package jellyfin

// connect_test.go — §4.1 路径 (a) connect-existing 的钉测(naslo-l52m):
// 用户已运行实例的连接登记。覆盖:快乐路径(行落库 + base_url 登记 +
// 管理 key 密封可开 + 零初始化写入)、已登记拒绝(两条产品路径互相挡:
// connect 后再 connect / 再托管安装都 typed ALREADY_EXISTS)、上游未初
// 始化的诚实拒绝、契约外版本的拒绝、非管理员账户的可行动拒绝、基址/
// 凭据形状门,以及「任意主机准入」(connect 的基址是操作员意图,不受
// 托管面的回环-only 约束——那条规则在 contentcore 侧逐字未动)。

import (
	"context"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// connectFixture 造一个"用户已运行且已完成初始化"的实例形状:上游有一
// 个真实管理员账户(调用方凭据),启动向导已完成。
func connectFixture(t *testing.T) *serviceFixture {
	t.Helper()
	fx := newServiceFixture(t)
	fx.up.startupDone.Store(true)
	fx.up.seedAdmin("operator", "s3cret-pw")
	return fx
}

func TestConnectExternalInstanceFlow(t *testing.T) {
	fx := newServiceFixture(t)
	// 被连的是"另一个主机上的用户实例"(与装配解析器指向的上游不同):
	// 已完成初始化 + 有一个真实管理员账户。
	other := newFakeUpstream(t)
	other.startupDone.Store(true)
	other.seedAdmin("operator", "s3cret-pw")
	ctx := context.Background()

	st, err := fx.svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: other.srv.URL + "/", Username: "operator", Password: "s3cret-pw",
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	// 登记事实:身份/版本/契约来自探针,基址归一化后进行(尾斜杠去除)。
	if st.AppInstanceUID != externalConnectInstanceUID {
		t.Fatalf("app instance uid = %q, want the stable external key %q", st.AppInstanceUID, externalConnectInstanceUID)
	}
	if st.BackendInstanceID != "srv-1" || st.BackendVersion != "12.1.0" || st.SupportedContract != SupportedContract {
		t.Fatalf("instance identity/version/contract = %+v", st)
	}
	if st.BaseURL != other.srv.URL {
		t.Fatalf("registered base url = %q, want the normalized %q", st.BaseURL, other.srv.URL)
	}
	// 零初始化写入:connect 一次都不许碰 /Startup/*(§4.1 逐字)。
	if n := other.startupWriteCount(); n != 0 {
		t.Fatalf("startup writes = %d, want 0 (connect must not initialize)", n)
	}
	// 没有 bootstrap 密码(外部实例没有 naslo 铸造的恢复凭据)。
	if st.BootstrapSecretRef != "" {
		t.Fatalf("bootstrap secret ref = %q, want empty (no bootstrap password on the connect path)", st.BootstrapSecretRef)
	}
	// 管理 key 密封落库且可按 management purpose 开回。
	key, err := fx.sealer.Open(ctx, st.ManagementSecretRef, PurposeManagement)
	if err != nil || !strings.HasPrefix(string(key), "key-") {
		t.Fatalf("management key not sealed/openable: %q %v", key, err)
	}
	// 写后读回(原则 1):登记以持久面读回值为准。
	after, err := fx.store.GetInstance(ctx, externalConnectInstanceUID)
	if err != nil || after != st {
		t.Fatalf("registration not persisted verbatim: %+v err=%v, want %+v", after, err, st)
	}
	// 实例行优先寻址(naslo-27se):关闭装配解析器指向的上游后,控制面仍
	// 按登记的基址成功——回落解析器只会连接拒绝。
	fx.up.srv.Close()
	if _, err := fx.svc.VerifyInstance(ctx, externalConnectInstanceUID); err != nil {
		t.Fatalf("verify via the registered base url: %v", err)
	}
}

// 恰好一个实例策略:connect 之后再 connect / 再走托管安装都 typed
// ALREADY_EXISTS(后者是 naslo-l52m 补的楔死口:两条路径按行存在性互相
// 挡,不再各写各的行)。
func TestConnectExternalInstanceRefusesWhenRegistered(t *testing.T) {
	fx := connectFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: fx.up.srv.URL, Username: "operator", Password: "s3cret-pw",
	}); err != nil {
		t.Fatalf("connect: %v", err)
	}
	before, err := fx.store.GetInstance(ctx, externalConnectInstanceUID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := fx.svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: fx.up.srv.URL, Username: "operator", Password: "s3cret-pw",
	}); !isCode(err, errs.CodeAlreadyExists) {
		t.Fatalf("second connect = %v, want typed ALREADY_EXISTS", err)
	}
	// 托管安装路径同样被挡(不同 appInstanceUID 也不放行——否则第二份登
	// 记会把恰好一个实例策略楔死)。
	if _, err := fx.svc.InitializeInstance(ctx, "app-managed-1", fx.up.srv.URL); !isCode(err, errs.CodeAlreadyExists) {
		t.Fatalf("managed install after connect = %v, want typed ALREADY_EXISTS", err)
	}
	list, err := fx.store.ListInstances(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("instance rows = %d (err %v), want exactly 1", len(list), err)
	}
	after, err := fx.store.GetInstance(ctx, externalConnectInstanceUID)
	if err != nil || after != before {
		t.Fatalf("refused connect mutated the row: %+v -> %+v", before, after)
	}
	if n := fx.up.startupWriteCount(); n != 0 {
		t.Fatalf("startup writes = %d, want 0 (refusals must not initialize)", n)
	}
}

