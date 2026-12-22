package immich

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// store_test.go — 协调状态持久面的钉测(真控制库:Bootstrap 迁移到链尾,
// v030 表契约在真实 DDL 上兑现;不 mock SQL)。纪律与 jellyfin store 同
// 款:写后读回、RowsAffected 两段式、typed NOT_FOUND。

func newStoreDB(t *testing.T) *Store {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      t.TempDir() + "/control.db",
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewStore(db)
}

func sampleInstance(uid string) InstanceState {
	now := nowStamp(time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC))
	return InstanceState{
		AppInstanceUID:      uid,
		BackendInstanceID:   "inst-fingerprint-1",
		BackendVersion:      "3.2.4",
		SupportedContract:   "3.2.4",
		ManagementSecretRef: "sec-mgmt",
		BootstrapSecretRef:  "sec-boot",
		AllowSetupBaseline:  InitialSetupBaseline(),
		ConfigFingerprint:   "3.2.4/inst-fingerprint-1",
		CreatedAt:           now,
		UpdatedAt:           now,
	}
}

// 实例登记:写后读回逐列一致;初始化基线恒 closed(§6.3);登记表列出
// 全部实例(Photos 面解析唯一实例的读法)。多行是存量楔死库的形状:
// naslo-6spr4 起 PutInstance 同事务拒绝异键登记,API 造不出第二行——
// raw SQL 种入,ListInstances 的多行读法照钉。
func TestStoreInstanceRoundTrip(t *testing.T) {
	s := newStoreDB(t)
	ctx := context.Background()

	st, err := s.PutInstance(ctx, sampleInstance("app-1"))
	if err != nil {
		t.Fatalf("put instance: %v", err)
	}
	if st.AllowSetupBaseline != SetupClosed {
		t.Fatalf("initial baseline = %q, want %q (§6.3)", st.AllowSetupBaseline, SetupClosed)
	}
	got, err := s.GetInstance(ctx, "app-1")
	if err != nil {
		t.Fatalf("get instance: %v", err)
	}
	if got != st {
		t.Fatalf("read-back mismatch:\n got %+v\nwant %+v", got, st)
	}

	if err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO immich_instances
			 (app_instance_uid, backend_instance_id, backend_version, supported_contract,
			  management_secret_ref, bootstrap_secret_ref, allow_setup_baseline,
			  config_fingerprint, created_at, updated_at, base_url)
			 VALUES ('app-2','inst-fingerprint-2','3.2.4','3.2.4','sec-mgmt-2','sec-boot-2','closed','fp-2',?,?,'')`,
			nowStamp(time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC)),
			nowStamp(time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC)))
		return err
	}); err != nil {
		t.Fatalf("seed second instance row: %v", err)
	}
	list, err := s.ListInstances(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v err=%v, want 2 instances", list, err)
	}
}

// naslo-6spr4:PutInstance 与"恰好一个实例"策略同事务互斥——异键行在场
// = typed ALREADY_EXISTS 且零副作用(写事务回滚);同键重入(幂等重登
// 记/VerifyInstance 契约前进/connect 固定键收敛)不受影响。
func TestStorePutInstanceRejectsForeignInstanceRow(t *testing.T) {
	s := newStoreDB(t)
	ctx := context.Background()
	if _, err := s.PutInstance(ctx, sampleInstance("app-1")); err != nil {
		t.Fatalf("put first instance: %v", err)
	}
	if _, err := s.PutInstance(ctx, sampleInstance("app-2")); !isCode(err, errs.CodeAlreadyExists) {
		t.Fatalf("foreign-uid put = %v, want typed ALREADY_EXISTS", err)
	}
	if list, err := s.ListInstances(ctx); err != nil || len(list) != 1 {
		t.Fatalf("rows after refused put = %d (err %v), want exactly 1 (refusal must be side-effect free)", len(list), err)
	}
	if _, err := s.PutInstance(ctx, sampleInstance("app-1")); err != nil {
		t.Fatalf("same-uid re-put must stay idempotent: %v", err)
	}
}

// 词表外基线进不了持久面(准入在写事务之前 typed 拒)。
func TestStoreInstanceRejectsForeignBaseline(t *testing.T) {
	s := newStoreDB(t)
	st := sampleInstance("app-1")
	st.AllowSetupBaseline = "wide-open"
	if _, err := s.PutInstance(context.Background(), st); !isCode(err, errs.CodeSchemaInvalid) {
		t.Fatalf("foreign baseline err = %v, want typed SCHEMA_INVALID", err)
	}
}

// §6.3 基线转移:closed→open→closed 合法;open→open 幂等;不存在实例
// typed NOT_FOUND;读回值是权威(写后读回)。
func TestStoreSetupBaselineTransitions(t *testing.T) {
	s := newStoreDB(t)
	ctx := context.Background()
	if _, err := s.PutInstance(ctx, sampleInstance("app-1")); err != nil {
		t.Fatalf("put instance: %v", err)
	}

	st, err := s.SetSetupBaseline(ctx, "app-1", SetupOpen)
	if err != nil || st.AllowSetupBaseline != SetupOpen {
		t.Fatalf("open transition = %+v err=%v", st, err)
	}
	if _, err := s.SetSetupBaseline(ctx, "app-1", SetupClosed); err != nil {
		t.Fatalf("close transition: %v", err)
	}
	// 全部合法组合钉死(同词自转移幂等;open↔closed 是受控恢复的两腿),
	// 词表外目标一律拒绝。
	for _, tr := range [][2]string{
		{SetupClosed, SetupOpen},
		{SetupOpen, SetupClosed},
		{SetupOpen, SetupOpen},
		{SetupClosed, SetupClosed},
	} {
		if !ValidSetupTransition(tr[0], tr[1]) {
			t.Fatalf("transition %s→%s refused, want valid", tr[0], tr[1])
		}
	}
	if ValidSetupTransition(SetupClosed, "wide-open") {
		t.Fatalf("foreign word accepted as a transition target")
	}

	if _, err := s.SetSetupBaseline(ctx, "app-absent", SetupOpen); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("absent instance err = %v, want typed NOT_FOUND", err)
	}
}

// §6.4 映射:principal → Immich user UUID → 密封口令引用,三列都要在
// 读回里;缺席是 typed NOT_FOUND + photosError=mapping_missing。
func TestStoreUserMappingRoundTrip(t *testing.T) {
	s := newStoreDB(t)
	ctx := context.Background()

	m, err := s.PutUserMapping(ctx, UserMapping{
		AppInstanceUID:    "app-1",
		PrincipalUID:      "principal-1",
		BackendUserID:     "uuid-1",
		BackendEmail:      "naslo-principal-1@users.invalid",
		BackendName:       "alice",
		PasswordSecretRef: "sec-pw-1",
		UpdatedAt:         nowStamp(time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC)),
	})
	if err != nil {
		t.Fatalf("put mapping: %v", err)
	}
	got, err := s.GetUserMapping(ctx, "app-1", "principal-1")
	if err != nil {
		t.Fatalf("get mapping: %v", err)
	}
	if got != m || got.PasswordSecretRef != "sec-pw-1" {
		t.Fatalf("read-back mismatch: %+v vs %+v", got, m)
	}
	list, err := s.ListUserMappings(ctx, "app-1")
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v err=%v", list, err)
	}

	_, err = s.GetUserMapping(ctx, "app-1", "principal-absent")
	if !isCode(err, errs.CodeNotFound) {
		t.Fatalf("absent mapping err = %v, want typed NOT_FOUND", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["photosError"] != "mapping_missing" {
		t.Fatalf("absent mapping is not the mapping_missing shape: %v", err)
	}
}

// §6.5 会话绑定:upsert 读回;撤销 = 删行且幂等;删后读回缺席
// (NOT_FOUND + mapping_missing)。
func TestStoreSessionBindingLifecycle(t *testing.T) {
	s := newStoreDB(t)
	ctx := context.Background()

	b, err := s.PutSessionBinding(ctx, SessionBinding{
		SessionID:         "naslo-session-1",
		AppInstanceUID:    "app-1",
		PrincipalUID:      "principal-1",
		BackendSessionRef: "sec-tok-1",
		UpdatedAt:         nowStamp(time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC)),
	})
	if err != nil {
		t.Fatalf("put binding: %v", err)
	}
	got, err := s.GetSessionBinding(ctx, "naslo-session-1")
	if err != nil || got != b {
		t.Fatalf("read-back = %+v err=%v, want %+v", got, err, b)
	}

	// 同 session 重建绑定(重新登录):upsert 覆盖并读回新值。
	rebound, err := s.PutSessionBinding(ctx, SessionBinding{
		SessionID:         "naslo-session-1",
		AppInstanceUID:    "app-1",
		PrincipalUID:      "principal-1",
		BackendSessionRef: "sec-tok-2",
		UpdatedAt:         nowStamp(time.Date(2026, 10, 5, 9, 30, 0, 0, time.UTC)),
	})
	if err != nil || rebound.BackendSessionRef != "sec-tok-2" {
		t.Fatalf("rebind = %+v err=%v", rebound, err)
	}

	if err := s.DeleteSessionBinding(ctx, "naslo-session-1"); err != nil {
		t.Fatalf("delete binding: %v", err)
	}
	if err := s.DeleteSessionBinding(ctx, "naslo-session-1"); err != nil {
		t.Fatalf("idempotent delete: %v", err)
	}
	_, err = s.GetSessionBinding(ctx, "naslo-session-1")
	if !isCode(err, errs.CodeNotFound) {
		t.Fatalf("post-delete err = %v, want typed NOT_FOUND", err)
	}
}

// isCode 由 service.go 的生产助手提供(同包共享,不再独立声明)。

// v036 撤销事实(naslo-6xx.9;README §4.3:150):写后读回逐列一致;重复
// Put 幂等覆盖 revoked_at(撤销不是可重复授予,但重复执行不报错);缺席
// typed NOT_FOUND(未撤销是正常路径,入口门只判命中)。
func TestStoreAccessRevocationLifecycle(t *testing.T) {
	s := newStoreDB(t)
	ctx := context.Background()

	r, err := s.PutAccessRevocation(ctx, AccessRevocation{
		AppInstanceUID: "app-1",
		PrincipalUID:   "principal-1",
		RevokedAt:      nowStamp(time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)),
	})
	if err != nil {
		t.Fatalf("put revocation: %v", err)
	}
	got, err := s.GetAccessRevocation(ctx, "app-1", "principal-1")
	if err != nil || got != r {
		t.Fatalf("read-back = %+v err=%v, want %+v", got, err, r)
	}

	// 重复撤销幂等覆盖 revoked_at。
	r2, err := s.PutAccessRevocation(ctx, AccessRevocation{
		AppInstanceUID: "app-1",
		PrincipalUID:   "principal-1",
		RevokedAt:      nowStamp(time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)),
	})
	if err != nil {
		t.Fatalf("repeat put: %v", err)
	}
	if r2.RevokedAt == r.RevokedAt {
		t.Fatal("repeated put did not overwrite revoked_at")
	}
	if got, err := s.GetAccessRevocation(ctx, "app-1", "principal-1"); err != nil || got != r2 {
		t.Fatalf("read-back after overwrite = %+v err=%v, want %+v", got, err, r2)
	}

	_, err = s.GetAccessRevocation(ctx, "app-1", "principal-absent")
	if !isCode(err, errs.CodeNotFound) {
		t.Fatalf("absent revocation err = %v, want typed NOT_FOUND", err)
	}
}

// 主体级绑定读法/摘除(撤销/禁用腿的持久面):跨主体隔离(删 A 不动
// B)、写后重查、0 行删除幂等成立。
func TestStorePrincipalBindingIsolation(t *testing.T) {
	s := newStoreDB(t)
	ctx := context.Background()
	stamp := nowStamp(time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC))
	put := func(sessionID, principalUID string) {
		t.Helper()
		if _, err := s.PutSessionBinding(ctx, SessionBinding{
			SessionID:         sessionID,
			AppInstanceUID:    "app-1",
			PrincipalUID:      principalUID,
			BackendSessionRef: "sec-" + sessionID,
			UpdatedAt:         stamp,
		}); err != nil {
			t.Fatalf("put binding %s: %v", sessionID, err)
		}
	}
	put("sess-a1", "prn-a")
	put("sess-a2", "prn-a")
	put("sess-b1", "prn-b")

	list, err := s.ListSessionBindingsOfPrincipal(ctx, "app-1", "prn-a")
	if err != nil || len(list) != 2 {
		t.Fatalf("list prn-a = %+v err=%v, want 2 bindings", list, err)
	}
	n, err := s.DeletePrincipalSessionBindings(ctx, "app-1", "prn-a")
	if err != nil || n != 2 {
		t.Fatalf("delete prn-a = %d err=%v, want 2", n, err)
	}
	if left, err := s.ListSessionBindingsOfPrincipal(ctx, "app-1", "prn-a"); err != nil || len(left) != 0 {
		t.Fatalf("post-delete list prn-a = %+v err=%v, want 0", left, err)
	}
	// 跨主体隔离:prn-b 的绑定不动。
	if other, err := s.ListSessionBindingsOfPrincipal(ctx, "app-1", "prn-b"); err != nil || len(other) != 1 {
		t.Fatalf("list prn-b = %+v err=%v, want 1 (跨主体隔离)", other, err)
	}
	// 0 行删除幂等。
	if n, err := s.DeletePrincipalSessionBindings(ctx, "app-1", "prn-a"); err != nil || n != 0 {
		t.Fatalf("idempotent delete = %d err=%v, want 0", n, err)
	}
}

// DeleteInstance:摘行 + 销毁实例行铸出的两个密封凭据信封(naslo-z7qd,与
// jellyfin store_test 同批同形状);行缺席 = 幂等成功。
func TestStoreDeleteInstance(t *testing.T) {
	s := newStoreDB(t)
	ctx := context.Background()
	if _, err := s.PutInstance(ctx, sampleInstance("app-1")); err != nil {
		t.Fatalf("put instance: %v", err)
	}
	seedSecret(t, s, "sec-mgmt", PurposeManagement)
	seedSecret(t, s, "sec-boot", PurposeBootstrap)

	if err := s.DeleteInstance(ctx, "app-1"); err != nil {
		t.Fatalf("delete instance: %v", err)
	}
	if _, err := s.GetInstance(ctx, "app-1"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("get after delete = %v, want typed NOT_FOUND", err)
	}
	if rows := secretRows(t, s); rows != 0 {
		t.Fatalf("sealed credential envelopes survived the delete: %d rows", rows)
	}
	if err := s.DeleteInstance(ctx, "app-1"); err != nil {
		t.Fatalf("second delete = %v, want idempotent success", err)
	}
	if err := s.DeleteInstance(ctx, "app-never-existed"); err != nil {
		t.Fatalf("delete of an absent instance = %v, want idempotent success", err)
	}
}

// seedSecret / secretRows 是密封凭据信封(secret_blobs)的测试夹具:只关心
// "行在与不在",不关心信封内容——销毁腿按引用定位。
func seedSecret(t *testing.T, s *Store, ref, purpose string) {
	t.Helper()
	if err := s.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(context.Background(),
			`INSERT INTO secret_blobs (secret_uid, purpose, version, key_generation, envelope, updated_at)
			 VALUES (?, ?, 1, 1, x'00', ?)`, ref, purpose, nowStamp(time.Now().UTC()))
		return err
	}); err != nil {
		t.Fatalf("seed secret %s: %v", ref, err)
	}
}

func secretRows(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT count(*) FROM secret_blobs`).Scan(&n)
	}); err != nil {
		t.Fatalf("count secrets: %v", err)
	}
	return n
}
