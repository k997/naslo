package nfs

// NFS 实例身份面(naslo-0u2h 登记;naslo-lim.2 指纹判据;docs/
// architecture.md §3.2)。形状照 smb instance.go 逐字裁剪——本包只出示证
// 据,不读登记状态(登记面 internal/providers/instance 只读消费)。
//
// §3.2:真实实例身份由具体 Provider 定义并验证连续性;端口、PID、配置
// 文件路径、服务名字符串只用于定位,不能单独证明身份;「原生部署的持久
// 实例标识及其控制配置/数据存储的对应关系」是合法的身份证据形态;无法
// 重验时拒绝管理写入。
//
// 本 Provider 定义的身份证据 = NAS 独占 exports 片段文件(Spec.
// FragmentPath——实例身份即片段身份,control.go Spec 注)与铸造实例 UID
// 的对应关系,并且实例 UID 进判据(lim.2:路径只用于定位):
//
//   - 指纹 = sha256(片段绝对路径 ⊕ 实例 UID)。同一部署跨重启同一身份;
//     同路径重建携带不同(或没有)UID 时不再是同一实例的证据,永不与旧
//     登记同键——被替换的旧登记经 instance.Retire 显式退场。
//   - UID 由登记面铸造(instance.MintUID),渲染器把它嵌进 managed header
//     (renderer.go 的 managedHeaderPrefix);出示时从标记读回。
//   - 锚不在场(片段缺失/不可读/宿主换了内容/标记不带 UID)时 typed 拒绝
//     出示证据——实例级管理写入因此拿不到证据而 fail-closed(§3.2),不
//     把换了内容的同名片段当成同一实例静默续管。
//
// 首落盘前片段不在场是合法空态(装配零宿主落笔,nfswiring.go):登记先
// 行(UID 铸进渲染标记),出示证据的责任从首次 Apply 落盘起生效。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// ProviderKind 是本 Provider 在实例登记面的类别词(instance.Spec.Provider)。
const ProviderKind = "nfs"

// fingerprintScheme 是指纹判据版本前缀:判据演进时换前缀、不重写旧值。
// v1 = 片段路径 ⊕ 实例 UID(登记面落地即 lim.2 判据,无 v1 时代只认路径
// 的旧登记)。
const fingerprintScheme = "nfs-cfg-v1"

// InstanceFingerprint 出示本实例的控制配置存储指纹:sha256(片段绝对路径
// ⊕ 实例 UID)。纯字符串规范化(Abs+Clean + SHA-256),不读文件系统——
// 存在性与锚(含标记里的 UID)是 AttestInstance 的出示责任。
func InstanceFingerprint(fragmentPath, instanceUID string) (string, error) {
	if err := fragmentPathArg(fragmentPath); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nfs instance fingerprint: %v", err), "path", fragmentPath)
	}
	if err := instance.ValidUID(instanceUID); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nfs instance fingerprint: %v", err), "uid", instanceUID)
	}
	abs, err := filepath.Abs(fragmentPath)
	if err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nfs instance fingerprint: path %q cannot be normalized: %v", fragmentPath, err),
			"path", fragmentPath)
	}
	sum := sha256.Sum256([]byte(abs + "\x00" + instanceUID))
	return fingerprintScheme + ":" + hex.EncodeToString(sum[:]), nil
}

// ManagedUID 从一份片段体解析 managed header 携带的实例 UID(纯函数)。
// ok=false 表示锚不在场或标记不带 UID(宿主篡改/外来内容/判据前代产物)
// ——调用方按出示不了证据处理,绝不猜测归属。
func ManagedUID(body string) (string, bool) {
	if !strings.HasPrefix(body, managedHeaderPrefix) {
		return "", false
	}
	rest := body[len(managedHeaderPrefix):]
	uid := rest
	if i := strings.IndexByte(rest, '\n'); i >= 0 {
		uid = rest[:i]
	}
	if instance.ValidUID(uid) != nil {
		return "", false
	}
	return uid, true
}

// AttestInstance 从真实片段文件出示新鲜身份证据(instance.Evidence)。
// 文件缺失/不可读/不可解析/首行失去 NAS 管理锚(managed header)或标记
// 不携带本登记面铸造的实例 UID 时 typed 拒绝、不出示证据——调用方不得
// 伪造证据,instance 闸对空证据按无法重验 fail-closed。
func AttestInstance(spec Spec) (instance.Evidence, error) {
	if err := fragmentPathArg(spec.FragmentPath); err != nil {
		return instance.Evidence{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nfs instance attestation: %v", err), "path", spec.FragmentPath)
	}
	raw, err := os.ReadFile(spec.FragmentPath)
	if err != nil {
		// 读不到 = 控制配置存储不在场:身份证据无法重验。这不是 5xx
		// (宿主读失败另计),是「出示不了」的 typed 事实。
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("nfs instance attestation: the managed fragment %q is unreadable: %v", spec.FragmentPath, err),
			"path", spec.FragmentPath)
	}
	body := string(raw)
	uid, ok := ManagedUID(body)
	if !ok {
		// 锚不在首行(外来内容)或标记不带实例 UID:这份片段按本 Provider
		// 的现行判据出示不了可验延续——拒绝出示,绝不静默续管;旧登记经
		// 重新登记 + instance.Retire 显式退场。
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("nfs instance attestation: the fragment at %q does not carry the NAS-managed marker with a minted instance id; the provider refuses to attest this deployment's identity", spec.FragmentPath),
			"path", spec.FragmentPath)
	}
	if _, err := parseExports(body); err != nil {
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("nfs instance attestation: the fragment at %q does not parse: %v", spec.FragmentPath, err),
			"path", spec.FragmentPath)
	}
	fp, err := InstanceFingerprint(spec.FragmentPath, uid)
	if err != nil {
		return instance.Evidence{}, err
	}
	return instance.Evidence{Provider: ProviderKind, Fingerprint: fp}, nil
}
