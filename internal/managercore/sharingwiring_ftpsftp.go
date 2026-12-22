package managercore

// sharingwiring_ftpsftp.go — SFTP/FTP(SFTPGo)协议面在 Manager 的竖切
// (naslo-ipkw7.2;docs/architecture.md §1.1/§4.3/§5.2):cmd/nasd 随两进
// 程改造退役(naslo-mht4)后,SFTPGo 的生产装配(sftpwiring.go)随目录删
// 失,manager 侧从未接回——provider 实现、API 面、竖切测试都在,但生产装
// 配零调用方(/api/v1/sharing/ftpsftp/* 在真实部署里 404,provider_
// instances 里 sftpgo 行数恒 0)。本文件把「面」重建在 Manager:装配 +
// Surface 四方法 + 两条 binding 腿。集成注入(managerSharingHandler /
// wiring.go)由主会话在合并时做,本文件只导出可注入对象。
//
// ── 与 nasd 形态的结构性差异(逐条裁决)────────────────────────────────
//
//  1. 渲染输入的宿主路径:Manager 无 storage 台账(space_bindings 归
//     Core 库),路径解析走 Core folder 事实通道(sharingwiring.go 的
//     coreFolderFacts:Core 资源登记行的 Path ⊕ folder 相对路径)。Core
//     行不携带宿主路径 = 渲染输入无法兑现导出边界,typed 拒绝(与 NFS/
//     SMB 同缝)。
//  2. 渲染输入的授权行:派生语义是 identity+storage 域事实的组合,派生
//     单点留在 Core 侧 service sharing 子树(servicecredentials.go),
//     Manager 经 ListProtocolAccessRowsForFolder(space, folder, "SFTP")
//     取逐 folder 投影(naslo-0fohz:文件夹级覆盖逐主体改写空间底座,行
//     access 可为 RW/RO),零授权语义复制。通道失效 = typed SERVER_BUSY,
//     绝不按「无人被授权」继续(纪律 5)。
//  3. 账号供给表(sftpgo_accounts,v040)落 Manager 自持库:供给是「凭据
//     材料显式落库 → 下一次 Apply 渲染进 dump」,与 smb 的宿主 passdb
//     供给不同——dump 是 memory driver 每次启动从 NAS 文件收敛的确定性
//     产物,账号面没有任何宿主独立事实可与之竞争。
//
// 供给语义与门(继承 nasd,naslo-gdd):未供给凭据(secret_hash 空且
// public_keys 空)的已授权账号不进 dump——门是关闭的(fail-closed,smb
// valid users 先例)。口令在供给边界 argon2id(identity-security.md §2
// 同一策略,复用 auth.HashPassword,不自造参数);明文只过请求体,哈希形
// 态之外永不存续,渲染入口对明文形态 typed 拒绝(双保险)。
//
// 失败语义继承 nasd(sftpwiring.go 文件头 + smbwiring.go 文件头):域事实
// 已落库后的 Reconcile 失败以 typed 错误上抛,本层永不回滚已落库的域事
// 实;三态回执逐字透传。Apply 回执 RestartPending 恒 true(后端 2.7.6
// 无热加载,实测钉死),不折进 state:文件代际已落盘核验,运行中实例是
// 否已服务该代际由宿主重启后的观察结算。
//
// 诚实边界(逐字):dump 是 all-or-nothing 装载——渲染输入的准入在触盘
// 之前 typed 拒绝;全部 binding 停用/全部账号无供给折算为零监听 + 零账
// 号的合法空代际(naslo-inkb:末位退出必须落盘,已停用 binding 与已撤凭
// 据的旧代际不得继续占据协议面)。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/api"
	"naslo/internal/assembly"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/providers/ftpsftp"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// sftpStateDirName 是 SFTPGo 实例受控根在数据目录下的子目录名(受控路
// 径语义单一事实来源:sftpgo.json、用户 dump、宿主密钥与 templates 都在
// 它之下)。
const sftpStateDirName = "sftpgo"

// sftpEmailTemplates 是后端启动即装载的邮件模板全集(2.7.6 实测逐个钉
// 死:缺任何一个 = 启动即退;文件存在即可,空模板合法——装配铸造空模
// 板,不发明邮件内容)。
var sftpEmailTemplates = []string{"reset-password.html", "password-expiration.html"}

// SFTPConfig 是 SFTPGo 实例的部署事实覆盖(SharingConfig.SFTP;nil =
// 缺省回环 SFTP 监听、无 FTP)。监听 pin 进渲染基线,改它 = 下一次 Apply
// 的配置代际变更(基线缝按 ExpectedDigest 拒绝旧提交)。
type SFTPConfig struct {
	// Address 是监听/证明地址(IP 字面量;"" = 127.0.0.1)。
	Address string
	// SFTPPort 是 SFTP 监听端口(0 = 2022,后端缺省)。
	SFTPPort int
	// FTP 是可选的 FTP/FTPS 监听(nil = 本部署不暴露 FTP;能力差异如实
	// 呈现:plain 是明文协议,TLS 词表是同一 binding 的收窄)。
	FTP *SFTPFTPConfig
}

// SFTPConfigFromFlags 把 serve 的 SFTP/FTP 监听 flags 折算成部署事实
// (naslo-0dpkd):词表外 TLS mode、证书不成对、FTP 端口与 TLS 组合矛盾在
// main 解析期即拒——不把必然失败的部署送进装配。零 flags = nil(缺省
// 回环 SFTP 2022、FTP 关),与「不带任何新 flag 启动 = 今天的行为」一致。
func SFTPConfigFromFlags(address string, sftpPort, ftpPort int, tlsMode, certPath, keyPath string) (*SFTPConfig, error) {
	if sftpPort == 0 && ftpPort == 0 && address == "" && tlsMode == "" && certPath == "" && keyPath == "" {
		return nil, nil
	}
	switch {
	case ftpPort != 0 && (certPath == "") != (keyPath == ""):
		return nil, errs.E(errs.CodeSchemaInvalid,
			"nas-manager: -ftp-cert and -ftp-key must be given together (paired paths, or both empty = TLS off)",
			"field", "ftp.tls")
	case ftpPort != 0 && certPath != "" && tlsMode == "":
		return nil, errs.E(errs.CodeSchemaInvalid,
			"nas-manager: FTP certificates require -ftp-tls-mode explicit or implicit (plain FTP does not read certificates)",
			"field", "ftp.tlsMode")
	}
	cfg := &SFTPConfig{Address: address, SFTPPort: sftpPort}
	if ftpPort != 0 {
		switch ftpsftp.TLSVocabulary(tlsMode) {
		case "", ftpsftp.TLSNone:
			tlsMode = ""
		case ftpsftp.TLSExplicit:
			tlsMode = "explicit"
		case ftpsftp.TLSImplicit:
			tlsMode = "implicit"
		default:
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("nas-manager: -ftp-tls-mode %q is not in the vocabulary (plain/explicit/implicit)", tlsMode),
				"field", "ftp.tlsMode")
		}
		cfg.FTP = &SFTPFTPConfig{
			Port:               ftpPort,
			TLSMode:            tlsMode,
			CertificatePath:    certPath,
			CertificateKeyPath: keyPath,
		}
	}
	return cfg, nil
}

// SFTPFTPConfig 是 FTP/FTPS 监听的部署事实。
type SFTPFTPConfig struct {
	// Port 是 FTP 监听端口(必填;0 = 未配置)。
	Port int
	// TLSMode 是传输安全词表(""(= plain)/plain/explicit/implicit;词汇
	// 单点在 providers/ftpsftp,装配只做部署词到渲染词的折算)。
	TLSMode string
	// CertificatePath/CertificateKeyPath 是 PEM 证书与私钥的绝对路径
	// (TLS 模式必填;存在性归部署,实测缺失 = 后端启动失败腿)。
	CertificatePath    string
	CertificateKeyPath string
}

// sftpFace 是装配完成的 SFTPGo 生产面:渲染/Apply 面、登记身份、账号供
// 给面与协调面的一份组合(组合根内可见,竖切测试经它驱动全链)。实现
// api.SharingFTPSFTPSurface(投影方法在文件尾)。
type sftpFace struct {
	db    *sqlite.DB
	core  *CoreClient
	coord *instance.Coordinator
	spec  ftpsftp.Spec
	uid   string
	// usersDumpPath/templatesPath 是渲染基线的两个伴生路径(dump 位置由
	// 渲染输入携带进 data_provider.name;templates 是后端启动必需)。
	usersDumpPath string
	templatesPath string
	// sftpListener/ftpListener 是部署监听事实(渲染输入的常量部分;
	// binding 的启停决定它们是否进当前代际的渲染输入)。
	sftpListener ftpsftp.SFTPBinding
	ftpListener  *ftpsftp.FTPBinding
}

