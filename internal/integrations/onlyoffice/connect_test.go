package onlyoffice

// connect_test.go — connect-existing 流程的钉测(naslo-wsgw7,jellyfin
// connect_test 同形):快乐路径(探测三证 + 密封落库 + 写后读回)、
// 恰好一个实例策略、密钥形状门、断开(删行 + 缺席 typed NOT_FOUND)。

import (
	"context"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/testutil"
)

// fakeSealer 是 CredentialSealer 的内存 stub(明文存 map;钉的是调用
// 顺序与 ref/purpose 传递,密封机制由 identity 域自测)。
type fakeSealer struct {
	sealed map[string]string // ref → plaintext(purpose 恒 PurposeJWT,单凭据面)
}

func newFakeSealer() *fakeSealer { return &fakeSealer{sealed: map[string]string{}} }

func (s *fakeSealer) Seal(_ context.Context, ref, purpose string, plaintext []byte) error {
	if purpose != PurposeJWT {
		tpanic("unexpected purpose: " + purpose)
	}
	s.sealed[ref] = string(plaintext)
	return nil
}

func (s *fakeSealer) Open(_ context.Context, ref, purpose string) ([]byte, error) {
	if purpose != PurposeJWT {
		tpanic("unexpected purpose: " + purpose)
	}
	v, ok := s.sealed[ref]
	if !ok {
		return nil, errs.E(errs.CodeNotFound, "fakeSealer: ref absent")
	}
	return []byte(v), nil
}

func tpanic(msg string) { panic(msg) }

func newConnectService(t *testing.T) (*Service, *fakeSealer) {
	t.Helper()
	sealer := newFakeSealer()
	svc, err := NewService(ServiceConfig{DB: testutil.OpenControlClone(t), Sealer: sealer})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc, sealer
}

func TestConnectExternalInstanceFlow(t *testing.T) {
	svc, sealer := newConnectService(t)
	f := newFakeDS(t, "10.0.0.169", 0)
	secret := "probe-secret-at-least-16b"
	ctx := context.Background()

	st, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL:         f.srv.URL + "/", // 尾斜杠由连接归一(TrimRight)
		JWTSecret:       secret,
		CallbackBaseURL: "",
	})
	if err != nil {
		t.Fatalf("ConnectExternalInstance: %v", err)
	}
	// 行登记事实(写后读回的观察):定值键、契约、版本、归一基址。
	if st.AppInstanceUID != ExternalConnectInstanceUID {
		t.Fatalf("uid: %s", st.AppInstanceUID)
	}
	if st.BaseURL != f.srv.URL {
		t.Fatalf("base url: %s", st.BaseURL)
	}
	if st.BackendVersion != "10.0.0.169" || st.SupportedContract != SupportedContract {
		t.Fatalf("contract facts: %s %s", st.BackendVersion, st.SupportedContract)
	}
	if st.JWTSecretRef == "" {
		t.Fatal("secret ref empty")
	}
	// 密封纪律:ref 指向的密文可开封为原密钥(开封经 PurposeJWT;
	// 开封路径由 SignConfig/VerifyCallback 的实际消费钉)。
	if sealer.sealed[st.JWTSecretRef] != secret {
		t.Fatal("sealed plaintext mismatch")
	}
	// 状态动词:连接态如实。
	if ok, err := svc.Connected(ctx); err != nil || !ok {
		t.Fatalf("Connected: %v %v", ok, err)
	}
	if _, err := svc.Status(ctx); err != nil {
		t.Fatalf("Status: %v", err)
	}
}

func TestConnectExactlyOneInstance(t *testing.T) {
	svc, _ := newConnectService(t)
	f := newFakeDS(t, "10.0.0.169", 0)
	ctx := context.Background()
	spec := ExternalConnectSpec{BaseURL: f.srv.URL, JWTSecret: "probe-secret-at-least-16b"}
	if _, err := svc.ConnectExternalInstance(ctx, spec); err != nil {
		t.Fatalf("first connect: %v", err)
	}
	_, err := svc.ConnectExternalInstance(ctx, spec)
	if !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("second connect: %v", err)
	}
}

