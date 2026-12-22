package apps

// catalog_ledger_tx_test.go — 安装幂等账本与 apps 行同事务原子提交
// (naslo-wcp1f)。「安装提交后、账本前」的 crash 窗口已被消灭:账本行
// 是安装单写事务的附加写面(installTxExt),要么两行都在(重试重放接回),
// 要么都不在(重试全新安装)。红证(修前逐字,/tmp/wcp1f-red.log 归档):
// 窗口态下同键重试得「ALREADY_EXISTS: app name ... is already in use」,
// 幂等承诺破。
import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// 机制腿:事务内账本写面失败 ⇒ 安装整体回滚(apps 行不落、名字释放),
// 同键重试全新安装成功、账本行落定——承诺在新原子边界下保持。
func TestCatalogInstallLedgerFailureRollsBackInstall(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()
	spec := CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", Name: "Rollback Pin",
		Params:         map[string]string{"ALPHA_PORT": "8401"},
		IdempotencyKey: "k-rollback",
	}
	if _, err := c.installFromCatalogOnce(ctx, spec, appsAuditCaller(nil), func(App, *sql.Tx) error {
		return errs.E(errs.CodeInternal, "injected in-tx ledger write failure")
	}); err == nil {
		t.Fatal("injected in-tx ledger failure did not surface")
	}
	// 回滚证据:名字已释放(若 apps 行残留,同键重试会撞名字占用)。
	retry, err := c.InstallFromCatalog(ctx, spec)
	if err != nil {
		t.Fatalf("same-key retry after rolled-back install must install fresh (name freed, no ledger row): %v", err)
	}
	row, found, err := lookupCatalogInstallLedger(ctx, h.db, "k-rollback")
	if err != nil || !found {
		t.Fatalf("ledger row after fresh retry: found=%v err=%v", found, err)
	}
	if row.AppUID != retry.App.UID {
		t.Fatalf("ledger row app uid = %s, want retry app %s", row.AppUID, retry.App.UID)
	}
}

// 并发腿:同键同形状竞态的输家在账本 UNIQUE 处整体回滚——赢家行完好、
// 输家零残留(旧两段式布局会泄漏一行多装应用;直击事务内写面复现竞态)。
func TestCatalogInstallLedgerKeyCollisionRollsBackLoser(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()
	winnerSpec := CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", Name: "Key Winner",
		Params:         map[string]string{"ALPHA_PORT": "8402"},
		IdempotencyKey: "k-collision",
	}
	winner, err := c.InstallFromCatalog(ctx, winnerSpec)
	if err != nil {
		t.Fatalf("winner install: %v", err)
	}
	// 输家:绕过 keyed 入口的入口查账(模拟「查账后、提交前赢家落账」),
	// 同键直击事务内账本写面。
	r, err := c.resolveCatalogInstall(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", Name: "Key Loser",
		Params: map[string]string{"ALPHA_PORT": "8403"},
	}, appsAuditCaller(nil))
	if err != nil {
		t.Fatalf("loser resolve: %v", err)
	}
	loserSpec := CatalogInstallSpec{SourceUID: src.UID, EntryID: "alpha-app", Name: "Key Loser", Params: map[string]string{"ALPHA_PORT": "8403"}}
	if _, err := c.installResolvedCatalog(ctx, loserSpec, r, func(app App, tx *sql.Tx) error {
		return writeCatalogInstallLedgerTx(ctx, tx, catalogInstallLedgerRow{
			IdempotencyKey: "k-collision", RequestHash: strings.Repeat("ab", 32), AppUID: app.UID,
			SourceUID: r.src.UID, SourceKind: r.src.Kind, Entry: r.entry, CreatedAt: c.now(),
		}, "{}")
	}); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("loser must fail on in-tx ledger UNIQUE, got %v", err)
	}
	// 输家零残留:名字未占(无键直装同一展示名成功)。
	if _, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", Name: "Key Loser",
		Params: map[string]string{"ALPHA_PORT": "8403"},
	}); err != nil {
		t.Fatalf("loser app row leaked (name still occupied): %v", err)
	}
	// 赢家行完好:同键同形状重放接回原行。
	replay, err := c.InstallFromCatalog(ctx, winnerSpec)
	if err != nil {
		t.Fatalf("winner replay: %v", err)
	}
	if replay.App.UID != winner.App.UID {
		t.Fatalf("replay uid = %s, want winner %s", replay.App.UID, winner.App.UID)
	}
}

// 诚实腿:账本行被外部抹除(遗留两段式产物/手工损坏)后同键重试——
// 无证据不冒认,名字占用逐字透传(域路径已不再产生该状态)。
func TestCatalogInstallLedgerAbsentRowOccupiedNameHonest(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()
	if _, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", Name: "Honest Pin",
		Params:         map[string]string{"ALPHA_PORT": "8404"},
		IdempotencyKey: "k-honest",
	}); err != nil {
		t.Fatalf("first install: %v", err)
	}
	if err := h.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM app_catalog_installs WHERE idempotency_key = 'k-honest'")
		return err
	}); err != nil {
		t.Fatalf("wipe ledger row: %v", err)
	}
	_, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", Name: "Honest Pin",
		Params:         map[string]string{"ALPHA_PORT": "8404"},
		IdempotencyKey: "k-honest",
	})
	wantCode(t, err, errs.CodeAlreadyExists)
}
