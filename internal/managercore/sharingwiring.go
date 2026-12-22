package managercore

// sharingwiring.go — nas-manager sharing 协议面的 folder 事实协调(naslo-
// lxg8;docs/architecture.md §1.1/§5.2):六协议(smb/nfs/webdav/s3/
// gerbera/sftp)的 folder 事实(shared_folders 行)归 Core 库,Manager 经
// 预留的服务令牌通道(coreclient.go + coreclient_sharing.go)只读读取;
// 协议 binding 台账(share_bindings 行)归 Manager 自持库——本文件是
// 「过渡复制」从 cmd/nasd 的 nfswiring/sharingbindlegs/surfaces 裁剪的
// Manager 侧竖切,Provider 管线(internal/providers/nfs)原样消费,本包
// 零复制 Provider 内部实现。
//
// ── 裁决(全部六协议的去向 + 两条腿的归属;2026-10-23,naslo-lxg8)────
//
//  1. folder 事实读取通道:Manager → Core 的 GET
//     /api/v1/service/sharing/roots + GET
//     /api/v1/service/sharing/roots/{uid}/folders + GET
//     /api/v1/service/sharing/folders/{uid}(Core 服务令牌门内的 sharing
//     事实投影子树,contentcore/servicefolders.go;认证 = X-Naslo-Service-
//     Token,coreclient.go 钉死;Core 侧读取投影含 readOnly/隐藏两维,
//     naslo-lxg8 起 internal/api/folders.go 随行)。
//     【naslo-qm26 订正】本条最初(naslo-lxg8)钉的是「读 Core 既有
//     /api/v1/roots 族、Core 侧服务令牌接收门已随 8rsl 落地、门对其放行」
//     ——两进程实跑证伪:8rsl 的服务门只覆盖 /api/v1/service/*,roots 族
//     仍在会话 cookie 门后,通道 401 DOA(两进程部署下本面整体不可用,
//     取证逐字在 naslo-qm26 票内)。修复 = Core 侧按 storageledger/
//     serviceidentity 同族先例在服务门内挂只读事实投影子树(零业务复
//     制),Manager 通道改指;Core 的 /api/v1/roots 会话面(浏览器 admin
//     面)零变化。挂载后的诚实语义:Core 不可达 = 通道读
//     失败 typed SERVER_BUSY(RETRY_READ,8rsl 传输三态词族);
//     Core 未接线/资源缺席 = 对端 typed 信封逐字透传;面不缓存、不降级
//     成空集,不伪装可用。缺席不是降级的纪律不变:面不存在(缺席协议)
//     时不以假成功伪装。
//  2. bindings 台账:归 Manager 自持库(naslo-manager.db 的
//     share_bindings 表,完整迁移链自带 schema)。folder_id 是裸列引用
//     (v008 无跨表 FK),Manager 台账行引用 Core folder 的 UID;Core
//     folder 的存在性由本面在挂接动词经 Core 事实核验(CreateBinding),
//     渲染输入 fail-closed 拒绝「Core 已无此 Active folder 而 Manager
//     台账还挂着 Enabled binding」的悬挂行(§1.1 边界缝,点名行,不静
//     默跳过——Enabled 声明服务而实际不渲染是 fail-open,禁)。
//     双写边界不变:shared_folders/share_folder_grants 仍恒归 Core,
//     Manager 恒不写(无挂载状态下 Build 装配的既有零行钉保持有效)。
//  3. SMB identity 凭据供给腿:裁掉。identity_protocol_credentials 归
//     Core 库(§1.1),Manager 不写 Core 库;经 Core 代理供给需要 Core
//     新开凭据出射面(秘密通道的安全设计自成票),而本票落地的协议面
//     (NFS)按 §5.2「按客户端 IP/CIDR 独立授权」根本不消费任何凭据——
//     没有真实消费者就不发明供给抽象(lessons 原则 10)。SMB 协议面落
//     地时该腿随面重新裁决,归属预期是 Core 侧受控供给 API。
//     【naslo-7i4z 更新】SMB 面与供给腿已随该票落地:面见
//     sharingwiring_smb.go(第 4 条 SMB 臂同步更新);供给腿的凭据出射
//     面与多腿编排在 Core 侧 servicecredentials.go(Core 的 Protocol
//     surface 适配器 + 单账号按需出射到 Manager 的 SMB 账号服务面),
//     账号代次门(smb_account_gates)归 Manager 库、供给事实归 Core 库,
//     两本账的合流在 Core 侧统一账户视图(通道读合并,不可达 fail-
//     closed)。本条保留为缺席期的历史裁决记录。
//  4. 六协议去向:
//       - NFS:本竖切完整落地(surface + 渲染/装载/观察链 + 台账 +
//         测试;§5.2 零身份耦合是它成为唯一可先行协议的依据)。挂载随
//         第 1 条的解阻塞条件。
//       - SMB:【naslo-7i4z 更新】完整落地(渲染/装载/观察链 + 台账 +
//         撤权终止腿 + 账号服务面;渲染授权行经 Core 授权行派生投影,
//         账号代次账本归 Manager 库,供给事实归 Core 库)——见
//         sharingwiring_smb.go 文件头的三条结构性差异裁决。缺席期的
//         原裁决(随凭据腿一起缺席)保留为历史记录。
//       - WEBDAV:继续诚实缺席(进程内 serving plan 的 Basic 凭据核验
//         接身份域口令面(auth.Store,归 Core);逐主体授权行派生自
//         Storage 授权(Core 事实);无 Core 凭据代理时面无法认证任何人
//         ——fail-closed 的诚实形状是不服务)。
//       - SFTP/FTP:【naslo-ipkw7.2 更新】已接线(sftpgo 渲染/Apply 面 +
//         账号供给面 + SFTP/FTP 两条 binding 腿;授权行经 Core 的
//         protocol-access 派生，词形 SFTP 已放开）。缺席期的原裁决保留为
//         历史记录。
//       - S3(s3gateway):【naslo-ipkw7.3 更新】已接线(plan-only 面:
//         观察 + plan 提交;命令类在包 init 注册,先于 executil.Seal)。
//         内容面命令族仍在 Manager 刻意不注册(wiring.go)。
//       - Gerbera:【naslo-ipkw7.3 更新】已接线(观察/plan/deploy/stop;
//         内容源经 folderUid → Core folder 事实折算，挂载恒 ro)。
//     仍未接线的协议(WEBDAV、S3/Gerbera 的 binding 形态——两者是 plan
//     only 点面,没有 binding 腿)的挂接/启停动词按「出生即无人服务」
//     typed UNSUPPORTED 拒绝(nasd 同款纪律),不静默落库。
//
// 失败语义继承 nasd(nfswiring.go 文件头):域事实已落库后的 Reconcile
// 失败以 typed 错误上抛,本层永不回滚已落库的域事实;三态回执逐字透传。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/api"
	"naslo/internal/assembly"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/nfs"
	"naslo/internal/providers/smb"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// managerProtocolLeg 是一条渲染腿的装配视图(nfs/smb 两腿同形;协议分
// 派单一入口)。naslo-7i4z 起腿表多成员:NFS + SMB;缺席协议仍在表外
// (挂接/启停 typed UNSUPPORTED)。
type managerProtocolLeg interface {
	Protocol() string
	PreflightBindingMutation(ctx context.Context) error
	PreflightBindingRender(ctx context.Context, folder sharing.Folder, b sharing.Binding) error
	Reconcile(ctx context.Context) (assembly.BindingApplyReceipt, error)
}

// 编译期钉:腿与台账适配的结构性形状(nasd sharingbindlegs_wiring.go /
// instance_epoch_ledger.go 同款;缝改形编译即红)。渲染腿的归一三态直接
// 消费 internal/assembly 的共享词汇(单一事实源,零字面复制)。
var (
	_ assembly.BindingApplier             = nfsBindingLeg{}
	_ assembly.BindingMutationPreflighter = nfsBindingLeg{}
	_ assembly.BindingRenderPreflighter   = nfsBindingLeg{}
	_ assembly.BindingApplier             = smbBindingLeg{}
	_ assembly.BindingMutationPreflighter = smbBindingLeg{}
	_ assembly.BindingRenderPreflighter   = smbBindingLeg{}
	_ managerProtocolLeg                  = nfsBindingLeg{}
	_ managerProtocolLeg                  = smbBindingLeg{}
	_ instance.EpochLedger                = managerEpochLedger{}
	_ api.SharingSurface                  = managerSharingSurface{}
	_ sharing.ShareDrainer                = smbManagerShareDrainer{}
)

// ── 装配输入 ─────────────────────────────────────────────────────────

