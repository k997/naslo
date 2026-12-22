package recovery

// upgrade.go — NAS 自升级(naslo-so9.2):download(离线包在盘;在线下载
// 腿属部署/VM 面)→ verify(ed25519 签名+逐文件哈希)→ near-atomic 切换
// (A/B 版本目录+指针单次 rename)→ health check → 失败自动回滚;schema
// 迁移前 backup 恢复点;离线升级包最小定形。
//
// 架构依据(architecture.md §13;qna 03 C12「download → verify → switch →
// health check → rollback on failure」/ C13 Offline Update / C14「升级前
// 备份状态,migration 有明确恢复策略」/ 05 C18「升级前 backup → migration
// → health check → recovery path」):
//
//	「升级采用独立版本目录和一次切换,在线及离线包都验证来源与完整性。
//	  迁移前保存匹配的数据库/配置恢复点,切换后检查服务与关键状态。
//	  失败时停写,恢复旧程序和旧状态,再验证;不能让旧程序读取不兼容的
//	  新 schema。回滚窗口中停止新管理副作用,用户文件与外部配置变化
//	  不能随数据库一起盲目倒退。」
//
// 布局(A/B+指针;root 由调用方给,CLI 缺省 /usr/local/lib/naslo):
//
//	<root>/releases/<version>/{contentd,nas-manager,nas-helper,nas-recovery}
//	<root>/current -> releases/<version>     单一符号链接指针;切换=同目录
//	                                         临时名 symlink + 单次 rename(2)
//	<root>/upgrade-marker.json               marker 先于 rename 落盘(marker
//	                                         与指针同住一个系统目录——
//	                                         Nexora reality.go 同款锚纪律)
//
// 离线升级包(目录形;manifest 即来源与完整性的唯一凭证):
//
//	manifest.json  canonical JSON,严格解码(未知字段拒绝);format=
//	               "naslo-upgrade"/v1;version、schemaVersion(该版本
//	               自带的控制库 schema)、逐 payload 的 sha256+size
//	manifest.sig   ed25519(manifest.json 原文字节)裸签名 64 字节
//	<payload>      contentd / nas-manager / nas-helper / nas-recovery(manifest 清单外
//	               的文件不属于本发布,staging 只拷清单内成员)
//
// 三窗口(票面「升级中断三窗口测试」;每个中间态由重跑 ApplyUpgrade
// 幂等修复,与 restore 的 reality 方法学同源):
//
//	W1 下载后/staging 中断(marker 缺席,release 目录残缺或带自产
//	   tmp 残渣)      → 重跑:逐文件复验/补拷,续完
//	W2 切换中(marker 已写、rename 未做;单次 rename 无半态)
//	                   → 重跑:恢复点复核(schema 未变则按需重取)、
//	                     staging 复验、完成切换
//	W3 health check 前(rename 已做、marker 在场)
//	                   → 重跑:staging 复验 → health → 提交;health
//	                     不过=自动回滚
//	marker 在场+指针既非 previous 又非 target → typed RECOVERY_
//	                   REQUIRED(指针不明禁止自动二选一,restore W3 同款)
//
// 回滚(独立于新版本可用性:只动指针与控制库恢复点,从不读/执行新
// release 目录):顺序钉死为「先回库(旧程序绝不读新 schema,§13)→
// 再回指针(单次 rename)→ 观察 → 消费 marker」。库回退按 digest 三态:
// 活库==恢复点 digest=已回(跳过,仍观察);活库!=恢复点=三件套置换
// (主文件先于 side file,rollback.go 同序;换下的世界留 .pre-upgrade
// 弃置产物);恢复点证据门(在盘/size/digest)不过=typed 拒绝,绝不
// 拿对不上账的恢复点回写库。迁移失败恢复路径=显式 upgrade-rollback:
// 新版本已把库迁走(digest≠恢复点)时,恢复点把库放回迁移前世界,
// 观察读到 marker 记录的迁移前 schema/化身才算数。
//
// 三态:任何中断/观察不过=UNCERTAIN 带重跑路径;写后必观察(切换后
// 重读指针、恢复点拷贝后回读 digest+开库读 nas_meta、回滚后重开库);
// 恢复面绝不破坏源数据(换出的一切先留产物,零 os.Remove 权威态)。

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/configarchive"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 本域 typed 码(码表 Declare 按进程去重,各域自declare 自define)。
const (
	// CodeUpgradePackageInvalid 是「这不是一份可验证的 naslo 升级包」
	// 的 typed 码(与 RECOVERY_ARCHIVE_INVALID 同义分立)。
	CodeUpgradePackageInvalid errs.Code = "UPGRADE_PACKAGE_INVALID"
	// CodeUpgradeFailed 是「health check 不过,已回滚」的终态失败码
	// (结局已证明:世界已放回旧版本;不是 UNCERTAIN,也不是 5xx 内部错)。
	CodeUpgradeFailed errs.Code = "UPGRADE_FAILED"
)

func init() {
	errs.Declare(CodeUpgradePackageInvalid)
	errs.Define(CodeUpgradePackageInvalid, http.StatusUnprocessableEntity, errs.Terminal)
	errs.Declare(CodeUpgradeFailed)
	errs.Define(CodeUpgradeFailed, http.StatusInternalServerError, errs.Terminal)
}

// 包与布局的 wire 词汇(落盘契约,不随手改名)。
const (
	// UpgradeFormat 是 manifest 的 format 标识。
	UpgradeFormat = "naslo-upgrade"
	// UpgradeFormatVersion 是本格式当前的包版本。
	UpgradeFormatVersion = 1
	// upgradeManifestName / upgradeSignatureName 是包内两个元数据成员名。
	upgradeManifestName  = "manifest.json"
	upgradeSignatureName = "manifest.sig"
	// MaxUpgradeManifestBytes 是 manifest.json 的字节上界(与配置归档
	// 同一组预算词汇,唯一出处 configarchive)。
	MaxUpgradeManifestBytes = configarchive.MaxManifestBytes

	// UpgradeRootDirName 之下的 releases/ 与 current 指针名。
	upgradeReleasesDirName = "releases"
	upgradePointerName     = "current"
	// upgradeMarkerFileName 是升级 marker 相对 root 的路径(marker 与
	// 指针同住一个目录:marker 先于 rename 持久,崩溃后同盘可读)。
	upgradeMarkerFileName = "upgrade-marker.json"
	// upgradeMarkerSchemaVersion 守 marker 文档格式(格式漂移=typed 拒绝)。
	upgradeMarkerSchemaVersion = 1
	// upgradeDiscardSuffix 标记回滚置换下来的(可能已被新版本迁移过的)
	// 控制库(可指认,不删除;restore 的 .pre-rollback 同款纪律)。
	upgradeDiscardSuffix = ".pre-upgrade"
)

// UpgradePayloadNames 是一份发布必须携带的四程序(install.sh 的
// BIN_NAMES 同一份台账;两进程形态 naslo-mht4:contentd/nas-manager 两个
// 业务进程 + helper + recovery。升级切换的是整个版本目录,缺任一程序=
// 切完即坏,apply 门在源头拒绝)。
var UpgradePayloadNames = []string{"contentd", "nas-manager", "nas-helper", "nas-recovery"}

// PackageFile 是 manifest 清单里一个 payload 的事实。
type PackageFile struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"` // sha256 hex
	Size   int64  `json:"size"`
}

// PackageManifest 是 manifest.json 的落盘形状(严格 JSON:未知字段拒绝
// ——包格式不漂移;jsonx.DecodeStrict)。
type PackageManifest struct {
	Format        string        `json:"format"`
	FormatVersion int           `json:"formatVersion"`
	Version       string        `json:"version"` // 目标版本(releases/<version> 目录名)
	SchemaVersion int64         `json:"schemaVersion"`
	CreatedAt     string        `json:"createdAt"`
	Files         []PackageFile `json:"files"`
}

// UpgradeFacts 是一份已验证升级包的事实(preview/apply/回执共用)。
type UpgradeFacts struct {
	Version        string        `json:"version"`
	SchemaVersion  int64         `json:"schemaVersion"`
	CreatedAt      string        `json:"createdAt"`
	Files          []PackageFile `json:"files"`
	ManifestDigest string        `json:"manifestDigest"` // manifest 字节 sha256(决策锚,与 restore 同一把尺子)
}

// UpgradeMarker 是升级的持久事实(marker 先于指针 rename 落盘;中断态
// 的解释锚)。RestorePoint* 三元组是迁移前恢复点的证据门材料;
// PreUpgrade* 是回滚后写后必观察的对照事实。
//
// 生命周期:Phase="switched"(marker 已写、health 未过)→ health 过=
// Phase 改写为 "committed"(原子写)。committed 的 marker 是常驻的回滚
// 锚:升级命令返回后,新版本首启的 schema 迁移才发生——迁移失败的恢复
// 路径(显式回滚)靠这份 marker 与恢复点,因此 apply 成功不消费 marker;
// 它由下一次升级取代(对账旧 target)或由一次完成的回滚消费。
type UpgradeMarker struct {
	SchemaVersion         int    `json:"schemaVersion"`
	Phase                 string `json:"phase"` // switched | committed
	TargetVersion         string `json:"targetVersion"`
	PreviousVersion       string `json:"previousVersion"`
	ManifestDigest        string `json:"manifestDigest"`
	RestorePointPath      string `json:"restorePointPath"`
	RestorePointDigest    string `json:"restorePointDigest"`
	RestorePointBytes     int64  `json:"restorePointBytes"`
	PreUpgradeSchema      int64  `json:"preUpgradeSchema"`
	PreUpgradeIncarnation string `json:"preUpgradeIncarnation"`
	CreatedAt             string `json:"createdAt"`
}

