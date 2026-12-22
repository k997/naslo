package certs

// codes_test.go — 域码→HTTP 状态映射的注册表钉测。api 测试二进制不链接
// 本包（archtest：api 是公共设施不 import 业务域），那里的透传钉测只能
// 用 errs 默认词汇；CERT_* 的具体映射只有这里能钉，漂移在此报警。
import (
	"net/http"
	"testing"
)

func TestCertCodeRegistryMapping(t *testing.T) {
	if got := CodeCertMaterialInvalid.HTTPStatus(); got != http.StatusUnprocessableEntity {
		t.Fatalf("CERT_MATERIAL_INVALID = %d, want 422", got)
	}
	if got := CodeCertAnchorDamaged.HTTPStatus(); got != http.StatusInternalServerError {
		t.Fatalf("CERT_ANCHOR_DAMAGED = %d, want 500", got)
	}
}