// NFSConfig 是 NFS 渲染缝的部署事实覆盖(cmd/nasd(已退役,naslo-mht4)/nfswiring.go 同形裁
// 剪;nil = 缺省片段路径与回环 showmount 目标)。
type NFSConfig struct {
	// FragmentPath 是 NAS 独占 exports 片段文件的绝对路径("" = 缺省
	// /etc/exports.d/naslo.exports)。
	FragmentPath string
	// Address 是 L2 showmount 探测目标(IP 字面量或主机名;"" = 127.0.0.1)。
	Address string
}

// nfsFragmentPathDefault 是装配默认的 NAS 独占 exports 片段路径(nasd
// 同值:跨部署的文件系统约定)。
const nfsFragmentPathDefault = "/etc/exports.d/naslo.exports"

// SharingConfig 是 sharing 协议面的部署事实覆盖(naslo-7i4z:SMB 面随
// NFS 先例加入;nil 成员 = 各自的缺省部署事实)。
type SharingConfig struct {
	// NFS 是 NFS 渲染缝的部署事实覆盖(nil = 缺省片段路径与回环 showmount)。
	NFS *NFSConfig
	// SMB 是 SMB 实例的部署事实覆盖(nil = 缺省回环监听 127.0.0.1:445)。
	SMB *SMBConfig
	// SFTP 是 SFTPGo 实例的部署事实覆盖(nil = 缺省回环 SFTP 监听
	// 127.0.0.1:2022、无 FTP 监听;naslo-ipkw7.2)。
	SFTP *SFTPConfig
	// WebDAV 是 WebDAV serving 面的部署事实覆盖(nil = 缺省回环监听
	// 127.0.0.1:8080;LAN 暴露为显式 opt-in,naslo-ha7bc)。
	WebDAV *WebDAVConfig
	// NFSSeams 是 NFS 受控写/装载通道(naslo-6om78):生产由组合根注入
	// nas-helper 交付实现;零值 = 通道缺席(诚实缺席,不是静默降级)。
	NFSSeams nfsSeams
}

// nfsSeams 是 NFS 受控写/装载通道的装配注入(naslo-6om78):由组合根在
// SharingConfig 上给出经 nas-helper 的实现;零值 = 通道缺席,NFS 面诚实
// 不可用(每个宿主写动词 typed 拒绝,能力声明与事实一致)。
func (c *SharingConfig) nfsSeams() nfsSeams {
	if c == nil {
		return nfsSeams{}
	}
	return c.NFSSeams
}

// sharingWiring 是装配完成的 sharing 协议面:Core folder 事实通道 +
// Manager binding 台账 + NFS/SMB 生产实例的一份组合。Build 已挂载本面
// (文件头裁决第 1 条收尾):「NewCoreClient + assembleSharing + 挂路由」
// 三步接线在 wiring.go——core 客户端复用 Build 既构造的同一实例,不另
// 开通道。
type sharingWiring struct {
	db   *sqlite.DB
	core *CoreClient
	nfs  *nfsFace
	smb  *smbFace
	// sftp 是 SFTPGo 生产面(渲染/Apply 面、登记身份、账号供给面与协调
	// 面;naslo-ipkw7.2)。装配注入由 managerSharingHandler 的腿表消费,
	// 本结构只持有对象。
	sftp *sftpFace
	// gerbera / s3gateway 是 DLNA 媒体服务与 S3 网关的生产面(naslo-ipkw7.3;
	// 各自的文件头钉了形态差异)。两者都是「plan 落盘即代际」的点面,没有
	// binding 腿——内容源/bucket 关系归各自的提交面。
	gerbera   *gerberaFace
	s3gateway *s3GatewayFace
	// webdav 是 WebDAV serving 面(naslo-ha7bc:进程内 serving,Basic 核
	// 验经 Core 协调通道;装配/腿/生命周期由 wiring.go 消费)。
	webdav *webdavFace
	// smbDrain 是 SMB 撤权终止腿的装配事实(close-share 命令类在场才非
	// nil;DeleteBinding 按协议分派,NFS 恒 nil——它没有会话终止语义)。
	smbDrain sharing.ShareDrainer
}

// assembleSharing 实例化 sharing 协议面(NFS + SMB 腿):NFS 实例装配
// (登记/身份/协调面)、SMB 实例装配(受控目录/登记/账号供给)与通道
// 及台账的组合。装配零宿主落笔(片段与 smb.conf 在首次 Apply 才落盘);
// 任何一步失败都上抛——装配失败不留半个事实。
func assembleSharing(ctx context.Context, db *sqlite.DB, core *CoreClient, dataDir string, cfg *SharingConfig, smbCaller smb.SMBPrivilegedCaller) (*sharingWiring, error) {
	if db == nil || core == nil {
		return nil, errs.E(errs.CodeInternal, "nas-manager: sharing assembly requires the control database and the core folder-fact channel")
	}
	if smbCaller == nil {
		return nil, errs.E(errs.CodeInternal, "nas-manager: sharing assembly requires the privileged SMB account helper")
	}
	var nfsCfg *NFSConfig
	var smbCfg *SMBConfig
	var sftpCfg *SFTPConfig
	var webdavCfg *WebDAVConfig
	if cfg != nil {
		nfsCfg, smbCfg, sftpCfg, webdavCfg = cfg.NFS, cfg.SMB, cfg.SFTP, cfg.WebDAV
	}
	face, err := assembleNFSFace(ctx, db, dataDir, nfsCfg, cfg.nfsSeams())
	if err != nil {
		return nil, err
	}
	smbF, err := assembleSMBFace(ctx, db, dataDir, smbCfg, smbCaller, core.GetPathAuthority)
	if err != nil {
		return nil, err
	}
	// SFTPGo 生产面(naslo-ipkw7.2):受控目录在 Manager 数据目录下,登记/
	// 身份/协调面与 SMB 面同形;装配零宿主落笔(配置与 dump 在首次 Apply
	// 才落盘,templates 下的两封空模板是后端启动必需物)。
	sftpF, err := assembleFTPSFTPFace(ctx, db, core, dataDir, sftpCfg)
	if err != nil {
		return nil, err
	}
	// Gerbera / S3 网关生产面(naslo-ipkw7.3):两面都是 plan-only 点面
	// (没有 binding 腿),受控目录同样在数据目录下。
	gerberaF, err := assembleGerberaFace(ctx, db, core, dataDir)
	if err != nil {
		return nil, err
	}
	s3GatewayF, err := assembleS3GatewayFace(ctx, db, core, dataDir)
	if err != nil {
		return nil, err
	}
	// WebDAV serving 面(naslo-ha7bc):进程内 serving,专用监听缺省回环;
	// Basic 核验经 Core 协调通道,通道失效 fail-closed。
	webdavF, err := assembleWebDAVFace(ctx, db, core, dataDir, webdavCfg)
	if err != nil {
		return nil, err
	}
	return &sharingWiring{
		db: db, core: core, nfs: face, smb: smbF, sftp: sftpF,
		gerbera: gerberaF, s3gateway: s3GatewayF, webdav: webdavF,
		smbDrain: smbDrainLegFor(smbF),
	}, nil
}

// ── NFS 生产实例(nasd nfswiring.go 同构裁剪)─────────────────────────

// nfsFace 是装配完成的 NFS 生产实例:控制面、部署片段、登记身份与协调
// 面的一份组合。组合根内可见(竖切测试经它驱动全链)。
//
// unavailable 非空 = 本装配没有受控写/装载通道(naslo-6om78):生产两进程
// 形态下 Manager 非特权,/etc/exports.d 是 root 属主 0755、exportfs -ra 需
// root——直做必然 EACCES。能力声明必须与实际一致:此状态下 NFS 面的每个
// 宿主写动词在触碰宿主之前 typed 拒绝(诚实缺席),不靠第一个 binding 的
// EACCES 才暴露,也不把 root 消费的配置面交给被攻破的 Manager。
type nfsFace struct {
	db    *sqlite.DB
	ctl   *nfs.Control
	spec  nfs.Spec
	uid   string
	coord *instance.Coordinator
	// unavailable 是诚实缺席的原因(空 = 受控通道在场)。
	unavailable string
}

// nfsSeams 是 NFS 受控写/装载的装配注入(naslo-6om78):生产由组合根注入
// 经 nas-helper 的实现;测试注入本地实现以驱动 provider 链。零值 = 通道
// 缺席 → NFS 面诚实不可用。
type nfsSeams struct {
	run   nfs.ExecFunc
	write nfs.WriteFunc
}

func (s nfsSeams) present() bool { return s.run != nil && s.write != nil }

