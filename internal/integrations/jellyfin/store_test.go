package jellyfin

// store_test.go — 协调状态持久面的钉测(真控制库:Bootstrap 迁移到链尾,
// v025/v079 表契约在真实 DDL 上兑现;不 mock SQL)。与 immich store_test
// 同款纪律:写后读回、RowsAffected 两段式、typed NOT_FOUND。
//
// naslo-z7qd:DeleteInstance(PutInstance 的逆动词)的钉测——摘行、销毁实例
// 行铸出的两个密封凭据信封、行缺席的幂等。

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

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
		BackendInstanceID:   "server-id-1",
		BackendVersion:      "12.1.0",
		SupportedContract:   SupportedContract,
		ManagementSecretRef: "sec-mgmt",
		BootstrapSecretRef:  "sec-boot",
		ConfigFingerprint:   "fingerprint-1",
		BaseURL:             "http://127.0.0.1:8096",
		CreatedAt:           now,
		UpdatedAt:           now,
	}
}

// seedSecret 落一个密封凭据信封(secret_blobs 行;本测试只关心"行在与不
// 在",不关心信封内容——销毁腿按引用定位)。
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

// DeleteInstance:摘行 + 销毁实例行铸出的两个密封凭据信封(行与信封同生共
// 死);行缺席 = 幂等成功(0 行,重进不是错误)。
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
	// 幂等:行本已缺席 = 成功(0 行)。
	if err := s.DeleteInstance(ctx, "app-1"); err != nil {
		t.Fatalf("second delete = %v, want idempotent success", err)
	}
	if err := s.DeleteInstance(ctx, "app-never-existed"); err != nil {
		t.Fatalf("delete of an absent instance = %v, want idempotent success", err)
	}
}

// 逆动词之后可重新登记(naslo-z7qd 的"卸载后重装走 resume-by-name"在
// Core 侧的形状):InitializeInstance 的 GetInstance 门重新看到缺席。
func TestStoreDeleteInstanceAllowsReRegistration(t *testing.T) {
	s := newStoreDB(t)
	ctx := context.Background()
	if _, err := s.PutInstance(ctx, sampleInstance("app-1")); err != nil {
		t.Fatalf("put instance: %v", err)
	}
	if err := s.DeleteInstance(ctx, "app-1"); err != nil {
		t.Fatalf("delete instance: %v", err)
	}
	st, err := s.PutInstance(ctx, sampleInstance("app-1"))
	if err != nil {
		t.Fatalf("re-put after delete: %v", err)
	}
	if st.AppInstanceUID != "app-1" {
		t.Fatalf("re-registered instance = %+v", st)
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

// naslo-au18 属主登记行:写后读回、幂等 upsert、缺席 typed NOT_FOUND、
// 删除幂等且读回缺席才结算(v080 表契约在真实 DDL 上兑现)。
func TestStoreCollectionOwnership(t *testing.T) {
	s := newStoreDB(t)
	ctx := context.Background()
	if _, err := s.GetCollectionOwnership(ctx, "app-1", "coll-1"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent ownership = %v, want typed NOT_FOUND", err)
	}
	o := CollectionOwnership{
		AppInstanceUID: "app-1", CollectionID: "coll-1", BackendUserID: "u-2",
		UpdatedAt: nowStamp(time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC)),
	}
	got, err := s.PutCollectionOwnership(ctx, o)
	if err != nil || got != o {
		t.Fatalf("put ownership = %+v err=%v, want %+v", got, err, o)
	}
	// 同键 upsert 覆盖属主(登记面幂等,值以后写为准)。
	o2 := o
	o2.BackendUserID = "u-3"
	if got, err = s.PutCollectionOwnership(ctx, o2); err != nil || got != o2 {
		t.Fatalf("re-put ownership = %+v err=%v, want %+v", got, err, o2)
	}
	// 不同实例的同名合集 ID 互不串(主键含 app_instance_uid)。
	if _, err := s.GetCollectionOwnership(ctx, "app-2", "coll-1"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("cross-instance ownership leaked: %v", err)
	}
	if err := s.DeleteCollectionOwnership(ctx, "app-1", "coll-1"); err != nil {
		t.Fatalf("delete ownership: %v", err)
	}
	// 幂等:行本已缺席 = 成功(0 行)。
	if err := s.DeleteCollectionOwnership(ctx, "app-1", "coll-1"); err != nil {
		t.Fatalf("second delete = %v, want idempotent success", err)
	}
	if _, err := s.GetCollectionOwnership(ctx, "app-1", "coll-1"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("ownership after delete = %v, want typed NOT_FOUND", err)
	}
}
