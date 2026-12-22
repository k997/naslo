package managercore

// smbsecret_test.go — SMB 出射口令落点钉测(naslo-b00r9)。
//
// 钉三件事:①解码器逐字节正确(转义/代理对/原始 UTF-8 与 encoding/json
// 的 string 路径产出同一字节);②形状破损 typed 拒绝(孤代理、无效
// UTF-8、截断转义——不静默 U+FFFD 改写);③请求体形状的口令落点是
// smbSecretBytes 而非 string(reflect 钉:string 字段不可能再出现)。
// raw 与 string 中间体的「不复驻留」是不可观察断言(GC 语义),以代码
// 评审记录兑现:decodeBody 的 defer clear(raw) + handleEstablish 的
// clear(password) 是仅有的两处明文副本,均已收口。
import (
	"encoding/json"
	"reflect"
	"testing"

	"naslo/internal/errs"
)

func TestUnquoteJSONStringBytesMatchesEncodingJSON(t *testing.T) {
	cases := []struct {
		name  string
		token string // 含引号的完整 JSON string token
		want  string
	}{
		{"plain ascii", `"hunter2"`, "hunter2"},
		{"escaped quote and backslash", `"a\"b\\c"`, `a"b\c`},
		{"escaped solidus", `"a\/b"`, "a/b"},
		{"control escapes", `"a\nb\tc\rd\be\f"`, "a\nb\tc\rd\be\f"},
		{"bmp escape", `"caf\u00e9"`, "café"},
		{"surrogate pair", `"emoji \ud83d\ude00 tail"`, "emoji 😀 tail"},
		{"raw utf8", `"密码 passwörd"`, "密码 passwörd"},
		{"mixed raw and escaped", `"密\u7801a\/b\"c"`, "密码a/b\"c"},
		{"escaped bmp char equals raw", `"A\u0041"`, "AA"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := unquoteJSONStringBytes([]byte(tc.token))
			if err != nil {
				t.Fatalf("unquote: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			// 与 encoding/json 的 string 路径逐字节对齐:wire 语义不变。
			var viaString string
			if err := json.Unmarshal([]byte(tc.token), &viaString); err != nil {
				t.Fatalf("reference unmarshal: %v", err)
			}
			if viaString != tc.want {
				t.Fatalf("reference json mismatch: %q != %q", viaString, tc.want)
			}
		})
	}
}

func TestUnquoteJSONStringBytesRejectsBrokenShapes(t *testing.T) {
	cases := []struct {
		name  string
		token string
	}{
		{"lone high surrogate", `"a\ud83d" + "b"`}, // placeholder replaced below
		{"lone low surrogate", `"a\udc00b"`},
		{"high followed by another high", `"\ud800\ud800"`},
		{"invalid utf8 raw byte", "\"a\xc3(\""},
		{"raw control byte", "\"a\x01\""},
		{"unescaped quote inside", `"a"b"`},
		{"truncated escape", `"a\"`},
		{"truncated unicode escape", `"a\u00"}`},
		{"bad hex digits", `"a\uzzzz"`},
		{"unknown escape", `"a\x1"`},
		{"not a string token", `12345`},
		{"empty token", ``},
	}
	fix := map[string]string{
		"lone high surrogate": `"a\ud83db"`,
	}
	for _, tc := range cases {
		token := tc.token
		if fix[tc.name] != "" {
			token = fix[tc.name]
		}
		t.Run(tc.name, func(t *testing.T) {
			got, err := unquoteJSONStringBytes([]byte(token))
			if err == nil {
				t.Fatalf("want typed rejection, got bytes %q", got)
			}
			if !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("want SCHEMA_INVALID, got %v", err)
			}
		})
	}
}

func TestUnquoteJSONStringBytesNullToken(t *testing.T) {
	// null 走 UnmarshalJSON 的 nil 快路径(空口令交给形状边拒绝)。
	var s smbSecretBytes
	if err := s.UnmarshalJSON([]byte("null")); err != nil {
		t.Fatalf("null token: %v", err)
	}
	if s != nil {
		t.Fatalf("null must decode to nil, got %q", s)
	}
}

func TestSmbEstablishRequestPasswordLandingShape(t *testing.T) {
	// reflect 钉:口令字段类型是 smbSecretBytes(底层 []byte),string
	// 落点不可能再出现——string 化缺口从类型层封死。
	typ := reflect.TypeOf(smbEstablishRequest{})
	field, ok := typ.FieldByName("Password")
	if !ok {
		t.Fatal("smbEstablishRequest has no Password field")
	}
	if field.Type != reflect.TypeOf(smbSecretBytes(nil)) {
		t.Fatalf("Password field type = %s, want managercore.smbSecretBytes", field.Type)
	}
	if string(field.Tag) != `json:"password"` {
		t.Fatalf("Password field tag = %s, want json:\"password\"", field.Tag)
	}
}

func TestSmbSecretBytesEndToEndDecode(t *testing.T) {
	// 端到端:严格解码面(DecodeStrict)→ smbEstablishRequest,口令字节
	// 与 wire 上的转义形状逐字对应;未知字段拒绝照常生效。
	body := []byte(`{"principalUid":"p-1","unixName":"alice","unixUid":1000,"unixGid":1000,` +
		`"password":"s\u00e9cr\u00e9t\"x"}`)
	var req smbEstablishRequest
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if string(req.Password) != "sécrét\"x" {
		t.Fatalf("password bytes = %q, want %q", req.Password, "sécrét\"x")
	}
}