// nfsUnavailable 构造诚实缺席的 typed 拒绝(能力不完整就拒绝,不静默降级)。
func nfsUnavailable(scene, detail string) error {
	return errs.E(errs.CodeUnsupported,
		fmt.Sprintf("nfs %s: %s; the manager process is non-privileged and the exports fragment plus exportfs reload belong to the privileged helper face — no host write was attempted (naslo-6om78)", scene, detail),
		"reason", "NFS_PRIVILEGED_CHANNEL_ABSENT")
}

// assembleNFSFace 实例化 NFS 生产实例:spec 校验、登记与(片段在场时的)
// 开机身份连续性核验、共同配置版本纪元的持久底线。装配本身零宿主落笔。
// dataDir 承载首落盘前的实例身份标记(<DataDir>/instances/nfs.uid)。
// seams 缺席 = 本装配没有受控写/装载通道,NFS 面按诚实缺席装配(见
// nfsFace.unavailable)。
func assembleNFSFace(ctx context.Context, db *sqlite.DB, dataDir string, cfg *NFSConfig, seams nfsSeams) (*nfsFace, error) {
	spec := nfs.Spec{
		FragmentPath: nfsFragmentPathDefault,
		Address:      "127.0.0.1",
	}
	if cfg != nil {
		if cfg.FragmentPath != "" {
			spec.FragmentPath = cfg.FragmentPath
		}
		if cfg.Address != "" {
			spec.Address = cfg.Address
		}
	}
	if err := spec.Validate(); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nas-manager: nfs assembly: instance spec: %v", err))
	}
	// 登记面(naslo-lim.2 判据,naslo-myw74 修订):UID 从在场片段的 managed
	// 标记读回(同一部署跨重启同一身份,同路径重建携带不同 UID 强制重新
	// 登记);首落盘(片段不在场)时从 <DataDir>/instances/nfs.uid 读回预
	// 铸身份(同一锚点的重启复用同一 UID)。指纹 = sha256(片段绝对路径 ⊕
	// UID)。在场但无标记 = 装配 typed 拒绝(naslo-vhgcy 同批:外来内容不
	// 能默认为 Naslo 状态,静默铸新 UID 只会给旧登记留 Confirmed 脏行)。
	uid, err := resolveInstanceUID(instanceIdentityRequest{
		DataDir:         dataDir,
		Provider:        nfs.ProviderKind,
		ManagedPath:     spec.FragmentPath,
		IdentityAnchor:  spec.FragmentPath,
		Scene:           "nas-manager: nfs assembly",
		Noun:            "managed fragment",
		PathField:       "path",
		ParseManagedUID: nfs.ManagedUID,
	})
	if err != nil {
		return nil, err
	}
	fp, err := nfs.InstanceFingerprint(spec.FragmentPath, uid)
	if err != nil {
		return nil, err
	}
	rec, outcome, err := instance.Register(ctx, db, instance.Spec{
		UID:             uid,
		Provider:        nfs.ProviderKind,
		BackendIdentity: fp,
		Creation:        instance.CreationNASCreated,
		CreationMarker:  spec.FragmentPath,
	})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: nfs assembly: instance registration: %w", err)
	}
	// 开机身份核验(尽力而为的观察,写闸才是强制点):片段在场时出示新
	// 鲜证据核对登记身份;出示不了或与登记不符都如实留痕,实例级写入随后
	// 由 AuthorizeWrite fail-closed 拒绝,装配本身不因身份事实拒绝上线。
	if _, statErr := os.Stat(spec.FragmentPath); statErr == nil {
		ev, aerr := nfs.AttestInstance(spec)
		switch {
		case aerr != nil:
			log.Printf("nas-manager assembly: nfs instance %s identity evidence unavailable (%v); management writes stay refused until re-registration", rec.UID, aerr)
		default:
			if _, verr := instance.VerifyIdentity(ctx, db, rec.UID, ev); verr != nil {
				log.Printf("nas-manager assembly: nfs instance %s identity verification failed (%v); the dispute is on record and management writes stay refused", rec.UID, verr)
			}
		}
	}
	log.Printf("nas-manager assembly: nfs instance %s registered (%s) at %s (showmount target %s; management role checked at the manager API boundary)",
		rec.UID, outcome, spec.FragmentPath, spec.Address)
	// 共同配置版本纪元的持久底线(naslo-tper 同款):纪元跨重启从控制库
	// 底线续起,不归 1;装载失败即装配失败。
	coord, err := instance.NewCoordinatorWithLedger(ctx, managerEpochLedger{db: db})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: nfs assembly: %w", err)
	}
	face := &nfsFace{db: db, spec: spec, uid: rec.UID, coord: coord}
	if seams.present() {
		face.ctl = nfs.NewControlWithEffects(seams.run, seams.write)
	} else {
		// 诚实缺席(naslo-6om78):没有受控写/装载通道就不装配直做面——
		// 非特权 Manager 对 /etc/exports.d 的写与 exportfs -ra 必然失败,
		// 而能力声明不能先于事实宣称可用。所有宿主写动词在此状态下
		// typed 拒绝(见 requireChannel)。
		face.unavailable = "no privileged write/load channel is wired for the exports fragment (the manager runs unprivileged and /etc/exports.d plus exportfs belong to the helper face)"
		log.Printf("nas-manager assembly: nfs instance %s assembled WITHOUT a privileged channel: %s; NFS host writes are honestly unavailable", rec.UID, face.unavailable)
	}
	return face, nil
}

// requireChannel 是 NFS 宿主写动词的诚实缺席门:受控通道不在场时在触碰
// 宿主之前 typed 拒绝(naslo-6om78;纪律 8:能力不完整就拒绝)。
func (f *nfsFace) requireChannel(scene string) error {
	if f.ctl != nil {
		return nil
	}
	return nfsUnavailable(scene, f.unavailable)
}

// managerEpochLedger 是 instance.EpochLedger 在 Manager 库上的装配闭合
// (nasd instance_epoch_ledger.go 同款;v067 instance_config_versions 表,
// Manager 库侧的协议实例纪元底线)。落账只前进,读回核验,绝不冒充。
type managerEpochLedger struct{ db *sqlite.DB }

// LoadInstanceConfigVersions 读全表为进程内初始状态(装配期)。
func (l managerEpochLedger) LoadInstanceConfigVersions(ctx context.Context) (map[string]instance.ConfigVersion, error) {
	out := map[string]instance.ConfigVersion{}
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListInstanceConfigVersions(ctx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			t, err := jsonx.ParseTime(r.UpdatedAt)
			if err != nil {
				return errs.E(errs.CodeInternal,
					fmt.Sprintf("nas-manager: the durable config version row for %s has a corrupt timestamp %q", r.InstanceUid, r.UpdatedAt))
			}
			out[r.InstanceUid] = instance.ConfigVersion{
				Epoch: uint64(r.Epoch), Fingerprint: r.Fingerprint, UpdatedAt: t,
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AdvanceInstanceConfigVersion 把一次已决定的发布落成持久底线(只前进;
// 影响行数两段式 + 落账后读回核验,nasd 同款)。
func (l managerEpochLedger) AdvanceInstanceConfigVersion(ctx context.Context, uid, fingerprint string, epoch uint64) error {
	return l.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).UpsertInstanceConfigVersionIfAdvance(ctx, opdb.UpsertInstanceConfigVersionIfAdvanceParams{
			InstanceUid: uid, Fingerprint: fingerprint, Epoch: int64(epoch),
			UpdatedAt: jsonx.FormatTime(time.Now()),
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: instance %s common config epoch %d does not advance its durable floor; the publication is refused (a floor regression is an invariant break, not a success)", uid, epoch))
		}
		row, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetInstanceConfigVersion(ctx, uid)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errs.E(errs.CodeInternal,
					fmt.Sprintf("nas-manager: instance %s durable config epoch readback found no row after an advancing upsert", uid))
			}
			return err
		}
		if row.Epoch != int64(epoch) || row.Fingerprint != fingerprint {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: instance %s durable config epoch readback = (epoch %d, fingerprint %s), want (epoch %d, fingerprint %s)",
					uid, row.Epoch, row.Fingerprint, epoch, fingerprint))
		}
		return nil
	})
}

// ── NFS 渲染链(空间访问根解析改走 Core 事实通道)────────────────────

