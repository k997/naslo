package gerbera

// 实例身份面(naslo-lim.7 登记;naslo-lim.2 指纹判据;docs/architecture.md
// §3.2)。形状照 ftpsftp instance.go / s3gateway instance.go 裁剪——本包只
// 出示证据,不读登记状态(登记面 internal/providers/instance 只读消费)。
//
// §3.2:真实实例身份由具体 Provider 定义并验证连续性;端口、PID、配置文
// 件路径、容器名单独只是定位;「原生部署的持久实例标识及其控制配置/数据
// 存储的对应关系」是合法的身份证据形态;无法重验时拒绝管理写入。
//
// 本 Provider 定义的身份证据 = NAS 受控状态目录(plan.json,NAS 独占产物)
// 与铸造实例 UID 的对应关系,并且实例 UID 进判据(lim.2:路径只用于定位):
//
//   - 指纹 = sha256(状态目录绝对路径 ⊕ 实例 UID)。同一部署跨重启同一
//     身份;同路径重建携带不同(或没有)UID 时不再是同一实例的证据,
//     永不与旧登记同键——被替换的旧登记经 instance.Retire 显式退场。
//   - UID 由登记面铸造(instance.MintUID),渲染器把它嵌进 plan.json 的
//     naslo 标记与 config.xml 的 <naslo> 锚(两者同值);出示时从 plan
//     标记读回。plan 与 config 双锚的 UID 不一致 = 结构损坏(L2 拒绝)。
//   - 锚不在场(plan 缺失/损坏/标记不带 UID)时 typed 拒绝出示证据——
//     实例级管理写入因此拿不到证据而 fail-closed(§3.2),不把换了内容
//     的同名目录当成同一实例静默续管。
//
// 容器名是定位词,不是身份:名字由 UID 派生(重建同名容器不改身份),
// 身份核对永远走 plan 锚,不走 docker inspect 的名字回显(§3.2「容器名
// 相同不证明是同一对象」)。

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
const ProviderKind = "gerbera"

// fingerprintScheme 是指纹判据版本前缀:判据演进时换前缀、不重写旧值。
// v2 = 状态目录 ⊕ 实例 UID(与 ftpsftp/s3gateway 同代判据)。
const fingerprintScheme = "gerbera-cfg-v2"

// InstanceFingerprint 出示本实例的控制配置存储指纹:sha256(状态目录绝对
// 路径 ⊕ 实例 UID)。纯字符串规范化(Abs + SHA-256),不读文件系统——
// 存在性与锚(plan 标记)是 AttestInstance 的出示责任。
func InstanceFingerprint(stateDir, instanceUID string) (string, error) {
	if err := validateStateDirArg(stateDir); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("gerbera instance fingerprint: %v", err), "dir", stateDir)
	}
	if err := instance.ValidUID(instanceUID); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("gerbera instance fingerprint: %v", err), "uid", instanceUID)
	}
	abs, err := filepath.Abs(stateDir)
	if err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("gerbera instance fingerprint: dir %q cannot be normalized: %v", stateDir, err),
			"dir", stateDir)
	}
	sum := sha256.Sum256([]byte(abs + "\x00" + instanceUID))
	return fingerprintScheme + ":" + hex.EncodeToString(sum[:]), nil
}

// ManagedUID 从一份 plan 体解析 naslo 标记携带的实例 UID(纯函数)。
// ok=false 表示锚不在场、标记损坏或不带 UID——调用方按出示不了证据处理,
// 绝不猜测归属。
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

// AttestInstance 从真实 plan 文件出示新鲜身份证据(instance.Evidence)。
// 文件缺失/不可读/不可解析/NAS 锚缺失或标记不携带铸造的实例 UID 时
// typed 拒绝、不出示证据——调用方不得伪造证据,instance 闸对空证据按
// 无法重验 fail-closed。
func AttestInstance(planPath string) (instance.Evidence, error) {
	if err := validateStateDirArg(planPath); err != nil {
		return instance.Evidence{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("gerbera instance attestation: %v", err), "path", planPath)
	}
	raw, err := os.ReadFile(planPath)
	if err != nil {
		// 读不到 = 控制配置存储不在场:身份证据无法重验。这是「出示不
		// 了」的 typed 事实(IDENTITY_UNVERIFIED),不是 5xx。
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("gerbera instance attestation: the plan %q is unreadable: %v", planPath, err),
			"path", planPath)
	}
	uid, ok := ManagedUID(string(raw))
	if !ok {
		// 锚不在场(宿主替换/重排了内容)或标记不带实例 UID:这份 plan
		// 按现行判据出示不了可验延续——拒绝出示,绝不静默续管;旧登记经
		// 重新登记 + instance.Retire 显式退场。
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("gerbera instance attestation: the plan at %q does not carry the NAS-managed marker with a minted instance id; the provider refuses to attest this deployment's identity", planPath),
			"path", planPath)
	}
	dir := filepath.Dir(planPath)
	fp, err := InstanceFingerprint(dir, uid)
	if err != nil {
		return instance.Evidence{}, err
	}
	return instance.Evidence{Provider: ProviderKind, Fingerprint: fp}, nil
}

// validateStateDirArg 钉路径槽形状(ftpsftp validateConfigPathArg 同款:
// 绝对、非旗形、无 NUL、预算内)。
func validateStateDirArg(v string) error {
	switch {
	case v == "":
		return fmt.Errorf("path must be a non-empty absolute path")
	case v[0] == '-':
		return fmt.Errorf("path %q is flag-shaped", v)
	case len(v) > 4096:
		return fmt.Errorf("path exceeds the 4096-byte path budget")
	case v[0] != '/':
		return fmt.Errorf("path must be an absolute path, got %q", v)
	}
	for _, r := range v {
		if r == 0 {
			return fmt.Errorf("path must not contain NUL")
		}
	}
	return nil
}