// marker 的 phase 词汇(落盘契约)。
const (
	upgradePhaseSwitched  = "switched"
	upgradePhaseCommitted = "committed"
)

func upgradeMarkerPath(root string) string { return filepath.Join(root, upgradeMarkerFileName) }

// loadUpgradeMarker 读在场 marker;(nil, nil)=无 marker(正常态)。解不开
// 或 schemaVersion 不认识 = typed RECOVERY_REQUIRED:marker 面的未知与
// 库面的未知同权,绝不猜(LoadCommitMarker 同一裁决)。
func loadUpgradeMarker(root string) (*UpgradeMarker, error) {
	raw, err := os.ReadFile(upgradeMarkerPath(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("recovery: read upgrade marker: %w", err)
	}
	var m UpgradeMarker
	if err := jsonx.DecodeStrict(raw, &m); err != nil {
		return nil, recoveryRequired(
			"upgrade marker does not decode; refusing to act on this release root",
			"cause", err.Error())
	}
	if m.SchemaVersion != upgradeMarkerSchemaVersion {
		return nil, recoveryRequired(
			"upgrade marker schemaVersion is not supported",
			"schemaVersion", fmt.Sprint(m.SchemaVersion))
	}
	if m.Phase != upgradePhaseSwitched && m.Phase != upgradePhaseCommitted {
		return nil, recoveryRequired(
			"upgrade marker phase is not recognized",
			"phase", m.Phase)
	}
	return &m, nil
}

// writeUpgradeMarker 以原子写落 marker(临时文件+0600+fsync+rename+目录
// fsync;writeFileSync 复用),保证 marker 先于指针 rename 持久。
func writeUpgradeMarker(root string, m UpgradeMarker) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("recovery: encode upgrade marker: %w", err)
	}
	raw = append(raw, '\n')
	if err := writeFileSync(upgradeMarkerPath(root), raw, 0o600); err != nil {
		return err
	}
	return syncDir(root)
}

// consumeUpgradeMarker 删除已收口的 marker(一次完成的回滚把升级生命
// 周期收口;apply 成功不消费——committed 的 marker 是常驻回滚锚),并
// fsync 父目录。
func consumeUpgradeMarker(root string) error {
	if err := os.Remove(upgradeMarkerPath(root)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("recovery: consume upgrade marker: %w", err)
	}
	return syncDir(root)
}

// UpgradeLayout 是 A/B 升级布局的根(root 之下是 releases/ 与 current
// 指针;指针目标是相对形式 releases/<version>,单次 rename 的对象)。
type UpgradeLayout struct{ Root string }

func (l UpgradeLayout) releasesDir() string { return filepath.Join(l.Root, upgradeReleasesDirName) }
func (l UpgradeLayout) releaseDir(v string) string {
	return filepath.Join(l.Root, upgradeReleasesDirName, v)
}
func (l UpgradeLayout) pointerPath() string { return filepath.Join(l.Root, upgradePointerName) }

// pointerTarget 是指针的规范目标形式(相对 symlink;Readlink 的期望值)。
func pointerTarget(version string) string {
	return upgradeReleasesDirName + string(os.PathSeparator) + version
}

// validReleaseName 守版本目录名与 payload 名的词形:受限字符集、禁路径
// 分隔与点首(词形不是归属,但词形不合法的连归属问题都不用问)。
func validReleaseName(name string) bool {
	if name == "" || len(name) > 128 || name == "." || name == ".." {
		return false
	}
	if strings.HasPrefix(name, ".") {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-':
		default:
			return false
		}
	}
	return true
}

// currentRelease 读指针的实际指向(写后必观察的读半边)。指针缺席/不是
// symlink/目标不是 releases/<name> 形式 = typed 拒绝:布局的形状不是
// 本面写的,如实报错不猜。
func currentRelease(l UpgradeLayout) (string, error) {
	st, err := os.Lstat(l.pointerPath())
	if err != nil {
		if os.IsNotExist(err) {
			return "", errs.E(errs.CodeNotFound,
				"recovery: the A/B layout has no current pointer; adopt the versioned layout first",
				"path", l.pointerPath())
		}
		return "", fmt.Errorf("recovery: stat upgrade pointer: %w", err)
	}
	if st.Mode()&os.ModeSymlink == 0 {
		return "", errs.E(errs.CodeSchemaInvalid,
			"recovery: the current pointer is not a symlink; the release root was not laid out by this face",
			"path", l.pointerPath())
	}
	target, err := os.Readlink(l.pointerPath())
	if err != nil {
		return "", fmt.Errorf("recovery: readlink upgrade pointer: %w", err)
	}
	version, ok := strings.CutPrefix(target, upgradeReleasesDirName+"/")
	if !ok || !validReleaseName(version) {
		return "", errs.E(errs.CodeSchemaInvalid,
			"recovery: the current pointer does not point at a releases/<version> member",
			"target", target)
	}
	return version, nil
}

// switchPointer 是 near-atomic 切换本体:同目录临时名 symlink → 单次
// rename(2) 盖掉 current → 目录 fsync。rename 是原子的:观察者看到的
// 指针要么是旧版本要么是新版本,没有半态。
func switchPointer(l UpgradeLayout, version string) error {
	tmp := filepath.Join(l.Root, "."+upgradePointerName+".tmp-"+randomHex(8))
	if err := os.Symlink(pointerTarget(version), tmp); err != nil {
		if os.IsExist(err) {
			_ = os.Remove(tmp)
		}
		return fmt.Errorf("recovery: stage pointer symlink: %w", err)
	}
	if err := os.Rename(tmp, l.pointerPath()); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("recovery: switch pointer to %s: %w", version, err)
	}
	return syncDir(l.Root)
}

// observePointer 是切换后的写后必观察:重读指针,必须恰好指向目标版本
// (原则 1:rename ACK 不是证据)。不过=typed OPERATION_UNCERTAIN,marker
// 留场,重跑收敛。
func observePointer(l UpgradeLayout, version string) error {
	got, err := currentRelease(l)
	if err != nil {
		return errs.E(errs.CodeOperationUncertain,
			"cannot observe the switched pointer; rerun to complete the upgrade",
			"want", pointerTarget(version), "cause", err.Error())
	}
	if got != version {
		return errs.E(errs.CodeOperationUncertain,
			"pointer does not read back as the target version; rerun to complete the upgrade",
			"want", pointerTarget(version), "observed", pointerTarget(got))
	}
	return nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("recovery: crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// ---- 升级包:构建(发布侧)与验证(消费侧) --------------------------------

// BuildUpgradeOptions 是一次离线升级包构建的输入(Bin 必须恰为
// UpgradePayloadNames 四程序——构建门与 apply 门同一份台账)。
type BuildUpgradeOptions struct {
	Version       string
	SchemaVersion int64
	// CreatedAt 覆写 manifest 时间戳(空=now;测试用固定值钉 digest 稳定)。
	CreatedAt string
	// Bin 是 name → 源二进制路径(四程序,一个不多一个不少)。
	Bin map[string]string
	// KeyPath 是 ed25519 私钥文件(hex 单行;upgrade-keygen 生成)。
	KeyPath string
}

// GenerateUpgradeKeyPair 铸一对 ed25519 发布密钥并落盘:私钥 0600 hex
// 单行,公钥 0644 hex 单行。已存在即 typed 拒绝(密钥文件永不静默覆盖)。
// 返回公钥 hex(分发/登记用)。
func GenerateUpgradeKeyPair(privPath, pubPath string) (string, error) {
	for _, p := range []string{privPath, pubPath} {
		if p == "" {
			return "", errs.E(errs.CodeSchemaInvalid, "recovery: keygen requires -priv and -pub paths", "field", "priv/pub")
		}
		if _, err := os.Lstat(p); err == nil {
			return "", errs.E(errs.CodeAlreadyExists,
				"recovery: key file already exists; refusing to overwrite", "path", p)
		} else if !os.IsNotExist(err) {
			return "", fmt.Errorf("recovery: stat %s: %w", filepath.Base(p), err)
		}
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", fmt.Errorf("recovery: generate ed25519 key: %w", err)
	}
	if err := writeFileSync(privPath, []byte(hex.EncodeToString(priv)+"\n"), 0o600); err != nil {
		return "", err
	}
	if err := writeFileSync(pubPath, []byte(hex.EncodeToString(pub)+"\n"), 0o644); err != nil {
		return "", err
	}
	return hex.EncodeToString(pub), nil
}

// loadHexKeyFile 读 hex 编码的密钥文件并校验期望长度(32=公钥,64=私钥)。
func loadHexKeyFile(path string, wantLen int) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("recovery: read key file %s: %w", filepath.Base(path), err)
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, errs.E(CodeUpgradePackageInvalid,
			"recovery: key file is not hex", "path", path)
	}
	if len(key) != wantLen {
		return nil, errs.E(CodeUpgradePackageInvalid,
			"recovery: key file has the wrong length",
			"path", path, "bytes", fmt.Sprint(len(key)), "want", fmt.Sprint(wantLen))
	}
	return key, nil
}