// Reconcile 是渲染路径的生产执行体(nasd 同链):实例互斥 → 身份闸 →
// 渲染输入(Core folder 事实 × Manager 台账)→ ExpectedDigest → 基线重
// 验 → Apply(渲染/原子写/读回复核/exportfs/三链观察在 Provider 缝内)
// → 写后读回落盘基线 → 共同配置版本发布闸。
func (f *nfsFace) Reconcile(ctx context.Context, in nfs.RenderInput) (nfs.ApplyReceipt, error) {
	if err := f.requireChannel("reconcile"); err != nil {
		return nfs.ApplyReceipt{}, err
	}
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return nfs.ApplyReceipt{}, err
	}
	defer unlock()
	if _, statErr := os.Stat(f.spec.FragmentPath); statErr == nil {
		ev, aerr := nfs.AttestInstance(f.spec)
		if aerr != nil {
			return nfs.ApplyReceipt{}, aerr
		}
		if _, aerr := instance.AuthorizeWrite(ctx, f.db, f.uid, ev); aerr != nil {
			return nfs.ApplyReceipt{}, aerr
		}
	}
	expected, err := f.currentManagedDigest()
	if err != nil {
		return nfs.ApplyReceipt{}, err
	}
	if err := f.checkManagedConfigBaseline(ctx, expected); err != nil {
		return nfs.ApplyReceipt{}, err
	}
	receipt, err := f.ctl.Apply(ctx, f.spec, in, expected)
	if receipt.Observation.Rendered.Outcome == nfs.RenderedMatch {
		if _, persistErr := f.persistManagedConfigBaseline(ctx, receipt.Observation.Rendered.ExpectedDigest); persistErr != nil {
			return receipt, persistErr
		}
	}
	if err != nil {
		return receipt, err
	}
	// 发布闸(naslo-tll1 同款):只有三态结算为 serving 才发布新的共同配
	// 置版本;证据缺席时 InstanceConfig 维持原状,日志如实留痕。
	if receipt.State != nfs.StateServing {
		log.Printf("nas-manager: nfs instance %s apply settled service state %s (%s); common config version publication withheld because the serving verdict did not pass",
			f.uid, receipt.State, receipt.Detail)
		return receipt, nil
	}
	if receipt.Observation.Rendered.Outcome != nfs.RenderedMatch {
		return receipt, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: nfs instance %s is serving but its rendered fragment was not confirmed as an exact match", f.uid))
	}
	if err := f.publishConfigVersion(ctx, receipt.Observation.Rendered.ExpectedDigest); err != nil {
		return receipt, err
	}
	return receipt, nil
}

func (f *nfsFace) publishConfigVersion(ctx context.Context, fp string) error {
	_, had := f.coord.InstanceConfig(f.uid)
	v, changed, err := f.coord.PublishConfig(ctx, f.uid, fp)
	if err != nil {
		return fmt.Errorf("nas-manager: nfs instance %s in-process common config version publication after durable baseline: %w", f.uid, err)
	}
	switch {
	case !had:
		log.Printf("nas-manager: nfs instance %s published common config version epoch=%d (fingerprint %s)", f.uid, v.Epoch, clipManagerFingerprint(v.Fingerprint))
	case changed:
		log.Printf("nas-manager: nfs instance %s common config version advanced to epoch=%d (new generation)", f.uid, v.Epoch)
	}
	return nil
}

// PreflightBindingMutation 在 binding CAS 提交前拒绝已知的外部漂移;
// Reconcile 在实例锁内重验同一比较。
func (f *nfsFace) PreflightBindingMutation(ctx context.Context) error {
	if err := f.requireChannel("binding mutation preflight"); err != nil {
		return err
	}
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return err
	}
	defer unlock()
	observed, err := f.currentManagedDigest()
	if err != nil {
		return err
	}
	return f.checkManagedConfigBaseline(ctx, observed)
}

func (f *nfsFace) currentManagedDigest() (string, error) {
	current, err := os.ReadFile(f.spec.FragmentPath)
	switch {
	case err == nil:
		return nfs.FragmentDigest(string(current)), nil
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	default:
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: nfs reconcile: the managed fragment %s is unreadable: %v", f.spec.FragmentPath, err))
	}
}

func (f *nfsFace) checkManagedConfigBaseline(ctx context.Context, observed string) error {
	baseline, ok, err := f.db.ManagedConfigBaseline(ctx, sqlite.ManagedConfigNFS, f.spec.FragmentPath)
	if err != nil {
		return err
	}
	if !ok {
		if observed == "" {
			return nil
		}
		return errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("nas-manager: nfs managed fragment %s exists without a persisted confirmed baseline; back it up and move it out of the managed path before explicitly requesting a fresh render", f.spec.FragmentPath),
			"path", f.spec.FragmentPath, "observedDigest", observed)
	}
	if baseline == observed {
		return nil
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("nas-manager: nfs managed fragment %s changed outside Naslo (confirmed %q, observed %q); the binding change was refused before its database update; review the external edit and resolve it before resubmitting", f.spec.FragmentPath, baseline, observed),
		"path", f.spec.FragmentPath, "expectedDigest", baseline, "observedDigest", observed)
}

func (f *nfsFace) persistManagedConfigBaseline(ctx context.Context, rendered string) (string, error) {
	if rendered == "" {
		return "", errs.E(errs.CodeInternal, "nas-manager: nfs apply receipt has no rendered digest for its managed config baseline")
	}
	raw, err := os.ReadFile(f.spec.FragmentPath)
	if err != nil {
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: nfs managed fragment %s cannot be read back for durable baseline persistence: %v", f.spec.FragmentPath, err))
	}
	fp := nfs.FragmentDigest(string(raw))
	if fp != rendered {
		return "", errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("nas-manager: nfs fragment %s changed after its file read-back evidence (rendered %q, observed %q); durable baseline was not saved", f.spec.FragmentPath, rendered, fp),
			"path", f.spec.FragmentPath, "expectedDigest", rendered, "observedDigest", fp)
	}
	if err := f.db.SaveManagedConfigBaseline(ctx, sqlite.ManagedConfigNFS, f.spec.FragmentPath, fp); err != nil {
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: verified NFS fragment fingerprint for %s could not be persisted: %v", f.spec.FragmentPath, err))
	}
	return fp, nil
}

func clipManagerFingerprint(fp string) string {
	if len(fp) <= 12 {
		return fp
	}
	return fp[:12] + "…"
}

// ── 渲染输入:Core folder 事实 × Manager binding 台账 ─────────────────

// nfsBindingConfig 是 NFS binding ConfigJSON 的封闭键表(nasd 同款:唯一
// 键 clients,每项 {pattern, readOnly};键表外 typed 拒绝,绝不静默丢弃
// 未知键渲染一个缩水的导出)。
type nfsBindingConfig struct {
	Clients []nfsClientConfig `json:"clients"`
}

type nfsClientConfig struct {
	Pattern  string `json:"pattern"`
	ReadOnly bool   `json:"readOnly"`
}

// nfsExportSpec 把一条 NFS binding 的封闭键表配置折算成导出规格(渲染与
// 预检的共享单点;folder.ReadOnly 是目录写保护承诺,任一客户端轴的上界)。
func nfsExportSpec(b sharing.Binding, path string, folderReadOnly bool) (nfs.ExportSpec, error) {
	var keys nfsBindingConfig
	if cfg := strings.TrimSpace(b.ConfigJSON); cfg != "" {
		if err := jsonx.DecodeStrict([]byte(cfg), &keys); err != nil {
			return nfs.ExportSpec{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("nfs render input: binding %s carries configuration outside the closed key table (clients): %v", b.UID, err),
				"binding", b.UID)
		}
	}
	if len(keys.Clients) == 0 {
		return nfs.ExportSpec{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nfs render input: binding %s carries no client restriction; an export without a host restriction would serve every client and cannot be rendered (add at least one client pattern or disable the binding)", b.UID),
			"binding", b.UID)
	}
	clients := make([]nfs.ClientSpec, 0, len(keys.Clients))
	for _, c := range keys.Clients {
		clients = append(clients, nfs.ClientSpec{
			Pattern:  c.Pattern,
			ReadOnly: folderReadOnly || c.ReadOnly,
		})
	}
	return nfs.ExportSpec{Path: path, Clients: clients}, nil
}

// coreFolderFacts 读取 Core folder 事实全集与「目录资源 → 宿主访问根」
// 映射(1 + N 次通道调用:roots 列表 + 逐资源 folder 列表,Core 既有面
// 的形状;loopback 秒级预算内)。任一腿失败 typed 上抛——通道失效不是
// 「没有 folder」。
func (s *sharingWiring) coreFolderFacts(ctx context.Context) ([]CoreFolder, map[string]string, error) {
	roots, err := s.core.ListRoots(ctx)
	if err != nil {
		return nil, nil, err
	}
	paths := make(map[string]string, len(roots))
	var folders []CoreFolder
	for _, r := range roots {
		paths[r.UID] = strings.TrimSpace(r.Path)
		fs, err := s.core.ListRootFolders(ctx, r.UID)
		if err != nil {
			return nil, nil, err
		}
		folders = append(folders, fs...)
	}
	return folders, paths, nil
}

