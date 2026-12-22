package ftpsftp

// 实例身份面(naslo-lim.4 登记;naslo-lim.2 指纹判据修订;docs/
// architecture.md §3.2;lim.1 的登记面 internal/providers/instance 只读
// 消费——本包只出示证据,不读登记状态)。形状照 smb instance.go 裁剪。
//
// §3.2:真实实例身份由具体 Provider 定义并验证连续性;端口、PID、配置文
// 件路径单独只是定位;「原生部署的持久实例标识及其控制配置/数据存储的
// 对应关系」是合法的身份证据形态;无法重验时拒绝管理写入。
//
// 本 Provider 定义的身份证据 = 控制配置存储的对应关系,并且实例 ID 进
// 判据(naslo-lim.2:路径只用于定位——
//   - lim.4 时代的指纹 = sha256(路径):同路径重建(同一 ConfigPath 换了
//     一个部署)会与旧登记同键,静默继承旧登记与授权;
//   - 现行判据 = sha256(路径 ⊕ 铸造的实例 UID):实例 UID 由登记面铸造
//     (instance.MintUID),渲染器把它嵌进顶层 "naslo" 标记(见
//     renderer.go),出示时从标记读回——同一 UID 的重发现仍归一同一指纹
//     (SFTP/FTP/FTPS 三个协议 binding 指向同一份配置,多入口只登记一份,
//     §3.2);同路径的不同部署携带不同(或没有)UID,永不与旧登记同键。
//     UID 不符 → IDENTITY_CHANGED 争执(复确认);锚/标记不在场 →
//     IDENTITY_UNVERIFIED 拒绝出示(重新登记);被替换的旧登记经
//     instance.Retire 显式退场;
//   - 锚不在场(宿主替换/删除了配置内容)时 typed 拒绝出示证据——实例
//     级管理写入因此拿不到证据而 fail-closed(§3.2),不会把换了内容的
//     同名配置当成同一实例静默续管。
//
// 旧判据(v1)落盘的配置 naslo 标记只有 {"managed":true}:按现行判据出示
// 不了证据(如实 IDENTITY_UNVERIFIED)——旧登记不得静默延续,重新登记 +
// 显式退场,不写兼容伪装。
//
// 多入口归一:SFTP/FTP/FTPS 三个协议 binding 都指向同一份配置文件,同一
// UID 出示同一指纹;instance.Register 据此只登记一份。不同 ConfigPath
// 即使端口相同也是不同实例(端口只用于定位)。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// ProviderKind 是本 Provider 在实例登记面的类别词(instance.Spec.Provider)。
const ProviderKind = "sftpgo"

// fingerprintScheme 是指纹判据版本前缀:判据演进时换前缀、不重写旧值。
// v2 = 路径 ⊕ 实例 UID(naslo-lim.2;v1 只有路径,同路径重建会静默继承
// 旧登记)。
const fingerprintScheme = "sftpgo-cfg-v2"

// InstanceFingerprint 出示本实例的控制配置存储指纹:sha256(绝对路径 ⊕
// 实例 UID)。纯字符串规范化(Abs + SHA-256),不读文件系统——存在性与
// 锚(含标记里的 UID)是 AttestInstance 的出示责任。
func InstanceFingerprint(configPath, instanceUID string) (string, error) {
	if err := validateConfigPathArg(configPath); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("sftpgo instance fingerprint: %v", err), "path", configPath)
	}
	if err := instance.ValidUID(instanceUID); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("sftpgo instance fingerprint: %v", err), "uid", instanceUID)
	}
	abs, err := filepath.Abs(configPath)
	if err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("sftpgo instance fingerprint: path %q cannot be normalized: %v", configPath, err),
			"path", configPath)
	}
	sum := sha256.Sum256([]byte(abs + "\x00" + instanceUID))
	return fingerprintScheme + ":" + hex.EncodeToString(sum[:]), nil
}

// ManagedUID 从一份配置体解析 naslo 标记携带的实例 UID(纯函数)。
// ok=false 表示锚不在场、标记损坏或不带 UID(v1 时代产物/宿主篡改/外来
// 内容)——调用方按出示不了证据处理,绝不猜测归属。
func ManagedUID(body string) (string, bool) {
	var top struct {
		Naslo json.RawMessage `json:"naslo"`
	}
	if err := json.Unmarshal([]byte(body), &top); err != nil {
		return "", false
	}
	var m map[string]any
	if err := json.Unmarshal(top.Naslo, &m); err != nil || m["managed"] != true {
		return "", false
	}
	uid, ok := m["instance"].(string)
	if !ok || instance.ValidUID(uid) != nil {
		return "", false
	}
	return uid, true
}

// AttestInstance 从真实控制配置文件出示新鲜身份证据(instance.Evidence)。
// 文件缺失/不可读/不可解析/NAS 锚缺失或标记不携带铸造的实例 UID 时
// typed 拒绝、不出示证据——调用方不得伪造证据,instance 闸对空证据按
// 无法重验 fail-closed。
func AttestInstance(configPath string) (instance.Evidence, error) {
	if err := validateConfigPathArg(configPath); err != nil {
		return instance.Evidence{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("sftpgo instance attestation: %v", err), "path", configPath)
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		// 读不到 = 控制配置存储不在场:身份证据无法重验。这是「出示不
		// 了」的 typed 事实(IDENTITY_UNVERIFIED),不是 5xx。
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("sftpgo instance attestation: the control config %q is unreadable: %v", configPath, err),
			"path", configPath)
	}
	uid, ok := ManagedUID(string(raw))
	if !ok {
		// 锚不在场(宿主替换/重排了内容)或标记不带实例 UID(v1 时代产
		// 物/篡改):这份配置按现行判据出示不了可验延续——拒绝出示,绝
		// 不静默续管;旧登记经重新登记 + instance.Retire 显式退场。
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("sftpgo instance attestation: the config at %q does not carry the NAS-managed marker with a minted instance id; the provider refuses to attest this deployment's identity", configPath),
			"path", configPath)
	}
	fp, err := InstanceFingerprint(configPath, uid)
	if err != nil {
		return instance.Evidence{}, err
	}
	return instance.Evidence{Provider: ProviderKind, Fingerprint: fp}, nil
}
