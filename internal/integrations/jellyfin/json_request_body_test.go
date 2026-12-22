package jellyfin

// json_request_body_test.go — naslo-l60k:请求体一律 json.Marshal,禁止
// %q 手拼。%q 的控制字节转义是 Go 词法(\xNN),不是 JSON 词法(\uXXXX)
// ——名字/口令含控制字节时手拼体是非法 JSON,上游必 400。四条写体钉测:
// InitializeInstance(/Startup/User)、AuthenticateByName、CreateUser、
// ResetUserPassword,全部在 fake 上游服务端判定「体是合法 JSON 且字段
// 逐字回传」。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 控制字节输入词:\x01 的 %q 形状是 \x01(非法 JSON 转义),json.Marshal
// 形状是 \u0001(合法)——恰是手拼与编码的判别字节。
const controlByteName = "na\x01slo-admin"
const controlByteSecret = "pw\x02s3cret"

// decodeBody 读请求体并按 JSON 解码进 v,返回体是否为合法 JSON。
func decodeBody(r *http.Request, v any) bool {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, v) == nil
}

func TestInitializeInstanceStartupUserBodyIsJSONEncoded(t *testing.T) {
	var bodyValid bool
	var gotName, gotPassword string
	observed := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/Startup/User":
			var in struct {
				Name     string `json:"Name"`
				Password string `json:"Password"`
			}
			bodyValid = decodeBody(r, &in)
			gotName, gotPassword = in.Name, in.Password
			observed = in.Name
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/Startup/User":
			// 写后读回:返回已写名字(原则 1 的读回腿)。
			b, _ := json.Marshal(map[string]string{"Name": observed})
			_, _ = w.Write(b)
		case r.Method == http.MethodGet && r.URL.Path == "/System/Info/Public":
			_, _ = w.Write([]byte(`{"Version":"12.1.0","Id":"srv-1","StartupWizardCompleted":false}`))
		case r.Method == http.MethodPost && (r.URL.Path == "/Startup/Configuration" ||
			r.URL.Path == "/Startup/RemoteAccess" || r.URL.Path == "/Startup/Complete"):
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	e := controlPlane(srv.URL, srv.Client(), clientIdentity{
		Client: clientName, Device: deviceName, DeviceID: "dev-1", Version: "0.1.0"}, "key-1")
	if err := e.InitializeInstance(context.Background(), controlByteName, controlByteSecret); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if !bodyValid || gotName != controlByteName || gotPassword != controlByteSecret {
		t.Fatalf("startup user body not JSON-encoded verbatim: valid=%t name=%q password=%q",
			bodyValid, gotName, gotPassword)
	}
}

func TestAuthenticateByNameBodyIsJSONEncoded(t *testing.T) {
	var bodyValid bool
	var gotUsername, gotPw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/Users/AuthenticateByName" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var in struct {
			Username string `json:"Username"`
			Pw       string `json:"Pw"`
		}
		bodyValid = decodeBody(r, &in)
		gotUsername, gotPw = in.Username, in.Pw
		_, _ = w.Write([]byte(`{"User":{"Id":"u-1","Name":"x"},"AccessToken":"tok-1","ServerId":"srv-1"}`))
	}))
	defer srv.Close()

	e := controlPlane(srv.URL, srv.Client(), clientIdentity{
		Client: clientName, Device: deviceName, DeviceID: "dev-1", Version: "0.1.0"}, "key-1")
	if _, err := e.AuthenticateByName(context.Background(), controlByteName, controlByteSecret); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if !bodyValid || gotUsername != controlByteName || gotPw != controlByteSecret {
		t.Fatalf("authenticate body not JSON-encoded verbatim: valid=%t username=%q pw=%q",
			bodyValid, gotUsername, gotPw)
	}
}

func TestCreateUserBodyIsJSONEncoded(t *testing.T) {
	var bodyValid bool
	var gotName, gotPassword string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/Users/New" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var in struct {
			Name     string `json:"Name"`
			Password string `json:"Password"`
		}
		bodyValid = decodeBody(r, &in)
		gotName, gotPassword = in.Name, in.Password
		_, _ = w.Write([]byte(`{"Id":"u-1","Name":"x","Policy":{}}`))
	}))
	defer srv.Close()

	e := controlPlane(srv.URL, srv.Client(), clientIdentity{
		Client: clientName, Device: deviceName, DeviceID: "dev-1", Version: "0.1.0"}, "key-1")
	if _, err := e.CreateUser(context.Background(), controlByteName, controlByteSecret); err != nil {
		t.Fatalf("create user: %v", err)
	}
	if !bodyValid || gotName != controlByteName || gotPassword != controlByteSecret {
		t.Fatalf("create user body not JSON-encoded verbatim: valid=%t name=%q password=%q",
			bodyValid, gotName, gotPassword)
	}
}

func TestResetUserPasswordBodyIsJSONEncoded(t *testing.T) {
	var bodyValid bool
	var gotID, gotNewPw string
	var gotReset bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/Users/user-1/Password" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var in struct {
			ID            string `json:"Id"`
			NewPw         string `json:"NewPw"`
			ResetPassword bool   `json:"ResetPassword"`
		}
		bodyValid = decodeBody(r, &in)
		gotID, gotNewPw, gotReset = in.ID, in.NewPw, in.ResetPassword
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	e := controlPlane(srv.URL, srv.Client(), clientIdentity{
		Client: clientName, Device: deviceName, DeviceID: "dev-1", Version: "0.1.0"}, "key-1")
	if err := e.ResetUserPassword(context.Background(), "user-1", controlByteSecret); err != nil {
		t.Fatalf("reset password: %v", err)
	}
	if !bodyValid || gotID != "user-1" || gotNewPw != controlByteSecret || gotReset {
		t.Fatalf("reset body not JSON-encoded verbatim: valid=%t id=%q pw=%q reset=%t",
			bodyValid, gotID, gotNewPw, gotReset)
	}
}
