package notify

// 设备登记面验收(naslo-uty.10,§11.3):
//   - 注册铸 id/时间、列表按登记序、注销撤销(未知 id 与越权同为
//     NOT_FOUND,不泄露存在性);
//   - token UNIQUE:重复登记 = 所有权转移(重装登录),id 与 created_at
//     保留,旧主体列表清空;
//   - 形状门:principal/token 必填、长度上界、控制字符与首尾空白拒绝,
//     typed SCHEMA_INVALID 不落半行;
//   - v026 schema 契约:列集合 + CHECK 负例(DDL 与 Go 校验双侧钉死)。
//
// 全程注入时钟,无 sleep;模式沿 rules_store_test.go。

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/migrations"
)

func openDeviceService(t *testing.T) (*Service, *fakeClock, *sqlite.DB) {
	t.Helper()
	db := openControlDB(t)
	ck := newFakeClock()
	return New(Config{DB: db, Clock: ck.Now}), ck, db
}

// openControlDBPath 只给路径不打开——重启存活测试自己开自己关。
func openControlDBPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "control.db")
}

func TestDeviceRegisterListDeregister(t *testing.T) {
	ctx := t.Context()
	svc, ck, _ := openDeviceService(t)

	d1, err := svc.RegisterDevice(ctx, "usr-alice", "tok-phone-1", "Phone")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if !strings.HasPrefix(d1.ID, "pd-") || len(d1.ID) != 25 {
		t.Fatalf("minted id = %q, want pd-* with 25 chars", d1.ID)
	}
	if d1.Principal != "usr-alice" || d1.Token != "tok-phone-1" || d1.Label != "Phone" {
		t.Fatalf("projection lost fields: %+v", d1)
	}
	if !d1.CreatedAt.Equal(ck.now) || !d1.UpdatedAt.Equal(ck.now) {
		t.Fatalf("times not from injected clock: %+v", d1)
	}

	ck.Advance(time.Minute)
	d2, err := svc.RegisterDevice(ctx, "usr-alice", "tok-tv-2", "")
	if err != nil {
		t.Fatalf("register 2: %v", err)
	}

	devices, err := svc.ListDevices(ctx, "usr-alice")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(devices) != 2 || devices[0].ID != d1.ID || devices[1].ID != d2.ID {
		t.Fatalf("list order: want %s,%s got %+v", d1.ID, d2.ID, devices)
	}

	// 注销撤销;注销后不可达(列表只剩一台)。
	if err := svc.DeregisterDevice(ctx, "usr-alice", d1.ID); err != nil {
		t.Fatalf("deregister: %v", err)
	}
	devices, err = svc.ListDevices(ctx, "usr-alice")
	if err != nil {
		t.Fatalf("list after deregister: %v", err)
	}
	if len(devices) != 1 || devices[0].ID != d2.ID {
		t.Fatalf("deregister did not remove the association: %+v", devices)
	}

	// 未知 id typed NOT_FOUND。
	if err := svc.DeregisterDevice(ctx, "usr-alice", "pd-DoesNotExist00000001"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown id: want NOT_FOUND, got %v", err)
	}
	// 越权注销他人设备:同为 NOT_FOUND(不泄露存在性)。
	if err := svc.DeregisterDevice(ctx, "usr-bob", d2.ID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("cross-principal deregister: want NOT_FOUND, got %v", err)
	}
	// bob 看不见 alice 的登记。
	bobDevices, err := svc.ListDevices(ctx, "usr-bob")
	if err != nil {
		t.Fatalf("list bob: %v", err)
	}
	if len(bobDevices) != 0 {
		t.Fatalf("bob sees alice's devices: %+v", bobDevices)
	}
}

func TestDeviceTokenOwnershipTransfer(t *testing.T) {
	ctx := t.Context()
	svc, ck, _ := openDeviceService(t)

	first, err := svc.RegisterDevice(ctx, "usr-alice", "tok-shared", "Alice phone")
	if err != nil {
		t.Fatalf("register alice: %v", err)
	}
	// 设备重装登录到新账号:同 token 再登记 = 所有权转移,不并排登记
	// 两行;id 与 created_at 保留(同一关联换了主人,不是新登记)。
	ck.Advance(time.Hour)
	second, err := svc.RegisterDevice(ctx, "usr-bob", "tok-shared", "Bob phone")
	if err != nil {
		t.Fatalf("register bob: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("ownership transfer minted a new id: %q -> %q", first.ID, second.ID)
	}
	if !second.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("ownership transfer rewound created_at: %v -> %v", first.CreatedAt, second.CreatedAt)
	}
	if !second.UpdatedAt.Equal(ck.now) {
		t.Fatalf("updated_at not from injected clock: %v", second.UpdatedAt)
	}

	alice, err := svc.ListDevices(ctx, "usr-alice")
	if err != nil {
		t.Fatalf("list alice: %v", err)
	}
	if len(alice) != 0 {
		t.Fatalf("alice still holds the transferred device: %+v", alice)
	}
	bob, err := svc.ListDevices(ctx, "usr-bob")
	if err != nil {
		t.Fatalf("list bob: %v", err)
	}
	if len(bob) != 1 || bob[0].ID != first.ID || bob[0].Principal != "usr-bob" || bob[0].Label != "Bob phone" {
		t.Fatalf("bob's view of the transfer: %+v", bob)
	}
}