// assembleFTPSFTPFace 实例化生产 SFTPGo 面:受控目录、templates 空模板
// 铸造、监听事实、登记与(片段在场时的)开机身份连续性核验。任何一步失
// 败都上抛——装配失败不留半个事实。装配在受控目录下只铸 templates 下
// 的两封空模板:host keys 由后端在配置目录自动生成(实测),配置与 dump
// 在首次 Apply 才落盘。
func assembleFTPSFTPFace(ctx context.Context, db *sqlite.DB, core *CoreClient, dataDir string, cfg *SFTPConfig) (*sftpFace, error) {
	if db == nil || core == nil {
		return nil, errs.E(errs.CodeInternal, "nas-manager: sftpgo assembly requires the control database and the core folder-fact channel")
	}
	if strings.TrimSpace(dataDir) == "" {
		return nil, errs.E(errs.CodeInternal, "nas-manager: sftpgo assembly requires the manager data directory")
	}
	dir := filepath.Join(dataDir, sftpStateDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: sftpgo assembly: create controlled instance directory %s: %v", dir, err))
	}
	templates := filepath.Join(dir, "templates", "email")
	if err := os.MkdirAll(templates, 0o700); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: sftpgo assembly: create templates directory %s: %v", templates, err))
	}
	for _, name := range sftpEmailTemplates {
		path := filepath.Join(templates, name)
		if _, statErr := os.Stat(path); statErr == nil {
			continue // 已铸造(重启幂等);不覆盖——NAS 管理痕迹不被装配重写。
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: sftpgo assembly: the email template %s cannot be inspected: %v", path, statErr))
		}
		if werr := os.WriteFile(path, nil, 0o600); werr != nil {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: sftpgo assembly: write template %s: %v", path, werr))
		}
	}
	f := &sftpFace{
		db:            db,
		core:          core,
		spec:          ftpsftp.Spec{ConfigPath: filepath.Join(dir, "sftpgo.json")},
		usersDumpPath: filepath.Join(dir, "users.json"),
		templatesPath: filepath.Join(dir, "templates"),
		sftpListener:  ftpsftp.SFTPBinding{Address: "127.0.0.1", Port: 2022},
	}
	if cfg != nil {
		if cfg.Address != "" {
			f.sftpListener.Address = cfg.Address
		}
		if cfg.SFTPPort != 0 {
			f.sftpListener.Port = cfg.SFTPPort
		}
		if cfg.FTP != nil {
			fb := ftpsftp.FTPBinding{
				Address:            f.sftpListener.Address,
				Port:               cfg.FTP.Port,
				TLSMode:            ftpsftp.TLSNone,
				CertificatePath:    cfg.FTP.CertificatePath,
				CertificateKeyPath: cfg.FTP.CertificateKeyPath,
			}
			switch ftpsftp.TLSVocabulary(cfg.FTP.TLSMode) {
			case "", ftpsftp.TLSNone:
			case ftpsftp.TLSExplicit:
				fb.TLSMode = ftpsftp.TLSExplicit
			case ftpsftp.TLSImplicit:
				fb.TLSMode = ftpsftp.TLSImplicit
			default:
				return nil, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("nas-manager: sftpgo assembly: ftp tls mode %q is not in the vocabulary (plain/explicit/implicit)", cfg.FTP.TLSMode),
					"field", "ftp.tlsMode")
			}
			f.ftpListener = &fb
		}
	}
	if err := f.spec.Validate(); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nas-manager: sftpgo assembly: instance spec: %v", err))
	}
	// 登记面(naslo-lim.2 判据,v2 指纹;naslo-myw74 修订):UID 从在场片段
	// 的 naslo 标记读回(同一部署跨重启同一身份;同路径重建携带不同 UID 强
	// 制重新登记);首落盘(片段不在场)时从 <DataDir>/instances/ 下的身份标记
	// 读回预铸身份——同一锚点的重启复用同一 UID,不再每次 MintUID。指纹 =
	// sha256(路径 ⊕ UID)。在场但无标记 = 装配 typed 拒绝(naslo-vhgcy,与
	// SMB/NFS/gerbera/s3gateway 四面同批:外来内容不能默认为 Naslo 状态,
	// 静默铸新 UID 只会给旧登记留 Confirmed 脏行)。
	uid, err := resolveInstanceUID(instanceIdentityRequest{
		DataDir:         dataDir,
		Provider:        ftpsftp.ProviderKind,
		ManagedPath:     f.spec.ConfigPath,
		IdentityAnchor:  f.spec.ConfigPath,
		Scene:           "nas-manager: sftpgo assembly",
		Noun:            "managed config",
		PathField:       "configPath",
		ParseManagedUID: ftpsftp.ManagedUID,
	})
	if err != nil {
		return nil, err
	}
	fp, err := ftpsftp.InstanceFingerprint(f.spec.ConfigPath, uid)
	if err != nil {
		return nil, err
	}
	rec, outcome, err := instance.Register(ctx, db, instance.Spec{
		UID:             uid,
		Provider:        ftpsftp.ProviderKind,
		BackendIdentity: fp,
		Creation:        instance.CreationNASCreated,
		CreationMarker:  f.spec.ConfigPath,
	})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: sftpgo assembly: instance registration: %w", err)
	}
	f.uid = rec.UID
	// 开机身份核验(尽力而为的观察,写闸才是强制点;smb 面同款):片段在
	// 场时出示新鲜证据核对登记身份;出示不了(IDENTITY_UNVERIFIED)或与
	// 登记不符(IDENTITY_CHANGED)都如实留痕,实例级写入随后 fail-closed
	// 拒绝,装配本身不因身份事实拒绝上线(观察不冒充裁决)。
	present, err := sftpManagedFragmentPresent(f.spec.ConfigPath)
	if err != nil {
		return nil, err
	}
	if present {
		ev, aerr := ftpsftp.AttestInstance(f.spec.ConfigPath)
		switch {
		case aerr != nil:
			log.Printf("nas-manager assembly: sftpgo instance %s identity evidence unavailable (%v); management writes stay refused until re-registration", rec.UID, aerr)
		default:
			if _, verr := instance.VerifyIdentity(ctx, db, rec.UID, ev); verr != nil {
				log.Printf("nas-manager assembly: sftpgo instance %s identity verification failed (%v); the dispute is on record and management writes stay refused", rec.UID, verr)
			}
		}
	}
	// 共同配置版本纪元的持久底线(naslo-tper 同款;SMB/NFS 面各自持一份
	// 进程内纪元,实例互斥按实例 UID 分离)。
	coord, err := instance.NewCoordinatorWithLedger(ctx, managerEpochLedger{db: db})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: sftpgo assembly: %w", err)
	}
	f.coord = coord
	log.Printf("nas-manager assembly: sftpgo instance %s registered (%s) at %s (sftp %s:%d, ftp %s, users dump %s; no in-process daemon face — the process lifecycle belongs to the host supervisor)",
		rec.UID, outcome, f.spec.ConfigPath, f.sftpListener.Address, f.sftpListener.Port, sftpFTPListenerLog(f.ftpListener), f.usersDumpPath)
	return f, nil
}

// sftpFTPListenerLog 是装配日志的 FTP 监听呈现(nil = 本部署不暴露 FTP)。
func sftpFTPListenerLog(fb *ftpsftp.FTPBinding) string {
	if fb == nil {
		return "off"
	}
	return fmt.Sprintf("%s:%d/%s", fb.Address, fb.Port, fb.TLSMode)
}

// sftpManagedFragmentPresent 观察受管片段的在场性并区分错误类(smb 面
// managedSMBFragmentPresent 同款裁剪):NotExist 是合法空态;其余 Stat
// 错误是「观察不了」不是「不在场」——fail-closed typed 上抛,绝不静默当
// 作缺席跳过身份闸。
func sftpManagedFragmentPresent(path string) (bool, error) {
	if _, statErr := os.Stat(path); statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			return false, nil
		}
		return false, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: sftpgo managed fragment %s cannot be inspected (%v); the identity gate refuses closed instead of treating the unobservable fragment as absent", path, statErr))
	}
	return true, nil
}

// ── 渲染链 ──────────────────────────────────────────────────────────

