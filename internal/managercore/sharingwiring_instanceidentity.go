package managercore

// sharingwiring_instanceidentity.go — 「首次落盘前的实例身份」的持久化
// (naslo-myw74;docs/architecture.md §3.2)。
//
// 缺陷:各协议面装配在受管文件不在场时直接 instance.MintUID()。首次落盘
// 之前的每次 manager 重启都会铸新 UID,而 backend_identity = hash(路径 ⊕
// UID) 随之变化,(provider, backend_identity) 查重永不命中 → 每次重启都
// 新增一行 provider_instances(协议页出现同名幽灵后端)。
//
// 不变量:同一部署、同一锚点上的实例跨重启恒为同一身份(同一 UID、同一
// backend_identity、同一登记行)。身份只在两种情况下换代:
//   - 受管文件在场且携带不同 managed UID(另一份受管内容,§3.2「同路径
//     重建携带不同 UID 强制重新登记」);
//   - 部署锚点本身变了(不同配置路径/状态目录/监听端点 = 不同的真实实例
//     承载面,指纹随之不同,必须换 UID 才能落新行——登记行 id 是主键)。
//
// 载体:<DataDir>/instances/<provider>-<anchor digest>.uid(0600,原子发
// 布)。标记记录 provider + 身份锚点 + UID,一锚点一份:同一锚点原样复用,
// 锚点变了命中另一份标记(没有则铸新)——锚点改走再改回仍复认原身份。受管
// 文件在场时以文件内的 managed UID 为准,并把该锚点的标记刷新成它——文件
// 是权威,标记只是「文件还没落盘时」的持久底账。
//
// 失败语义(fail-closed,纪律 5):标记存在但读不懂 / 写不下去 / 锚点或
// Provider 记录损坏 ⇒ 装配 typed 拒绝,绝不静默铸新——静默铸新正是本缺陷
// 的脏行来源。拒绝发生在任何登记写之前。

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/providers/instance"
)

// instanceIdentityDirName 是待落盘实例身份标记在 Manager 数据目录下的
// 子目录名(0600 的 <provider>-<anchor digest>.uid 都在这里)。
const instanceIdentityDirName = "instances"

// preLandingIdentity 是一份待落盘实例身份标记的正文(NAS 自有产物,严格
// 解码;未知字段 = 损坏,不是前向兼容点)。
type preLandingIdentity struct {
	Provider       string `json:"provider"`
	IdentityAnchor string `json:"identityAnchor"`
	UID            string `json:"uid"`
}

// instanceIdentityMarkerPath 定位某 Provider 在某个身份锚点上的标记文件。
// 文件名带锚点摘要:一个锚点一份标记,锚点换回来时仍能复认它原来的身份
// (端点/配置路径改走再改回,不会凭空多出一行旧登记;单文件方案会把后写
// 的锚点覆盖掉先前锚点的底账)。
func instanceIdentityMarkerPath(dataDir, provider, anchor string) string {
	sum := sha256.Sum256([]byte(anchor))
	name := provider + "-" + hex.EncodeToString(sum[:8]) + ".uid"
	return filepath.Join(dataDir, instanceIdentityDirName, name)
}

// instanceIdentityRequest 是一次「解析本部署的实例 UID」的输入。
type instanceIdentityRequest struct {
	// DataDir 是 Manager 数据目录(标记的落点)。
	DataDir string
	// Provider 是登记面类别词(标记文件名与标记正文的双重身份)。
	Provider string
	// ManagedPath 是受管文件(在场则其中的 managed 标记是权威身份事实)。
	ManagedPath string
	// IdentityAnchor 是指纹绑定的锚点(缺省 = ManagedPath;gerbera/s3
	// 网关的指纹绑定受控目录而不是 plan 文件)。锚点变化 = 另一部署。
	IdentityAnchor string
	// Scene 是装配错误词头(如 "nas-manager: smb assembly")。
	Scene string
	// Noun 是受管文件的称谓(如 "managed config" / "managed fragment" /
	// "managed plan"),用于拒绝词形。
	Noun string
	// PathField 是拒绝详情里路径字段名("path"/"configPath"/"planPath")。
	PathField string
	// ParseManagedUID 是 Provider 的 managed 标记解析(纯函数)。nil = 本
	// Provider 没有宿主受管文件(WebDAV 的 plan 常驻内存):身份只由登记
	// 行与待落盘标记承载。
	ParseManagedUID func(body string) (string, bool)
}