func TestDeviceShapeValidation(t *testing.T) {
	ctx := t.Context()
	svc, _, db := openDeviceService(t)

	longToken := strings.Repeat("t", 513)
	longLabel := strings.Repeat("l", 129)
	cases := []struct {
		name                    string
		principal, token, label string
	}{
		{"empty principal", "", "tok", ""},
		{"blank principal", "   ", "tok", ""},
		{"empty token", "usr-a", "", ""},
		{"blank token", "usr-a", "  ", ""},
		{"token over 512", "usr-a", longToken, ""},
		{"token leading space", "usr-a", " tok", ""},
		{"token trailing newline", "usr-a", "tok\n", ""},
		{"token control char", "usr-a", "tok\x00", ""},
		{"label over 128", "usr-a", "tok", longLabel},
		{"label control char", "usr-a", "tok", "pho\x1bne"},
	}
	for _, tc := range cases {
		if _, err := svc.RegisterDevice(ctx, tc.principal, tc.token, tc.label); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: want SCHEMA_INVALID, got %v", tc.name, err)
		}
	}
	// 边界合法:512 token / 128 label / 无 label。
	if _, err := svc.RegisterDevice(ctx, "usr-a", strings.Repeat("t", 512), strings.Repeat("l", 128)); err != nil {
		t.Fatalf("boundary-length registration: %v", err)
	}
	// 一条都不落:形状违规不写半行。
	var n int
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, `SELECT COUNT(*) FROM push_devices`).Scan(&n)
	}); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Fatalf("push_devices rows = %d, want 1 (boundary row only)", n)
	}
}

func TestV026PushDevicesSchemaContract(t *testing.T) {
	var v26 string
	for _, m := range migrations.Chain() {
		if m.Version == 26 {
			v26 = m.SQL
		}
	}
	if v26 == "" {
		t.Fatal("migration v26 not registered")
	}
	// 列集合钉死:Go 侧列知识与 DDL 两侧一致。
	for _, col := range []string{"id", "principal", "token", "label", "created_at", "updated_at"} {
		if !strings.Contains(v26, col) {
			t.Errorf("column %q missing from v026 push_devices DDL", col)
		}
	}
	if !strings.Contains(v26, "idx_push_devices_principal") {
		t.Error("principal index missing from v026 DDL")
	}

	db := openControlDB(t)
	ctx := t.Context()
	ts := jsonx.FormatTime(time.Unix(0, 0).UTC())

	// 合法行落得进(DDL 层词汇形状,Go 校验之下还有一层兜底)。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO push_devices (id, principal, token, label, created_at, updated_at)
			 VALUES ('pd-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h', 'usr-admin', 'tok-1', 'Phone', ?, ?)`,
			ts, ts)
		return err
	}); err != nil {
		t.Fatalf("valid device row rejected: %v", err)
	}

	// CHECK 负例 + token UNIQUE 在 SQL 层拒绝。
	rejections := []struct {
		name string
		sql  string
	}{
		{"id prefix", `INSERT INTO push_devices (id, principal, token, created_at, updated_at)
			VALUES ('bad-id', 'r', 'tok-x', '` + ts + "', '" + ts + `')`},
		{"id length", `INSERT INTO push_devices (id, principal, token, created_at, updated_at)
			VALUES ('pd-short', 'r', 'tok-y', '` + ts + "', '" + ts + `')`},
		{"empty principal", `INSERT INTO push_devices (id, principal, token, created_at, updated_at)
			VALUES ('pd-Ba2Bb3Cc4Dd5Ee6Ff7Gg8h', '', 'tok-z', '` + ts + "', '" + ts + `')`},
		{"empty token", `INSERT INTO push_devices (id, principal, token, created_at, updated_at)
			VALUES ('pd-Ca2Bb3Cc4Dd5Ee6Ff7Gg8h', 'r', '', '` + ts + "', '" + ts + `')`},
		{"token over 512", `INSERT INTO push_devices (id, principal, token, created_at, updated_at)
			VALUES ('pd-Da2Bb3Cc4Dd5Ee6Ff7Gg8h', 'r', '` + strings.Repeat("t", 513) + `', '` + ts + "', '" + ts + `')`},
		{"label over 128", `INSERT INTO push_devices (id, principal, token, label, created_at, updated_at)
			VALUES ('pd-Ea2Bb3Cc4Dd5Ee6Ff7Gg8h', 'r', 'tok-w', '` + strings.Repeat("l", 129) + `', '` + ts + "', '" + ts + `')`},
		{"timestamp width", `INSERT INTO push_devices (id, principal, token, created_at, updated_at)
			VALUES ('pd-Fa2Bb3Cc4Dd5Ee6Ff7Gg8h', 'r', 'tok-v', '2026-10-05', '` + ts + `')`},
		{"duplicate token", `INSERT INTO push_devices (id, principal, token, created_at, updated_at)
			VALUES ('pd-Ga2Bb3Cc4Dd5Ee6Ff7Gg8h', 'r2', 'tok-1', '` + ts + "', '" + ts + `')`},
	}
	for _, tc := range rejections {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, tc.sql)
			return err
		})
		if err == nil {
			t.Errorf("%s: insert accepted, want DDL rejection", tc.name)
		}
	}
}

func TestDeviceSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	path := openControlDBPath(t)

	db, err := sqlite.Open(sqlite.Config{Path: path, Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	ck := newFakeClock()
	svc1 := New(Config{DB: db, Clock: ck.Now})
	if _, err := svc1.RegisterDevice(ctx, "usr-alice", "tok-persist", "Phone"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// 「重启」的域内替身:进程没了、库还在。
	svc2, ck2 := reopenService(t, path, nil)
	ck2.Set(ck.now)
	devices, err := svc2.ListDevices(ctx, "usr-alice")
	if err != nil {
		t.Fatalf("list after restart: %v", err)
	}
	if len(devices) != 1 || devices[0].Token != "tok-persist" || devices[0].Label != "Phone" {
		t.Fatalf("device association did not survive restart: %+v", devices)
	}
}
