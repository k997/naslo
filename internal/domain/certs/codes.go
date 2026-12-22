package certs

import (
	"net/http"

	"naslo/internal/errs"
)

// certs 域新增 wire 错误码（architecture.md §12：只读无权、未知观察、
// 不支持、结果不明分别表达）。既有 errs 词汇够用的地方用既有码（回滚
// 目标未知=NOT_FOUND、目标形态非法=SCHEMA_INVALID），这里只声明证书
// 服务特有的两类：
const (
	// CodeCertMaterialInvalid 是候选材料在晋升前的准入拒绝：pair 不匹配、
	// 有效期窗口外、缺 ServerAuth EKU、无 SAN、KeyUsage 钉扎时缺
	// digitalSignature、PEM 无法解析。全部是 pre-promotion 可判定事实，
	// 零副作用（指针不动、旧身份继续有效），重试同一份材料永远是同一个
	// 拒绝（Terminal）。
	CodeCertMaterialInvalid errs.Code = "CERT_MATERIAL_INVALID"

	// CodeCertAnchorDamaged 是锚纪律的 fail-closed 拒绝：ACTIVE 代际缺失
	// /损坏/来源记录缺失、指针不可读或形态非法、初始对半 present、晋升后
	// 重读与晋升身份不符。共同语义： serving 身份不可证明，拒绝服务好过
	// 伪造或复活一个身份。修复是操作者显式动作（导入/轮换已验证材料），
	// 不是重试（Terminal）。
	CodeCertAnchorDamaged errs.Code = "CERT_ANCHOR_DAMAGED"
)

func init() {
	errs.Declare(CodeCertMaterialInvalid)
	errs.Define(CodeCertMaterialInvalid, http.StatusUnprocessableEntity, errs.Terminal)
	errs.Declare(CodeCertAnchorDamaged)
	errs.Define(CodeCertAnchorDamaged, http.StatusInternalServerError, errs.Terminal)
}
