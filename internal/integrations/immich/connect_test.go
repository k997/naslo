package immich

// connect_test.go — §4.1 路径 (a) connect-existing 的钉测(naslo-l52m):
// 用户已运行实例的连接登记。与 jellyfin 深度集成的同名钉测同覆盖、
// 各自实现:快乐路径(行落库 + base_url 登记 + scoped 管理 key 密封可开
// + 零初始化写入)、已登记拒绝(两条产品路径互相挡)、上游未初始化的诚
// 实拒绝、契约外版本的拒绝、非管理员账户的可行动拒绝、形状门,以及
// 「任意主机准入」(connect 的基址是操作员意图,不受托管面的回环-only
// 约束——那条规则在 contentcore 侧逐字未动)。

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	immich "naslo/integrations/immich"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// connectFixture 造一个"用户已运行且已完成初始化"的实例形状:上游有
// 一个真实管理员账户(调用方凭据)、初始化门已关、版本在契约线内,实例
// 表为空(未登记)。
func connectFixture(t *testing.T) (*Service, *upstreamStub, *fakeSealer) {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	up := newUpstream(t) // setupInitialized 缺省 true、probeVersion 3.2.4
	up.seedUser(stubUser{id: "u-admin-1", email: "operator@example.com",
		password: "s3cret-pw", name: "Operator", isAdmin: true, storageLabel: "operator"})
	sealer := newFakeSealer()
	svc, err := NewService(ServiceConfig{
		DB:      db,
		Sealer:  sealer,
		BaseURL: func(context.Context, string) (string, *http.Client, error) { return up.srv.URL, up.srv.Client(), nil },
		Now:     func() time.Time { return time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return svc, up, sealer
}

// photosWordOf 读回 typed 错误 details 里的九态词(本文件的断言助手;
// store_test.go 同款 errors.As 读法)。
func photosWordOf(err error) string {
	var e *errs.Error
	if errors.As(err, &e) {
		return e.Details[photosErrorKey]
	}
	return ""
}

func TestConnectExternalInstanceFlow(t *testing.T) {
	svc, up, sealer := connectFixture(t)
	ctx := context.Background()

	st, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: up.srv.URL + "/", Email: "operator@example.com", Password: "s3cret-pw",
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	// 登记事实:身份/版本/契约来自探针,基址归一化后进行(尾斜杠去除)。
	if st.AppInstanceUID != externalConnectInstanceUID {
		t.Fatalf("app instance uid = %q, want the stable external key %q", st.AppInstanceUID, externalConnectInstanceUID)
	}
	if st.BackendInstanceID != "u-admin-1" || st.BackendVersion != "3.2.4" {
		t.Fatalf("registered identity/version = %q/%q, want u-admin-1/3.2.4", st.BackendInstanceID, st.BackendVersion)
	}
	if st.SupportedContract != immich.SupportedContract {
		t.Fatalf("supported contract = %q, want %q", st.SupportedContract, immich.SupportedContract)
	}
	if st.BaseURL != up.srv.URL {
		t.Fatalf("registered base url = %q, want the normalized %q", st.BaseURL, up.srv.URL)
	}
	// setup 基线 = closed(观测到的初始化门即"已完成、入口已关";实例日后
	// 被重置到门重开时,EstablishSession 的 SetupGateDrift 以 drift 拒绝)。
	if st.AllowSetupBaseline != SetupClosed {
		t.Fatalf("setup baseline = %q, want %q", st.AllowSetupBaseline, SetupClosed)
	}
	// 零初始化写入:connect 一次都不许碰 admin-sign-up(§4.1 逐字)。
	if up.adminSignupCount() != 0 {
		t.Fatalf("admin sign-ups = %d, want 0 (connect must not initialize)", up.adminSignupCount())
	}
	// 没有 bootstrap 密码(外部实例没有 naslo 铸造的恢复凭据)。
	if st.BootstrapSecretRef != "" {
		t.Fatalf("bootstrap secret ref = %q, want empty (no bootstrap password on the connect path)", st.BootstrapSecretRef)
	}
	// scoped 管理 key 密封落库(stub 的顶层 secret,只在 CreateAPIKey 应答
	// 出现)。
	if got := string(sealer.seled[st.ManagementSecretRef][PurposeManagement]); got != "mgmt-key-new" {
		t.Fatalf("management key = %q, want the api-key secret verbatim", got)
	}
	// 写后读回(原则 1):登记以持久面读回值为准。
	after, err := svc.store.GetInstance(ctx, externalConnectInstanceUID)
	if err != nil || after != st {
		t.Fatalf("registration not persisted verbatim: %+v err=%v, want %+v", after, err, st)
	}
	// 登记行被生命周期真实消费:连接后的实例照常开通用户与 session(§6.4/
	// §6.5 与托管安装登记的实例同一消费面)。
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatalf("ensure user on the connected instance: %v", err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatalf("establish session on the connected instance: %v", err)
	}
}

// 恰好一个实例策略:已登记(含托管安装登记的行)再 connect typed
// ALREADY_EXISTS;connect 之后再走托管安装同样被挡(naslo-l52m 补的楔死
// 口:两条路径按行存在性互相挡,不再各写各的行)。
func TestConnectExternalInstanceRefusesWhenRegistered(t *testing.T) {
	svc, up, _ := connectFixture(t)
	ctx := context.Background()
	if _, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: up.srv.URL, Email: "operator@example.com", Password: "s3cret-pw",
	}); err != nil {
		t.Fatalf("connect: %v", err)
	}
	before, err := svc.store.GetInstance(ctx, externalConnectInstanceUID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: up.srv.URL, Email: "operator@example.com", Password: "s3cret-pw",
	}); !isCodeT(t, err, errs.CodeAlreadyExists) {
		t.Fatalf("second connect = %v, want typed ALREADY_EXISTS", err)
	}
	if _, err := svc.InitializeInstance(ctx, "app-managed-1", ""); !isCodeT(t, err, errs.CodeAlreadyExists) {
		t.Fatalf("managed install after connect = %v, want typed ALREADY_EXISTS", err)
	}
	list, err := svc.store.ListInstances(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("instance rows = %d (err %v), want exactly 1", len(list), err)
	}
	after, err := svc.store.GetInstance(ctx, externalConnectInstanceUID)
	if err != nil || after != before {
		t.Fatalf("refused connect mutated the row: %+v -> %+v", before, after)
	}
	if up.adminSignupCount() != 0 {
		t.Fatalf("admin sign-ups = %d, want 0 (refusals must not initialize)", up.adminSignupCount())
	}

	// 托管安装已登记的形态(newTestService 的预置行):connect 同样拒绝。
	registered, _, _ := newTestService(t)
	if _, err := registered.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: "http://127.0.0.1:2283", Email: "operator@example.com", Password: "s3cret-pw",
	}); !isCodeT(t, err, errs.CodeAlreadyExists) {
		t.Fatalf("connect over a managed row = %v, want typed ALREADY_EXISTS", err)
	}
}