func TestConnectShapeGates(t *testing.T) {
	t.Run("shortSecret", func(t *testing.T) {
		svc, _ := newConnectService(t)
		f := newFakeDS(t, "10.0.0.169", 0)
		_, err := svc.ConnectExternalInstance(context.Background(),
			ExternalConnectSpec{BaseURL: f.srv.URL, JWTSecret: "short"})
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("short secret: %v", err)
		}
	})
	t.Run("emptySecret", func(t *testing.T) {
		svc, _ := newConnectService(t)
		f := newFakeDS(t, "10.0.0.169", 0)
		_, err := svc.ConnectExternalInstance(context.Background(),
			ExternalConnectSpec{BaseURL: f.srv.URL})
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("empty secret: %v", err)
		}
	})
	t.Run("unreachableUpstream", func(t *testing.T) {
		svc, _ := newConnectService(t)
		f := newFakeDS(t, "10.0.0.169", 0)
		url := f.srv.URL
		f.srv.Close()
		_, err := svc.ConnectExternalInstance(context.Background(),
			ExternalConnectSpec{BaseURL: url, JWTSecret: "probe-secret-at-least-16b"})
		if !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("unreachable: %v", err)
		}
	})
}

func TestDisconnectFlow(t *testing.T) {
	svc, _ := newConnectService(t)
	f := newFakeDS(t, "10.0.0.169", 0)
	ctx := context.Background()
	// 缺席断开 = typed NOT_FOUND(没有"断开没连接的东西还是成功"的形状)。
	if err := svc.DisconnectExternalInstance(ctx); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent disconnect: %v", err)
	}
	if _, err := svc.ConnectExternalInstance(ctx,
		ExternalConnectSpec{BaseURL: f.srv.URL, JWTSecret: "probe-secret-at-least-16b"}); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := svc.DisconnectExternalInstance(ctx); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	// 撤销后:Connected=false;Status/开封 = typed NOT_FOUND。
	if ok, err := svc.Connected(ctx); err != nil || ok {
		t.Fatalf("Connected after disconnect: %v %v", ok, err)
	}
	if _, err := svc.Status(ctx); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("Status after disconnect: %v", err)
	}
	if _, err := svc.SignConfig(ctx, map[string]any{"c": "probe"}); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("SignConfig after disconnect: %v", err)
	}
	// 重连收敛到同一行(定值键)。
	st, err := svc.ConnectExternalInstance(ctx,
		ExternalConnectSpec{BaseURL: f.srv.URL, JWTSecret: "probe-secret-at-least-16b"})
	if err != nil || st.AppInstanceUID != ExternalConnectInstanceUID {
		t.Fatalf("reconnect: %v", err)
	}
}

func TestSignAndVerifyViaService(t *testing.T) {
	svc, _ := newConnectService(t)
	f := newFakeDS(t, "10.0.0.169", 0)
	ctx := context.Background()
	if _, err := svc.ConnectExternalInstance(ctx,
		ExternalConnectSpec{BaseURL: f.srv.URL, JWTSecret: "probe-secret-at-least-16b"}); err != nil {
		t.Fatal(err)
	}
	token, err := svc.SignConfig(ctx, map[string]any{"document": map[string]any{"key": "k"}})
	if err != nil {
		t.Fatalf("SignConfig: %v", err)
	}
	// DS 侧核对视角:同一密钥可验(payload-is-body 形态)。
	raw, err := VerifyToken([]byte("probe-secret-at-least-16b"), token)
	if err != nil || !strings.Contains(string(raw), `"key":"k"`) {
		t.Fatalf("signed config: %v %s", err, raw)
	}
	// 回调验签:正确密钥的 DS 回调通过,错误密钥 typed UNAUTHORIZED。
	body := []byte(`{"key":"k","status":4}`)
	tok, err := SignToken([]byte("probe-secret-at-least-16b"),
		map[string]any{"payload": map[string]any{"key": "k", "status": 4}, "operation": "callback"})
	if err != nil {
		t.Fatal(err)
	}
	cb, err := svc.VerifyCallback(ctx, "Bearer "+tok, body)
	if err != nil || cb.Status != CallbackStatusClosed {
		t.Fatalf("VerifyCallback: %+v %v", cb, err)
	}
	badTok, _ := SignToken([]byte("wrong-secret-entirely!!!"),
		map[string]any{"payload": map[string]any{"key": "k", "status": 4}, "operation": "callback"})
	if _, err := svc.VerifyCallback(ctx, "Bearer "+badTok, body); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("bad callback: %v", err)
	}
}