// 上游未初始化(启动向导未完成):诚实拒绝 + 指路(完成上游设置或用托管
// 安装),不把"未就绪"假装成"凭据错误",也不写任何行。
func TestConnectExternalInstanceRefusesUninitializedUpstream(t *testing.T) {
	fx := newServiceFixture(t) // startupDone 缺省 false
	ctx := context.Background()
	fx.up.seedAdmin("operator", "s3cret-pw")

	_, err := fx.svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: fx.up.srv.URL, Username: "operator", Password: "s3cret-pw",
	})
	if !isCode(err, errs.CodeDependencyBlocked) || mediaState(err) != stateBackendUnavailable {
		t.Fatalf("uninitialized upstream = %v, want DEPENDENCY_BLOCKED + backend_unavailable", err)
	}
	if !strings.Contains(err.Error(), "startup wizard") {
		t.Fatalf("refusal must name the honest cause: %v", err)
	}
	if _, err := fx.store.GetInstance(ctx, externalConnectInstanceUID); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("refused connect left a row: %v", err)
	}
	if n := fx.up.startupWriteCount(); n != 0 {
		t.Fatalf("startup writes = %d, want 0", n)
	}
}

// 契约外版本:ProbeInstance 的 fail-closed 判定(README §10.1:未知版本
// 不能仅因健康端点成功就标记兼容),typed backend_contract_mismatch。
func TestConnectExternalInstanceRefusesContractMismatch(t *testing.T) {
	fx := connectFixture(t)
	fx.up.setProbeVersion("12.2.0")
	ctx := context.Background()

	_, err := fx.svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: fx.up.srv.URL, Username: "operator", Password: "s3cret-pw",
	})
	if !isCode(err, errs.CodeDependencyBlocked) || mediaState(err) != stateBackendContractMismatch {
		t.Fatalf("out-of-line version = %v, want DEPENDENCY_BLOCKED + backend_contract_mismatch", err)
	}
	if !strings.Contains(err.Error(), "12.2.0") {
		t.Fatalf("refusal must carry the observed version: %v", err)
	}
	if _, err := fx.store.GetInstance(ctx, externalConnectInstanceUID); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("refused connect left a row: %v", err)
	}
}