// Reconcile 是渲染路径的生产执行体(§4.3 全程):实例互斥 → 身份闸(片
// 段在场时才出示新鲜证据并授权写入)→ 控制库事实 → 渲染输入 → 当前双
// 文件摘要 + 已确认基线对照 → ftpsftp.Apply(授权闸/备份/原子写/读回复
// 核在 Provider 缝内)→ 仅 applied 时发布共同配置版本。身份/基线/输入
// 形状拒绝发生在任何宿主触碰之前(零触碰)。返回 Apply 的文件面回执
// (RestartPending 恒 true);restartPending 不折进 state。
func (f *sftpFace) Reconcile(ctx context.Context) (ftpsftp.ApplyReceipt, error) {
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return ftpsftp.ApplyReceipt{}, err
	}
	defer unlock()
	present, err := sftpManagedFragmentPresent(f.spec.ConfigPath)
	if err != nil {
		return ftpsftp.ApplyReceipt{}, err
	}
	if present {
		ev, aerr := ftpsftp.AttestInstance(f.spec.ConfigPath)
		if aerr != nil {
			return ftpsftp.ApplyReceipt{}, aerr
		}
		if _, aerr := instance.AuthorizeWrite(ctx, f.db, f.uid, ev); aerr != nil {
			return ftpsftp.ApplyReceipt{}, aerr
		}
	}
	cfgIn, usersIn, err := f.renderInput(ctx)
	if err != nil {
		return ftpsftp.ApplyReceipt{}, err
	}
	baselines, err := f.currentBaselines()
	if err != nil {
		return ftpsftp.ApplyReceipt{}, err
	}
	if err := f.checkManagedConfigBaseline(ctx, baselines); err != nil {
		return ftpsftp.ApplyReceipt{}, err
	}
	receipt, err := ftpsftp.Apply(f.spec, cfgIn, usersIn, baselines)
	if err != nil {
		return ftpsftp.ApplyReceipt{}, err
	}
	if receipt.State != ftpsftp.StateApplied {
		log.Printf("nas-manager: sftpgo instance %s apply settled %s (%s); durable confirmed baseline publication withheld", f.uid, receipt.State, receipt.Detail)
		return receipt, nil
	}
	if err := f.publishConfigVersion(ctx, receipt); err != nil {
		return receipt, err
	}
	return receipt, nil
}

// PreflightBindingMutation 在 binding CAS 提交前拒绝已知的外部漂移;
// Reconcile 在实例锁内重验同一比较。
func (f *sftpFace) PreflightBindingMutation(ctx context.Context) error {
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return err
	}
	defer unlock()
	observed, err := f.currentBaselines()
	if err != nil {
		return err
	}
	return f.checkManagedConfigBaseline(ctx, observed)
}

// currentBaselines 在临界区内读取两个管理文件,供外部漂移比较和 Provider
// Apply 的逐文件竞态复核使用。漂移检查先于 Apply;因此这里读取当前摘要不
// 会把它直接采纳为新基线。缺席 = 首落盘(空基线;Apply 要求目标文件不
// 在场)。
func (f *sftpFace) currentBaselines() (ftpsftp.ApplyBaselines, error) {
	var bl ftpsftp.ApplyBaselines
	raw, err := os.ReadFile(f.spec.ConfigPath)
	switch {
	case err == nil:
		bl.ConfigDigest = ftpsftp.Digest(string(raw))
	case errors.Is(err, fs.ErrNotExist):
	default:
		return bl, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: sftpgo reconcile: the managed config %s is unreadable: %v", f.spec.ConfigPath, err))
	}
	raw, err = os.ReadFile(f.usersDumpPath)
	switch {
	case err == nil:
		bl.UsersDigest = ftpsftp.Digest(string(raw))
	case errors.Is(err, fs.ErrNotExist):
	default:
		return bl, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: sftpgo reconcile: the users dump %s is unreadable: %v", f.usersDumpPath, err))
	}
	return bl, nil
}

// checkManagedConfigBaseline 比较当前双文件摘要与最近一次确认的共同配置
// 摘要:确认行缺席且两个文件也缺席 = 首落盘(放行);文件在场却无确认基线
// = typed 拒绝(不自动重基);基线不符 = 外部漂移 typed 拒绝(不自动重
// 基)。自伤半代际(一次 Apply 物理上两次 rename,崩溃可留下「一个文件 =
// 本方中断渲染、另一个 = 确认基线」)识别成立时放行——Apply 以在场字节为
// 基线按控制库事实补完整代。
func (f *sftpFace) checkManagedConfigBaseline(ctx context.Context, observed ftpsftp.ApplyBaselines) error {
	baseline, ok, err := f.db.ManagedConfigBaseline(ctx, sqlite.ManagedConfigSFTPGo, f.spec.ConfigPath)
	if err != nil {
		return err
	}
	observedFingerprint := sftpConfigFingerprint(observed.ConfigDigest, observed.UsersDigest)
	if !ok {
		if observed.ConfigDigest == "" && observed.UsersDigest == "" {
			return nil
		}
		return errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("nas-manager: sftpgo managed files at %s and %s exist without a persisted confirmed baseline; back them up and move them out of the managed paths before explicitly requesting a fresh render", f.spec.ConfigPath, f.usersDumpPath),
			"configPath", f.spec.ConfigPath, "usersPath", f.usersDumpPath,
			"observedFingerprint", observedFingerprint)
	}
	if baseline == observedFingerprint {
		return nil
	}
	if f.halfGenerationResidue(ctx, baseline, observed) {
		log.Printf("nas-manager: sftpgo instance %s self-inflicted half-generation residue identified (confirmed %q, observed %q: one managed file holds Naslo's interrupted render, the other holds the confirmed baseline); the apply completes the whole generation from control-library facts", f.uid, baseline, observedFingerprint)
		return nil
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("nas-manager: sftpgo managed files changed outside Naslo (confirmed %q, observed %q); review the external edit and resolve it before resubmitting the binding change", baseline, observedFingerprint),
		"configPath", f.spec.ConfigPath, "usersPath", f.usersDumpPath,
		"expectedFingerprint", baseline, "observedFingerprint", observedFingerprint)
}

// halfGenerationResidue 识别自伤半代际:「一个管理文件 = 本方中断渲染、另
// 一个 = 已确认基线」的两副形状(见 nasd 同款裁注)。判据是渲染对同一控
// 制库事实 + 同一实例 UID 确定性——在场文件字节逐字等于重渲染 digest 即
// 证明该半是本方产物。识别不成立(任一半既非本方渲染也非确认基线)= 真
// 外部漂移,调用方照旧 typed 拒绝;解析/渲染/读取任何一步失败 = 无法自
// 证,一律按未识别返回 false(fail closed)。
func (f *sftpFace) halfGenerationResidue(ctx context.Context, baseline string, observed ftpsftp.ApplyBaselines) bool {
	baseCfg, baseUsers, ok := parseSFTPFingerprint(baseline)
	if !ok || baseCfg == "" || baseUsers == "" {
		return false
	}
	cfgIn, usersIn, err := f.renderInput(ctx)
	if err != nil {
		return false
	}
	artCfg, err := ftpsftp.RenderConfig(cfgIn)
	if err != nil {
		return false
	}
	artUsers, err := ftpsftp.RenderUsers(usersIn)
	if err != nil {
		return false
	}
	switch {
	case observed.ConfigDigest == artCfg.Digest && observed.UsersDigest == baseUsers:
		return true
	case observed.ConfigDigest == baseCfg && observed.UsersDigest == artUsers.Digest:
		return true
	}
	return false
}

// parseSFTPFingerprint 把 sftpConfigFingerprint 的拼接形态("config=<c>;
// users=<u>")拆回两份 digest(与拼接腿同源,不发明第二词形)。形状不符
// 或任一半为空 = false,不猜。
func parseSFTPFingerprint(fp string) (configDigest, usersDigest string, ok bool) {
	rest, ok := strings.CutPrefix(fp, "config=")
	if !ok {
		return "", "", false
	}
	cfg, users, ok := strings.Cut(rest, ";users=")
	if !ok || cfg == "" || users == "" {
		return "", "", false
	}
	return cfg, users, true
}

// sftpConfigFingerprint 是本 Provider 的共同配置面指纹:配置体与用户
// dump 两份既有 digest 事实的确定性拼接(判据归 Provider;拼接形态在发布
// 腿与漂移诊断两处同源)。
func sftpConfigFingerprint(configDigest, usersDigest string) string {
	return "config=" + configDigest + ";users=" + usersDigest
}