// BuildUpgradePackage 构建一份离线升级包:四程序拷入 out 目录(0755)、
// 回读拷贝件逐个哈希(写后必观察:清单记的是拷贝件的事实,不是源文件
// 的)、canonical manifest、ed25519 签名、目录 fsync。out 目录已有内容
// 属覆盖写(构建工具语义);签名私钥缺席=typed 拒绝,不产 unsigned 包。
func BuildUpgradePackage(outDir string, opts BuildUpgradeOptions) (UpgradeFacts, error) {
	facts := UpgradeFacts{}
	if !validReleaseName(opts.Version) {
		return facts, errs.E(CodeUpgradePackageInvalid,
			"recovery: upgrade version is not a safe release name (restricted charset, no leading dot)",
			"version", opts.Version)
	}
	if opts.SchemaVersion < 0 {
		return facts, errs.E(CodeUpgradePackageInvalid,
			"recovery: schemaVersion must be non-negative", "schemaVersion", fmt.Sprint(opts.SchemaVersion))
	}
	if len(opts.Bin) != len(UpgradePayloadNames) {
		return facts, errs.E(CodeUpgradePackageInvalid,
			"recovery: a release carries exactly the three naslo programs",
			"want", strings.Join(UpgradePayloadNames, ","), "got", fmt.Sprint(len(opts.Bin)))
	}
	for _, name := range UpgradePayloadNames {
		if opts.Bin[name] == "" {
			return facts, errs.E(CodeUpgradePackageInvalid,
				"recovery: a release carries exactly the three naslo programs",
				"missing", name)
		}
	}
	priv, err := loadHexKeyFile(opts.KeyPath, ed25519.PrivateKeySize)
	if err != nil {
		return facts, err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return facts, fmt.Errorf("recovery: create package dir: %w", err)
	}

	// payload:拷贝 → 回读哈希(清单记拷贝件;源与拷贝不一致当场暴露)。
	files := make([]PackageFile, 0, len(UpgradePayloadNames))
	for _, name := range UpgradePayloadNames {
		dst := filepath.Join(outDir, name)
		if err := copyFileSync(opts.Bin[name], dst, 0o755); err != nil {
			return facts, err
		}
		digest, size, err := sha256File(dst)
		if err != nil {
			return facts, err
		}
		files = append(files, PackageFile{Name: name, SHA256: digest, Size: size})
	}

	createdAt := opts.CreatedAt
	if createdAt == "" {
		createdAt = jsonx.FormatTime(time.Now())
	}
	manifest := PackageManifest{
		Format:        UpgradeFormat,
		FormatVersion: UpgradeFormatVersion,
		Version:       opts.Version,
		SchemaVersion: opts.SchemaVersion,
		CreatedAt:     createdAt,
		Files:         files,
	}
	raw, err := jsonx.CanonicalJSON(manifest)
	if err != nil {
		return facts, fmt.Errorf("recovery: encode manifest: %w", err)
	}
	if err := writeFileSync(filepath.Join(outDir, upgradeManifestName), raw, 0o644); err != nil {
		return facts, err
	}
	sig := ed25519.Sign(ed25519.PrivateKey(priv), raw)
	if err := writeFileSync(filepath.Join(outDir, upgradeSignatureName), sig, 0o644); err != nil {
		return facts, err
	}
	if err := syncDir(outDir); err != nil {
		return facts, err
	}
	return UpgradeFacts{
		Version:        manifest.Version,
		SchemaVersion:  manifest.SchemaVersion,
		CreatedAt:      manifest.CreatedAt,
		Files:          files,
		ManifestDigest: configarchive.ManifestDigest(raw),
	}, nil
}

// upgradeInvalid 是升级包面 typed 拒绝的统一形状(422,Terminal)。
func upgradeInvalid(msg string, details ...string) error {
	return errs.E(CodeUpgradePackageInvalid, "recovery: "+msg, details...)
}

// VerifyUpgradePackage 验证一份离线升级包:形状门(manifest 严格解码/
// format/版本词形)→ 签名门(ed25519 over manifest 原文字节)→ 完整性门
// (逐 payload Lstat 常规文件+size+sha256)。全部通过才返回事实;任何
// 一道不过=typed 拒绝,零交付。verify 只为清单作保:包目录里清单外的
// 文件不属于本发布(staging 只拷清单内成员)。
func VerifyUpgradePackage(pkgDir, pubkeyPath string) (UpgradeFacts, error) {
	facts := UpgradeFacts{}
	if pkgDir == "" || pubkeyPath == "" {
		return facts, errs.E(errs.CodeSchemaInvalid,
			"recovery: package dir and pubkey path are required", "field", "pkg/pubkey")
	}
	if st, err := os.Stat(pkgDir); err != nil || !st.IsDir() {
		return facts, upgradeInvalid("upgrade package is not a readable directory", "path", pkgDir)
	}
	manifestPath := filepath.Join(pkgDir, upgradeManifestName)
	if st, err := os.Lstat(manifestPath); err != nil || !st.Mode().IsRegular() {
		return facts, upgradeInvalid("manifest.json is not a readable regular file", "path", manifestPath)
	} else if st.Size() > MaxUpgradeManifestBytes {
		return facts, upgradeInvalid("manifest exceeds the budget",
			"path", manifestPath, "bytes", fmt.Sprint(st.Size()), "budget", fmt.Sprint(MaxUpgradeManifestBytes))
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return facts, upgradeInvalid("manifest.json is not readable", "cause", err.Error())
	}
	var m PackageManifest
	if err := jsonx.DecodeStrict(raw, &m); err != nil {
		return facts, upgradeInvalid("manifest does not decode (strict)", "cause", err.Error())
	}
	switch {
	case m.Format != UpgradeFormat:
		return facts, upgradeInvalid("manifest format is not a naslo upgrade package", "format", m.Format)
	case m.FormatVersion != UpgradeFormatVersion:
		return facts, upgradeInvalid("manifest formatVersion is not supported", "formatVersion", fmt.Sprint(m.FormatVersion))
	case !validReleaseName(m.Version):
		return facts, upgradeInvalid("manifest version is not a safe release name", "version", m.Version)
	case m.SchemaVersion < 0:
		return facts, upgradeInvalid("manifest schemaVersion must be non-negative", "schemaVersion", fmt.Sprint(m.SchemaVersion))
	case len(m.Files) == 0:
		return facts, upgradeInvalid("manifest carries no payload files")
	}
	seen := map[string]bool{}
	for _, f := range m.Files {
		if !validReleaseName(f.Name) || seen[f.Name] {
			return facts, upgradeInvalid("manifest file name is not a safe unique member name", "name", f.Name)
		}
		seen[f.Name] = true
	}
	// 签名门:ed25519 over manifest 原文字节(真密钥真签名;验不过=
	// 来源不可证,拒绝,不猜)。
	sig, err := os.ReadFile(filepath.Join(pkgDir, upgradeSignatureName))
	if err != nil {
		return facts, upgradeInvalid("manifest.sig is not readable", "cause", err.Error())
	}
	if len(sig) != ed25519.SignatureSize {
		return facts, upgradeInvalid("manifest.sig is not an ed25519 signature",
			"bytes", fmt.Sprint(len(sig)), "want", fmt.Sprint(ed25519.SignatureSize))
	}
	pubRaw, err := loadHexKeyFile(pubkeyPath, ed25519.PublicKeySize)
	if err != nil {
		return facts, err
	}
	if !ed25519.Verify(ed25519.PublicKey(pubRaw), raw, sig) {
		return facts, upgradeInvalid("package signature does not verify against the release public key",
			"pubkey", configarchive.ShortDigest(hex.EncodeToString(pubRaw)))
	}
	// 完整性门:逐 payload 常规文件(Lstat 拒 symlink——签名名指向目录
	// 外是逃逸通道)+ size + sha256(流式,不整体物化)。
	for _, f := range m.Files {
		p := filepath.Join(pkgDir, f.Name)
		st, err := os.Lstat(p)
		if err != nil {
			return facts, upgradeInvalid("payload member is missing", "name", f.Name)
		}
		if !st.Mode().IsRegular() {
			return facts, upgradeInvalid("payload member is not a regular file", "name", f.Name)
		}
		if st.Size() != f.Size {
			return facts, upgradeInvalid("payload member size does not match the manifest",
				"name", f.Name, "want", fmt.Sprint(f.Size), "got", fmt.Sprint(st.Size()))
		}
		digest, _, err := sha256File(p)
		if err != nil {
			return facts, err
		}
		if digest != f.SHA256 {
			return facts, upgradeInvalid("payload member digest does not match the manifest",
				"name", f.Name, "want", configarchive.ShortDigest(f.SHA256), "got", configarchive.ShortDigest(digest))
		}
	}
	return UpgradeFacts{
		Version:        m.Version,
		SchemaVersion:  m.SchemaVersion,
		CreatedAt:      m.CreatedAt,
		Files:          m.Files,
		ManifestDigest: configarchive.ManifestDigest(raw),
	}, nil
}

// ---- 预览(dry-run,零写入) ----------------------------------------------

// UpgradeLayoutFacts 是 A/B 布局的一份只读盘点事实。
type UpgradeLayoutFacts struct {
	Root           string `json:"root"`
	RootPresent    bool   `json:"rootPresent"`
	ReleasesAbsent bool   `json:"releasesAbsent"`
	// PointerVersion 是指针当前指向的版本(可读时);PointerClass 是
	// current | absent | invalid 的形状分类,Detail 如实带原因。
	PointerVersion string `json:"pointerVersion,omitempty"`
	PointerClass   string `json:"pointerClass"`
	PointerDetail  string `json:"pointerDetail,omitempty"`
}