// coreFolder 按 UID 取一条 Core folder 事实(naslo-qm26 起走 Core 投影面
// 的单 folder 读腿(coreclient_sharing.go 的 GetFolder,1 次通道调用替代
// 全集聚合);缺席与墓碑都在 Core 侧折算 typed NOT_FOUND 逐字透传——事实
// 面不猜墓碑)。
func (s *sharingWiring) coreFolder(ctx context.Context, uid string) (CoreFolder, error) {
	return s.core.GetFolder(ctx, uid)
}

// renderInput 把 Core folder 事实与 Manager 台账组装成渲染输入:Core
// Active folder × Enabled NFS binding × Core 目录资源宿主路径 × 封闭键
// 表折算。两条 fail-closed 缝:
//   - 悬挂台账行:Manager 台账的 Enabled NFS binding 引用的 folder 不在
//     Core Active 集(Core 侧已删除而 split 守卫缝隙让台账行残留)→
//     typed 拒绝并点名行,不静默跳过(Enabled 声明服务而实际不渲染是
//     fail-open,禁;解决路径 = 删除该悬挂 binding,行移除不受阻)。
//   - 资源无宿主路径:folder 所属目录资源在 Core 登记行不携带宿主路径
//     → 渲染输入无法兑现导出边界,typed 拒绝。
func (s *sharingWiring) renderInput(ctx context.Context) (nfs.RenderInput, error) {
	folders, roots, err := s.coreFolderFacts(ctx)
	if err != nil {
		return nfs.RenderInput{}, err
	}
	active := make(map[string]bool, len(folders))
	for _, f := range folders {
		active[f.UID] = true
	}
	var exports []nfs.ExportSpec
	for _, f := range folders {
		bindings, err := sharing.ListBindings(ctx, s.db, f.UID)
		if err != nil {
			return nfs.RenderInput{}, err
		}
		var nfsBindings []sharing.Binding
		for _, b := range bindings {
			if b.Protocol == sharingProtocolNFS && b.Status == sharing.BindingEnabled {
				nfsBindings = append(nfsBindings, b)
			}
		}
		if len(nfsBindings) == 0 {
			continue
		}
		root := roots[f.RootUID]
		if root == "" {
			return nfs.RenderInput{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("nfs render input: shared folder %s resolves to directory resource %s which records no host access path; the host path cannot be resolved and nothing is exported", f.UID, f.RootUID),
				"folderUid", f.UID, "rootUid", f.RootUID)
		}
		path := filepath.Join(root, f.Path)
		for _, b := range nfsBindings {
			export, err := nfsExportSpec(b, path, f.ReadOnly)
			if err != nil {
				return nfs.RenderInput{}, err
			}
			exports = append(exports, export)
		}
	}
	// 悬挂台账行核验(全表 Enabled NFS 行 × Core Active 集;只读两列,
	// 归 Manager 自有台账表)。
	var dangling []string
	err = s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := q.QueryContext(ctx,
			"SELECT id, folder_id FROM share_bindings WHERE protocol = ? AND status = ?",
			sharingProtocolNFS, sharing.BindingEnabled)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, folderID string
			if err := rows.Scan(&id, &folderID); err != nil {
				return err
			}
			if !active[folderID] {
				dangling = append(dangling, fmt.Sprintf("%s (folder %s)", id, folderID))
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nfs.RenderInput{}, fmt.Errorf("nas-manager: nfs render input: scan the binding ledger for dangling rows: %w", err)
	}
	if len(dangling) > 0 {
		return nfs.RenderInput{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nfs render input: the manager binding ledger holds enabled nfs bindings whose folders are no longer active in the core registry (%s); the render was refused fail-closed — delete the stale bindings to resolve", strings.Join(dangling, ", ")))
	}
	return nfs.RenderInput{InstanceUID: s.nfs.uid, Exports: exports}, nil
}

// sharingProtocolNFS 是本装配声明服务的协议 token(binding.Protocol 落库
// 大写归一的同一字面;腿表唯一成员——文件头裁决第 4 条)。
const sharingProtocolNFS = "NFS"

// PreflightBindingRender 是创建/启用面的零副作用可渲染性 dry-run(nasd
// naslo-1jq9 同款):renderInput(当前事实集,Enabled-only 成员资格)→
// 注入 prospective binding 的导出规格 → nfs.Render 纯函数。
func (s *sharingWiring) PreflightBindingRender(ctx context.Context, folder sharing.Folder, b sharing.Binding) error {
	in, err := s.renderInput(ctx)
	if err != nil {
		return err
	}
	roots, err := s.coreRootPaths(ctx)
	if err != nil {
		return err
	}
	root := roots[folder.SpaceUID]
	if root == "" {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nfs render input: shared folder %s resolves to directory resource %s which records no host access path; the host path cannot be resolved and nothing is exported", folder.UID, folder.SpaceUID),
			"folderUid", folder.UID, "rootUid", folder.SpaceUID)
	}
	path := filepath.Join(root, folder.Path)
	if b.Status == sharing.BindingEnabled {
		for _, e := range in.Exports {
			if e.Path == path {
				// 行已在渲染输入中(幂等 enable):当前事实集过一遍纯渲染。
				_, err := nfs.Render(in)
				return err
			}
		}
	}
	export, err := nfsExportSpec(b, path, folder.ReadOnly)
	if err != nil {
		return err
	}
	in.Exports = append(in.Exports, export)
	_, err = nfs.Render(in)
	return err
}

func (s *sharingWiring) coreRootPaths(ctx context.Context) (map[string]string, error) {
	_, roots, err := s.coreFolderFacts(ctx)
	return roots, err
}

// nestedExportHints 计算 NFS 导出集的嵌套导出提示(nasd naslo-uwy6 同款;
// §5.2「嵌套导出须提示权限范围和文件系统边界风险」):提示不阻塞写入,
// 失败 typed 留痕、字段如实缺席。
func (s *sharingWiring) nestedExportHints(ctx context.Context) ([]api.SharingNestedExportWarning, error) {
	in, err := s.renderInput(ctx)
	if err != nil {
		return nil, err
	}
	pairs := nfs.NestedExports(in.Exports)
	if len(pairs) == 0 {
		return []api.SharingNestedExportWarning{}, nil
	}
	out := make([]api.SharingNestedExportWarning, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, api.SharingNestedExportWarning{
			ParentPath: p.ParentPath,
			ChildPath:  p.ChildPath,
			Detail: fmt.Sprintf("export %s is an ancestor of export %s: by exports(5) semantics the parent's clients can reach the child directory through the parent path, so the child's narrower client list does not bound the parent clients' reach; cross-filesystem nesting (a different filesystem under the parent path) also changes the kernel boundary behavior — review the permission scope and the filesystem boundary before keeping both exports",
				p.ParentPath, p.ChildPath),
		})
	}
	return out, nil
}

// ── NFS binding 渲染腿(nasd sharingbindlegs_wiring.go 同构裁剪)──────

// nfsBindingLeg 是 NFS 腿:启停后重渲染 NAS 独占 exports 片段 + 装载 +
// 写后观察(nfsFace.Reconcile 全链),回执按字面对齐投影。

type nfsBindingLeg struct{ s *sharingWiring }

// Protocol 钉本腿的协议 token(binding.Protocol 落库大写归一的同一字面)。
func (l nfsBindingLeg) Protocol() string { return sharingProtocolNFS }

func (l nfsBindingLeg) PreflightBindingMutation(ctx context.Context) error {
	return l.s.nfs.PreflightBindingMutation(ctx)
}

// PreflightBindingRender 投影创建/启用面的可渲染性 dry-run(零副作用):
// typed 拒绝逐字透传,装配层一字不改。
func (l nfsBindingLeg) PreflightBindingRender(ctx context.Context, folder sharing.Folder, b sharing.Binding) error {
	return l.s.PreflightBindingRender(ctx, folder, b)
}

// Reconcile 组装渲染输入并驱动生产渲染链(实例锁/身份闸/基线缝在链内)。
func (l nfsBindingLeg) Reconcile(ctx context.Context) (assembly.BindingApplyReceipt, error) {
	in, err := l.s.renderInput(ctx)
	if err != nil {
		return assembly.BindingApplyReceipt{}, err
	}
	r, err := l.s.nfs.Reconcile(ctx, in)
	if err != nil {
		return assembly.BindingApplyReceipt{}, err
	}
	return projectNFSApplyReceipt(r), nil
}