// resolveInstanceUID 解析本部署的稳定实例 UID:
//
//  1. 受管文件在场 → 读回其 managed UID(权威);在场却无标记 = typed
//     RESOURCE_VERSION_CONFLICT(§4.1:不能把首次观察到的内容默认为 Naslo
//     状态)。拿到 UID 后把标记刷新成它(文件缺席后重启仍可复用)。
//  2. 受管文件缺席(或本 Provider 无宿主受管文件)→ 读该锚点的标记
//     <DataDir>/instances/<provider>-<anchor digest>.uid;存在则复用(跨
//     重启同一身份),缺席则铸新身份(该锚点的首次装配)。
//  3. 标记也缺席 → 铸新 UID 并原子发布标记(先持久化,后登记)。
func resolveInstanceUID(req instanceIdentityRequest) (string, error) {
	anchor := req.IdentityAnchor
	if anchor == "" {
		anchor = req.ManagedPath
	}
	if req.PathField == "" {
		req.PathField = "path"
	}
	if req.ParseManagedUID == nil {
		return preLandingInstanceUID(req, anchor)
	}
	raw, err := os.ReadFile(req.ManagedPath)
	if err == nil {
		uid, ok := req.ParseManagedUID(string(raw))
		if !ok {
			return "", errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("%s: the %s %s exists without a NAS management marker; the on-disk content cannot be adopted as Naslo state — back it up and move it out of the managed path, then restart the manager", req.Scene, req.Noun, req.ManagedPath),
				req.PathField, req.ManagedPath)
		}
		if err := persistInstanceIdentity(req, anchor, uid); err != nil {
			return "", err
		}
		return uid, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("%s: read %s: %v", req.Scene, req.ManagedPath, err))
	}
	return preLandingInstanceUID(req, anchor)
}

// preLandingInstanceUID 读回(或铸造并持久化)受管文件尚未落盘时的实例
// 身份。标记存在但读不懂、记录与本次装配不符都是 typed 拒绝,绝不铸新。
func preLandingInstanceUID(req instanceIdentityRequest, anchor string) (string, error) {
	if req.DataDir == "" {
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("%s: the instance identity needs the manager data directory (the pre-landing identity marker lives under it)", req.Scene))
	}
	marker := instanceIdentityMarkerPath(req.DataDir, req.Provider, anchor)
	raw, err := os.ReadFile(marker)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		return mintAndPersistInstanceIdentity(req, anchor)
	default:
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("%s: the pre-landing instance identity marker %s cannot be read (%v); the assembly refuses closed instead of minting a fresh identity", req.Scene, marker, err))
	}
	var ident preLandingIdentity
	if derr := jsonx.DecodeStrict(raw, &ident); derr != nil {
		return "", errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("%s: the pre-landing instance identity marker %s does not parse as a managed identity (%v); an existing marker is never silently re-minted — restore its content or remove it deliberately (removal mints a new instance identity), then restart the manager", req.Scene, marker, derr),
			"path", marker)
	}
	if ident.Provider != req.Provider {
		return "", errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("%s: the pre-landing instance identity marker %s carries provider %q, want %q; the marker is NAS-owned and a mismatched body is structural damage, not a fresh start", req.Scene, marker, ident.Provider, req.Provider),
			"path", marker)
	}
	if verr := instance.ValidUID(ident.UID); verr != nil {
		return "", errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("%s: the pre-landing instance identity marker %s carries no minted instance id: %v", req.Scene, marker, verr),
			"path", marker)
	}
	if ident.IdentityAnchor != anchor {
		// 文件名带锚点摘要,正文锚点却对不上 = 手改/错拷贝,不是「换了
		// 部署」(换锚点会命中另一份标记)。按结构损坏拒绝,绝不铸新。
		return "", errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("%s: the pre-landing instance identity marker %s records anchor %q, want %q; an existing marker is never silently re-minted — restore its content or remove it deliberately (removal mints a new instance identity), then restart the manager", req.Scene, marker, ident.IdentityAnchor, anchor),
			"path", marker)
	}
	return ident.UID, nil
}

// mintAndPersistInstanceIdentity 铸一个 UID 并原子发布标记。持久化失败 =
// typed 拒绝(没有持久身份就不登记,否则下一次重启又铸新 → 正是本缺陷)。
func mintAndPersistInstanceIdentity(req instanceIdentityRequest, anchor string) (string, error) {
	uid := instance.MintUID()
	if err := persistInstanceIdentity(req, anchor, uid); err != nil {
		return "", err
	}
	return uid, nil
}

// persistInstanceIdentity 把 (provider, anchor, uid) 原子发布成 0600 标记。
// 内容与现有完全一致时不动盘(重启不产生无谓写)。
func persistInstanceIdentity(req instanceIdentityRequest, anchor, uid string) error {
	ident := preLandingIdentity{Provider: req.Provider, IdentityAnchor: anchor, UID: uid}
	if err := instance.ValidUID(uid); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("%s: refusing to persist an instance identity with a non-registry uid: %v", req.Scene, err))
	}
	raw, err := jsonx.CanonicalJSON(ident)
	if err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("%s: encode the pre-landing instance identity: %v", req.Scene, err))
	}
	marker := instanceIdentityMarkerPath(req.DataDir, req.Provider, anchor)
	if cur, rerr := os.ReadFile(marker); rerr == nil && string(cur) == string(raw) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("%s: create the instance identity directory %s: %v", req.Scene, filepath.Dir(marker), err))
	}
	if werr := writeFileAtomic0600(marker, raw); werr != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("%s: persist the pre-landing instance identity %s: %v; the assembly refuses to register an instance whose identity would not survive the next restart", req.Scene, marker, werr))
	}
	return nil
}

// writeFileAtomic0600 原子发布一个 0600 文件(同目录 temp → write → fsync
// → close → rename → fsync(dir);形状与 providers/native 的
// writeFileAtomic 逐字同构,跨包不互 import)。直写是 open(O_TRUNC)+write
// 两段 syscall,崩溃窗留下半截标记;标记半截 = 下次启动的 typed 拒绝。
func writeFileAtomic0600(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