// UpgradePreview 是 dry-run 预览:验包+布局盘点+库侧迁移范围+恢复点
// 可行性。零写入。
type UpgradePreview struct {
	Facts UpgradeFacts `json:"package"`
	// Layout 是 A/B 布局现状(未采纳=如实报告,apply 会拒绝)。
	Layout UpgradeLayoutFacts `json:"layout"`
	// ControlDB 是活控制库体检(分类/版本/化身;与 restore 预览同一把尺)。
	ControlDB DBStatus `json:"controlDb"`
	// SchemaGate:upgrade-migrates(包 schema 更新,新版本首启迁移)
	// | same-schema | downgrade-refused(包 schema 更旧——旧程序读新
	// schema 已被 §13 禁止,反向的数据降级同样拒绝)。
	SchemaGate string `json:"schemaGate"`
	// SideFilesPresent:活库带 -wal/-shm(业务进程未停净)——恢复点不可证,
	// apply 会拒绝。
	SideFilesPresent bool `json:"sideFilesPresent"`
	// RestoreMarkerPresent:数据目录带着中断 restore 的 commit marker
	// (先解决恢复,再升级)。
	RestoreMarkerPresent bool `json:"restoreMarkerPresent"`
	// UpgradeMarkerPresent:release 根带着未收口的升级 marker(重跑
	// apply 收敛,或显式回滚)。
	UpgradeMarkerPresent bool `json:"upgradeMarkerPresent"`
	// AlreadyCurrent:指针已在目标版本(幂等重跑世界)。
	AlreadyCurrent bool     `json:"alreadyCurrent"`
	Warnings       []string `json:"warnings,omitempty"`
	Anchor         string   `json:"anchor"`
	PayloadNames   []string `json:"payloadNames"`
}

// PreviewUpgrade 做升级 dry-run:全部只读。
func PreviewUpgrade(ctx context.Context, root, dataDir, pkgDir, pubkeyPath string) (UpgradePreview, error) {
	facts, err := VerifyUpgradePackage(pkgDir, pubkeyPath)
	if err != nil {
		return UpgradePreview{}, err
	}
	preview := UpgradePreview{
		Facts:        facts,
		Anchor:       facts.ManifestDigest,
		SchemaGate:   "same-schema",
		PayloadNames: UpgradePayloadNames,
	}

	// 布局盘点(只读;缺席/形状坏=如实事实,不是预览错误)。
	preview.Layout.Root = root
	if info, err := os.Stat(root); err == nil && info.IsDir() {
		preview.Layout.RootPresent = true
		if _, err := os.Stat(filepath.Join(root, upgradeReleasesDirName)); os.IsNotExist(err) {
			preview.Layout.ReleasesAbsent = true
		}
	}
	version, err := currentRelease(UpgradeLayout{Root: root})
	switch {
	case err == nil:
		preview.Layout.PointerVersion = version
		preview.Layout.PointerClass = "current"
		preview.AlreadyCurrent = version == facts.Version
	case errs.Is(err, errs.CodeNotFound):
		preview.Layout.PointerClass = "absent"
		preview.Layout.PointerDetail = "no current pointer"
	default:
		preview.Layout.PointerClass = "invalid"
		preview.Layout.PointerDetail = err.Error()
	}

	// 库侧盘点(只读)。
	preview.ControlDB = classifyControlDB(ctx, dbPath(dataDir))
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Lstat(dbPath(dataDir) + suffix); err == nil {
			preview.SideFilesPresent = true
		}
	}
	if marker, err := LoadCommitMarker(dataDir); err != nil {
		preview.Warnings = append(preview.Warnings, "restore commit marker unreadable: "+err.Error())
	} else {
		preview.RestoreMarkerPresent = marker != nil
	}
	if marker, err := loadUpgradeMarker(root); err != nil {
		preview.Warnings = append(preview.Warnings, "upgrade marker unreadable: "+err.Error())
	} else {
		preview.UpgradeMarkerPresent = marker != nil
	}

	// 迁移范围与警告(执行闸在 apply;预览如实投影)。
	switch {
	case facts.SchemaVersion < preview.ControlDB.SchemaVersion:
		preview.SchemaGate = "downgrade-refused"
		preview.Warnings = append(preview.Warnings,
			fmt.Sprintf("package targets schema v%d older than the live schema v%d; downgrade is refused",
				facts.SchemaVersion, preview.ControlDB.SchemaVersion))
	case facts.SchemaVersion > preview.ControlDB.SchemaVersion:
		preview.SchemaGate = "upgrade-migrates"
	}
	if preview.SideFilesPresent {
		preview.Warnings = append(preview.Warnings,
			"control database side file present; the business processes do not appear to be stopped cleanly — the restore point cannot be proven until it is")
	}
	if preview.RestoreMarkerPresent {
		preview.Warnings = append(preview.Warnings,
			"a restore commit marker is present; finish or resolve the interrupted restore before upgrading")
	}
	if preview.Layout.PointerClass != "current" {
		preview.Warnings = append(preview.Warnings,
			"A/B layout has no usable current pointer; adopt the versioned layout (installer leg) before upgrading")
	}
	return preview, nil
}

// ---- 执行(apply)与回滚 --------------------------------------------------

// UpgradeOptions 是一次自升级的输入。
type UpgradeOptions struct {
	// Root 是 A/B 版本根(含 releases/ 与 current 指针)。
	Root string
	// DataDir 是数据目录(恢复点落在 <dataDir>/recovery/upgrade-*/)。
	DataDir string
	// PkgDir / PubKeyPath 是离线升级包与发布公钥。
	PkgDir     string
	PubKeyPath string
	// Anchor 是 preview 交付的决策锚(manifest digest;预览后换包=
	// typed 409;空=SCHEMA_INVALID)。
	Anchor string
	// Confirm 是操作员确认门(false=typed 428,零变更)。
	Confirm bool
	// Health 是切换后的健康检查端口(装配注入;nil=typed 拒绝,无
	// fail-open 默认——§13 流式里 health check 不可跳过)。不过=自动
	// 回滚(先库后指针)。
	Health func(ctx context.Context) error
}

// UpgradeReceipt 是一次升级的事实回执(失败时如实携带已落事实)。
type UpgradeReceipt struct {
	TargetVersion        string   `json:"targetVersion"`
	PreviousVersion      string   `json:"previousVersion,omitempty"`
	ManifestDigest       string   `json:"manifestDigest"`
	RestorePointPath     string   `json:"restorePointPath,omitempty"`
	RestorePointDigest   string   `json:"restorePointDigest,omitempty"`
	PreUpgradeSchema     int64    `json:"preUpgradeSchema,omitempty"`
	Switched             bool     `json:"switched"`
	HealthChecked        bool     `json:"healthChecked"`
	RolledBack           bool     `json:"rolledBack"`
	RecoveredInterrupted bool     `json:"recoveredInterrupted"`
	AlreadyCurrent       bool     `json:"alreadyCurrent"`
	Notes                []string `json:"notes,omitempty"`
}