// projectNFSApplyReceipt 是 nfs.ApplyReceipt → 归一回执的纯函数投影(nasd
// 同款钉测直喂)。StateServing/StateProvablyDead/StateUnknown 字面对齐;
// 词汇外状态降格 unknown(fail-closed)并携带成因。
func projectNFSApplyReceipt(r nfs.ApplyReceipt) assembly.BindingApplyReceipt {
	out := assembly.BindingApplyReceipt{Detail: r.Detail, Err: r.Err}
	switch r.State {
	case nfs.StateServing:
		out.State = assembly.ApplyServed
	case nfs.StateProvablyDead:
		out.State = assembly.ApplyFailed
	case nfs.StateUnknown:
		out.State = assembly.ApplyUnknown
	default:
		out.State = assembly.ApplyUnknown
		out.Detail = joinManagerDetail(out.Detail,
			fmt.Sprintf("the nfs apply leg reported state %q outside the aligned vocabulary; degraded to unknown (fail-closed)", string(r.State)))
	}
	return out
}

func joinManagerDetail(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	default:
		return a + "; " + b
	}
}

// driveManagerBindingLeg 驱动一条渲染腿并归一回执语义(nasd
// assembly.driveBindingLeg 同款):三态如实上抛——served = 零错误;
// failed/unknown = 确证未生效/结局不可观察,typed 错误携带成因(事实已
// 落库,协议面没跟上;域事实绝不回滚)。
func driveManagerBindingLeg(ctx context.Context, leg managerProtocolLeg, bindingUID, protocol string) error {
	receipt, rerr := leg.Reconcile(ctx)
	if rerr != nil {
		return rerr
	}
	if receipt.State != assembly.ApplyServed {
		applyErr := receipt.Err
		if applyErr == nil {
			applyErr = errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("protocol apply outcome for binding %s (%s): %s (%s)", bindingUID, protocol, receipt.State, receipt.Detail),
				"bindingUid", bindingUID, "protocol", protocol, "state", string(receipt.State))
		}
		return applyErr
	}
	return nil
}

// ── Manager sharing surface(api.SharingSurface 的 Manager 形状)──────

// managerSharingSurface 实现 api.SharingSurface:folder 读 = Core 事实通
// 道投影(只读;folder 写动词 typed UNSUPPORTED——folder 事实归 Core,
// 产品面在 Core 的 /api/v1/roots/{uid}/folders);binding 台账 = Manager
// 自持库。typed 拒绝逐字透传。
type managerSharingSurface struct {
	s *sharingWiring
	// legs 是本装配声明的渲染腿表(NFS + SMB;缺席协议的挂接/启停
	// typed UNSUPPORTED——文件头裁决第 4 条)。
	legs []managerProtocolLeg
}

// legFor 按协议 token 分派渲染腿;腿表外协议 = 本装配声明无人服务。
func (m managerSharingSurface) legFor(protocol string) (managerProtocolLeg, bool) {
	for _, leg := range m.legs {
		if leg.Protocol() == protocol {
			return leg, true
		}
	}
	return nil, false
}

// drainerFor 按协议分派撤权终止腿:NFS 恒 nil(没有会话终止语义——
// unknown 回执如实陈述);SMB 在 close-share 命令类在场时非 nil(smbd
// 从未有能力发布会话的宿主上缺席,同词 unknown);其余协议 nil。
func (m managerSharingSurface) drainerFor(protocol string) sharing.ShareDrainer {
	switch protocol {
	case sharingProtocolSMB:
		return m.s.smbDrain
	default:
		return nil
	}
}

// managerBindingSemanticsVocabulary 是挂接面的语义词汇表(直接引用域的
// 公开常量,零字面复制;DB CHECK 与域词汇同词)。
var managerBindingSemanticsVocabulary = map[string]bool{
	sharing.SemanticsNative:        true,
	sharing.SemanticsPOSIXPortable: true,
	sharing.SemanticsWindowsACL:    true,
}

// validateManagerBindingSpec 是挂接输入的形状门(域 BindingSpec.validate
// 的 Manager 侧镜像:domain 的 CreateBinding 自带「folder 在本库」的存在
// 性事务,Manager 台账引用 Core folder,不能直接复用——本镜逐词对齐域
// 文案,词汇表引用域公开常量零复制)。
func validateManagerBindingSpec(spec sharing.BindingSpec) (sharing.BindingSpec, error) {
	protocol := strings.ToUpper(strings.TrimSpace(spec.Protocol))
	if protocol == "" {
		return spec, errs.E(errs.CodeSchemaInvalid,
			"share binding requires a protocol", "field", "protocol")
	}
	shareName := strings.TrimSpace(spec.ShareName)
	if shareName == "" {
		return spec, errs.E(errs.CodeSchemaInvalid,
			"share binding requires a public share name", "field", "shareName")
	}
	semantics := strings.ToUpper(strings.TrimSpace(spec.AccessSemantics))
	if !managerBindingSemanticsVocabulary[semantics] {
		return spec, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("binding access semantics %q is not in the vocabulary (NATIVE/POSIX_PORTABLE/WINDOWS_ACL)", semantics),
			"field", "accessSemantics")
	}
	config := strings.TrimSpace(spec.ConfigJSON)
	if config != "" {
		var doc map[string]any
		if err := jsonx.DecodeStrict([]byte(config), &doc); err != nil {
			return spec, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("binding config must be a JSON object: %v", err),
				"field", "configJSON")
		}
	}
	spec.Protocol, spec.ShareName, spec.AccessSemantics, spec.ConfigJSON = protocol, shareName, semantics, config
	return spec, nil
}

func (m managerSharingSurface) ListFolders(ctx context.Context) ([]api.SharingFolderView, error) {
	folders, _, err := m.s.coreFolderFacts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.SharingFolderView, 0, len(folders))
	for _, f := range folders {
		out = append(out, projectCoreFolder(f))
	}
	return out, nil
}

func (m managerSharingSurface) GetFolder(ctx context.Context, uid string) (api.SharingFolderView, error) {
	f, err := m.s.coreFolder(ctx, uid)
	if err != nil {
		return api.SharingFolderView{}, err
	}
	return projectCoreFolder(f), nil
}

// CreateFolder 拒绝:folder 事实归 Core(§1.1),产品创建面是 Core 的
// /api/v1/roots/{uid}/folders;Manager 协议面只消费事实不复制写通道。
func (m managerSharingSurface) CreateFolder(context.Context, api.SharingFolderCreate) (api.SharingFolderView, error) {
	return api.SharingFolderView{}, errs.E(errs.CodeUnsupported,
		"sharing: shared folders are created on the core (the core owns the folder facts; use POST /api/v1/roots/{uid}/folders on the core origin)")
}

func (m managerSharingSurface) UpdateFolder(context.Context, string, int64, api.SharingFolderUpdate) (api.SharingFolderView, error) {
	return api.SharingFolderView{}, errs.E(errs.CodeUnsupported,
		"sharing: shared folders are updated on the core (the core owns the folder facts; use PUT /api/v1/roots/{uid}/folders/{folderUID} on the core origin)")
}

func (m managerSharingSurface) DeleteFolder(context.Context, string, int64, string) error {
	return errs.E(errs.CodeUnsupported,
		"sharing: shared folders are deleted on the core (the core owns the folder facts; use DELETE /api/v1/roots/{uid}/folders/{folderUID} on the core origin)")
}

func (m managerSharingSurface) ListBindings(ctx context.Context, folderUID string) ([]api.SharingBindingView, error) {
	rows, err := sharing.ListBindings(ctx, m.s.db, folderUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.SharingBindingView, len(rows))
	for i, r := range rows {
		out[i] = projectManagerBinding(r)
	}
	return out, nil
}