// 非管理员账户:能登录但不具备管理面资格(管理 key 只能由管理员铸造)——
// 可行动的 typed 拒绝(换个管理员账户),不是 generic 失败。
func TestConnectExternalInstanceRefusesNonAdminAccount(t *testing.T) {
	fx := newServiceFixture(t)
	fx.up.startupDone.Store(true)
	fx.up.users["u-admin"] = map[string]any{"Name": "operator", "Policy": defaultPolicy()}
	fx.up.authOK["operator"] = "s3cret-pw"
	ctx := context.Background()

	_, err := fx.svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: fx.up.srv.URL, Username: "operator", Password: "s3cret-pw",
	})
	if !isCode(err, errs.CodeDependencyBlocked) || mediaState(err) != stateBackendAuthInvalid {
		t.Fatalf("non-admin account = %v, want DEPENDENCY_BLOCKED + backend_auth_invalid", err)
	}
	if !strings.Contains(err.Error(), "not an administrator") {
		t.Fatalf("refusal must name the actionable cause: %v", err)
	}
	// 口令永不进错误(details 只带观测词,不带凭据)。
	if strings.Contains(err.Error(), "s3cret-pw") {
		t.Fatalf("refusal leaked the password: %v", err)
	}
	if _, err := fx.store.GetInstance(ctx, externalConnectInstanceUID); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("refused connect left a row: %v", err)
	}
}

// 凭据错误:上游 401 走既有归一(backend_auth_invalid,DEPENDENCY_BLOCKED
// ——客户端 naslo 会话本身是好的,401 绝不透传)。
func TestConnectExternalInstanceRefusesBadCredential(t *testing.T) {
	fx := connectFixture(t)
	ctx := context.Background()

	_, err := fx.svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: fx.up.srv.URL, Username: "operator", Password: "wrong",
	})
	if !isCode(err, errs.CodeDependencyBlocked) || mediaState(err) != stateBackendAuthInvalid {
		t.Fatalf("bad credential = %v, want DEPENDENCY_BLOCKED + backend_auth_invalid", err)
	}
	if _, err := fx.store.GetInstance(ctx, externalConnectInstanceUID); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("refused connect left a row: %v", err)
	}
}

// 形状门:基址必须绝对 http(s)、必填;凭据必填。坏形状零网络副作用、
// 零行。
func TestConnectExternalInstanceShapeGate(t *testing.T) {
	fx := connectFixture(t)
	ctx := context.Background()
	for _, bad := range []string{"127.0.0.1:8096", "ftp://127.0.0.1:8096", "/relative", "http://", "  "} {
		if _, err := fx.svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
			BaseURL: bad, Username: "operator", Password: "s3cret-pw",
		}); !isCode(err, errs.CodeSchemaInvalid) {
			t.Fatalf("base url %q = %v, want typed SCHEMA_INVALID", bad, err)
		}
	}
	if _, err := fx.svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: fx.up.srv.URL, Password: "s3cret-pw",
	}); !isCode(err, errs.CodeSchemaInvalid) {
		t.Fatalf("missing username = %v, want typed SCHEMA_INVALID", err)
	}
	if _, err := fx.svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: fx.up.srv.URL, Username: "operator",
	}); !isCode(err, errs.CodeSchemaInvalid) {
		t.Fatalf("missing password = %v, want typed SCHEMA_INVALID", err)
	}
	if _, err := fx.store.GetInstance(ctx, externalConnectInstanceUID); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("shape-refused connect left a row: %v", err)
	}
}

// 任意主机准入:connect 的基址是操作员连接意图(用户自有实例可以在任何
// 主机),形状门不限定回环——托管面的回环-only 规则在 contentcore 侧未
// 动。判据取"形状门放行之后才可能发生的失败形态"(可达性/契约),绝不
// 是 SCHEMA_INVALID。
func TestConnectExternalInstanceAdmitsAnyHost(t *testing.T) {
	fx := connectFixture(t)
	ctx := context.Background()

	_, err := fx.svc.ConnectExternalInstance(ctx, ExternalConnectSpec{
		BaseURL: "http://naslo-host.invalid:8096", Username: "operator", Password: "s3cret-pw",
	})
	if err == nil {
		t.Fatal("an unreachable host was accepted")
	}
	if isCode(err, errs.CodeSchemaInvalid) {
		t.Fatalf("non-loopback host refused at the shape gate: %v (the connect verb admits any host)", err)
	}
	if !isCode(err, errs.CodeDependencyBlocked) {
		t.Fatalf("unreachable host = %v, want the typed unreachable vocabulary", err)
	}
	if _, err := fx.store.GetInstance(ctx, externalConnectInstanceUID); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("failed connect left a row: %v", err)
	}
}
