package onlyoffice

// jwt_test.go — HS256 机器与回调解包的钉测(naslo-wsgw7)。testdata/
// 的三个回调 JWT 是真实 DS 10.0.0.169 会话逐字捕获(密钥
// naslo-probe-secret-0f8a2b,实测部署的 JWT_SECRET):钉的是 DS 发来
// 令牌的实测形状({"payload":...} 包裹、iat/exp、HS256),不是构造样本。

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

const fixtureSecret = "naslo-probe-secret-0f8a2b"

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return strings.TrimSpace(string(b))
}

// fixtureJWTNow 把验签时钟拨回捕获时刻:实机令牌的 iat/exp 是五分钟
// 窗,捕获之后必然超窗;钉测关心的是形状与签名,不是捕获时刻的早晚。
// 返回恢复函数(defer 调)。
func fixtureJWTNow(t *testing.T, rawToken string) {
	t.Helper()
	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 {
		t.Fatalf("fixture token shape")
	}
	var claims struct {
		Iat int64 `json:"iat"`
	}
	blob, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("fixture payload: %v", err)
	}
	if err := json.Unmarshal(blob, &claims); err != nil {
		t.Fatalf("fixture claims: %v", err)
	}
	captured := time.Unix(claims.Iat, 0)
	prev := jwtNow
	jwtNow = func() time.Time { return captured }
	t.Cleanup(func() { jwtNow = prev })
}

func TestSignTokenRoundtrip(t *testing.T) {
	payload := map[string]any{"c": "version"}
	tok, err := SignToken([]byte(fixtureSecret), payload)
	if err != nil {
		t.Fatalf("SignToken: %v", err)
	}
	if strings.Count(tok, ".") != 2 {
		t.Fatalf("token shape: %s", tok)
	}
	raw, err := VerifyToken([]byte(fixtureSecret), tok)
	if err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	var back map[string]any
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("payload: %v", err)
	}
	if back["c"] != "version" {
		t.Fatalf("payload roundtrip: %v", back)
	}
}

func TestVerifyTokenRejects(t *testing.T) {
	tok, err := SignToken([]byte(fixtureSecret), map[string]any{"c": "version"})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		mutate func(string) string
	}{
		"wrongSecret": {func(s string) string {
			other, _ := SignToken([]byte("another-secret-entirely!!"), map[string]any{"c": "version"})
			return other
		}},
		"tamperedPayload": {func(s string) string {
			parts := strings.Split(s, ".")
			return parts[0] + "." + "eyJjIjoidmVyc2lvbi14In0" + "." + parts[2]
		}},
		"garbage": {func(string) string { return "garbage" }},
		"empty":   {func(string) string { return "" }},
		"twoParts": {func(s string) string {
			parts := strings.Split(s, ".")
			return parts[0] + "." + parts[1]
		}},
		"algNone": {func(s string) string {
			// alg 混淆:头部换 none,签名段原样——alg 钉死 HS256 即拒。
			none := "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0"
			parts := strings.Split(s, ".")
			return none + "." + parts[1] + "." + parts[2]
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := VerifyToken([]byte(fixtureSecret), tc.mutate(tok)); err == nil {
				t.Fatal("VerifyToken accepted a token it must refuse")
			}
		})
	}
}

