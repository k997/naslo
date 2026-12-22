package jellyfin

// provisioning_test.go — naslo-ykch 供给收敛钉测(镜像 immich naslo-c4yr
// 的 service_test 形状):同一 (实例,主体) 供给拒绝重叠执行、CreateUser
// 后本地半途失败的 OPERATION_UNCERTAIN 三态(重试收敛,不盲重试)、映射
// 缺席先按内部登录名探测上游既有用户(占用内部登录名的管理员 = 非供给
// 产物,typed 拒绝接管)。
//
// 重名楔死事实(真容器 12.1.0 实钉,2026-10-20,证据见 vertical_test.go
// 真容器腿):上游对重名 POST /Users/New 回 HTTP 400——修前行为 = 半途
// 失败后重试再建同名,确定性 400,principal 楔死无产品路径恢复(与
// immich v3.2.4 "Email is not available" 同形)。

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// mappingTableDDL 读回映射表的建表语句(测试内 drop 后原样重建的机械
// 依据;不手抄 DDL,防与迁移漂移)。
func mappingTableDDL(t *testing.T, db *sqlite.DB) string {
	t.Helper()
	var ddl string
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT sql FROM sqlite_master WHERE type='table' AND name='jellyfin_user_mappings'`).Scan(&ddl)
	}); err != nil {
		t.Fatalf("capture mapping table ddl: %v", err)
	}
	if ddl == "" {
		t.Fatal("mapping table ddl is empty")
	}
	return ddl
}

func execMutate(t *testing.T, db *sqlite.DB, stmt string) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(context.Background(), stmt)
		return err
	}); err != nil {
		t.Fatalf("exec %q: %v", stmt, err)
	}
}

// mustInitialize 折叠各测共用前置(实例初始化)。
func mustInitialize(t *testing.T, fx *serviceFixture) {
	t.Helper()
	if _, err := fx.svc.InitializeInstance(context.Background(), fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
}

// naslo-ykch 并发供给互斥(验收 1):同主体两个 session 并发供给,第二个
// 必须是确定的零副作用拒绝(OPERATION_IN_PROGRESS),不是双双建号。
// 确定性机制:第一个供给停在 POST /Users/New 存储前(onUserCreate 钉点,
// 无 sleep),第二个照常跑完全程;修前红 = 上游两个同名用户。
func TestConcurrentProvisioningSamePrincipalHasZeroOverlap(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	mustInitialize(t, fx)

	parked := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unpark := func() { releaseOnce.Do(func() { close(release) }) }
	defer unpark()                  // 断言失败也必须放行:fake srv.Close() 等全部在途请求
	first := make(chan struct{}, 1) // 缓冲 1 = 只有第一个到达者占坑挂起
	fx.up.onUserCreate = func() {
		select {
		case first <- struct{}{}:
			parked <- struct{}{}
			<-release
		default: // 后续到达者直接放行(不得挂起:Once.Do 会连坐阻塞)
		}
	}

	g1done := make(chan error, 1)
	go func() {
		_, err := fx.svc.EnsureUser(ctx, "naslo-sess-1", "principal-1", "Alice")
		g1done <- err
	}()
	<-parked // 第一个供给已停在 CreateUser 内,映射未写。

	_, err2 := fx.svc.EnsureUser(ctx, "naslo-sess-2", "principal-1", "Alice")
	if !isCode(err2, errs.CodeOperationInProgress) {
		t.Fatalf("overlapping same-principal provisioning = %v, want typed OPERATION_IN_PROGRESS (deterministic zero-side-effect rejection)", err2)
	}
	unpark()
	if err := <-g1done; err != nil {
		t.Fatalf("first provisioning leg: %v", err)
	}
	if got := fx.up.userCreates.Load(); got != 1 {
		t.Fatalf("upstream user creations = %d, want exactly 1 (zero overlapping side effects)", got)
	}
	if _, err := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1"); err != nil {
		t.Fatalf("mapping after converged provisioning: %v", err)
	}
}

// naslo-ykch 半途失败三态 + 收敛(验收 2):CreateUser 成功而 PutUserMapping
// 失败 = typed OPERATION_UNCERTAIN + operation_uncertain(上游用户已建立、
// 映射未落,证据进 details);重试不再建同名(上游重名 400 实钉),先按
// 内部登录名探测发现孤儿 → 轮换后端口令 → 重写映射 → 策略收敛。
func TestEnsureUserHalfFailureIsUncertainAndRetryConverges(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	mustInitialize(t, fx)
	ddl := mappingTableDDL(t, fx.db)
	name := backendUserName("Alice", "principal-1")

	// 确定性半途失败:建号已落后(POST /Users/New 存储后)摘掉映射表。
	fx.up.onUserCreated = func() {
		if err := fx.db.Mutate(context.Background(), func(tx *sql.Tx) error {
			_, err := tx.ExecContext(context.Background(), `DROP TABLE jellyfin_user_mappings`)
			return err
		}); err != nil {
			t.Errorf("drop mapping table: %v", err)
		}
	}
	_, err := fx.svc.EnsureUser(ctx, "naslo-sess-1", "principal-1", "Alice")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain || mediaState(err) != stateOperationUncertain {
		t.Fatalf("half-failed provisioning = %v, want typed OPERATION_UNCERTAIN + operation_uncertain", err)
	}
	if e.Details["principalUid"] != "principal-1" || e.Details["backendName"] != name || e.Details["backendUserID"] == "" {
		t.Fatalf("uncertain error lacks evidence details: %v", e.Details)
	}
	fx.up.onUserCreated = nil
	if got := fx.up.userCreates.Load(); got != 1 {
		t.Fatalf("upstream creations after half-failure = %d, want 1", got)
	}

	// 映射确实未落(表重建后读回缺席 = 可恢复态)。
	execMutate(t, fx.db, ddl)
	if _, err := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1"); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("mapping after half-failure = %v, want typed NOT_FOUND (recoverable)", err)
	}

	// 重试收敛:探测接管,不再建第二个同名用户。
	m, err := fx.svc.EnsureUser(ctx, "naslo-sess-1", "principal-1", "Alice")
	if err != nil {
		t.Fatalf("retry converge: %v", err)
	}
	if got := fx.up.userCreates.Load(); got != 1 {
		t.Fatalf("retry re-created a same-name user: creations=%d, want 1 (adopt, not create; upstream pins duplicate-name as HTTP 400)", got)
	}
	if m.BackendUserID == "" || m.BackendName != name {
		t.Fatalf("converged mapping = %+v, want the adopted orphan %q", m, name)
	}
	if _, rotated := fx.up.passwordResets[m.BackendUserID]; !rotated {
		t.Fatalf("adoption did not rotate the backend password: resets=%v", fx.up.passwordResets)
	}
	// 策略腿同步收敛(§5.3:EnableAllFolders 缺省 true 必须被压掉)。
	policy := fx.up.users[m.BackendUserID]["Policy"].(map[string]any)
	if policy["IsAdministrator"] != false || policy["EnableAllFolders"] != false ||
		policy["EnableContentDownloading"] != false || policy["EnablePublicSharing"] != false {
		t.Fatalf("policy after convergence = %v, want §5.3 pinned keys", policy)
	}
}

// naslo-ykch 诚实降级:内部登录名被管理员用户占用 = 非供给产物,typed
// 拒绝接管(管理员口令轮换越权);不建号、不动该用户、不落映射。
func TestEnsureUserRefusesAdministratorOccupyingInternalName(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	mustInitialize(t, fx)
	name := backendUserName("Alice", "principal-1")
	fx.up.users["u-foreign-admin"] = map[string]any{"Name": name, "Policy": map[string]any{
		"IsAdministrator": true, "EnableAllFolders": true,
		"AuthenticationProviderId": "Default", "PasswordResetProviderId": "Default"}}

	_, err := fx.svc.EnsureUser(ctx, "naslo-sess-1", "principal-1", "Alice")
	if !isCode(err, errs.CodeAlreadyExists) {
		t.Fatalf("administrator occupying the internal login name = %v, want typed ALREADY_EXISTS (refuse takeover)", err)
	}
	if got := fx.up.userCreates.Load(); got != 0 {
		t.Fatalf("refused takeover still created a user: %d", got)
	}
	if len(fx.up.passwordResets) != 0 {
		t.Fatalf("refused takeover still reset a password: %v", fx.up.passwordResets)
	}
	if got, gerr := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1"); !isCode(gerr, errs.CodeNotFound) {
		t.Fatalf("mapping after refusal = %+v err=%v, want typed NOT_FOUND", got, gerr)
	}
}

// naslo-ykch 策略腿半途失败(验收 2 的另一段):CreateUser 与映射都成功而
// SyncUserPolicy 失败 = OPERATION_UNCERTAIN(映射已落是可恢复态);重试经
// 映射在场路径重新同步 §5.3 策略收敛——修前该腿重试直接返回既有映射,
// 策略永不同步,上游缺省策略 EnableAllFolders=true 构成 fail-open。
func TestEnsureUserPolicyLegFailureIsUncertainAndRetryConverges(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	mustInitialize(t, fx)

	fx.up.policyWriteFail = true
	_, err := fx.svc.EnsureUser(ctx, "naslo-sess-1", "principal-1", "Alice")
	if !isCode(err, errs.CodeOperationUncertain) || mediaState(err) != stateOperationUncertain {
		t.Fatalf("policy-leg half-failure = %v, want typed OPERATION_UNCERTAIN + operation_uncertain", err)
	}
	// 可恢复态:映射已落。
	m, gerr := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1")
	if gerr != nil {
		t.Fatalf("mapping after policy-leg failure: %v", gerr)
	}

	fx.up.policyWriteFail = false
	if _, err := fx.svc.EnsureUser(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("retry through the mapped path: %v", err)
	}
	policy := fx.up.users[m.BackendUserID]["Policy"].(map[string]any)
	if policy["EnableAllFolders"] != false || policy["IsAdministrator"] != false ||
		policy["EnableContentDownloading"] != false || policy["EnablePublicSharing"] != false {
		t.Fatalf("policy after retry = %v, want §5.3 pinned keys (fail-open closed)", policy)
	}
}

// naslo-ykch 供给互斥门:同一 (实例,主体) 的供给在飞行中时,重叠供给
// 是确定的零副作用拒绝(OPERATION_IN_PROGRESS),不是结果不明——口令
// 轮换若与并发建号交错,会使映射指向不确定的上游用户(对照 immich
// service_test 的 TestUserProvisioningGateRejectsOverlap 同形)。
func TestUserProvisioningGateRejectsOverlap(t *testing.T) {
	fx := newServiceFixture(t)
	release, err := fx.svc.beginUserProvisioning("app-1", "principal-1")
	if err != nil {
		t.Fatalf("first provisioning leg: %v", err)
	}
	_, err = fx.svc.beginUserProvisioning("app-1", "principal-1")
	if !isCode(err, errs.CodeOperationInProgress) {
		t.Fatalf("overlapping provisioning = %v, want typed OPERATION_IN_PROGRESS", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != userProvisioningOverlapReason {
		t.Fatalf("overlap rejection lacks the fixed reason: %v", e.Details)
	}
	// 不同主体不受影响。
	other, err := fx.svc.beginUserProvisioning("app-1", "principal-2")
	if err != nil {
		t.Fatalf("different principal blocked: %v", err)
	}
	other()
	release()
	after, err := fx.svc.beginUserProvisioning("app-1", "principal-1")
	if err != nil {
		t.Fatalf("provisioning after release: %v", err)
	}
	after()
}

// 互斥门在供给链上的接线:飞行中的供给使同主体 EnsureUser 整链拒绝,
// 零上游副作用(不建号、不探测、不落映射)。
func TestEnsureUserRejectsOverlappingProvisioningWithZeroSideEffects(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	mustInitialize(t, fx)
	release, err := fx.svc.beginUserProvisioning(fx.appUID, "principal-1")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, err = fx.svc.EnsureUser(ctx, "naslo-sess-1", "principal-1", "Alice")
	if !isCode(err, errs.CodeOperationInProgress) {
		t.Fatalf("EnsureUser during in-flight provisioning = %v, want typed OPERATION_IN_PROGRESS", err)
	}
	if got := fx.up.userCreates.Load(); got != 0 {
		t.Fatalf("rejected overlap created upstream users: %d", got)
	}
	if got, gerr := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1"); !isCode(gerr, errs.CodeNotFound) {
		t.Fatalf("mapping after rejected overlap = %+v err=%v, want typed NOT_FOUND", got, gerr)
	}
}

// TestBackendUserNameUTF8SafeTruncation 钉住多字节显示名的截断形状
// (naslo-br69):字节截断会把截点落在 rune 中间,上游收到携带无效 UTF-8
// 的用户名(json 序列化折 U+FFFD,原生 UI 出现替换符)。截断必须在 rune
// 边界收笔,同时不超 32 字节预算。
func TestBackendUserNameUTF8SafeTruncation(t *testing.T) {
	display := strings.Repeat("飞", 40) // 3 字节/rune:40 rune = 120 字节
	name := backendUserName(display, "usr-pin-abc123def456")
	if !utf8.ValidString(name) {
		t.Fatalf("backend user name carries invalid UTF-8: %q", name)
	}
	if suffix := "-" + lastSegment("usr-pin-abc123def456"); !strings.HasSuffix(name, suffix) {
		t.Fatalf("name lost its principal suffix: %q", name)
	}
	base := strings.TrimSuffix(name, "-"+lastSegment("usr-pin-abc123def456"))
	if byteLen := len(base); byteLen > 32 {
		t.Fatalf("base exceeds the 32-byte budget: %d bytes", byteLen)
	}
	if runeCount := len([]rune(base)); runeCount < 10 {
		t.Fatalf("base truncated too aggressively: %d runes", runeCount)
	}
}
