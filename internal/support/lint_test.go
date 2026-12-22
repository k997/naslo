package support

// lint_test.go — lint 结构性兜底钉测(NX-0508③ 的"绕不过"半环)。
// 红测先行:本文件先于 lint.go 落地,先证明"带 raw 形态的序列化文档
// 被整包拒绝"在实现前是红的。

import (
	"encoding/json"
	"strings"
	"testing"
)

// mustJSON 序列化辅助(文档构造失败即测试失败)。
func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func TestLintRefusesRawPathInErrorField(t *testing.T) {
	doc := mustJSON(t, map[string]any{
		"sources": []any{map[string]any{
			"name":   "ups",
			"status": "failed",
			"error":  "open /home/alice/secret/notes.txt: permission denied",
		}},
	})
	err := Lint(doc)
	if err == nil {
		t.Fatal("lint accepted a document whose error field carries a raw path; want whole-bundle refusal")
	}
	var le *LintError
	if !asLintError(err, &le) {
		t.Fatalf("lint refusal type = %T, want *LintError", err)
	}
	if !strings.Contains(le.Error(), "path") {
		t.Errorf("violation should name the path rule, got %q", le.Error())
	}
}

func TestLintRefusesRawIPv4InErrorField(t *testing.T) {
	doc := mustJSON(t, map[string]any{
		"sources": []any{map[string]any{
			"name":   "net",
			"status": "failed",
			"error":  "dial tcp 192.168.10.57:9100: connect: connection refused",
		}},
	})
	if err := Lint(doc); err == nil {
		t.Fatal("lint accepted a raw IPv4 inside an error field; want refusal")
	}
}

func TestLintRefusesRawIPv6InErrorField(t *testing.T) {
	doc := mustJSON(t, map[string]any{
		"sources": []any{map[string]any{
			"name":   "net6",
			"status": "failed",
			"error":  "dial tcp [2001:db8:0:0:0:0:0:1]:9100: connect: connection refused",
		}},
	})
	if err := Lint(doc); err == nil {
		t.Fatal("lint accepted a raw IPv6 inside an error field; want refusal")
	}
}

func TestLintErrorFieldDeepInDocument(t *testing.T) {
	// error 字段在任意深度都要被扫到(嵌套 content 内亦然)。
	doc := mustJSON(t, map[string]any{
		"sources": []any{map[string]any{
			"name":   "deep",
			"status": "ok",
			"content": map[string]any{
				"probe": map[string]any{"error": "stat /etc/naslo/private.conf failed"},
			},
		}},
	})
	if err := Lint(doc); err == nil {
		t.Fatal("lint accepted a raw path in a nested error field; want refusal")
	}
}

func TestLintAcceptsMaskedErrorForms(t *testing.T) {
	// mask 的输出必须能通过 lint(mask 与 lint 共用同一组正则):
	// 占位符形态不是 raw 形态。
	doc := mustJSON(t, map[string]any{
		"sources": []any{
			map[string]any{
				"name":   "ups",
				"status": "failed",
				"error":  "open <path>: permission denied",
			},
			map[string]any{
				"name":   "net",
				"status": "failed",
				"error":  "dial tcp <ip>:9100: connect: connection refused",
			},
		},
	})
	if err := Lint(doc); err != nil {
		t.Fatalf("lint refused masked forms: %v", err)
	}
}

func TestLintDenylistedFieldNames(t *testing.T) {
	cases := []struct {
		name string
		key  string
	}{
		{"password", "password"},
		{"userPassword camel", "userPassword"},
		{"api_token snake", "api_token"},
		{"privateKey camel", "privateKey"},
		{"private_key underscore", "private_key"},
		{"secret nested", "clientSecret"},
		{"recoveryKey", "recoveryKey"},
		{"credential", "credentials"},
		{"authorization", "Authorization"},
		{"cookie", "sessionCookie"},
	}
	for _, c := range cases {
		doc := mustJSON(t, map[string]any{
			"sources": []any{map[string]any{
				"name":    "src",
				"status":  "ok",
				"content": map[string]any{c.key: ""},
			}},
		})
		if err := Lint(doc); err == nil {
			t.Errorf("%s: lint accepted denylisted field name %q", c.name, c.key)
		}
	}
}

func TestLintRefusesPEMBlock(t *testing.T) {
	doc := mustJSON(t, map[string]any{
		"sources": []any{map[string]any{
			"name":   "tls",
			"status": "ok",
			"content": map[string]any{
				"note": "-----BEGIN RSA PRIVATE KEY-----\nMIIE",
			},
		}},
	})
	if err := Lint(doc); err == nil {
		t.Fatal("lint accepted a document carrying a PEM private-key block")
	}
}

func TestLintAcceptsCleanDocument(t *testing.T) {
	// 干净文档:空字符串放过(拒绝内容,不拒绝形状);正常键名放过。
	doc := mustJSON(t, map[string]any{
		"format":        "naslo-support-bundle",
		"formatVersion": 1,
		"generatedAt":   "2026-10-05T00:00:00.000000000Z",
		"level":         "basic",
		"sources": []any{
			map[string]any{
				"name":    "build",
				"status":  "ok",
				"content": map[string]any{"version": "1.2.3", "empty": ""},
			},
			map[string]any{
				"name":   "ups",
				"status": "withheld",
				"reason": "UPS absent",
			},
			map[string]any{
				"name":   "disk",
				"status": "failed",
				"error":  "smartctl exited 4",
			},
		},
	})
	if err := Lint(doc); err != nil {
		t.Fatalf("lint refused a clean document: %v", err)
	}
}

func TestLintRefusesUnparsableDocument(t *testing.T) {
	if err := Lint([]byte("{\"sources\": [")); err == nil {
		t.Fatal("lint accepted an unparsable document; want refusal")
	}
}

func TestLintViolationMessageCarriesNoValue(t *testing.T) {
	// 违规消息只带规则名与 JSON 路径,绝不带命中值本身——lint 的
	// 报错通道也是字符串离开系统的通道。
	const secret = "/home/alice/secret/notes.txt"
	doc := mustJSON(t, map[string]any{
		"sources": []any{map[string]any{
			"name":   "ups",
			"status": "failed",
			"error":  "open " + secret + ": permission denied",
		}},
	})
	err := Lint(doc)
	if err == nil {
		t.Fatal("want refusal")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("lint violation message embeds the offending value; it must carry rule and JSON path only")
	}
}

// asLintError 是 *LintError 的 errors.As 本地替身(测试专用,避免为
// 断言引入 errors 包分支)。
func asLintError(err error, target **LintError) bool {
	for err != nil {
		if le, ok := err.(*LintError); ok {
			*target = le
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}
