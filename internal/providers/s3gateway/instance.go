package s3gateway

// S3 网关实例身份面(naslo-lim.5 登记;naslo-lim.2 指纹判据修订;docs/
// architecture.md §3.2/§5.3;形状照 smb/instance.go 裁剪)。只读消费 lim.1
// 登记面:本包出示指纹与新鲜证据,注册/核对/争执销案全部走 instance 包
// 的既有闸,不建第二套身份机制。
//
// §3.2:真实实例身份由具体 Provider 定义并验证连续性;端口、PID、进程
// 字符串只用于定位,不能单独证明身份;「原生部署的持久实例标识及其控制
// 配置/数据存储的对应关系」是合法的身份证据形态。
//
// 本 Provider 定义的身份证据 = 实例的 IAM 持久状态存储(--iam-dir)+ NAS
// 落盘 plan 携带的实例 UID,并且实例 ID 进判据(naslo-lim.2:路径只用于
// 定位——
//   - lim.5 时代的指纹 = sha256(iam 目录):同路径重建(同一 iam-dir 换了
//     一个网关部署/换了 IAM 存储)会与旧登记同键,静默继承旧登记与授权;
//   - 现行判据 = sha256(iam 目录 ⊕ 铸造的实例 UID):实例 UID 由登记面
//     铸造(instance.MintUID),渲染器把它嵌进 plan 首行 managed header
//     (见 renderer.go)——IAM 状态是网关自己写的(导入不改后端配置,
//     NAS 不得往 users.json 里塞标记),plan 是本 Provider 唯一的 NAS
//     渲染面,UID 锚落它身上;出示 = plan header 读回 UID + IAM 形状锚
//     在场。同一 UID 的重发现归一同一指纹;同路径的不同部署携带不同(或
//     没有)UID,永不与旧登记同键。UID 不符 → IDENTITY_CHANGED 争执
//     (复确认);锚/标记不在场 → IDENTITY_UNVERIFIED 拒绝出示(重新
//     登记);被替换的旧登记经 instance.Retire 显式退场;
//   - 锚不在场(iam 目录被删/users.json 形状漂移/plan 缺失或被换)时
//     拒绝出示证据——实例级管理写入因此拿不到证据而 fail-closed(§3.2:
//     无法重验时拒绝管理写入),不会把换了内容的同名目录当成同一实例
//     静默续管;
//   - 证据读取只验形状,绝不提取/记录 secret(users.json 含明文密钥,
//     smb passdb 外置纪律的同族:证据面零口令物)。
//
// 旧判据(v1)时代的 plan 首行不带 UID:按现行判据出示不了证据(如实
// IDENTITY_UNVERIFIED)——旧登记不得静默延续,重新登记 + 显式退场。
//
// 多入口归一:网关端点(S3/admin)与 iam-dir 定位参数的不同 Spec 出示
// 同一指纹,instance.Register 据此只登记一份;不同 iam-dir 即使端点相同
// 也是不同实例(端点只用于定位)。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// ProviderKind 是本 Provider 在实例登记面的类别词(instance.Spec.Provider)。
const ProviderKind = "s3gateway"

// fingerprintScheme 是指纹判据版本前缀:判据演进时换前缀、不重写旧值
// (旧指纹按原判据重验,不假装新判据能认出旧登记)。v2 = iam 目录 ⊕
// 实例 UID(naslo-lim.2;v1 只有路径,同路径重建会静默继承旧登记)。
const fingerprintScheme = "s3gw-iam-v2"

// iamStateFile 是网关 IAM 持久状态的锚文件(实机钉死:users.json +
// users.json.backup;锚取 users.json)。
const iamStateFile = "users.json"

// validateIamDirPath 是 iam 目录定位参数的形状门(InstanceFingerprint 与
// AttestInstance 共用;相对路径的规范化依赖进程 CWD(环境事实)——指纹
// 必须环境无关,smb configPathArg 同款拒绝)。
func validateIamDirPath(iamDir string) error {
	switch {
	case iamDir == "":
		return errs.E(errs.CodeSchemaInvalid,
			"s3gateway instance fingerprint: iam dir must not be empty", "path", iamDir)
	case strings.HasPrefix(iamDir, "-"):
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("s3gateway instance fingerprint: iam dir %q is flag-shaped", iamDir), "path", iamDir)
	case strings.ContainsAny(iamDir, "\x00"):
		return errs.E(errs.CodeSchemaInvalid,
			"s3gateway instance fingerprint: iam dir carries NUL", "path", iamDir)
	case len(iamDir) > 4096:
		return errs.E(errs.CodeSchemaInvalid,
			"s3gateway instance fingerprint: iam dir exceeds the 4096-byte path budget", "path", iamDir)
	case !strings.HasPrefix(iamDir, "/"):
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("s3gateway instance fingerprint: iam dir %q must be an absolute path", iamDir), "path", iamDir)
	}
	return nil
}