// ApplyUpgrade 执行自升级。任何 typed 拒绝发生时零变更(确认门/锚/
// 验包/布局/库门全过之前);恢复点拷贝之后的一切失败,回执如实携带已落
// 事实与恢复点路径;health 不过=自动回滚后 typed UPGRADE_FAILED;观察
// 不过=typed OPERATION_UNCERTAIN,marker 留场,重跑收敛(三窗口)。
func ApplyUpgrade(ctx context.Context, opts UpgradeOptions) (UpgradeReceipt, error) {
	receipt := UpgradeReceipt{}
	switch {
	case opts.Root == "" || opts.DataDir == "" || opts.PkgDir == "" || opts.PubKeyPath == "":
		return receipt, errs.E(errs.CodeSchemaInvalid,
			"recovery: root, data-dir, pkg and pubkey are required", "field", "root/dataDir/pkg/pubkey")
	case opts.Health == nil:
		return receipt, errs.E(errs.CodeInternal,
			"recovery: upgrade health check is required (装配注入,无 fail-open 默认)")
	}
	layout := UpgradeLayout{Root: opts.Root}

	// 数据目录门:存在 + 中断的 restore 先解决(替库与升级的恢复点对
	// 「活库状态」的解释冲突,不允许并存;reset/rollback 同一裁决)。
	if info, err := os.Stat(opts.DataDir); err != nil || !info.IsDir() {
		return receipt, errs.E(errs.CodeNotFound, "recovery: data directory does not exist", "path", opts.DataDir)
	}
	if marker, err := LoadCommitMarker(opts.DataDir); err != nil {
		return receipt, err
	} else if marker != nil {
		return receipt, recoveryRequired(
			"a restore commit marker is present; finish or resolve the interrupted restore before upgrading",
			"action", "upgrade")
	}
	// 确认门(428)与决策锚(空=SCHEMA_INVALID)。
	if !opts.Confirm {
		return receipt, errs.E(errs.CodePreconditionRequired,
			"upgrade switches the running release and requires explicit confirmation",
			"action", "upgrade", "confirm", "required")
	}
	if opts.Anchor == "" {
		return receipt, errs.E(errs.CodeSchemaInvalid,
			"upgrade requires the previewed manifest digest as the decision anchor", "field", "anchor")
	}
	// 验包(真签名真哈希)与锚复核。
	facts, err := VerifyUpgradePackage(opts.PkgDir, opts.PubKeyPath)
	if err != nil {
		return receipt, err
	}
	if opts.Anchor != facts.ManifestDigest {
		return receipt, errs.E(errs.CodeVersionConflict,
			"upgrade package changed since the preview was approved; re-preview required",
			"approved", configarchive.ShortDigest(opts.Anchor), "present", configarchive.ShortDigest(facts.ManifestDigest))
	}
	receipt.TargetVersion = facts.Version
	receipt.ManifestDigest = facts.ManifestDigest
	// 发布完整性:四程序一个不能少(缺任一,切完即坏;按组合拒绝,
	// 原则 7)。
	if err := requirePayloadSet(facts); err != nil {
		return receipt, err
	}

	// 布局门:A/B 布局必须已被采纳(指针可读;releases/ 在)。
	previous, err := currentRelease(layout)
	if err != nil {
		return receipt, err
	}
	receipt.PreviousVersion = previous
	if _, err := os.Stat(layout.releasesDir()); err != nil {
		return receipt, fmt.Errorf("recovery: stat releases dir: %w", err)
	}

	// 无 marker:全新升级或幂等重跑(指针已在目标=已提交,零写入)。
	marker, err := loadUpgradeMarker(opts.Root)
	if err != nil {
		return receipt, err
	}
	if marker == nil {
		if previous == facts.Version {
			receipt.AlreadyCurrent = true
			receipt.Notes = append(receipt.Notes,
				"the current pointer already names the target version; nothing to do (already committed)")
			return receipt, nil
		}
		return applyFresh(ctx, opts, layout, facts, previous, receipt)
	}
	// marker 在场。phase 决定对账语义:
	//
	//	switched:中断升级在收敛——包必须与在场 marker 同一份(manifest
	//	  digest 对账;换包=typed 409),否则收敛无锚。
	//	committed:上一轮已提交,marker 是常驻回滚锚。指针必须在它的
	//	  target(否则指针不明,拒绝);同版本同包=幂等重跑(零写入);
	//	  更新的包=序列升级取回上一轮(旧 target 就是本轮 previous,
	//	  旧 marker 被新 marker 取代——committed 锚不拦后继升级)。
	if marker.Phase == upgradePhaseSwitched {
		if marker.ManifestDigest != facts.ManifestDigest {
			return receipt, errs.E(errs.CodeVersionConflict,
				"the upgrade in progress was started with a different package; finish or roll it back first",
				"marker", configarchive.ShortDigest(marker.ManifestDigest),
				"present", configarchive.ShortDigest(facts.ManifestDigest))
		}
		return resumeUpgrade(ctx, opts, layout, facts, marker, receipt)
	}
	switch {
	case previous != marker.TargetVersion:
		return receipt, recoveryRequired(
			"the committed upgrade marker does not match the current pointer; refusing to choose automatically",
			"pointer", previous, "markerTarget", marker.TargetVersion)
	case facts.Version == marker.TargetVersion:
		if marker.ManifestDigest != facts.ManifestDigest {
			return receipt, errs.E(errs.CodeVersionConflict,
				"this version is already committed from a different package; roll back or re-rollback first",
				"marker", configarchive.ShortDigest(marker.ManifestDigest),
				"present", configarchive.ShortDigest(facts.ManifestDigest))
		}
		// 幂等重跑:升级已提交;marker 是常驻回滚锚,保留,零写入。
		receipt.AlreadyCurrent = true
		receipt.PreviousVersion = marker.PreviousVersion
		receipt.RestorePointPath = marker.RestorePointPath
		receipt.RestorePointDigest = marker.RestorePointDigest
		receipt.PreUpgradeSchema = marker.PreUpgradeSchema
		receipt.Notes = append(receipt.Notes,
			"this upgrade is already committed; the marker and restore point remain as the rollback anchor")
		return receipt, nil
	default:
		// 序列升级:committed 锚让位给新的一轮;新恢复点取自当前(可能
		// 已被上一轮迁移过的)世界,回滚语义随之(滚回上一轮的提交世界)。
		return applyFresh(ctx, opts, layout, facts, previous, receipt)
	}
}