// CreateBinding 挂协议 binding:形状门(域镜像)→ 协议腿门(表外协议
// typed UNSUPPORTED,六协议裁决的落点)→ folder 存在性(Core 事实)→
// 预检(指纹 + 可渲染性)→ Manager 台账单行插入 → 驱动渲染链。任何拒绝
// 都发生在落库之前(零副作用);落库后的渲染失败 typed 随行上抛(事实
// 不回滚,调用方重读)。
func (m managerSharingSurface) CreateBinding(ctx context.Context, folderUID string, in api.SharingBindingCreate) (api.SharingBindingView, []api.SharingConflictWarning, error) {
	spec, err := validateManagerBindingSpec(sharing.BindingSpec{
		Protocol:        in.Protocol,
		ShareName:       in.ShareName,
		AccessSemantics: in.AccessSemantics,
		ConfigJSON:      strings.TrimSpace(string(in.Config)),
	})
	if err != nil {
		return api.SharingBindingView{}, nil, err
	}
	// 协议腿门:腿表外协议的 Enabled binding 出生即无人服务(nasd
	// assembly.CreateBinding 同款 fail-open 禁)。
	leg, ok := m.legFor(spec.Protocol)
	if !ok {
		return api.SharingBindingView{}, nil, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("a %s share binding cannot be created: this assembly wires no protocol render leg for %s, so the enabled binding would be born served by nothing; the create was refused with zero side effects (protocol faces are wired by the assembly, not implied by the binding token)", spec.Protocol, spec.Protocol),
			"protocol", spec.Protocol)
	}
	// folder 存在性:Core 事实(台账行引用 Core folder UID;Core 墓碑不
	// 进 Active 集,挂接自然拒绝)。
	cf, err := m.s.coreFolder(ctx, folderUID)
	if err != nil {
		return api.SharingBindingView{}, nil, err
	}
	folder := projectCoreToDomainFolder(cf)
	prospective := sharing.Binding{
		FolderUID:       folderUID,
		Protocol:        spec.Protocol,
		ShareName:       spec.ShareName,
		AccessSemantics: spec.AccessSemantics,
		ConfigJSON:      spec.ConfigJSON,
	}
	// 预检先于域写(nasd 同裁决):指纹漂移零副作用拒绝;可渲染性
	// dry-run 在落库前 typed 拒绝必然拖死协议面的输入。
	if err := leg.PreflightBindingMutation(ctx); err != nil {
		return api.SharingBindingView{}, nil, err
	}
	if err := leg.PreflightBindingRender(ctx, folder, prospective); err != nil {
		return api.SharingBindingView{}, nil, err
	}
	b, warnings, err := insertManagerBinding(ctx, m.s.db, folderUID, spec)
	if err != nil {
		return api.SharingBindingView{}, nil, err
	}
	out := make([]api.SharingConflictWarning, len(warnings))
	for i, w := range warnings {
		out[i] = api.SharingConflictWarning{
			FolderUID: w.FolderUID, ProtocolA: w.ProtocolA, ProtocolB: w.ProtocolB,
			Kind: w.Kind, Detail: w.Detail,
		}
	}
	if rerr := driveManagerBindingLeg(ctx, leg, b.UID, b.Protocol); rerr != nil {
		return projectManagerBinding(b), out, rerr
	}
	return projectManagerBinding(b), out, nil
}

// insertManagerBinding 是 Manager 台账的单行插入(域 CreateBinding 的
// Manager 形状:folder 存在性已在面上经 Core 事实核验,行插入/UNIQUE 冲
// 突映射/影响行数两段式与域同词;列写入走 opdb 单点)。
func insertManagerBinding(ctx context.Context, db *sqlite.DB, folderUID string, spec sharing.BindingSpec) (sharing.Binding, []sharing.ConflictWarning, error) {
	siblings, err := sharing.ListBindings(ctx, db, folderUID)
	if err != nil {
		return sharing.Binding{}, nil, err
	}
	now := time.Now()
	binding := sharing.Binding{
		UID:             ids.NewUID("shb-"),
		FolderUID:       folderUID,
		Protocol:        spec.Protocol,
		ShareName:       spec.ShareName,
		AccessSemantics: spec.AccessSemantics,
		ConfigJSON:      spec.ConfigJSON,
		Status:          sharing.BindingEnabled,
		EntityVersion:   1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertSharingBinding(ctx, opdb.InsertSharingBindingParams{
			ID: binding.UID, FolderID: binding.FolderUID, Protocol: binding.Protocol,
			ShareName: binding.ShareName, AccessSemantics: binding.AccessSemantics,
			ConfigJson: binding.ConfigJSON, Status: binding.Status,
			CreatedAt: jsonx.FormatTime(binding.CreatedAt), UpdatedAt: jsonx.FormatTime(binding.UpdatedAt),
		})
		if err != nil {
			return sqlite.MapUnique(err,
				fmt.Sprintf("protocol %s is already bound to shared folder %s", spec.Protocol, folderUID))
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("sharing: insert binding affected %d rows, want 1", n))
		}
		return nil
	})
	if err != nil {
		return sharing.Binding{}, nil, err
	}
	// 告警是派生数据:插入后含新行的全集成对比对(域 ConflictWarnings
	// 纯函数,单一事实源)。
	return binding, sharing.ConflictWarnings(append(siblings, binding)), nil
}

func (m managerSharingSurface) EnableBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (api.SharingBindingView, error) {
	return m.toggleBinding(ctx, folderUID, bindingUID, expectedVersion, true)
}

func (m managerSharingSurface) DisableBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (api.SharingBindingView, error) {
	return m.toggleBinding(ctx, folderUID, bindingUID, expectedVersion, false)
}

// toggleBinding 是启停动词的装配实现(nasd assembly.toggleBinding 同构):
// 归属核对 → enable 的腿门(腿表外协议 typed UNSUPPORTED 零副作用;
// disable 照常——撤下从未被服务的面不需要腿)→ 指纹预检(enable)→
// 域事实 CAS → 驱动渲染链。
func (m managerSharingSurface) toggleBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64, enable bool) (api.SharingBindingView, error) {
	cur, err := sharing.GetBinding(ctx, m.s.db, bindingUID)
	if err != nil {
		return api.SharingBindingView{}, err
	}
	if cur.FolderUID != folderUID {
		return api.SharingBindingView{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("share binding %s is not attached to shared folder %s", bindingUID, folderUID),
			"bindingUid", bindingUID, "folderUid", folderUID)
	}
	leg, ok := m.legFor(cur.Protocol)
	if enable {
		if !ok {
			return api.SharingBindingView{}, errs.E(errs.CodeUnsupported,
				fmt.Sprintf("share binding %s (protocol %s) cannot be enabled: this assembly wires no protocol render leg for %s, so the enabled fact would be served by nothing; the toggle was refused with zero side effects (protocol faces are wired by the assembly, not implied by the binding token)", bindingUID, cur.Protocol, cur.Protocol),
				"bindingUid", bindingUID, "protocol", cur.Protocol)
		}
		if err := leg.PreflightBindingMutation(ctx); err != nil {
			return api.SharingBindingView{}, err
		}
		// 可渲染性 dry-run(enable 把一条 binding 带回渲染输入;disable
		// 不咨询——撤下渲染面不会引入渲染拒绝)。
		fv, ferr := m.GetFolder(ctx, cur.FolderUID)
		if ferr != nil {
			return api.SharingBindingView{}, ferr
		}
		folder := sharing.Folder{
			UID: fv.UID, Name: fv.Name, SpaceUID: fv.SpaceUID, Path: fv.Path,
			ReadOnly: fv.ReadOnly, ProtocolHidden: fv.ProtocolHidden, UIHidden: fv.UIHidden,
			Status: fv.Status, EntityVersion: fv.EntityVersion,
		}
		if rerr := leg.PreflightBindingRender(ctx, folder, cur); rerr != nil {
			return api.SharingBindingView{}, rerr
		}
	}
	var row sharing.Binding
	if enable {
		row, err = sharing.EnableBinding(ctx, m.s.db, bindingUID, expectedVersion)
	} else {
		row, err = sharing.DisableBinding(ctx, m.s.db, bindingUID, expectedVersion)
	}
	if err != nil {
		return api.SharingBindingView{}, err
	}
	if leg != nil {
		if rerr := driveManagerBindingLeg(ctx, leg, bindingUID, cur.Protocol); rerr != nil {
			return projectManagerBinding(row), rerr
		}
	}
	return projectManagerBinding(row), nil
}

// DeleteBinding 是 binding 移除的装配实现(nasd assembly.DeleteBinding
// 同构裁剪;drain 腿按协议分派:NFS 没有会话终止语义恒 nil 腿,RevokeBinding
// 的 nil 腿按 unknown 回执如实陈述;SMB 腿在 close-share 命令类在场时注入,
// 类缺席 = 本宿主从未有能力发布 SMB 会话,同样 unknown 如实陈述):
// 指纹预检 → 先断后删 → 驱动渲染链 → 最后 binding 场景的实例处置评估。
func (m managerSharingSurface) DeleteBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (api.SharingBindingDeleteView, error) {
	cur, err := sharing.GetBinding(ctx, m.s.db, bindingUID)
	if err != nil {
		return api.SharingBindingDeleteView{}, err
	}
	if cur.FolderUID != folderUID {
		return api.SharingBindingDeleteView{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("share binding %s is not attached to shared folder %s", bindingUID, folderUID),
			"bindingUid", bindingUID, "folderUid", folderUID)
	}
	leg, _ := m.legFor(cur.Protocol)
	if leg != nil {
		if err := leg.PreflightBindingMutation(ctx); err != nil {
			return api.SharingBindingDeleteView{}, err
		}
	}
	receipt, err := sharing.RevokeBinding(ctx, m.s.db, m.drainerFor(cur.Protocol), bindingUID, expectedVersion)
	if err != nil {
		return api.SharingBindingDeleteView{}, err
	}
	out := api.SharingBindingDeleteView{
		BindingUID: bindingUID,
		FolderUID:  folderUID,
		Drain: api.SharingDrainView{
			State:  string(receipt.State),
			Share:  receipt.Share,
			Detail: receipt.Detail,
		},
	}
	// 域事实(行移除)落库后立即驱动渲染链:导出/共享段从管理面实际撤下。
	// 渲染未 settled 时协议面仍装载旧配置——窗口如实声明,不谎称收口。
	if leg != nil {
		if rerr := driveManagerBindingLeg(ctx, leg, bindingUID, cur.Protocol); rerr != nil {
			out.Drain.Detail = joinManagerDetail(out.Drain.Detail,
				fmt.Sprintf("the %s re-render did not settle served, so the deleted share/export may still be loaded in the protocol face until a later render converges — re-observe before asserting it closed (%v)", strings.ToLower(cur.Protocol), rerr))
			if d, derr := m.lastBindingDisposition(ctx, cur.Protocol); derr == nil {
				out.LastBindingDisposition = d
			}
			return out, rerr
		}
	}
	if d, derr := m.lastBindingDisposition(ctx, cur.Protocol); derr == nil {
		out.LastBindingDisposition = d
	}
	return out, nil
}