// publishConfigVersion 是写面的共同版本发布腿(§4.3「重新观察真实效果 →
// 验证后确认基线 → 再发布新的共同观察版本」):发布闸 = 写后必观察——重
// 读两个管理文件,内容摘要逐字复现本次渲染代际(receipt 的
// ConfigDigest/UsersDigest,Apply 读回复核过的期望值)才发布;证据缺席
// (读失败/digest 不符 = 失败回执或回滚结算)如实不发布,不伪造。单一共
// 同版本折叠 SFTP 与 FTP 两个协议视角与共享用户面(各协议视角读回一致,
// 不各自维护一份)。同指纹重复发布折叠为同一版本(changed=false);指纹
// 变化纪元 +1。
func (f *sftpFace) publishConfigVersion(ctx context.Context, receipt ftpsftp.ApplyReceipt) error {
	if receipt.ConfigDigest == "" || receipt.UsersDigest == "" {
		return errs.E(errs.CodeInternal, "nas-manager: sftpgo applied receipt has no config/users digests to persist")
	}
	raw, err := os.ReadFile(f.spec.ConfigPath)
	if err != nil || ftpsftp.Digest(string(raw)) != receipt.ConfigDigest {
		return errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("nas-manager: sftpgo config %s could not be read back at the applied generation; durable baseline was not published: %v", f.spec.ConfigPath, err),
			"configPath", f.spec.ConfigPath, "expectedDigest", receipt.ConfigDigest)
	}
	raw, err = os.ReadFile(f.usersDumpPath)
	if err != nil || ftpsftp.Digest(string(raw)) != receipt.UsersDigest {
		return errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("nas-manager: sftpgo users dump %s could not be read back at the applied generation; durable baseline was not published: %v", f.usersDumpPath, err),
			"usersPath", f.usersDumpPath, "expectedDigest", receipt.UsersDigest)
	}
	fp := sftpConfigFingerprint(receipt.ConfigDigest, receipt.UsersDigest)
	if err := f.db.SaveManagedConfigBaseline(ctx, sqlite.ManagedConfigSFTPGo, f.spec.ConfigPath, fp); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: sftpgo apply succeeded but durable confirmed config baseline for %s could not be saved: %v", f.spec.ConfigPath, err))
	}
	_, had := f.coord.InstanceConfig(f.uid)
	v, changed, err := f.coord.PublishConfig(ctx, f.uid, fp)
	if err != nil {
		return fmt.Errorf("nas-manager: sftpgo instance %s in-process common config version publication after durable baseline: %w", f.uid, err)
	}
	switch {
	case !had:
		log.Printf("nas-manager: sftpgo instance %s published common config version epoch=%d (fingerprint %s)", f.uid, v.Epoch, clipManagerFingerprint(v.Fingerprint))
	case changed:
		log.Printf("nas-manager: sftpgo instance %s common config version advanced to epoch=%d (new generation)", f.uid, v.Epoch)
	default:
		// 同指纹折叠:重复应用不推进纪元,SFTP/FTP 视角继续读回同一版本。
	}
	return nil
}

// ── 渲染输入(控制库事实 → 两个产物)────────────────────────────────

// sftpGrantedAccount 是授权行折算的一行:账号 → 产品三值 + 导出目录。
type sftpGrantedAccount struct {
	Username string
	Dir      string
	Access   rights.ProductAccess
}

// sftpFold 是控制库账号面的一次折算结果(binding 门、授权行、目录解析;
// 渲染输入与 pending 视图共用同一折算——两个消费者看同一事实)。
type sftpFold struct {
	// granted 是折算后的授权行(确定性序:目录序 × 用户名字节序;同名同
	// 目录合并,同名不同目录/同目录矛盾在折算时 typed 拒绝)。
	granted []sftpGrantedAccount
	// sftpUsed/ftpUsed 是是否有 Enabled binding 使用对应协议(binding 启
	// 停 = 渲染输入监听集的进出)。
	sftpUsed, ftpUsed bool
}

// renderInput 把 Core folder 事实 × Manager 台账 × Core 授权行投影 × 账号
// 供给表组装成两个渲染输入。诚实边界:
//   - 只收 Enabled 的 SFTP/FTP binding(binding 启停 = 渲染输入监听集的
//     进出;Disabled 行在本 Provider 的 dump 里没有形态——协议面无
//     available 位);
//   - folder 宿主路径 = Core 资源登记行 Path ⊕ folder 相对路径;资源无路
//     径 = 渲染输入无法兑现共享边界,typed 拒绝(与 NFS/SMB 同缝);
//   - 未供给凭据(secret_hash 空且 public_keys 空)的已授权账号不进
//     dump(门关闭,fail-closed,smb valid users 先例);
//   - 零折算行/零供给/零 Enabled binding = 空代际照常渲染(零监听 + 零
//     账号;naslo-inkb:末位退出的「不再导出」必须落盘——停用/撤凭据事
//     实已落库,拒绝渲染会让旧监听与已撤凭据的旧代际继续占据协议面);
//   - Enabled FTP binding 而部署未配 FTP 监听 = typed 拒绝(监听是渲染
//     输入的常量事实,缺席的腿无法诚实渲染,naslo-7fs5;解引用 nil 的形
//     状由钉测钉死)。
func (f *sftpFace) renderInput(ctx context.Context) (ftpsftp.ConfigInput, ftpsftp.UsersInput, error) {
	fold, err := f.foldAccounts(ctx)
	if err != nil {
		return ftpsftp.ConfigInput{}, ftpsftp.UsersInput{}, err
	}
	accounts, err := f.listAccounts(ctx)
	if err != nil {
		return ftpsftp.ConfigInput{}, ftpsftp.UsersInput{}, err
	}
	supplied := make(map[string]sftpAccount, len(accounts))
	for _, a := range accounts {
		supplied[a.Username] = a
	}
	users := make([]ftpsftp.UserSpec, 0, len(fold.granted))
	for _, g := range fold.granted {
		acc, ok := supplied[g.Username]
		if !ok || (acc.SecretHash == "" && len(acc.PublicKeys) == 0) {
			continue // 未供给 = 门关闭(不在 dump = 无法认证,fail-closed)。
		}
		users = append(users, ftpsftp.UserSpec{
			Username:   g.Username,
			SecretHash: acc.SecretHash,
			PublicKeys: acc.PublicKeys,
			Access:     g.Access,
			Dir:        g.Dir,
		})
	}
	cfgIn := ftpsftp.ConfigInput{
		InstanceUID:   f.uid,
		UsersDumpPath: f.usersDumpPath,
		TemplatesPath: f.templatesPath,
	}
	if fold.sftpUsed {
		cfgIn.SFTP = []ftpsftp.SFTPBinding{f.sftpListener}
	}
	if fold.ftpUsed {
		if f.ftpListener == nil {
			return ftpsftp.ConfigInput{}, ftpsftp.UsersInput{}, errs.E(errs.CodeSchemaInvalid,
				"sftp render input: an enabled ftp binding needs the deployment ftp listener, but this deployment configures none; the ftp leg cannot be rendered (configure the ftp listener or disable the binding)")
		}
		cfgIn.FTP = []ftpsftp.FTPBinding{*f.ftpListener}
	}
	return cfgIn, ftpsftp.UsersInput{Users: users}, nil
}