// requirePayloadSet 钉发布完整性:manifest 必须覆盖四程序(apply 门;
// verify 只为清单作保,清单本身可以合法地少——构建门已钉三件套,这里
// 防的是异源签名包)。
func requirePayloadSet(facts UpgradeFacts) error {
	have := map[string]bool{}
	for _, f := range facts.Files {
		have[f.Name] = true
	}
	var missing []string
	for _, name := range UpgradePayloadNames {
		if !have[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return errs.E(CodeUpgradePackageInvalid,
			"recovery: the signed package does not carry the full release payload",
			"missing", strings.Join(missing, ","))
	}
	return nil
}

// applyFresh 是全新升级(含序列升级取代 committed marker 的世界;确认门
// 之后的首个写动作在 releases 区,数据目录的首个写动作是恢复点):
//
//	库门(类/完整性/外键/side file/降级)→ staging(逐文件复验/补拷;
//	包内容的全部拒绝在此收口,恢复点之前)→ 恢复点(拷贝→回读 digest
//	→开库读 nas_meta 对照)→ marker 先落盘 → 指针单次 rename → 写后
//	必观察 → health → marker 改写 committed。
func applyFresh(ctx context.Context, opts UpgradeOptions, layout UpgradeLayout,
	facts UpgradeFacts, previous string, receipt UpgradeReceipt) (UpgradeReceipt, error) {

	status, err := gateLiveDBForUpgrade(ctx, opts.DataDir, 0)
	if err != nil {
		return receipt, err
	}
	if facts.SchemaVersion < status.SchemaVersion {
		return receipt, errs.E(errs.CodeUnsupported,
			"upgrade package targets an older schema than the live database; downgrade unsupported",
			"package", fmt.Sprint(facts.SchemaVersion), "live", fmt.Sprint(status.SchemaVersion))
	}
	receipt.PreUpgradeSchema = status.SchemaVersion

	// staging(下载后窗口的重跑入口:残缺/自产残渣在此幂等修复;包
	// 内容的拒绝先于一切数据目录写入)。
	if err := stageReleaseDir(layout, facts, opts.PkgDir); err != nil {
		return receipt, err
	}

	// 恢复点(迁移前的 backup 恢复点,§13/C14;此时新版本从未碰过库,
	// 活库就是迁移前世界)。
	rp, err := takeRestorePoint(ctx, opts.DataDir, status)
	if err != nil {
		return receipt, err
	}
	receipt.RestorePointPath = rp.Path
	receipt.RestorePointDigest = rp.Digest

	// marker 先于 rename 落盘(与指针同住 root,崩溃后同盘可读)。
	marker := UpgradeMarker{
		SchemaVersion:         upgradeMarkerSchemaVersion,
		Phase:                 upgradePhaseSwitched,
		TargetVersion:         facts.Version,
		PreviousVersion:       previous,
		ManifestDigest:        facts.ManifestDigest,
		RestorePointPath:      rp.Path,
		RestorePointDigest:    rp.Digest,
		RestorePointBytes:     rp.Bytes,
		PreUpgradeSchema:      status.SchemaVersion,
		PreUpgradeIncarnation: status.Incarnation,
		CreatedAt:             jsonx.FormatTime(time.Now()),
	}
	if err := writeUpgradeMarker(opts.Root, marker); err != nil {
		return receipt, err
	}

	// 切换(单次 rename)+ 写后必观察。
	if err := switchPointer(layout, facts.Version); err != nil {
		return receipt, err
	}
	if err := observePointer(layout, facts.Version); err != nil {
		return receipt, err
	}
	receipt.Switched = true
	return finishWithHealth(ctx, opts, layout, marker, receipt)
}

// resumeUpgrade 是 marker 在场的收敛路径(W2/W3;apply 重跑的入口)。
// 指针分类决定窗口:target=W3(切换已做,补 health/提交);previous=W2
// (rename 未做,复核恢复点与 staging 后补切换);两者皆非=typed 拒绝
// (指针不明禁止自动二选一)。
func resumeUpgrade(ctx context.Context, opts UpgradeOptions, layout UpgradeLayout,
	facts UpgradeFacts, marker *UpgradeMarker, receipt UpgradeReceipt) (UpgradeReceipt, error) {

	receipt.PreviousVersion = marker.PreviousVersion
	receipt.RestorePointPath = marker.RestorePointPath
	receipt.RestorePointDigest = marker.RestorePointDigest
	receipt.PreUpgradeSchema = marker.PreUpgradeSchema

	pointerNow, err := currentRelease(layout)
	if err != nil {
		return receipt, err
	}
	switch pointerNow {
	case marker.TargetVersion:
		// W3:切换已做。staging 复验(哈希)后补 health/提交。Switched
		// 如实保持 false:本轮没有 rename,指针是上一轮切的。
		if err := stageReleaseDir(layout, facts, opts.PkgDir); err != nil {
			return receipt, err
		}
		receipt.RecoveredInterrupted = true
		receipt.Notes = append(receipt.Notes,
			"resumed an interrupted upgrade: the pointer was already switched; re-running the health check")
		return finishWithHealth(ctx, opts, layout, *marker, receipt)

	case marker.PreviousVersion:
		// W2:marker 已写、rename 未做。staging 复验/修复先行(包内容
		// 的拒绝先于一切数据目录写入);恢复点复核:库还是迁移前世界
		// (schema 同、digest 同)则复用;digest 变而 schema 未变=预升级
		// 窗口内的合法写入,重取恢复点并改写 marker;schema 变了=新
		// 版本曾被手动拉起迁移过库——恢复点语义已不可自证,typed 拒绝。
		if err := stageReleaseDir(layout, facts, opts.PkgDir); err != nil {
			return receipt, err
		}
		if _, err := gateLiveDBForUpgrade(ctx, opts.DataDir, marker.PreUpgradeSchema); err != nil {
			return receipt, err
		}
		liveDigest, _, derr := sha256File(dbPath(opts.DataDir))
		if derr != nil {
			return receipt, fmt.Errorf("recovery: digest live database: %w", derr)
		}
		rpDigest := marker.RestorePointDigest
		rpPath := marker.RestorePointPath
		if liveDigest != marker.RestorePointDigest {
			status := classifyControlDB(ctx, dbPath(opts.DataDir))
			rp, err := takeRestorePoint(ctx, opts.DataDir, status)
			if err != nil {
				return receipt, err
			}
			rpPath, rpDigest = rp.Path, rp.Digest
			marker.RestorePointPath, marker.RestorePointDigest, marker.RestorePointBytes =
				rp.Path, rp.Digest, rp.Bytes
			if err := writeUpgradeMarker(opts.Root, *marker); err != nil {
				return receipt, err
			}
			receipt.Notes = append(receipt.Notes,
				"the control database changed after the marker was written (pre-switch window); a fresh restore point was taken")
		}
		receipt.RestorePointPath = rpPath
		receipt.RestorePointDigest = rpDigest
		if err := switchPointer(layout, facts.Version); err != nil {
			return receipt, err
		}
		if err := observePointer(layout, facts.Version); err != nil {
			return receipt, err
		}
		receipt.Switched = true
		receipt.RecoveredInterrupted = true
		receipt.Notes = append(receipt.Notes,
			"resumed an interrupted upgrade: the marker was written but the switch had not happened")
		return finishWithHealth(ctx, opts, layout, *marker, receipt)
	default:
		return receipt, recoveryRequired(
			"the current pointer is on neither the previous nor the target release; refusing to choose between them automatically",
			"pointer", pointerNow,
			"previous", marker.PreviousVersion, "target", marker.TargetVersion)
	}
}

// finishWithHealth 跑 health check 并收口:过=marker 改写 committed
// (提交;marker 与恢复点保留为常驻回滚锚,直到回滚消费或下一轮升级
// 取代);不过=自动回滚(先库后指针,独立于新版本可用性)并消费 marker
// (生命周期收口)后 typed UPGRADE_FAILED;回滚自身不完整=UNCERTAIN
// (两件未决事实如实上抛,绝不折成伪终态)。
func finishWithHealth(ctx context.Context, opts UpgradeOptions, layout UpgradeLayout,
	marker UpgradeMarker, receipt UpgradeReceipt) (UpgradeReceipt, error) {

	if err := opts.Health(ctx); err != nil {
		rerr := rollbackFromMarker(ctx, layout, opts.DataDir, marker)
		if rerr != nil {
			return receipt, errs.E(errs.CodeOperationUncertain,
				"upgrade health check failed and the automatic rollback did not complete",
				"healthCause", err.Error(), "rollbackCause", rerr.Error(),
				"marker", upgradeMarkerPath(layout.Root))
		}
		// 回滚已完整:世界回到 previous + 迁移前库。消费 marker 收口
		// (与显式回滚同一收尾)。
		if cerr := consumeUpgradeMarker(layout.Root); cerr != nil {
			return receipt, errs.E(errs.CodeOperationUncertain,
				"upgrade rolled back but the marker could not be consumed",
				"cause", cerr.Error(), "marker", upgradeMarkerPath(layout.Root))
		}
		receipt.RolledBack = true
		return receipt, errs.E(CodeUpgradeFailed,
			"upgrade health check failed; rolled back to the previous release",
			"cause", err.Error(), "previousVersion", marker.PreviousVersion)
	}
	receipt.HealthChecked = true
	marker.Phase = upgradePhaseCommitted
	if err := writeUpgradeMarker(layout.Root, marker); err != nil {
		return receipt, err
	}
	receipt.Notes = append(receipt.Notes,
		"committed: the marker and restore point remain as the rollback anchor until a rollback consumes them or the next upgrade supersedes them")
	return receipt, nil
}

// gateLiveDBForUpgrade 是执行前的库门(读-only):nas_meta 的版本行可读
// (current/older/newer 三类皆可——本面消费的证据全部取自活库文件自身:
// 恢复点是字节拷贝、完整性/外键是 PRAGMA、回滚观察对照 marker 记录的
// 事实,没有一处依赖本二进制的 migrations 知识;schema-newer 只拦业务进程
// 的开库面,不拦文件手术面);absent/no-schema/bootstrap-interrupted/
// unreadable 各自 typed 拒绝——形状/归属/可知性不可证的世界不升级。
// side file 缺席(业务进程停净,恢复点才可证);wantSchema>0 时另钉 schema
// 未变(W2 重取恢复点的前提)。manifest schema 降级门在调用方(需要
// status.SchemaVersion 与包 schema 对比)。
func gateLiveDBForUpgrade(ctx context.Context, dataDir string, wantSchema int64) (DBStatus, error) {
	status := classifyControlDB(ctx, dbPath(dataDir))
	switch status.Class {
	case DBClassCurrent, DBClassOlder, DBClassNewer:
		// 可保护的库:版本行可读(newer=本二进制不识其 schema,但本面
		// 的证据链不依赖它)。
	case DBClassAbsent:
		return status, recoveryRequired(
			"no control database is present; complete first-install before upgrading",
			"class", string(DBClassAbsent))
	case DBClassNoSchema:
		return status, recoveryRequired(
			"the file at the control database path carries no nas_meta schema (foreign or external file); ownership cannot be proven — refusing to upgrade",
			"class", string(DBClassNoSchema))
	case DBClassBootstrapInterrupted:
		return status, recoveryRequired(
			"the control database records an interrupted bootstrap; recovery is a human decision before any upgrade",
			"class", string(DBClassBootstrapInterrupted))
	case DBClassUnreadable:
		return status, recoveryRequired(
			"the control database cannot be opened; refusing to upgrade an unreadable world",
			"class", string(DBClassUnreadable), "detail", status.Detail)
	default:
		return status, recoveryRequired("unknown control database class", "class", string(status.Class))
	}
	if wantSchema > 0 && status.SchemaVersion != wantSchema {
		return status, recoveryRequired(
			"the control database schema changed since the restore point was taken; the pre-upgrade world can no longer be re-derived",
			"restorePoint", fmt.Sprint(wantSchema), "live", fmt.Sprint(status.SchemaVersion))
	}
	// side file 在场=疑似未停净的业务进程:恢复点只能证「主文件自洽」,
	// 证不了「没在写」。拒绝而不是警告(与 reset 的预览警告不同:这里
	// 即将拿它当恢复点)。
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Lstat(dbPath(dataDir) + suffix); err == nil {
			return status, recoveryRequired(
				"control database side file present; the business processes do not appear to have shut down cleanly — stop the services cleanly before upgrading",
				"side", suffix)
		} else if !os.IsNotExist(err) {
			return status, fmt.Errorf("recovery: stat side file: %w", err)
		}
	}
	// 显式完整性/外键(类 current 的分类器已带结论;older 类分类器未跑
	// ——这里统一跑,恢复点保护的世界必须先证干净)。
	q, err := sqlite.OpenReadOnlyFile(dbPath(dataDir))
	if err != nil {
		return status, recoveryRequired(
			"the control database cannot be opened read-only; refusing to upgrade",
			"cause", err.Error())
	}
	defer func() { _ = q.Close() }()
	if v, err := integrityViolations(ctx, q); err != nil {
		return status, recoveryRequired("integrity_check error", "cause", err.Error())
	} else if len(v) > 0 {
		return status, recoveryRequired(
			"the control database fails integrity_check; resolve it before upgrading",
			"violations", configarchive.BoundedLines(v))
	}
	if v, err := foreignKeyViolations(ctx, q); err != nil {
		return status, recoveryRequired("foreign_key_check error", "cause", err.Error())
	} else if len(v) > 0 {
		return status, recoveryRequired(
			"the control database fails foreign_key_check; resolve it before upgrading",
			"violations", configarchive.BoundedLines(v))
	}
	return status, nil
}

// restorePointFacts 是一份已落盘恢复点的事实。
type restorePointFacts struct {
	Path   string
	Digest string
	Bytes  int64
}

