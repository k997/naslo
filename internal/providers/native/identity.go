package native

// identity.go — 原生服务实例身份面（docs/architecture.md §3.2；与
// internal/providers/smb/instance.go 的 lim.2 判据同构）：
//
//   - 指纹 = scheme + sha256(unit ⊕ binary ⊕ 铸造的实例 UID)：实例 UID
//     进判据（naslo-lim.2——同 unit 的重新登记携带新 UID，永不与旧登记
//     同键，同路径重建静默继承旧登记与授权的路是断的）；binary 为空按
//     空串进哈希（空是「未记录」的合法登记形状，指纹仍唯一锚定 UID）。
//   - 出证 = 读受控记录文件（record.go）：记录缺席/不可读/不可解析/
//     UID 不符 → IDENTITY_UNVERIFIED（拒绝出示，调用方 fail-closed，
//     §3.2「无法重验时拒绝管理写入」）；记录可验 → 按其 unit/binary/
//     UID 出示指纹。宿主 unit 此刻是否在跑不是身份事实（是观察事实，
//     observe.go）——unit 文件被宿主删除不构成身份变更。
//
// 身份闸（VerifyIdentity/AuthorizeWrite/Reconfirm）单点在 instance 包，
// 本包只负责出示证据，绝不伪造。

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// ProviderKind 是本 Provider 在实例登记面的类别词（instance.Spec.Provider）。
const ProviderKind = "nativesvc"

// fingerprintScheme 是指纹判据版本前缀：判据演进时换前缀、不重写旧值
// （旧指纹按原判据重验，不假装新判据能认出旧登记）。v1 = unit ⊕
// binary ⊕ 实例 UID。
const fingerprintScheme = "nativesvc-v1"

// InstanceFingerprint 出示本实例的受控记录存储指纹：scheme +
// sha256(unit ⊕ binary ⊕ 实例 UID)。纯字符串计算，不读文件系统——记录
// 的存在与内容是 AttestInstance 的出示责任。unit 词形按三 init 并集校验
// （initsys.go ValidateRecordUnitWord）：指纹是身份锚，跨 init 检测漂移
// 稳定。
func InstanceFingerprint(unit, binary, instanceUID string) (string, error) {
	if err := ValidateRecordUnitWord(unit); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("native service fingerprint: %v", err), "unit", unit)
	}
	if err := ValidateBinaryPath(binary); err != nil {
		return "", err
	}
	if err := instance.ValidUID(instanceUID); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("native service fingerprint: %v", err), "uid", instanceUID)
	}
	sum := sha256.Sum256([]byte(unit + "\x00" + binary + "\x00" + instanceUID))
	return fingerprintScheme + ":" + hex.EncodeToString(sum[:]), nil
}

// AttestInstance 从受控记录出示新鲜身份证据。记录缺席（未落盘/被宿主
// 删除）或不可验时 typed 拒绝、不出示证据——instance 闸对空证据按无法
// 重验 fail-closed，调用方绝不伪造。
func AttestInstance(recordsDir, uid string) (instance.Evidence, error) {
	rec, err := LoadRecord(recordsDir, uid)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return instance.Evidence{}, errs.E(instance.CodeIdentityUnverified,
				fmt.Sprintf("native service attestation: the managed record for %s is absent; the provider refuses to attest this deployment's identity", uid),
				"uid", uid)
		}
		return instance.Evidence{}, err
	}
	return AttestRecord(rec)
}

// AttestRecord 从一份在手的记录出示证据（已过 LoadRecord 的形状门）。
func AttestRecord(rec Record) (instance.Evidence, error) {
	fp, err := InstanceFingerprint(rec.Unit, rec.Binary, rec.UID)
	if err != nil {
		return instance.Evidence{}, err
	}
	return instance.Evidence{Provider: ProviderKind, Fingerprint: fp}, nil
}
