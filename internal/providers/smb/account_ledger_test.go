package smb

// 代次门账本测试族(naslo-f7k.3;naslo-eo2 迁 v024 smb_account_gates 后
// 的等价钉测):诚实「未记录」、fail-closed 读取、CAS 代次、状态词表。
// 旧文件面的专属测试(0 字节文件/外来版本/原子写收紧 mode)随 JSON 面退役,
// 等价物钉在真实 schema 上:CHECK 封闭词表/代次正值/时间戳定宽(见
// TestLedgerSchemaPinsClosedVocabulary),表缺席/基础设施故障的 fail-closed
// 见 TestLedgerDroppedTableFailsClosed。秘密卫生的表内容扫描在 sync_test.go
// (带阳性对照)。

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// testLedgerDB opens a real control database over a temp path (bootstrap
// runs the whole migration chain, v024 smb_account_gates included).
func testLedgerDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func testLedger(t *testing.T) *AccountLedger {
	t.Helper()
	return NewAccountLedger(testLedgerDB(t))
}

// ledgerTableBytes reads the gate table's full content as bytes — the
// secret-hygiene scan face (旧 JSON 文件字节扫描的迁移后等价物).
func ledgerTableBytes(t *testing.T, l *AccountLedger) []byte {
	t.Helper()
	var buf bytes.Buffer
	err := l.db.Read(context.Background(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(context.Background(),
			`SELECT uid, state, generation, updated_at FROM smb_account_gates ORDER BY uid`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var uid, gen int64
			var st, updated string
			if err := rows.Scan(&uid, &st, &gen, &updated); err != nil {
				return err
			}
			fmt.Fprintf(&buf, "%d %s %d %s\n", uid, st, gen, updated)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read ledger table: %v", err)
	}
	return buf.Bytes()
}

// dropGateTable 使账本不可读(基础设施故障的 fail-closed 钉测入口:表
// 缺席是「门回答未知」的最小真实形态——旧面的「损坏文件」类比物)。
func dropGateTable(t *testing.T, db *sqlite.DB) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`DROP TABLE smb_account_gates`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestLedgerLookupMissingRowIsHonestNotError(t *testing.T) {
	l := testLedger(t)
	st, gen, present, err := l.Lookup(context.Background(), 4242)
	if err != nil || present {
		t.Fatalf("empty ledger: present=%v err=%v, want false/nil", present, err)
	}
	if st != "" || gen != 0 {
		t.Fatalf("empty ledger record = %q/%d, want zero values", st, gen)
	}
}

func TestLedgerRecordLookupRoundTripAndMonotonicGeneration(t *testing.T) {
	l := testLedger(t)
	ctx := context.Background()
	gen, err := l.Record(ctx, 4242, AccountPlaceholder, 0)
	if err != nil || gen != 1 {
		t.Fatalf("first record: gen=%d err=%v, want 1/nil", gen, err)
	}
	st, gen, present, err := l.Lookup(ctx, 4242)
	if !present || st != AccountPlaceholder || gen != 1 || err != nil {
		t.Fatalf("lookup after record: %q/%d/%v/%v", st, gen, present, err)
	}
	// 升级:占位 → 已建立,代次 +1。
	gen, err = l.Record(ctx, 4242, AccountEstablished, gen)
	if err != nil || gen != 2 {
		t.Fatalf("upgrade record: gen=%d err=%v, want 2/nil", gen, err)
	}
	// established→established(密码轮换)同样 +1,永不回退。
	gen, err = l.Record(ctx, 4242, AccountEstablished, gen)
	if err != nil || gen != 3 {
		t.Fatalf("rotation record: gen=%d err=%v, want 3/nil", gen, err)
	}
	st, _, _, _ = l.Lookup(ctx, 4242)
	if st != AccountEstablished {
		t.Fatalf("state = %q, want established", st)
	}
	// 另一账号互不串线。
	if _, _, present, _ := l.Lookup(ctx, 4243); present {
		t.Fatal("a record for uid 4242 must not leak into 4243")
	}
}

func TestLedgerRecordCASRefusesStaleGeneration(t *testing.T) {
	l := testLedger(t)
	ctx := context.Background()
	if _, err := l.Record(ctx, 7, AccountEstablished, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Record(ctx, 7, AccountPlaceholder, 0); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale-generation record: err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	// 拒绝后账本原状(绝不盲写)。
	st, gen, _, _ := l.Lookup(ctx, 7)
	if st != AccountEstablished || gen != 1 {
		t.Fatalf("refused record mutated the gate: %q/%d", st, gen)
	}
}

func TestLedgerRefusesUnknownState(t *testing.T) {
	l := testLedger(t)
	if _, err := l.Record(context.Background(), 9, AccountState("bogus"), 0); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("err = %v, want SCHEMA_INVALID", err)
	}
}

func TestLedgerRefusesNonPositiveUID(t *testing.T) {
	// NAS 数字身份是正整数(AccountSpec.Validate 同形):越形是调用方
	// bug,typed 422 在事务前拒绝,不落成驱动约束错误再误分类。
	l := testLedger(t)
	for _, uid := range []int64{0, -1} {
		if _, err := l.Record(context.Background(), uid, AccountEstablished, 0); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("uid %d: err = %v, want SCHEMA_INVALID", uid, err)
		}
	}
}

func TestLedgerDroppedTableFailsClosed(t *testing.T) {
	db := testLedgerDB(t)
	l := NewAccountLedger(db)
	dropGateTable(t, db)
	// 读失败 = 门回答「未知」= typed 拒绝,不是「未记录」。
	if _, _, _, err := l.Lookup(context.Background(), 1); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("unreadable lookup: err = %v, want a typed refusal", err)
	}
	// 未知门拒绝记账(fail-closed):账本不可读时凭据变更不许跑。
	if _, err := l.Record(context.Background(), 1, AccountEstablished, 0); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("unreadable record: err = %v, want a typed refusal (fail closed)", err)
	}
}