// takeRestorePoint 是迁移前的 backup 恢复点(§13「迁移前保存匹配的数据
// 库/配置恢复点」)。离线前提(业务进程停净、side file 已被库门拒绝)下
// 活库主文件不是「正在写入的主库」——§13 禁的是复制在写库;停净世界
// 的拷贝先过完整性门(gateLiveDBForUpgrade),拷贝后写后必观察:回读
// digest/size 与源一致、开库读 nas_meta 与活库同 schema 同化身、
// integrity/FK 干净。任何一条不过=typed UNCERTAIN(拷贝结局未证明),
// 残件留场可指认。
func takeRestorePoint(ctx context.Context, dataDir string, status DBStatus) (restorePointFacts, error) {
	facts := restorePointFacts{}
	live := dbPath(dataDir)
	srcDigest, srcBytes, err := sha256File(live)
	if err != nil {
		return facts, fmt.Errorf("recovery: digest live database: %w", err)
	}
	recoveryDir := filepath.Join(dataDir, RecoveryDirName)
	if err := os.MkdirAll(recoveryDir, 0o700); err != nil {
		return facts, fmt.Errorf("recovery: create recovery dir: %w", err)
	}
	dir, err := os.MkdirTemp(recoveryDir, "upgrade-*")
	if err != nil {
		return facts, fmt.Errorf("recovery: create restore point dir: %w", err)
	}
	snapshot := filepath.Join(dir, snapshotMemberName)
	if err := copyFileSync(live, snapshot, 0o600); err != nil {
		return facts, err
	}
	dstDigest, dstBytes, err := sha256File(snapshot)
	if err != nil {
		return facts, err
	}
	if dstDigest != srcDigest || dstBytes != srcBytes {
		return facts, errs.E(errs.CodeOperationUncertain,
			"restore point copy does not read back as the live database; the copy is unproven",
			"want", configarchive.ShortDigest(srcDigest), "got", configarchive.ShortDigest(dstDigest),
			"path", snapshot)
	}
	// 开库对照:恢复点必须自己证明自己是迁移前世界(同 schema 同化身,
	// 完整性/外键干净)。query-only 打开的 side 残留随 promote 前的
	// 防御清理走(promoteCandidate 同款)。
	q, err := sqlite.OpenReadOnlyFile(snapshot)
	if err != nil {
		return facts, errs.E(errs.CodeOperationUncertain,
			"restore point does not open as the pre-upgrade control database",
			"cause", err.Error(), "path", snapshot)
	}
	defer func() { _ = q.Close() }()
	meta, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetNasMetaFacts(ctx)
	if err != nil {
		return facts, errs.E(errs.CodeOperationUncertain,
			"restore point carries no readable nas_meta",
			"cause", err.Error(), "path", snapshot)
	}
	schema, incarnation := meta.SchemaVersion, meta.DbIncarnation
	if schema != status.SchemaVersion || incarnation != status.Incarnation {
		return facts, errs.E(errs.CodeOperationUncertain,
			"restore point does not read back as the live world",
			"schema", fmt.Sprint(schema), "wantSchema", fmt.Sprint(status.SchemaVersion),
			"path", snapshot)
	}
	if v, err := integrityViolations(ctx, q); err != nil || len(v) > 0 {
		detail := "integrity_check failed"
		if err != nil {
			detail = "integrity_check error: " + err.Error()
		} else {
			detail = "integrity_check: " + configarchive.BoundedLines(v)
		}
		return facts, errs.E(errs.CodeOperationUncertain,
			"restore point fails verification", "cause", detail, "path", snapshot)
	}
	if v, err := foreignKeyViolations(ctx, q); err != nil || len(v) > 0 {
		detail := "foreign_key_check failed"
		if err != nil {
			detail = "foreign_key_check error: " + err.Error()
		} else {
			detail = "foreign_key_check: " + configarchive.BoundedLines(v)
		}
		return facts, errs.E(errs.CodeOperationUncertain,
			"restore point fails verification", "cause", detail, "path", snapshot)
	}
	// 属主对齐(naslo-wyb):恢复点与其宿主恢复面目录按数据目录属主
	// 落盘——root 操作员形状下零对齐会把 root:root 0600 恢复点留给
	// 后继回滚的晋升路径(contentd 开不开库的源头)。此处一切改名未发生,
	// 失败=确定性拒绝,活库原样。
	for _, p := range []string{recoveryDir, dir, snapshot} {
		if err := alignOwnership(p, dataDir); err != nil {
			return facts, err
		}
	}
	return restorePointFacts{Path: snapshot, Digest: dstDigest, Bytes: dstBytes}, nil
}

// stageReleaseDir 把包内 payload 布进 releases/<version>(W1 重跑的幂等
// 修复入口):清单内成员逐一 Lstat+size+sha256 复验,缺失/不符=从包补拷
// (拷完再哈希);本面自产 tmp 残渣(临时拷贝)清理;其余外来内容=
// typed 拒绝(版本目录是程序区,外来内容是篡改信号,零容忍)。收口
// 目录 fsync。
func stageReleaseDir(l UpgradeLayout, facts UpgradeFacts, pkgDir string) error {
	rel := l.releaseDir(facts.Version)
	entries, err := os.ReadDir(rel)
	switch {
	case err == nil:
		for _, e := range entries {
			name := e.Name()
			if _, ok := manifestFile(facts, name); ok {
				continue // 清单成员在下方统一复验
			}
			// 本面自产残渣:copyFileSync 的 ".<base>.tmp-*" 临时件。
			if strings.HasPrefix(name, ".") && strings.Contains(name, ".tmp-") && e.IsDir() == false && e.Type().IsRegular() {
				if err := os.Remove(filepath.Join(rel, name)); err != nil {
					return fmt.Errorf("recovery: remove staging debris %s: %w", name, err)
				}
				continue
			}
			return errs.E(CodeUpgradePackageInvalid,
				"the staged release directory carries foreign content; refusing to reuse it",
				"dir", rel, "entry", name)
		}
	case os.IsNotExist(err):
		if err := os.MkdirAll(rel, 0o755); err != nil {
			return fmt.Errorf("recovery: create release dir: %w", err)
		}
	default:
		return fmt.Errorf("recovery: read release dir: %w", err)
	}
	for _, f := range facts.Files {
		dst := filepath.Join(rel, f.Name)
		if st, err := os.Lstat(dst); err == nil && st.Mode().IsRegular() && st.Size() == f.Size {
			if digest, _, derr := sha256File(dst); derr == nil && digest == f.SHA256 {
				continue // 已布好且哈希符合:复用
			}
		}
		src := filepath.Join(pkgDir, f.Name)
		if err := copyFileSync(src, dst, 0o755); err != nil {
			return err
		}
		digest, size, err := sha256File(dst)
		if err != nil {
			return err
		}
		if digest != f.SHA256 || size != f.Size {
			return errs.E(errs.CodeOperationUncertain,
				"staged payload does not read back as the verified package member",
				"name", f.Name, "want", configarchive.ShortDigest(f.SHA256), "got", configarchive.ShortDigest(digest))
		}
	}
	return syncDir(rel)
}

// manifestFile 返回清单里同名成员(在场判断用)。
func manifestFile(facts UpgradeFacts, name string) (PackageFile, bool) {
	for _, f := range facts.Files {
		if f.Name == name {
			return f, true
		}
	}
	return PackageFile{}, false
}

// RollbackOptions 是一次显式升级回滚的输入。
type UpgradeRollbackOptions struct {
	Root    string
	DataDir string
	Confirm bool
}

// UpgradeRollbackReceipt 是一次升级回滚的事实回执。
type UpgradeRollbackReceipt struct {
	RestoredVersion     string   `json:"restoredVersion"`
	RestorePointPath    string   `json:"restorePointPath"`
	RestorePointDigest  string   `json:"restorePointDigest"`
	DBIncarnation       string   `json:"dbIncarnation,omitempty"`
	SchemaVersion       int64    `json:"schemaVersion,omitempty"`
	AbortedBeforeSwitch bool     `json:"abortedBeforeSwitch,omitempty"`
	Notes               []string `json:"notes,omitempty"`
}