// foldAccounts 把控制库事实折算成账号面:Core Active folder × Enabled
// SFTP/FTP binding(启停的渲染输入进出)× 逐文件夹授权行投影 × 宿主路
// 径解析。诚实边界:
//   - 零 Enabled binding 的折算如实空手而归——零监听 + 零账号的空代际照
//     常渲染落盘(naslo-inkb);
//   - 一个账号同时被两个不同目录的 binding 授权 = 一个账号无法诚实承载
//     两个 home_dir,typed 拒绝(同目录的重复授权行:权限矛盾同样拒绝,
//     权限一致则合并为一份);
//   - 授权行按 folder 取(naslo-0fohz:文件夹级覆盖逐主体改写空间底座,
//     行 access 可为 RW/RO;home_dir 的 permissions 随行——RO = list/
//     download,实机钉死的只读臂);
//   - 授权行投影失效(通道不可达/对端拒绝)typed 上抛——通道失效不是
//     「无人被授权」(纪律 5)。
func (f *sftpFace) foldAccounts(ctx context.Context) (sftpFold, error) {
	folders, roots, err := f.coreFolderFacts(ctx)
	if err != nil {
		return sftpFold{}, err
	}
	active := make(map[string]bool, len(folders))
	for _, cf := range folders {
		active[cf.UID] = true
	}
	fold := sftpFold{granted: []sftpGrantedAccount{}}
	byName := map[string]sftpGrantedAccount{}
	rowsByFolder := map[string][]sftpGrantedAccount{}
	for _, cf := range folders {
		bindings, err := sharing.ListBindings(ctx, f.db, cf.UID)
		if err != nil {
			return sftpFold{}, err
		}
		var hasSFTP, hasFTP bool
		for _, b := range bindings {
			if b.Status != sharing.BindingEnabled {
				continue
			}
			switch b.Protocol {
			case sharingProtocolSFTP:
				hasSFTP = true
			case sharingProtocolFTP:
				hasFTP = true
			}
		}
		if !hasSFTP && !hasFTP {
			continue
		}
		fold.sftpUsed = fold.sftpUsed || hasSFTP
		fold.ftpUsed = fold.ftpUsed || hasFTP
		root := strings.TrimSpace(roots[cf.RootUID])
		if root == "" {
			return sftpFold{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("sftp render input: shared folder %s resolves to directory resource %s which records no host access path; the host path cannot be resolved and nothing is exported", cf.UID, cf.RootUID),
				"folderUid", cf.UID, "rootUid", cf.RootUID)
		}
		// home_dir 是 folder 的完整宿主路径(空间访问根 + folder 相对路径;
		// 与 smb share path 同一解析,路径只是访问位置,§3.2)。
		dir := filepath.Join(root, cf.Path)
		rows, ok := rowsByFolder[cf.UID]
		if !ok {
			coreRows, cerr := f.core.ListProtocolAccessRowsForFolder(ctx, cf.RootUID, cf.UID, sharingProtocolSFTP)
			if cerr != nil {
				return sftpFold{}, cerr
			}
			rows = make([]sftpGrantedAccount, 0, len(coreRows))
			for _, r := range coreRows {
				rows = append(rows, sftpGrantedAccount{Username: r.Username, Access: rights.ProductAccess(r.Access)})
			}
			rowsByFolder[cf.UID] = rows
		}
		for _, r := range rows {
			prev, dup := byName[r.Username]
			if !dup {
				row := sftpGrantedAccount{Username: r.Username, Dir: dir, Access: r.Access}
				byName[r.Username] = row
				fold.granted = append(fold.granted, row)
				continue
			}
			if prev.Dir != dir {
				return sftpFold{}, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("sftp render input: account %q is granted on two bindings exporting different directories (%s and %s); one sftpgo account carries one home_dir and cannot honestly serve both", r.Username, prev.Dir, dir),
					"username", r.Username)
			}
			if prev.Access != r.Access {
				return sftpFold{}, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("sftp render input: account %q carries contradictory access rows (%s and %s) across bindings of the same directory; one record cannot carry both", r.Username, prev.Access, r.Access),
					"username", r.Username)
			}
		}
	}
	// 悬挂台账行核验(全表 Enabled SFTP/FTP 行 × Core Active 集;只读两
	// 列,归 Manager 自有台账表——与 NFS/SMB 同缝:Core 侧已删而 split 守
	// 卫缝隙让台账行残留时,点名行 typed 拒绝,不静默跳过)。
	var dangling []string
	err = f.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := q.QueryContext(ctx,
			"SELECT id, folder_id, protocol FROM share_bindings WHERE protocol IN (?, ?) AND status = ?",
			sharingProtocolSFTP, sharingProtocolFTP, sharing.BindingEnabled)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, folderID, protocol string
			if err := rows.Scan(&id, &folderID, &protocol); err != nil {
				return err
			}
			if !active[folderID] {
				dangling = append(dangling, fmt.Sprintf("%s (%s binding on folder %s)", id, protocol, folderID))
			}
		}
		return rows.Err()
	})
	if err != nil {
		return sftpFold{}, fmt.Errorf("nas-manager: sftp render input: scan the binding ledger for dangling rows: %w", err)
	}
	if len(dangling) > 0 {
		return sftpFold{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("sftp render input: the manager binding ledger holds enabled sftp/ftp bindings whose folders are no longer active in the core registry (%s); the render was refused fail-closed — delete the stale bindings to resolve", strings.Join(dangling, ", ")))
	}
	return fold, nil
}

// coreFolderFacts 读取 Core folder 事实全集与「目录资源 → 宿主访问根」
// 映射(1 + N 次通道调用;sharingwiring.go 既有腿共用同一读路,零第二套
// 通道)。任一腿失败 typed 上抛——通道失效不是「没有 folder」。
func (f *sftpFace) coreFolderFacts(ctx context.Context) ([]CoreFolder, map[string]string, error) {
	roots, err := f.core.ListRoots(ctx)
	if err != nil {
		return nil, nil, err
	}
	paths := make(map[string]string, len(roots))
	var folders []CoreFolder
	for _, r := range roots {
		paths[r.UID] = strings.TrimSpace(r.Path)
		fs, err := f.core.ListRootFolders(ctx, r.UID)
		if err != nil {
			return nil, nil, err
		}
		folders = append(folders, fs...)
	}
	return folders, paths, nil
}

// ── 账号供给表(sftpgo_accounts,v040)─────────────────────────────────

// sftpAccount 是账号供给表的一行:实例账号的凭据材料(哈希/公钥形态;明
// 文永不落库——供给边界已哈希)。
type sftpAccount struct {
	Username   string
	SecretHash string
	PublicKeys []string
}

// listAccounts 读实例的全部账号供给行(确定性序:用户名字节序)。空集 =
// 无供给(合法初始态,门全关)。
func (f *sftpFace) listAccounts(ctx context.Context) ([]sftpAccount, error) {
	var out []sftpAccount
	err := f.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListNasdSFTPAccounts(ctx, f.uid)
		if err != nil {
			return fmt.Errorf("nas-manager: sftp accounts: list: %w", err)
		}
		for _, row := range rows {
			acc, err := mapSFTPAccount(row.Username, row.SecretHash, row.PublicKeys)
			if err != nil {
				return err
			}
			out = append(out, acc)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// mapSFTPAccount 逐列搬运一行供给记录;public_keys 是 canonical JSON 数组
// 文本,解码失败 = 记录不可解释,typed 拒绝(不猜)。
func mapSFTPAccount(username, secretHash, keys string) (sftpAccount, error) {
	acc := sftpAccount{Username: username, SecretHash: secretHash}
	if keys != "" {
		if err := json.Unmarshal([]byte(keys), &acc.PublicKeys); err != nil {
			return sftpAccount{}, errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: sftp accounts: public keys of %q do not decode as a JSON array: %v", acc.Username, err))
		}
	}
	return acc, nil
}

// setAccount 供给/轮换一个账号(upsert):单行写事务 + 同事务写后读回
// (RowsAffected 两段式;读回的行必须与提交材料逐字一致才回执)。昂贵哈希
// 已在调用方事务外完成——本事务只有单行 SQL。
func (f *sftpFace) setAccount(ctx context.Context, acc sftpAccount) error {
	keys, err := json.Marshal(acc.PublicKeys)
	if err != nil {
		return errs.E(errs.CodeInternal, fmt.Sprintf("nas-manager: sftp accounts: encode public keys: %v", err))
	}
	if len(keys) == 0 || string(keys) == "null" {
		keys = []byte("[]")
	}
	now := jsonx.FormatTime(time.Now())
	return f.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).UpsertNasdSFTPAccount(ctx, opdb.UpsertNasdSFTPAccountParams{
			InstanceUid: f.uid, Username: acc.Username, SecretHash: acc.SecretHash,
			PublicKeys: string(keys), CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("nas-manager: sftp accounts: upsert %s: %w", acc.Username, err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: sftp accounts: upsert %s affected %d rows, want 1", acc.Username, n))
		}
		// 写后必观察:同一事务读回,材料逐字一致才回执。
		row, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetNasdSFTPAccount(ctx, opdb.GetNasdSFTPAccountParams{
			InstanceUid: f.uid, Username: acc.Username,
		})
		if err != nil {
			return fmt.Errorf("nas-manager: sftp accounts: read back %s: %w", acc.Username, err)
		}
		if row.SecretHash != acc.SecretHash || row.PublicKeys != string(keys) {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: sftp accounts: %s did not read back after the write", acc.Username))
		}
		return nil
	})
}

// clearAccount 撤回账号供给(行删除;不存在 = 幂等缺席,不是错误;影响
// 行数两段式——>1 是库不变量破坏)。
func (f *sftpFace) clearAccount(ctx context.Context, username string) error {
	return f.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteNasdSFTPAccount(ctx, opdb.DeleteNasdSFTPAccountParams{
			InstanceUid: f.uid, Username: username,
		})
		if err != nil {
			return fmt.Errorf("nas-manager: sftp accounts: clear %s: %w", username, err)
		}
		if n > 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: sftp accounts: clear %s affected %d rows, want at most 1", username, n))
		}
		return nil
	})
}

// ── 观察面 ───────────────────────────────────────────────────────────