// lastBindingDisposition 评估 §5.2 的「删除最后一个 binding」实例处置
// (nasd 同款裁剪:剩余数按 Core folder 集 × Manager 台账统计;NFS 的
// Provider 类别词寻址 Manager 库的登记行)。
func (m managerSharingSurface) lastBindingDisposition(ctx context.Context, protocol string) (*api.SharingLastBindingDispositionView, error) {
	folders, _, err := m.s.coreFolderFacts(ctx)
	if err != nil {
		return nil, err
	}
	remaining := 0
	for _, f := range folders {
		bindings, err := sharing.ListBindings(ctx, m.s.db, f.UID)
		if err != nil {
			return nil, err
		}
		for _, b := range bindings {
			if b.Protocol == protocol {
				remaining++
			}
		}
	}
	if remaining > 0 {
		return nil, nil
	}
	kind := map[string]string{sharingProtocolNFS: nfs.ProviderKind, sharingProtocolSMB: smb.ProviderKind}[protocol]
	out := &api.SharingLastBindingDispositionView{
		Protocol:     protocol,
		ProviderKind: kind,
		Instances:    []api.SharingInstanceDispositionItem{},
	}
	if kind == "" {
		out.Detail = fmt.Sprintf("this assembly wires no registered instance face for protocol %s; removing the reference is the whole effect of the deletion", protocol)
		return out, nil
	}
	regs, err := instance.List(ctx, m.s.db)
	if err != nil {
		return nil, err
	}
	for _, r := range regs {
		if r.Provider != kind {
			continue
		}
		item := api.SharingInstanceDispositionItem{
			InstanceUID: r.UID,
			Provider:    r.Provider,
			Creation:    string(r.Creation),
		}
		switch r.Creation {
		case instance.CreationNASCreated:
			item.Disposition = "instance-retained"
			item.Detail = "the last binding of this protocol is removed; the NAS-created instance is retained by default and no stop or cleanup authorization is generated (cleanup waits on an explicit user-confirmed verb)"
		case instance.CreationExternal:
			item.Disposition = "reference-removed"
			item.Detail = "the NAS reference leaves with the binding and the management relationship ends; the external instance itself is retained (import or ending management is not deletion authorization)"
		default:
			item.Disposition = "unknown"
			item.Detail = fmt.Sprintf("the registered instance carries creation %q outside the disposition vocabulary; no disposition is asserted", string(r.Creation))
		}
		out.Instances = append(out.Instances, item)
	}
	if len(out.Instances) == 0 {
		out.Detail = fmt.Sprintf("no registered instance of kind %s is on record; the reference removal is the whole effect of the deletion", kind)
	}
	return out, nil
}

func (m managerSharingSurface) FolderConflicts(ctx context.Context, folderUID string) ([]api.SharingConflictWarning, error) {
	warnings, err := sharing.FolderConflicts(ctx, m.s.db, folderUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.SharingConflictWarning, len(warnings))
	for i, w := range warnings {
		out[i] = api.SharingConflictWarning{
			FolderUID: w.FolderUID, ProtocolA: w.ProtocolA, ProtocolB: w.ProtocolB,
			Kind: w.Kind, Detail: w.Detail,
		}
	}
	return out, nil
}

// ── 投影 ────────────────────────────────────────────────────────────

// projectCoreFolder 是 Core folder 事实 → api.SharingFolderView 的投影:
// Status 恒 Active(Core 面只列 Active folder——墓碑不进事实通道);
// readOnly/隐藏两维随 Core 行搬运,零派生。
func projectCoreFolder(f CoreFolder) api.SharingFolderView {
	return api.SharingFolderView{
		UID:            f.UID,
		Name:           f.Name,
		SpaceUID:       f.RootUID,
		Path:           f.Path,
		ReadOnly:       f.ReadOnly,
		ProtocolHidden: f.ProtocolHidden,
		UIHidden:       f.UIHidden,
		Status:         sharing.FolderActive,
		EntityVersion:  f.EntityVersion,
		CreatedAt:      f.CreatedAt,
		UpdatedAt:      f.UpdatedAt,
	}
}

// projectCoreToDomainFolder 是 Core folder 事实 → 域 Folder 的投影(渲染
// 预检的输入形状;只携带预检消费的字段,零派生)。
func projectCoreToDomainFolder(f CoreFolder) sharing.Folder {
	return sharing.Folder{
		UID:            f.UID,
		Name:           f.Name,
		SpaceUID:       f.RootUID,
		Path:           f.Path,
		ReadOnly:       f.ReadOnly,
		ProtocolHidden: f.ProtocolHidden,
		UIHidden:       f.UIHidden,
		Status:         sharing.FolderActive,
		EntityVersion:  f.EntityVersion,
	}
}

// projectManagerBinding 是域 Binding → api.SharingBindingView 的逐字段
// 投影(nasd 同款:Config 空串不进 RawMessage——缺席就是缺席)。
func projectManagerBinding(r sharing.Binding) api.SharingBindingView {
	view := api.SharingBindingView{
		UID: r.UID, FolderUID: r.FolderUID, Protocol: r.Protocol,
		ShareName: r.ShareName, AccessSemantics: r.AccessSemantics,
		Status: r.Status, EntityVersion: r.EntityVersion,
		CreatedAt: jsonx.FormatTime(r.CreatedAt), UpdatedAt: jsonx.FormatTime(r.UpdatedAt),
	}
	if cfg := strings.TrimSpace(r.ConfigJSON); cfg != "" {
		view.Config = json.RawMessage(cfg)
	}
	return view
}

// managerSharingHandler 是面的 HTTP 装配(消费轮的三步接线之一;会话/角
// 色门复用既有 api.SharingService 的形状)。
func managerSharingHandler(s *sharingWiring, resolver api.SessionResolver, authorize api.SharingAuthorizer) (http.Handler, error) {
	svc, err := api.NewSharingService(api.SharingDeps{
		Surface: managerSharingSurface{s: s, legs: []managerProtocolLeg{
			nfsBindingLeg{s: s},
			smbBindingLeg{s: s},
			// SFTP 与 FTP 是同一渲染链的两个协议视角(naslo-ipkw7.2):一份
			// sftpgo.json + 一份 users dump 同时承载两协议的监听集与账号面,
			// 所以腿表里是同一类型的两个实例。
			ftpsftpBindingLeg{s: s, protocol: sharingProtocolSFTP},
			ftpsftpBindingLeg{s: s, protocol: sharingProtocolFTP},
			webdavBindingLeg{f: s.webdav},
		}},
		NestedExportHints: s.nestedExportHints,
		// 实例影响面预检(naslo-ipkw7.4):只读,按 Provider 分派已接线面的
		// 真实渲染输入。
		Instances: managerSharingInstances{db: s.db, s: s},
		// FTP/SFTP 观察与账号供给面(naslo-ipkw7.2):协议账号管理逐请求
		// 读当前 Admin 角色(与 SMB 账号面同门)。
		FTPSFTP:          s.sftp,
		FTPSFTPAuthorize: managerPrincipalAdmin("sharing"),
		// 协议账号凭据供给/撤回的步升守卫(naslo-ipkw7.1):票台账与验票
		// 权威归 Core,本进程经协调通道转发(reauthclient.go)。
		FTPSFTPReauth: coordinatedStepUpGuard{core: s.core},
		Sessions:      resolver,
		Authorize:     authorize,
	})
	if err != nil {
		return nil, err
	}
	return svc.Handler(), nil
}
