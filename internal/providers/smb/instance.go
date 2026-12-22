package smb

// SMB 实例身份面(naslo-lim.1 登记;naslo-lim.2 指纹判据修订;docs/
// architecture.md §3.2;naslo-az6 裁决 2026-10-05 落 §2/§3.2/§5.2)。
//
// §3.2:真实实例身份由具体 Provider 定义并验证连续性;端口、PID、配置
// 文件路径、服务名字符串只用于定位,不能单独证明身份;「原生部署的
// 持久实例标识及其控制配置/数据存储的对应关系」是合法的身份证据形态;
// 无法重验时拒绝管理写入。
//
// 本 Provider 定义的身份证据 = 控制配置存储的对应关系,并且实例 ID 进
// 判据(naslo-lim.2:路径只用于定位——
//   - lim.1 时代的指纹 = sha256(路径):同路径重建(宿主在同一 ConfigPath
//     换了一个部署)会与旧登记同键,静默继承旧登记与授权;
//   - 现行判据 = sha256(路径 ⊕ 铸造的实例 UID):实例 UID 由登记面铸造
//     (instance.MintUID),渲染器把它嵌进 managed header(见 renderer.go
//     的 managedHeaderPrefix),出示时从标记读回——同一 UID 的重发现仍
//     归一同一指纹(多入口只登记一份,§3.2);同路径的不同部署携带不同
//     (或没有)UID,永不与旧登记同键。同路径重建走两条 typed 路:UID
//     不符 → IDENTITY_CHANGED 争执(复确认);锚/标记不在场 →
//     IDENTITY_UNVERIFIED 拒绝出示(重新登记)。被替换的旧登记经
//     instance.Retire 显式退场;
//   - 锚不在场(宿主替换/删除了配置内容)时拒绝出示证据——实例级管理
//     写入因此拿不到证据而 fail-closed(§3.2:无法重验时拒绝管理写入),
//     不会把换了内容的同名配置当成同一实例静默续管。
//
// lim.1 时代(v1 判据)落盘的托管片段头行不带 UID:按现行判据出示不了
// 证据(如实 IDENTITY_UNVERIFIED)——旧登记不得静默延续,重新登记+显式
// 退场,不写兼容伪装。
//
// 多入口归一:配置入口与网络入口(control.go 的 Address/Port 是探测
// 定位参数)产生的实例证据都经由 InstanceFingerprint——同一 ConfigPath
// 同一 UID 的不同 Spec 出示同一指纹,instance.Register 据此只登记一份;
// 不同 ConfigPath 即使 Address/Port 相同也是不同实例(端口只用于定位)。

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
const ProviderKind = "smb"

// fingerprintScheme 是指纹判据版本前缀:判据演进时换前缀、不重写旧值
// (旧指纹按原判据重验,不假装新判据能认出旧登记)。v2 = 路径 ⊕ 实例
// UID(naslo-lim.2;v1 只有路径,同路径重建会静默继承旧登记)。
const fingerprintScheme = "smb-cfg-v2"

// InstanceFingerprint 出示本实例的控制配置存储指纹:sha256(绝对路径 ⊕
// 实例 UID)。纯字符串规范化(Abs+Clean + SHA-256),不读文件系统——
// 存在性与锚(含标记里的 UID)是 AttestInstance 的出示责任。
func InstanceFingerprint(configPath, instanceUID string) (string, error) {
	if err := configPathArg(configPath); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb instance fingerprint: %v", err), "path", configPath)
	}
	if err := instance.ValidUID(instanceUID); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb instance fingerprint: %v", err), "uid", instanceUID)
	}
	abs, err := filepath.Abs(configPath)
	if err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb instance fingerprint: path %q cannot be normalized: %v", configPath, err),
			"path", configPath)
	}
	sum := sha256.Sum256([]byte(abs + "\x00" + instanceUID))
	return fingerprintScheme + ":" + hex.EncodeToString(sum[:]), nil
}

// ManagedUID 从一份配置体解析 managed header 携带的实例 UID(纯函数)。
// ok=false 表示锚不在场或标记不带 UID(v1 时代产物/宿主篡改/外来内容)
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

// AttestInstance 从真实控制配置文件出示新鲜身份证据(instance.Evidence)。
// 文件缺失/不可读/不可解析/首行失去 NAS 管理锚(managed header)或标记
// 不携带本登记面铸造的实例 UID 时 typed 拒绝、不出示证据——调用方不得
// 伪造证据,instance 闸对空证据按无法重验 fail-closed。
func AttestInstance(spec Spec) (instance.Evidence, error) {
	if err := configPathArg(spec.ConfigPath); err != nil {
		return instance.Evidence{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb instance attestation: %v", err), "path", spec.ConfigPath)
	}
	raw, err := os.ReadFile(spec.ConfigPath)
	if err != nil {
		// 读不到 = 控制配置存储不在场:身份证据无法重验。这不是 5xx
		// (宿主读失败另计),是「出示不了」的 typed 事实。
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("smb instance attestation: the control config %q is unreadable: %v", spec.ConfigPath, err),
			"path", spec.ConfigPath)
	}
	body := string(raw)
	uid, ok := ManagedUID(body)
	if !ok {
		// 锚不在首行(外来内容)或标记不带实例 UID(v1 时代产物/宿主
		// 篡改):这份配置按本 Provider 的现行判据出示不了可验延续——
		// 拒绝出示,绝不静默续管;旧登记经重新登记 + instance.Retire
		// 显式退场。
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("smb instance attestation: the config at %q does not carry the NAS-managed fragment marker with a minted instance id; the provider refuses to attest this deployment's identity", spec.ConfigPath),
			"path", spec.ConfigPath)
	}
	if _, err := parseConfig(body); err != nil {
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("smb instance attestation: the config at %q does not parse: %v", spec.ConfigPath, err),
			"path", spec.ConfigPath)
	}
	fp, err := InstanceFingerprint(spec.ConfigPath, uid)
	if err != nil {
		return instance.Evidence{}, err
	}
	return instance.Evidence{Provider: ProviderKind, Fingerprint: fp}, nil
}