// 上游未初始化(setup 门未关):诚实拒绝 + 指路(完成上游设置或用托管安
// 装),不把"未就绪"假装成"凭据错误",也不写任何行。
func TestConnectExternalInstanceRefusesUninitializedUpstream(t *testing.T) {
	svc, up, _ := connectFixture(t)
	ctx := context.Background()
	up.setSetupGate(false)

	_, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: up.srv.URL, Email: "operator@example.com", Password: "s3cret-pw",
	})
	if !isCodeT(t, err, errs.CodeDependencyBlocked) || photosWordOf(err) != photosBackendUnavailable {
		t.Fatalf("uninitialized upstream = %v, want DEPENDENCY_BLOCKED + backend_unavailable", err)
	}
	if !strings.Contains(err.Error(), "setup is not complete") {
		t.Fatalf("refusal must name the honest cause: %v", err)
	}
	if up.adminSignupCount() != 0 {
		t.Fatalf("admin sign-ups = %d, want 0", up.adminSignupCount())
	}
	if _, err := svc.store.GetInstance(ctx, externalConnectInstanceUID); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("refused connect left a row: %v", err)
	}
}

// 契约外版本:JudgeContract 的 fail-closed 判定(README §10.1:未知版本不
// 能仅因健康端点成功就标记兼容),typed backend_contract_mismatch。
func TestConnectExternalInstanceRefusesContractMismatch(t *testing.T) {
	svc, up, _ := connectFixture(t)
	ctx := context.Background()
	up.setProbeVersion("3.3.0")

	_, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: up.srv.URL, Email: "operator@example.com", Password: "s3cret-pw",
	})
	if !isCodeT(t, err, errs.CodeDependencyBlocked) || photosWordOf(err) != photosBackendContractMismatch {
		t.Fatalf("out-of-line version = %v, want DEPENDENCY_BLOCKED + backend_contract_mismatch", err)
	}
	if !strings.Contains(err.Error(), "3.3.0") {
		t.Fatalf("refusal must carry the observed version: %v", err)
	}
	if _, err := svc.store.GetInstance(ctx, externalConnectInstanceUID); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("refused connect left a row: %v", err)
	}
}