// Observe 跑实例的三级证据观察(实例互斥内的快照)。渲染输入可构造时直接
// 复用 Provider 的三级链(ftpsftp.Observe:L1 逐 binding 门面探测 + L2 双
// 管理文件结构 + L3 双文件字节比对),本层零复制 Provider 观察语义。渲染
// 输入无法构造(控制库事实不能诚实成代际:Enabled FTP binding 而部署无
// FTP 监听/授权行不可解释;零 binding 与零供给折算成合法空代际,照常比
// 对,naslo-inkb)时 L1 仍按部署监听事实探测、L2 照常解析,L3 按「证据没
// 赚到」如实 Unknown 并携带成因——观察不冒充健康,也不因比较意图缺席而
// 拒绝整个观察。
func (f *sftpFace) Observe(ctx context.Context) (ftpsftp.Observation, error) {
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return ftpsftp.Observation{}, err
	}
	defer unlock()
	// 双管理文件读回(装配职责;观察的字节输入)。缺席 = 结构证据按缺席
	// 呈现,读失败(非缺席)是通道失败 typed 上抛。
	configBytes, err := os.ReadFile(f.spec.ConfigPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ftpsftp.Observation{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: sftp observe: the managed config %s is unreadable: %v", f.spec.ConfigPath, err))
	}
	usersBytes, err := os.ReadFile(f.usersDumpPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ftpsftp.Observation{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: sftp observe: the users dump %s is unreadable: %v", f.usersDumpPath, err))
	}
	cfgIn, usersIn, rinErr := f.renderInput(ctx)
	if rinErr == nil {
		obs, oerr := ftpsftp.Observe(ctx, cfgIn, usersIn, configBytes, usersBytes)
		if oerr != nil {
			return ftpsftp.Observation{}, oerr
		}
		return obs, nil
	}
	// 渲染输入不可构造:证据轴按部署事实与结构解析呈现,L3 如实 Unknown。
	obs := ftpsftp.Observation{}
	// L1:部署监听事实(装配声明的托管端口;与文件轴互不冒充)。
	if p, perr := ftpsftp.ProbeBinding(ctx, ftpsftp.ProtocolSFTP, f.sftpListener.Address, f.sftpListener.Port); perr != nil {
		return ftpsftp.Observation{}, perr
	} else {
		obs.Bindings = append(obs.Bindings, p)
	}
	if f.ftpListener != nil {
		if p, perr := ftpsftp.ProbeBinding(ctx, ftpsftp.ProtocolFTP, f.ftpListener.Address, f.ftpListener.Port); perr != nil {
			return ftpsftp.Observation{}, perr
		} else {
			obs.Bindings = append(obs.Bindings, p)
		}
	}
	// L2:双管理文件结构解析(缺席 = 结构证据按缺席呈现)。
	obs.Config, _ = ftpsftp.ParseConfigFile(string(configBytes))
	obs.Users, _ = ftpsftp.ParseUsersFile(string(usersBytes))
	// L3:比较意图缺席不是「健康」——如实 Unknown 并携带成因。
	obs.RenderedConfig = ftpsftp.L3Result{Outcome: ftpsftp.BytesUnknown,
		Diagnosis: "the byte comparison was not earned: the control-library facts cannot render a generation right now (" + rinErr.Error() + ")"}
	obs.RenderedUsers = obs.RenderedConfig
	obs.Availability = ftpsftp.FoldObservation(obs)
	return obs, nil
}

// ── api.SharingFTPSFTPSurface 生产适配 ───────────────────────────────
//
// 实例存在性单点在登记面(Resolve;别的 Provider 的登记对本面同样
// NOT_FOUND——本面只服务自己的实例,反枚举);typed 拒绝逐字透传。

// resolveOwn 核对 instanceUid 是本装配登记的那份 sftpgo 实例(存在性单点
// 在登记面;未知 UID/别家 Provider 的登记一律 typed NOT_FOUND)。
func (f *sftpFace) resolveOwn(ctx context.Context, instanceUID string) error {
	rec, err := instance.Resolve(ctx, f.db, instanceUID)
	if err != nil {
		return err
	}
	if rec.Provider != ftpsftp.ProviderKind || rec.UID != f.uid {
		return errs.E(errs.CodeNotFound,
			fmt.Sprintf("no sftpgo instance %s is registered for this face", instanceUID),
			"instanceUid", instanceUID)
	}
	return nil
}

// Observation 实现观察路由(读回投影:逐轴搬运,不折叠、不改写)。
func (f *sftpFace) Observation(ctx context.Context, instanceUID string) (api.SharingFTPSFTPObservationView, error) {
	if err := f.resolveOwn(ctx, instanceUID); err != nil {
		return api.SharingFTPSFTPObservationView{}, err
	}
	obs, err := f.Observe(ctx)
	if err != nil {
		return api.SharingFTPSFTPObservationView{}, err
	}
	out := api.SharingFTPSFTPObservationView{
		InstanceUID:  instanceUID,
		Availability: obs.Availability,
		Config:       api.SharingFTPSFTPL2View{Outcome: string(obs.Config.Outcome), Detail: obs.Config.Detail},
		Users:        api.SharingFTPSFTPL2View{Outcome: string(obs.Users.Outcome), Detail: obs.Users.Detail},
		RenderedConfig: api.SharingFTPSFTPL3View{Outcome: string(obs.RenderedConfig.Outcome),
			Diagnosis: obs.RenderedConfig.Diagnosis, ExpectedDigest: obs.RenderedConfig.ExpectedDigest,
			ObservedDigest: obs.RenderedConfig.ObservedDigest},
		RenderedUsers: api.SharingFTPSFTPL3View{Outcome: string(obs.RenderedUsers.Outcome),
			Diagnosis: obs.RenderedUsers.Diagnosis, ExpectedDigest: obs.RenderedUsers.ExpectedDigest,
			ObservedDigest: obs.RenderedUsers.ObservedDigest},
	}
	for _, p := range obs.Bindings {
		out.Bindings = append(out.Bindings, api.SharingFTPSFTPBindingProbeView{
			Protocol: p.Protocol, Address: p.Address, Port: p.Port,
			Outcome: string(p.Outcome), Detail: p.Detail,
		})
	}
	return out, nil
}

// Users 实现账号面读回:users 投落盘 dump 的规范投影(协议面在册记
// 录);pending 投「授权行在、凭据未供给」的账号(门是关闭的)。两个事实
// 源分开列,互不冒充。
func (f *sftpFace) Users(ctx context.Context, instanceUID string) (api.SharingFTPSFTPUsersView, error) {
	if err := f.resolveOwn(ctx, instanceUID); err != nil {
		return api.SharingFTPSFTPUsersView{}, err
	}
	out := api.SharingFTPSFTPUsersView{InstanceUID: instanceUID,
		Users: []api.SharingFTPSFTPUserView{}, Pending: []string{}}
	raw, err := os.ReadFile(f.usersDumpPath)
	switch {
	case err == nil:
		views, verr := ftpsftp.ViewUsersDump(string(raw))
		if verr != nil {
			return api.SharingFTPSFTPUsersView{}, verr
		}
		for _, u := range views {
			out.Users = append(out.Users, api.SharingFTPSFTPUserView{
				Username: u.Username, Status: sftpUserStatusLabel(u.Enabled),
				Display: string(u.Access), Mappable: u.Mappable,
			})
		}
	case errors.Is(err, fs.ErrNotExist):
		// 首落盘前:dump 不在场,users 如实空(pending 照常投)。
	default:
		return api.SharingFTPSFTPUsersView{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: sftp users view: the managed dump %s is unreadable: %v", f.usersDumpPath, err))
	}
	fold, err := f.foldAccounts(ctx)
	if err != nil {
		return api.SharingFTPSFTPUsersView{}, err
	}
	accounts, err := f.listAccounts(ctx)
	if err != nil {
		return api.SharingFTPSFTPUsersView{}, err
	}
	supplied := map[string]bool{}
	for _, a := range accounts {
		supplied[a.Username] = a.SecretHash != "" || len(a.PublicKeys) > 0
	}
	for _, g := range fold.granted {
		if !supplied[g.Username] && (g.Access == rights.AccessReadWrite || g.Access == rights.AccessReadOnly) {
			out.Pending = append(out.Pending, g.Username)
		}
	}
	return out, nil
}

// sftpUserStatusLabel 把 dump 记录的 status 位投影成 wire 词(enabled/
// disabled,与 dump 源字节同源)。
func sftpUserStatusLabel(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}

// SetUser 供给/轮换一个账号的凭据材料:归属核对 → 名字形状门(与渲染入
// 口同一判定,越形名字直接 typed 422,不制造注定失败的落库事实)→ 口令
// 策略 + 供给边界 argon2id(明文只过请求体,从这一步起只以哈希形态存
// 续;哈希在任何事务之外完成)→ 公钥行形状门 → 至少一项凭据材料 → 落库
// → 供给事实记账回 Core(naslo-rfi4y;失败不回滚供给,如实日志+detail)
// → 驱动一次 Reconcile → 写后必观察读回。管理角色门在 api 层
// (SharingFTPSFTPAuthorizer),本面不重复授权。
func (f *sftpFace) SetUser(ctx context.Context, instanceUID, username string, in api.SharingFTPSFTPUserSet) (api.SharingFTPSFTPUserEditView, error) {
	if err := f.resolveOwn(ctx, instanceUID); err != nil {
		return api.SharingFTPSFTPUserEditView{}, err
	}
	if err := ftpsftp.ValidateUsername(username); err != nil {
		return api.SharingFTPSFTPUserEditView{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("sftp account supply: %v", err), "username", username)
	}
	acc := sftpAccount{Username: username}
	if in.Password != nil && strings.TrimSpace(*in.Password) != "" {
		// 口令策略与登录面同一(identity-security.md §2);哈希在供给边界完
		// 成——明文只过请求体,从这一步起只以哈希形态存续。Argon2 是昂贵
		// 计算:必须在任何写事务之外(纪律 3)。
		if err := auth.ValidateNewPassword(*in.Password); err != nil {
			return api.SharingFTPSFTPUserEditView{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("sftp account supply: password: %v", err), "username", username)
		}
		hash, err := auth.HashPassword(*in.Password)
		if err != nil {
			return api.SharingFTPSFTPUserEditView{}, err
		}
		acc.SecretHash = hash
	}
	for _, k := range in.PublicKeys {
		if err := ftpsftp.ValidatePublicKeyLine(k); err != nil {
			return api.SharingFTPSFTPUserEditView{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("sftp account supply: public key: %v", err), "username", username)
		}
		acc.PublicKeys = append(acc.PublicKeys, k)
	}
	if acc.SecretHash == "" && len(acc.PublicKeys) == 0 {
		return api.SharingFTPSFTPUserEditView{}, errs.E(errs.CodeSchemaInvalid,
			"sftp account supply: at least one credential material is required (a password or a public key); a record without either could never authenticate",
			"username", username)
	}
	if err := f.setAccount(ctx, acc); err != nil {
		return api.SharingFTPSFTPUserEditView{}, err
	}
	// 供给事实记账(naslo-rfi4y,与 SMB 链同一「宿主效应后记账」次序):
	// 宿主供给(sftpgo_accounts 落行)成功后把 (SFTP, name) 记回 Core 的
	// identity_protocol_credentials——PROTOCOL 臂的发射门以此行为事实源。
	// 记账是事实记录,失败不回滚供给(smb 供给编排 SupplySMBAccount 的记
	// 账失败折算同形:如实降 UNCERTAIN 级 detail,不冒充供给成功也不吞掉
	// 事实——本视图没有三态词位,诚实位置是 Apply.detail 加进程日志);
	// recorded=false 是 Core 的决定性「无事可记」(名字不是 PROTOCOL 主体
	// ——USER 臂的供给由 sftpgo_accounts 直接承载),不是失败。
	var recordDetail string
	if _, rerr := f.core.RecordProtocolCredential(ctx, sharingProtocolSFTP, username); rerr != nil {
		recordDetail = "SFTP host supply succeeded but the control-plane supply fact could not be recorded: " + rerr.Error()
		log.Printf("nas-manager: sftp account %s supply fact recording failed (supply kept, no rollback): %v", username, rerr)
	}
	receipt, err := f.Reconcile(ctx)
	if err != nil {
		return api.SharingFTPSFTPUserEditView{}, err
	}
	view, err := f.editView(ctx, instanceUID, username, receipt)
	if err != nil {
		return api.SharingFTPSFTPUserEditView{}, err
	}
	if recordDetail != "" {
		view.Apply.Detail = joinManagerDetail(view.Apply.Detail, recordDetail)
	}
	return view, nil
}

// ClearUser 撤回账号供给(记录退出下一次渲染的 dump,门关闭):供给行删
// 除(幂等缺席)→ Reconcile → 写后必观察。
func (f *sftpFace) ClearUser(ctx context.Context, instanceUID, username string) (api.SharingFTPSFTPUserEditView, error) {
	if err := f.resolveOwn(ctx, instanceUID); err != nil {
		return api.SharingFTPSFTPUserEditView{}, err
	}
	if err := ftpsftp.ValidateUsername(username); err != nil {
		return api.SharingFTPSFTPUserEditView{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("sftp account supply: %v", err), "username", username)
	}
	if err := f.clearAccount(ctx, username); err != nil {
		return api.SharingFTPSFTPUserEditView{}, err
	}
	receipt, err := f.Reconcile(ctx)
	if err != nil {
		return api.SharingFTPSFTPUserEditView{}, err
	}
	return f.editView(ctx, instanceUID, username, receipt)
}

// editView 是供给/撤回后的写后必观察读回:重读落盘 dump 投影该账号(投
// 影是权威事实,不是回显)。账号不在 dump(撤回后/从未进入)= NONE。
func (f *sftpFace) editView(ctx context.Context, instanceUID, username string, receipt ftpsftp.ApplyReceipt) (api.SharingFTPSFTPUserEditView, error) {
	view := api.SharingFTPSFTPUserEditView{
		Apply: api.SharingFTPSFTPApplyView{
			State:          string(receipt.State),
			ConfigDigest:   receipt.ConfigDigest,
			UsersDigest:    receipt.UsersDigest,
			RestartPending: receipt.RestartPending,
			Detail:         receipt.Detail,
		},
	}
	raw, err := os.ReadFile(f.usersDumpPath)
	switch {
	case err == nil:
		views, verr := ftpsftp.ViewUsersDump(string(raw))
		if verr != nil {
			return api.SharingFTPSFTPUserEditView{}, verr
		}
		for _, u := range views {
			if u.Username == username {
				view.User = api.SharingFTPSFTPUserView{
					Username: u.Username, Status: sftpUserStatusLabel(u.Enabled),
					Display: string(u.Access), Mappable: u.Mappable,
				}
				return view, nil
			}
		}
		view.User = api.SharingFTPSFTPUserView{Username: username, Display: string(rights.DisplayNone), Mappable: true}
		return view, nil
	case errors.Is(err, fs.ErrNotExist):
		view.User = api.SharingFTPSFTPUserView{Username: username, Display: string(rights.DisplayNone), Mappable: true}
		return view, nil
	default:
		return api.SharingFTPSFTPUserEditView{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: sftp users view: the managed dump %s is unreadable: %v", f.usersDumpPath, err))
	}
}

// ── SFTP/FTP binding 渲染腿(nasd sharingbindlegs_wiring.go 同构裁剪)──

// ftpsftpBindingLeg 是 SFTP/FTP 腿:启停后重渲染 sftpgo.json + 用户 dump
// 的整代(sftpFace.Reconcile 全链),回执按字面对齐投影。SFTP 与 FTP
// 是同一渲染链的两个协议视角——一份 sftpgo.json + 一份用户 dump 同时承
// 载两个协议的监听集与账号面——所以腿表里是同一类型的两个实例(协议
// token 不同),Reconcile 委托同一条链。停用一条 SFTP binding 的重渲染
// 同样会把 FTP 监听集与全部账号面收敛到新代际。
type ftpsftpBindingLeg struct {
	s        *sharingWiring
	protocol string
}

// Protocol 钉本腿的协议 token(binding.Protocol 落库大写归一的同一字面:
// SFTP 与 FTP 两个实例)。
func (l ftpsftpBindingLeg) Protocol() string { return l.protocol }

func (l ftpsftpBindingLeg) PreflightBindingMutation(ctx context.Context) error {
	return l.s.sftp.PreflightBindingMutation(ctx)
}

// PreflightBindingRender 投影创建/启用面的可渲染性 dry-run(零副作用):
// 当前事实 + prospective binding → 纯渲染。typed 拒绝逐字透传,装配层一
// 字不改。
func (l ftpsftpBindingLeg) PreflightBindingRender(ctx context.Context, folder sharing.Folder, b sharing.Binding) error {
	return l.s.PreflightBindingRenderFTPSFTP(ctx, folder, b)
}

// Reconcile 组装渲染输入并驱动生产渲染链(实例锁/身份闸/基线缝在链内)。
func (l ftpsftpBindingLeg) Reconcile(ctx context.Context) (assembly.BindingApplyReceipt, error) {
	r, err := l.s.sftp.Reconcile(ctx)
	if err != nil {
		return assembly.BindingApplyReceipt{}, err
	}
	return projectSFTPApplyReceipt(r), nil
}

// projectSFTPApplyReceipt 是 ftpsftp.ApplyReceipt → 归一回执的纯函数投影
// (钉测直喂)。StateApplied → served + Lagged(RestartPending 恒 true:无
// 热加载,实测钉死——运行中实例在宿主监督重启前继续服务旧代际;滞后如
// 实并行,不折进 served 的谎,也不折成 failed 的谎);StateUnknown →
// unknown;词汇外状态降格 unknown(fail-closed)并携带成因。
func projectSFTPApplyReceipt(r ftpsftp.ApplyReceipt) assembly.BindingApplyReceipt {
	out := assembly.BindingApplyReceipt{Detail: r.Detail, Err: r.Err}
	switch r.State {
	case ftpsftp.StateApplied:
		out.State = assembly.ApplyServed
		out.Lagged = r.RestartPending
	case ftpsftp.StateUnknown:
		out.State = assembly.ApplyUnknown
	default:
		out.State = assembly.ApplyUnknown
		out.Detail = joinManagerDetail(out.Detail,
			fmt.Sprintf("the sftpgo apply leg reported state %q outside the aligned vocabulary; degraded to unknown (fail-closed)", string(r.State)))
	}
	return out
}

// sharingProtocolSFTP / sharingProtocolFTP 是本面声明服务的两个协议
// token(binding.Protocol 落库大写归一的同一字面)。
const (
	sharingProtocolSFTP = "SFTP"
	sharingProtocolFTP  = "FTP"
)

// PreflightBindingRenderFTPSFTP 是创建/启用面的零副作用可渲染性 dry-run:
// 当前事实集 + prospective binding → RenderConfig + RenderUsers 纯函数。
// 在册与否按台账事实判定(同名 (folder, protocol) 行在不在),不按调用方
// 传入的 Status 猜:create 传的是 prospective 行,enable 传的是已落库行。
// 在册且已 Enabled = 当前渲染输入已经是目标代际(过一遍纯渲染);在册但
// Disabled / 不在册 = 本次动作会把它带回渲染输入,监听与账号面按
// prospective 事实注入后再渲染。
//
// prospective 的有效性来自三处,都必须在这里过门(落库前 typed 拒绝):
//   - 监听腿:SFTP 恒可用;FTP 需要部署配了 FTP 监听(否则渲染一个不服务
//     它的代际是 fail-open,naslo-7fs5)。
//   - 宿主路径:prospective folder 的导出目录必须可解析(与生产链同一条
//     拒绝)。
//   - 账号面:prospective folder 的授权行会进入下一次渲染的候选集——已供
//     给凭据的账号由此进入 dump,同名不同目录 / 同目录权限矛盾在此处就被
//     拒绝(与 foldAccounts 同一语义,预检与生产链不各写一份判定)。
func (s *sharingWiring) PreflightBindingRenderFTPSFTP(ctx context.Context, folder sharing.Folder, b sharing.Binding) error {
	cfgIn, usersIn, err := s.sftp.renderInput(ctx)
	if err != nil {
		return err
	}
	alreadyEnabled := false
	if b.Status != "" {
		// 调用方携带了落库行:读回台账确认它仍是本 folder 本协议的那条
		// 行及其启停事实(调用方词形与库事实不符 = 预检结论不成立)。
		cur, gerr := sharing.GetBinding(ctx, s.db, b.UID)
		if gerr != nil {
			return gerr
		}
		if cur.FolderUID != folder.UID || cur.Protocol != b.Protocol {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("sftp preflight: binding %s does not belong to folder %s protocol %s", b.UID, folder.UID, b.Protocol),
				"binding", b.UID)
		}
		alreadyEnabled = cur.Status == sharing.BindingEnabled
	}
	if alreadyEnabled {
		// 行已在渲染输入中(幂等 enable):当前事实集就是目标代际。
		if _, err := ftpsftp.RenderConfig(cfgIn); err != nil {
			return err
		}
		_, err := ftpsftp.RenderUsers(usersIn)
		return err
	}
	// 监听腿:本次动作把对应监听取入本代际(create 与 enable-Disabled
	// 同形——渲染输入只收 Enabled 行)。
	switch b.Protocol {
	case sharingProtocolSFTP:
		cfgIn.SFTP = []ftpsftp.SFTPBinding{s.sftp.sftpListener}
	case sharingProtocolFTP:
		if s.sftp.ftpListener == nil {
			return errs.E(errs.CodeSchemaInvalid,
				"sftp render input: an enabled ftp binding needs the deployment ftp listener, but this deployment configures none; the ftp leg cannot be rendered (configure the ftp listener or disable the binding)")
		}
		cfgIn.FTP = []ftpsftp.FTPBinding{*s.sftp.ftpListener}
	default:
		return errs.E(errs.CodeUnsupported,
			fmt.Sprintf("sftp preflight: protocol %q is not served by this face (SFTP/FTP)", b.Protocol),
			"protocol", b.Protocol)
	}
	// 宿主路径:prospective folder 的导出目录必须可解析(与生产链同一条
	// 拒绝)。
	roots, err := s.sftp.coreRootPaths(ctx)
	if err != nil {
		return err
	}
	root := strings.TrimSpace(roots[folder.SpaceUID])
	if root == "" {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("sftp render input: shared folder %s resolves to directory resource %s which records no host access path; the host path cannot be resolved and nothing is exported", folder.UID, folder.SpaceUID),
			"folderUid", folder.UID, "rootUid", folder.SpaceUID)
	}
	// 账号面:prospective folder 的授权行进入候选集;已供给凭据的账号进
	// dump,同名不同目录/同目录矛盾在预检就 typed 拒绝。
	if err := s.sftp.mergeProspectiveAccountRows(ctx, &usersIn, folder, filepath.Join(root, folder.Path)); err != nil {
		return err
	}
	if _, err := ftpsftp.RenderConfig(cfgIn); err != nil {
		return err
	}
	_, err = ftpsftp.RenderUsers(usersIn)
	return err
}

// mergeProspectiveAccountRows 把一条 prospective binding 所在 folder 的授
// 权行并入用户面(预检专用):已供给凭据的行按 foldAccounts 同一语义追加
// (同名同目录同权限合并、同名不同目录/权限矛盾 typed 拒绝);未供给的行
// 不进 dump(门关闭),因此预检不虚构凭据。
func (f *sftpFace) mergeProspectiveAccountRows(ctx context.Context, usersIn *ftpsftp.UsersInput, folder sharing.Folder, dir string) error {
	coreRows, err := f.core.ListProtocolAccessRowsForFolder(ctx, folder.SpaceUID, folder.UID, sharingProtocolSFTP)
	if err != nil {
		return err
	}
	accounts, err := f.listAccounts(ctx)
	if err != nil {
		return err
	}
	supplied := make(map[string]sftpAccount, len(accounts))
	for _, a := range accounts {
		supplied[a.Username] = a
	}
	byName := make(map[string]ftpsftp.UserSpec, len(usersIn.Users))
	for _, u := range usersIn.Users {
		byName[u.Username] = u
	}
	for _, r := range coreRows {
		acc, ok := supplied[r.Username]
		if !ok || (acc.SecretHash == "" && len(acc.PublicKeys) == 0) {
			continue // 未供给 = 门关闭(候选行不进 dump)。
		}
		want := ftpsftp.UserSpec{
			Username:   r.Username,
			SecretHash: acc.SecretHash,
			PublicKeys: acc.PublicKeys,
			Access:     rights.ProductAccess(r.Access),
			Dir:        dir,
		}
		prev, dup := byName[r.Username]
		if !dup {
			usersIn.Users = append(usersIn.Users, want)
			byName[r.Username] = want
			continue
		}
		if prev.Dir != want.Dir {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("sftp render input: account %q is granted on two bindings exporting different directories (%s and %s); one sftpgo account carries one home_dir and cannot honestly serve both", r.Username, prev.Dir, want.Dir),
				"username", r.Username)
		}
		if prev.Access != want.Access {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("sftp render input: account %q carries contradictory access rows (%s and %s) across bindings of the same directory; one record cannot carry both", r.Username, prev.Access, want.Access),
				"username", r.Username)
		}
	}
	return nil
}

// coreRootPaths 读 Core 目录资源 → 宿主访问根映射(单 folder 预检的路径
// 解析;通道失败 typed 上抛)。
func (f *sftpFace) coreRootPaths(ctx context.Context) (map[string]string, error) {
	_, roots, err := f.coreFolderFacts(ctx)
	return roots, err
}

// ── 编译期钉 ─────────────────────────────────────────────────────────

var (
	_ api.SharingFTPSFTPSurface           = (*sftpFace)(nil)
	_ assembly.BindingApplier             = ftpsftpBindingLeg{}
	_ assembly.BindingMutationPreflighter = ftpsftpBindingLeg{}
	_ assembly.BindingRenderPreflighter   = ftpsftpBindingLeg{}
	_ managerProtocolLeg                  = ftpsftpBindingLeg{}
)