// RollbackUpgrade 是显式回滚(迁移失败恢复路径的操作员入口;apply 的
// health 失败自动走同一条 rollbackFromMarker)。顺序钉死:先回库(旧
// 程序绝不读不兼容的新 schema,§13)→ 再回指针(单次 rename)→ 观察
// → 消费 marker。回滚路径从不读/执行新 release 目录——新版本目录整个
// 删掉也不影响回滚(独立性钉测见 upgrade_test)。
func RollbackUpgrade(ctx context.Context, opts UpgradeRollbackOptions) (UpgradeRollbackReceipt, error) {
	receipt := UpgradeRollbackReceipt{}
	if opts.Root == "" || opts.DataDir == "" {
		return receipt, errs.E(errs.CodeSchemaInvalid,
			"recovery: root and data-dir are required", "field", "root/dataDir")
	}
	if info, err := os.Stat(opts.DataDir); err != nil || !info.IsDir() {
		return receipt, errs.E(errs.CodeNotFound, "recovery: data directory does not exist", "path", opts.DataDir)
	}
	if !opts.Confirm {
		return receipt, errs.E(errs.CodePreconditionRequired,
			"upgrade rollback replaces the control database and requires explicit confirmation",
			"action", "upgrade-rollback", "confirm", "required")
	}
	// 中断的 restore 先解决(与库置换的解释冲突;reset/rollback 同款)。
	if marker, err := LoadCommitMarker(opts.DataDir); err != nil {
		return receipt, err
	} else if marker != nil {
		return receipt, recoveryRequired(
			"a restore commit marker is present; finish or resolve the interrupted restore before rolling back the upgrade",
			"action", "upgrade-rollback")
	}
	layout := UpgradeLayout{Root: opts.Root}
	marker, err := loadUpgradeMarker(opts.Root)
	if err != nil {
		return receipt, err
	}
	if marker == nil {
		return receipt, errs.E(errs.CodeNotFound,
			"recovery: no upgrade is in progress (no marker at the release root)",
			"marker", upgradeMarkerPath(opts.Root))
	}
	receipt.RestorePointPath = marker.RestorePointPath
	receipt.RestorePointDigest = marker.RestorePointDigest

	pointerNow, err := currentRelease(layout)
	if err != nil {
		return receipt, err
	}
	switch pointerNow {
	case marker.TargetVersion:
		// 正常回滚(或迁移失败恢复):先库后指针。
		if err := rollbackFromMarker(ctx, layout, opts.DataDir, *marker); err != nil {
			return receipt, err
		}
	case marker.PreviousVersion:
		// 指针已回、marker 未消费(上次回滚死在收口前)或升级从未切换
		// (W2 世界被显式回滚=放弃升级)。库侧:digest==恢复点=已回/
		// 从未离开,直接收口;digest 不同=升级没切而库却被写过一个不
		// 同的世界——本面拒绝折算(不盲改,不盲弃),操作员先解决分歧。
		liveDigest, _, derr := sha256File(dbPath(opts.DataDir))
		if derr != nil {
			return receipt, fmt.Errorf("recovery: digest live database: %w", derr)
		}
		if liveDigest != marker.RestorePointDigest {
			return receipt, recoveryRequired(
				"the pointer is on the previous release but the control database does not match the restore point; refusing to rewrite it during an abort — resolve the divergence first",
				"live", configarchive.ShortDigest(liveDigest),
				"restorePoint", configarchive.ShortDigest(marker.RestorePointDigest))
		}
		if marker.Phase == upgradePhaseSwitched {
			receipt.AbortedBeforeSwitch = true
		}
		receipt.Notes = append(receipt.Notes,
			"the pointer is already on the previous release and the database matches the restore point; consuming the marker to close the upgrade out")
	default:
		return receipt, recoveryRequired(
			"the current pointer is on neither the previous nor the target release; refusing to choose between them automatically",
			"pointer", pointerNow,
			"previous", marker.PreviousVersion, "target", marker.TargetVersion)
	}

	// 收口前写后必观察:库必须读回迁移前世界;不过=UNCERTAIN,marker
	// 留场(绝不折成伪终态)。
	schema, incarnation, obs := observeDBWorld(ctx, opts.DataDir)
	if obs != nil {
		return receipt, errs.E(errs.CodeOperationUncertain,
			"the rolled-back control database failed observation",
			"cause", obs.Error(), "restorePoint", marker.RestorePointPath)
	}
	if schema != marker.PreUpgradeSchema || incarnation != marker.PreUpgradeIncarnation {
		return receipt, errs.E(errs.CodeOperationUncertain,
			"the rolled-back control database does not read back as the pre-upgrade world",
			"schema", fmt.Sprint(schema), "wantSchema", fmt.Sprint(marker.PreUpgradeSchema),
			"restorePoint", marker.RestorePointPath)
	}
	receipt.SchemaVersion = schema
	receipt.DBIncarnation = incarnation
	receipt.RestoredVersion = marker.PreviousVersion
	if err := consumeUpgradeMarker(opts.Root); err != nil {
		return receipt, err
	}
	return receipt, nil
}

// rollbackFromMarker 是回滚本体(apply 的自动回滚与显式回滚共用):
// 先库(恢复点证据门 → digest 三态 → 三件套置换 → fsync)后指针(单次
// rename;指针已在 previous=零动作)。恢复点证据门:在盘/size/digest
// 对得上账才允许它回写库;对不上=typed 拒绝(绝不拿坏恢复点毁活库)。
func rollbackFromMarker(ctx context.Context, layout UpgradeLayout, dataDir string, marker UpgradeMarker) error {
	live := dbPath(dataDir)
	liveDigest, _, err := sha256File(live)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		liveDigest = ""
	default:
		return fmt.Errorf("recovery: digest live database: %w", err)
	}
	if liveDigest != marker.RestorePointDigest {
		// 恢复点证据门(在盘/size/digest)。
		st, serr := os.Lstat(marker.RestorePointPath)
		if serr != nil {
			return recoveryRequired(
				"the recorded restore point is not present; refusing to roll back without it",
				"path", marker.RestorePointPath, "cause", serr.Error())
		}
		if st.Size() != marker.RestorePointBytes {
			return recoveryRequired(
				"the restore point does not match the recorded size; refusing to roll back with it",
				"path", marker.RestorePointPath, "bytes", fmt.Sprint(st.Size()),
				"want", fmt.Sprint(marker.RestorePointBytes))
		}
		digest, _, derr := sha256File(marker.RestorePointPath)
		if derr != nil {
			return fmt.Errorf("recovery: digest restore point: %w", derr)
		}
		if digest != marker.RestorePointDigest {
			return recoveryRequired(
				"the restore point does not match the recorded digest (corrupted or replaced); refusing to roll back with it",
				"path", marker.RestorePointPath,
				"want", configarchive.ShortDigest(marker.RestorePointDigest),
				"got", configarchive.ShortDigest(digest))
		}
		// 属主对齐(naslo-wyb):恢复点晋升前对齐数据目录属主——晋升
		// (改名)带着正确属主落活路径,contentd(数据目录属主)才开得开库。
		// 放在不可逆改名之前:失败=确定性拒绝,两界原样,重跑同一对齐点
		// 收敛(证据门已过,重复对齐=零动作)。
		if err := alignOwnership(marker.RestorePointPath, dataDir); err != nil {
			return err
		}
		// 三件套置换:活库主文件先改名(先改 wal 会孤儿化已提交帧),
		// side file 配对进弃置产物;恢复点旁的只读打开残渣防御清理
		// (promoteCandidate 同款);恢复点提升;目录 fsync。
		discard := live + upgradeDiscardSuffix
		if _, err := os.Lstat(live); err == nil {
			if err := os.Rename(live, discard); err != nil {
				return fmt.Errorf("recovery: keep pre-upgrade discard artifact: %w", err)
			}
			for _, suffix := range []string{"-wal", "-shm"} {
				if err := os.Rename(live+suffix, discard+suffix); err != nil && !os.IsNotExist(err) {
					return fmt.Errorf("recovery: discard %s: %w", suffix, err)
				}
			}
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("recovery: stat live database: %w", err)
		}
		for _, suffix := range []string{"-wal", "-shm"} {
			if err := os.Remove(live + suffix); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("recovery: remove stale %s: %w", suffix, err)
			}
			if err := os.Remove(marker.RestorePointPath + suffix); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("recovery: remove restore point %s: %w", suffix, err)
			}
		}
		if err := os.Rename(marker.RestorePointPath, live); err != nil {
			return fmt.Errorf("recovery: promote restore point: %w", err)
		}
		if err := syncDir(dataDir); err != nil {
			return err
		}
	}
	// 指针回 previous(单次 rename;已在=零动作)。只动指针,不读不执行
	// 新 release 目录——回滚独立于新版本可用性。
	if got, err := currentRelease(layout); err != nil {
		return err
	} else if got != marker.PreviousVersion {
		if err := switchPointer(layout, marker.PreviousVersion); err != nil {
			return err
		}
		if err := observePointer(layout, marker.PreviousVersion); err != nil {
			return err
		}
	}
	return nil
}

// observeDBWorld 是库世界的只读观察(schema/化身;观察失败以 error 表达)。
func observeDBWorld(ctx context.Context, dataDir string) (int64, string, error) {
	q, err := sqlite.OpenReadOnlyFile(dbPath(dataDir))
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = q.Close() }()
	meta, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetNasMetaFacts(ctx)
	if err != nil {
		return 0, "", err
	}
	schema, incarnation := meta.SchemaVersion, meta.DbIncarnation
	if v, err := integrityViolations(ctx, q); err != nil {
		return 0, "", err
	} else if len(v) > 0 {
		return 0, "", fmt.Errorf("integrity_check: %s", configarchive.BoundedLines(v))
	}
	if v, err := foreignKeyViolations(ctx, q); err != nil {
		return 0, "", err
	} else if len(v) > 0 {
		return 0, "", fmt.Errorf("foreign_key_check: %s", configarchive.BoundedLines(v))
	}
	return schema, incarnation, nil
}

// copyFileSync 是大文件的受限写入点:同目录临时件、重申 mode、流式拷贝
// (不整体物化)、fsync、原子改名、父目录 fsync(writeFileSync 的流式
// 兄弟;恢复点与 payload 拷贝共用)。
func copyFileSync(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("recovery: open %s: %w", filepath.Base(src), err)
	}
	defer func() { _ = in.Close() }()
	dir := filepath.Dir(dst)
	f, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".tmp-*")
	if err != nil {
		return fmt.Errorf("recovery: create temp for %s: %w", filepath.Base(dst), err)
	}
	tmp := f.Name()
	cleanup := func() { _ = f.Close(); _ = os.Remove(tmp) }
	if err := f.Chmod(mode); err != nil {
		cleanup()
		return fmt.Errorf("recovery: chmod %s: %w", filepath.Base(dst), err)
	}
	if _, err := io.Copy(f, in); err != nil {
		cleanup()
		return fmt.Errorf("recovery: copy %s: %w", filepath.Base(dst), err)
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("recovery: sync %s: %w", filepath.Base(dst), err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("recovery: close %s: %w", filepath.Base(dst), err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("recovery: promote %s: %w", filepath.Base(dst), err)
	}
	return syncDir(dir)
}