func TestVerifyTokenExpiry(t *testing.T) {
	now := time.Now().Unix()
	tok, err := SignToken([]byte(fixtureSecret), map[string]any{"exp": now - 60})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyToken([]byte(fixtureSecret), tok); err == nil {
		t.Fatal("expired token accepted")
	}
	// 钟差容忍是保守方向:落在 30s 容忍窗内的 exp 已算过期(exp =
	// now+10 在窗内即拒),容忍的是"刚过期但可能还在路上"的窗,不是
	// 把未来 30s 内的令牌提前放行。
	tok2, err := SignToken([]byte(fixtureSecret), map[string]any{"exp": now + 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyToken([]byte(fixtureSecret), tok2); err == nil {
		t.Fatal("token within the leeway window was accepted")
	}
	// 超出容忍窗的未过期令牌照常接受。
	tok3, err := SignToken([]byte(fixtureSecret), map[string]any{"exp": now + 300})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyToken([]byte(fixtureSecret), tok3); err != nil {
		t.Fatalf("live token refused: %v", err)
	}
}

func TestUnwrapCallbackRealDSFixtures(t *testing.T) {
	t.Run("status1Editing", func(t *testing.T) {
		tok := readFixture(t, "callback_status1.jwt")
		fixtureJWTNow(t, tok)
		raw, err := VerifyToken([]byte(fixtureSecret), tok)
		if err != nil {
			t.Fatalf("real DS fixture does not verify: %v", err)
		}
		cb, err := UnwrapCallback([]byte(fixtureSecret), "Bearer "+tok, nil)
		if err != nil {
			t.Fatalf("UnwrapCallback: %v", err)
		}
		_ = raw
		if cb.Status != CallbackStatusEditing || cb.Key == "" || len(cb.Users) != 1 {
			t.Fatalf("status1 projection: %+v", cb)
		}
	})
	t.Run("status2SaveReady", func(t *testing.T) {
		tok := readFixture(t, "callback_status2.jwt")
		fixtureJWTNow(t, tok)
		cb, err := UnwrapCallback([]byte(fixtureSecret), "Bearer "+tok, nil)
		if err != nil {
			t.Fatalf("UnwrapCallback: %v", err)
		}
		if cb.Status != CallbackStatusSaveReady {
			t.Fatalf("status: %d", cb.Status)
		}
		// 实机形状钉:status 2 带 DS 缓存文件 url、filetype 与 notmodified=false。
		if cb.URL == "" || !strings.Contains(cb.URL, "/cache/files/data/") {
			t.Fatalf("save url: %q", cb.URL)
		}
		if cb.FileType != "docx" || cb.NotModified {
			t.Fatalf("save facts: filetype=%q notmodified=%v", cb.FileType, cb.NotModified)
		}
		if cb.ChangesURL == "" || cb.LastSave == "" {
			t.Fatalf("changesurl/lastsave absent: %+v", cb)
		}
	})
	t.Run("status4Closed", func(t *testing.T) {
		tok := readFixture(t, "callback_status4.jwt")
		fixtureJWTNow(t, tok)
		cb, err := UnwrapCallback([]byte(fixtureSecret), "Bearer "+tok, nil)
		if err != nil {
			t.Fatalf("UnwrapCallback: %v", err)
		}
		if cb.Status != CallbackStatusClosed || cb.URL != "" {
			t.Fatalf("status4 projection: %+v", cb)
		}
	})
	t.Run("bodyTokenFallback", func(t *testing.T) {
		tok := readFixture(t, "callback_status4.jwt")
		fixtureJWTNow(t, tok)
		body := `{"key":"k","status":4,"token":"` + tok + `"}`
		cb, err := UnwrapCallback([]byte(fixtureSecret), "", []byte(body))
		if err != nil {
			t.Fatalf("body transport: %v", err)
		}
		if cb.Status != CallbackStatusClosed {
			t.Fatalf("body transport projection: %+v", cb)
		}
	})
	t.Run("noTokenAnywhere", func(t *testing.T) {
		if _, err := UnwrapCallback([]byte(fixtureSecret), "", []byte(`{"key":"k","status":4}`)); err == nil {
			t.Fatal("callback without any token accepted")
		}
	})
	t.Run("unwrappedPayloadRefused", func(t *testing.T) {
		// 无 {"payload":...} 包裹的令牌不是 DS 发出的回调令牌(payload
		// 直接是回调体的形状被拒绝——签发方向的 payload-is-body 不回调
		// 方向复用)。
		tok, err := SignToken([]byte(fixtureSecret), map[string]any{"key": "k", "status": 4})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := UnwrapCallback([]byte(fixtureSecret), "Bearer "+tok, nil); err == nil {
			t.Fatal("unwrapped callback payload accepted")
		}
	})
}

// TestSignTokenMatchesInteroperabilityGolden 钉住签发机器与实机验证
// 阶段所用脚本(捕获 rig,python 手写同一 HS256/base64url 构造)的
// 逐字节一致:同密钥同载荷产出同一令牌——实机走查接受的令牌形状与
// 本包产出的形状是同一个,不是"看起来差不多"。
func TestSignTokenMatchesInteroperabilityGolden(t *testing.T) {
	tok, err := SignToken([]byte("golden-test-secret-16b"), map[string]string{"c": "version"})
	if err != nil {
		t.Fatal(err)
	}
	want := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJjIjoidmVyc2lvbiJ9.1vKiN2elBh0-xFj9AWlFRThl1F2r9Vzn6ITPvc2__qQ"
	if tok != want {
		t.Fatalf("golden mismatch:\n got %s\nwant %s", tok, want)
	}
}