func TestLedgerSchemaPinsClosedVocabulary(t *testing.T) {
	// 旧文件面的「外来版本/未知字段拒收」等价物:表 CHECK 把封闭词表
	// 钉进 schema——绕过账本 API 的外部手写行落不进来。
	db := testLedgerDB(t)
	const ts = "2026-01-01T00:00:00.000000000Z" // 合法定宽 30 字符 jsonx UTC
	cases := map[string]string{
		"state outside the closed vocabulary": `INSERT INTO smb_account_gates (uid, state, generation, updated_at) VALUES (1, 'bogus', 1, '` + ts + `')`,
		"zero generation":                     `INSERT INTO smb_account_gates (uid, state, generation, updated_at) VALUES (1, 'established', 0, '` + ts + `')`,
		"non-positive uid":                    `INSERT INTO smb_account_gates (uid, state, generation, updated_at) VALUES (0, 'established', 1, '` + ts + `')`,
		"off-width updated_at":                `INSERT INTO smb_account_gates (uid, state, generation, updated_at) VALUES (1, 'established', 1, '2026-01-01T00:00:00Z')`,
	}
	for name, stmt := range cases {
		err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
			_, err := tx.Exec(stmt)
			return err
		})
		if err == nil {
			t.Fatalf("%s: the v024 schema must refuse the row", name)
		}
	}
}

func TestLedgerRecordedUpdatedAtIsCanonicalWidth(t *testing.T) {
	// 消费侧钉 updated_at 契约:定宽 30 字符 jsonx UTC(表 CHECK 只钉
	// 长度,这里钉「账本写出的就是规范形态」)。
	l := testLedger(t)
	ctx := context.Background()
	if _, err := l.Record(ctx, 11, AccountEstablished, 0); err != nil {
		t.Fatal(err)
	}
	var updated string
	if err := l.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT updated_at FROM smb_account_gates WHERE uid = 11`).Scan(&updated)
	}); err != nil {
		t.Fatal(err)
	}
	if len(updated) != 30 {
		t.Fatalf("updated_at = %q (%d chars), want the 30-char jsonx UTC shape", updated, len(updated))
	}
}

func TestLedgerNilDBPanics(t *testing.T) {
	// nil 控制库是组合根 bug,必须在这里大声失败(旧面的相对路径
	// panic 同一姿势:装配错误大声炸,绝不静默漂移)。
	defer func() {
		if recover() == nil {
			t.Fatal("a nil control database is a composition-root bug and must panic")
		}
	}()
	NewAccountLedger(nil)
}

func TestAccountBlocksPlaceholderTruthTable(t *testing.T) {
	cases := []struct {
		st      AccountState
		present bool
		want    bool
	}{
		{AccountEstablished, true, true},
		{AccountUncertain, true, true},
		{AccountPlaceholder, true, false},
		{AccountState(""), false, false},
	}
	for _, tc := range cases {
		if got := AccountBlocksPlaceholder(tc.st, tc.present); got != tc.want {
			t.Errorf("blocks(%q, %v) = %v, want %v", tc.st, tc.present, got, tc.want)
		}
	}
}
