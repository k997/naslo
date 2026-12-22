package native

// unitname.go — 登记/启停输入的词形门。unit 名词形的单一定义源在
// internal/helper（ValidateUnitName：argv 与 systemd 词法共同的敌意输
// 入面，唯一拼写来源）；本包直接消费同一函数——provider 前门与 helper
// 前门钉同一条规则，绝不各写一份漂移的词表（rules: 一个事实一个归属）。
// 二进制路径词形按 apps 域的路径预算同款（绝对、无 NUL、4096 封顶）。

import (
	"strings"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// MaxBinaryPathBytes 是登记记录里二进制路径的字节上界（apps 域
// MaxPathBytes 同款预算）。
const MaxBinaryPathBytes = 4096

// ValidateUnitWord 把 unit 名词形门透传到 helper 单一定义源（拒绝 token
// SERVICE_UNIT_NAME_INVALID 逐字同源）。
func ValidateUnitWord(unit string) error {
	return helper.ValidateUnitName(unit)
}

// ValidateBinaryPath 钉登记二进制路径词形：允许空（「已有服务导入」可
// 不记二进制——不发明数据）；非空必须绝对、无 NUL、无控制字符、不越
// 4096 字节、不以 '/' 结尾（目录不是二进制）。这是词形门：路径是否存在
// 、是否真是该 unit 的可执行体，是观察事实，本门不猜。
func ValidateBinaryPath(binary string) error {
	switch {
	case binary == "":
		return nil
	case !strings.HasPrefix(binary, "/"):
		return errs.E(errs.CodeSchemaInvalid,
			"native service binary path must be absolute (empty records the binary as unknown)",
			"field", "binary", "binary", binary)
	case strings.ContainsRune(binary, 0):
		return errs.E(errs.CodeSchemaInvalid,
			"native service binary path must not contain NUL", "field", "binary")
	case strings.HasSuffix(binary, "/"):
		return errs.E(errs.CodeSchemaInvalid,
			"native service binary path must not end in '/'", "field", "binary", "binary", binary)
	case len(binary) > MaxBinaryPathBytes:
		return errs.E(errs.CodeSchemaInvalid,
			"native service binary path exceeds 4096 bytes", "field", "binary")
	}
	for i := 0; i < len(binary); i++ {
		if c := binary[i]; c < 0x20 || c == 0x7f {
			return errs.E(errs.CodeSchemaInvalid,
				"native service binary path contains control characters", "field", "binary")
		}
	}
	return nil
}