// 非管理员账户:能登录但不具备管理面资格(scoped 管理 key 只能由管理员
// 铸造)——可行动的 typed 拒绝(换个管理员账户),不是 generic 失败。
func TestConnectExternalInstanceRefusesNonAdminAccount(t *testing.T) {
	svc, up, _ := connectFixture(t)
	ctx := context.Background()
	up.seedUser(stubUser{id: "u-plain-1", email: "plain@example.com",
		password: "s3cret-pw", name: "Plain", storageLabel: "plain"})

	_, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: up.srv.URL, Email: "plain@example.com", Password: "s3cret-pw",
	})
	if !isCodeT(t, err, errs.CodeDependencyBlocked) || photosWordOf(err) != photosBackendAuthInvalid {
		t.Fatalf("non-admin account = %v, want DEPENDENCY_BLOCKED + backend_auth_invalid", err)
	}
	if !strings.Contains(err.Error(), "not an administrator") {
		t.Fatalf("refusal must name the actionable cause: %v", err)
	}
	// 口令永不进错误(details 只带观测词,不带凭据)。
	if strings.Contains(err.Error(), "s3cret-pw") {
		t.Fatalf("refusal leaked the password: %v", err)
	}
	if _, err := svc.store.GetInstance(ctx, externalConnectInstanceUID); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("refused connect left a row: %v", err)
	}
}

// 凭据错误:上游 401 走既有归一(backend_auth_invalid,DEPENDENCY_BLOCKED
// ——客户端 naslo 会话本身是好的,401 绝不透传)。
func TestConnectExternalInstanceRefusesBadCredential(t *testing.T) {
	svc, up, _ := connectFixture(t)
	ctx := context.Background()

	_, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: up.srv.URL, Email: "operator@example.com", Password: "wrong",
	})
	if !isCodeT(t, err, errs.CodeDependencyBlocked) || photosWordOf(err) != photosBackendAuthInvalid {
		t.Fatalf("bad credential = %v, want DEPENDENCY_BLOCKED + backend_auth_invalid", err)
	}
	if _, err := svc.store.GetInstance(ctx, externalConnectInstanceUID); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("refused connect left a row: %v", err)
	}
}

// 形状门:基址必须绝对 http(s)、必填;凭据必填。坏形状零网络副作用、
// 零行。
func TestConnectExternalInstanceShapeGate(t *testing.T) {
	svc, up, _ := connectFixture(t)
	ctx := context.Background()
	for _, bad := range []string{"127.0.0.1:2283", "ftp://127.0.0.1:2283", "/relative", "http://", "  "} {
		if _, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
			BaseURL: bad, Email: "operator@example.com", Password: "s3cret-pw",
		}); !isCodeT(t, err, errs.CodeSchemaInvalid) {
			t.Fatalf("base url %q = %v, want typed SCHEMA_INVALID", bad, err)
		}
	}
	if _, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: up.srv.URL, Password: "s3cret-pw",
	}); !isCodeT(t, err, errs.CodeSchemaInvalid) {
		t.Fatalf("missing email = %v, want typed SCHEMA_INVALID", err)
	}
	if _, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: up.srv.URL, Email: "operator@example.com",
	}); !isCodeT(t, err, errs.CodeSchemaInvalid) {
		t.Fatalf("missing password = %v, want typed SCHEMA_INVALID", err)
	}
	if _, err := svc.store.GetInstance(ctx, externalConnectInstanceUID); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("shape-refused connect left a row: %v", err)
	}
}

// 任意主机准入:connect 的基址是操作员连接意图(用户自有实例可以在任何
// 主机),形状门不限定回环——托管面的回环-only 规则在 contentcore 侧未
// 动。判据取"形状门放行之后才可能发生的失败形态"(可达性/契约),绝不
// 是 SCHEMA_INVALID。
func TestConnectExternalInstanceAdmitsAnyHost(t *testing.T) {
	svc, _, _ := connectFixture(t)
	ctx := context.Background()

	_, err := svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: "http://naslo-host.invalid:2283", Email: "operator@example.com", Password: "s3cret-pw",
	})
	if err == nil {
		t.Fatal("an unreachable host was accepted")
	}
	if isCodeT(t, err, errs.CodeSchemaInvalid) {
		t.Fatalf("non-loopback host refused at the shape gate: %v (the connect verb admits any host)", err)
	}
	if !isCodeT(t, err, errs.CodeDependencyBlocked) {
		t.Fatalf("unreachable host = %v, want the typed unreachable vocabulary", err)
	}
	if _, err := svc.store.GetInstance(ctx, externalConnectInstanceUID); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("failed connect left a row: %v", err)
	}
}