// InstanceFingerprint 出示本实例的 IAM 持久状态存储指纹:sha256(绝对
// 路径 ⊕ 实例 UID)。纯字符串规范化(Abs+Clean + SHA-256),不读文件
// 系统——存在性与锚(IAM 形状 + plan 携带的 UID)是 AttestInstance 的
// 出示责任。指纹面的形状门比渲染面宽(不同拼写的同一目录必须归一到同
// 一指纹;「..」逃逸形状是 plan 字节的关切,不是定位参数的关切)。
func InstanceFingerprint(iamDir, instanceUID string) (string, error) {
	if err := validateIamDirPath(iamDir); err != nil {
		return "", err
	}
	if err := instance.ValidUID(instanceUID); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("s3gateway instance fingerprint: %v", err), "uid", instanceUID)
	}
	abs, err := filepath.Abs(iamDir)
	if err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("s3gateway instance fingerprint: path %q cannot be normalized: %v", iamDir, err),
			"path", iamDir)
	}
	sum := sha256.Sum256([]byte(abs + "\x00" + instanceUID))
	return fingerprintScheme + ":" + hex.EncodeToString(sum[:]), nil
}

// ManagedUID 从一份 plan 体解析 managed header 携带的实例 UID(纯函数;
// 渲染器与观察侧共用同一前缀常量)。ok=false 表示锚不在场或标记不带
// UID——调用方按出示不了证据处理,绝不猜测归属。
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

// AttestInstance 从真实 IAM 持久状态与 NAS 落盘 plan 出示新鲜身份证据
// (instance.Evidence)。iam 目录缺失/锚文件缺失/不可读/JSON 损坏/首层
// 形状失去锚(无 accessAccounts 键),或 plan 缺失/不可读/managed header
// 不携带铸造的实例 UID 时 typed 拒绝、不出示证据——调用方不得伪造证据,
// instance 闸对空证据按无法重验 fail-closed。读取只验形状,secret 不进
// 任何返回值。
func AttestInstance(iamDir, planPath string) (instance.Evidence, error) {
	// 与指纹面同一形状门(定位参数,不是 plan 字节;见 InstanceFingerprint)。
	if err := validateIamDirPath(iamDir); err != nil {
		return instance.Evidence{}, err
	}
	planRaw, err := os.ReadFile(planPath)
	if err != nil {
		// plan 不在场 = NAS 渲染面缺失:实例 UID 出示不了。这是「出示不
		// 了」的 typed 事实,不是 5xx。
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("s3gateway instance attestation: the NAS plan %q is unreadable, so the instance id cannot be presented: %v", planPath, err),
			"path", iamDir, "planPath", planPath)
	}
	uid, ok := ManagedUID(string(planRaw))
	if !ok {
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("s3gateway instance attestation: the plan at %q does not carry the NAS-managed header with a minted instance id; the provider refuses to attest this deployment's identity", planPath),
			"path", iamDir, "planPath", planPath)
	}
	raw, err := os.ReadFile(filepath.Join(iamDir, iamStateFile))
	if err != nil {
		// 读不到 = 控制配置存储不在场:身份证据无法重验。这不是 5xx
		// (宿主读失败另计),是「出示不了」的 typed 事实。
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("s3gateway instance attestation: the IAM state %q is unreadable: %v",
				filepath.Join(iamDir, iamStateFile), err),
			"path", iamDir, "planPath", planPath)
	}
	var shape struct {
		AccessAccounts map[string]json.RawMessage `json:"accessAccounts"`
	}
	if jerr := json.Unmarshal(raw, &shape); jerr != nil || shape.AccessAccounts == nil {
		return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
			fmt.Sprintf("s3gateway instance attestation: the IAM state at %q does not carry the gateway's accessAccounts shape; the provider refuses to attest this deployment's identity", iamDir),
			"path", iamDir, "planPath", planPath)
	}
	fp, err := InstanceFingerprint(iamDir, uid)
	if err != nil {
		return instance.Evidence{}, err
	}
	return instance.Evidence{Provider: ProviderKind, Fingerprint: fp}, nil
}
