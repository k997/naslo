package apps

// upgradejournal_test.go — naslo-vpve 升级 journal 的 13 故障窗口钉红
// (cqi3 检查矩阵逐窗对应;用户 2026-10-24 裁决:每项记录实际观察与可复现
// 实验)。全部用确定性故障注入:效果腿是接缝,测试逐腿编排三值结局;
// 控制库是真实 bootstrap 库(mustOpenDB),相位推进的 RowsAffected 两段式
// 打在真实 SQLite 上——没有 mock 状态机。
//
// 窗口 → 测试对照:
//
//	1  授权/版本契约前拒绝        TestUpgradeWindow1VersionContractRefusal
//	2  镜像拉取中失败             TestUpgradeWindow2PullFailure
//	3  备份未证明                 TestUpgradeWindow3BackupNotProven
//	4  停旧 ACK 丢失/确证失败     TestUpgradeWindow4StopUnobservable
//	5  数据快照未证明             TestUpgradeWindow5SnapshotNotProven
//	6  半套新文件(混合代际)       TestUpgradeWindow6MixedGenerationCrash
//	7  CAS 冲突(n=0)             TestUpgradeWindow7PhaseAdvanceConflict
//	8  起新回执丢失/部分启动      TestUpgradeWindow8StartUnobservable
//	9  新起后数据迁移             TestUpgradeWindow9PostStartNoAutoRollback
//	10 验证不全                  TestUpgradeWindow10VerificationIncomplete
//	11 成功但结算失败             TestUpgradeWindow11SettleFailureThenObserve
//	12 恢复腿失败/恢复成功        TestUpgradeWindow12RollbackLegs
//	13 终态不变性                 TestUpgradeWindow13TerminalStateImmutability
//
// 另:幂等重跑/观察门/一活跃 journal/恢复裁决矩阵见文件后段机制测试。

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// testStamp 是满足 updated_at 30 字预算的确定性时间戳(测试注入用)。
func testStamp() string { return jsonx.FormatTime(time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)) }

// scriptedLegs 是逐腿可编程的效果通道(测试注入故障;calls 记录实际
// 调用顺序——"没有调用"与"调用了"都是断言对象)。
type scriptedLegs struct {
	pull     func() error
	place    func() (bool, error)
	snapshot func() (bool, error)
	stop     func() (bool, error)
	start    func() (bool, error)
	verify   func() (string, error)
	rollback func() (bool, error)
	observe  func() UpgradeObservation

	calls []string
}

func (s *scriptedLegs) legs() UpgradeEffectLegs {
	rec := func(name string) { s.calls = append(s.calls, name) }
	return UpgradeEffectLegs{
		PullImages: func(context.Context) error {
			rec("pull")
			if s.pull == nil {
				return nil
			}
			return s.pull()
		},
		PlaceFiles: func(context.Context) (bool, error) {
			rec("place")
			if s.place == nil {
				return true, nil
			}
			return s.place()
		},
		SnapshotData: func(context.Context) (bool, error) {
			rec("snapshot")
			if s.snapshot == nil {
				return true, nil
			}
			return s.snapshot()
		},
		StopOld: func(context.Context) (bool, error) {
			rec("stop")
			if s.stop == nil {
				return true, nil
			}
			return s.stop()
		},
		StartNew: func(context.Context) (bool, error) {
			rec("start")
			if s.start == nil {
				return true, nil
			}
			return s.start()
		},
		VerifyNew: func(context.Context) (string, error) {
			rec("verify")
			if s.verify == nil {
				return "contract+isolation+core-rw verified", nil
			}
			return s.verify()
		},
		RollbackOld: func(context.Context) (bool, error) {
			rec("rollback")
			if s.rollback == nil {
				return true, nil
			}
			return s.rollback()
		},
		Observe: func(context.Context) (UpgradeObservation, error) {
			rec("observe")
			if s.observe == nil {
				return UpgradeObservation{}, nil
			}
			return s.observe(), nil
		},
	}
}

// newUpgradeTx 构造一个绑定真实控制库的事务(测试库由 harness 模板拷贝,
// 每个测试独占)。
func newUpgradeTx(t *testing.T, legs *scriptedLegs) (*UpgradeTransaction, string) {
	t.Helper()
	db := mustOpenDB(t)
	appUID := ids.NewUID("app-")
	return NewUpgradeTransaction(db, appUID, legs.legs()), appUID
}

// mustRunOK 跑通一次完整升级(全部腿确证成功),失败即测试红。
func mustRunOK(t *testing.T, tx *UpgradeTransaction, from, to string) UpgradeJournal {
	t.Helper()
	j, err := tx.Run(context.Background(), from, to)
	if err != nil {
		t.Fatalf("upgrade run: %v", err)
	}
	if !j.Settled() || j.SettledOutcome != OutcomeSucceeded {
		t.Fatalf("journal not settled succeeded: %+v", j)
	}
	return j
}

// readJournal 读回 journal 行(断言落在库里,不只是内存)。
func readJournal(t *testing.T, tx *UpgradeTransaction, id string) UpgradeJournal {
	t.Helper()
	var row opdb.AppUpgradeJournal
	err := tx.db.Read(context.Background(), func(q sqlite.Querier) error {
		var rerr error
		row, rerr = opdb.New(sqlite.ReadOnly{Querier: q}).GetUpgradeJournalByID(context.Background(), id)
		return rerr
	})
	if err != nil {
		t.Fatalf("read journal %s: %v", id, err)
	}
	j, jerr := journalFromRow(row)
	if jerr != nil {
		t.Fatalf("journal from row: %v", jerr)
	}
	return j
}

// settleBehindBack 在事务背后直接结算 journal 行(模拟并发移动:CAS 的
// n=0 路径由此确定性产生)。
func settleBehindBack(t *testing.T, tx *UpgradeTransaction, id string, outcome UpgradeOutcome) {
	t.Helper()
	var n int64
	err := tx.db.Mutate(context.Background(), func(q *sql.Tx) error {
		var uerr error
		n, uerr = opdb.New(q).SettleUpgradeJournal(context.Background(), opdb.SettleUpgradeJournalParams{
			Phase: string(PhaseSettled), Evidence: "concurrent settlement (test injection)",
			SettledOutcome: string(outcome), RecoveryEligibility: string(RecoveryNone),
			UpdatedAt: testStamp(), ID: id,
		})
		return uerr
	})
	if err != nil {
		t.Fatalf("settle behind back: %v", err)
	}
	if n != 1 {
		t.Fatalf("behind-back settle affected %d rows, want 1", n)
	}
}

// plantRow 直接把 journal 行改成指定状态(测试专用:模拟上一轮进程死亡
// 后留在库里的世界——例如"verified 之后、settle 之前"那一窗口)。绕过大
// 事务的 WHERE 围栏,正是并发/崩溃在库里的形态。
func plantRow(t *testing.T, tx *UpgradeTransaction, id string, phase UpgradePhase, effect, evidence string, outcome UpgradeOutcome, eligibility RecoveryEligibility) {
	t.Helper()
	err := tx.db.Mutate(context.Background(), func(q *sql.Tx) error {
		_, uerr := q.Exec(`UPDATE app_upgrade_journals
			SET phase = ?, effect_issued = ?, evidence = ?, settled_outcome = ?, recovery_eligibility = ?, updated_at = ?
			WHERE id = ?`,
			string(phase), effect, evidence, string(outcome), string(eligibility),
			testStamp(), id)
		return uerr
	})
	if err != nil {
		t.Fatalf("plant row: %v", err)
	}
}

// wantState 断言 journal 的相位/结算/资格三元组。
func wantState(t *testing.T, j UpgradeJournal, phase UpgradePhase, outcome UpgradeOutcome, eligibility RecoveryEligibility) {
	t.Helper()
	if j.Phase != phase || j.SettledOutcome != outcome || j.RecoveryEligibility != eligibility {
		t.Fatalf("journal state = (%s,%s,%s), want (%s,%s,%s)",
			j.Phase, j.SettledOutcome, j.RecoveryEligibility, phase, outcome, eligibility)
	}
}

// --- 窗口 1:授权/版本契约/目标镜像验证前拒绝 -------------------------------

func TestUpgradeWindow1VersionContractRefusal(t *testing.T) {
	// 版本契约冻结先于任何效果:begin 要求两个代际标识都在场,缺一即
	// typed 拒绝且不落行(矩阵数据本身的拒绝在 integrations 包单测)。
	legs := &scriptedLegs{}
	tx, _ := newUpgradeTx(t, legs)
	if _, err := tx.Run(context.Background(), "", "12.1.0"); err == nil {
		t.Fatal("run with empty from-generation must refuse")
	} else {
		wantCode(t, err, errs.CodeSchemaInvalid)
	}
	if _, err := tx.Run(context.Background(), "12.0", ""); err == nil {
		t.Fatal("run with empty to-generation must refuse")
	} else {
		wantCode(t, err, errs.CodeSchemaInvalid)
	}
	if len(legs.calls) != 0 {
		t.Fatalf("effects issued before the version contract froze: %v", legs.calls)
	}
	// 拒绝没有污染 journal 面:同一事务随后可正常开始并冻结代际。
	legs2 := &scriptedLegs{observe: func() UpgradeObservation { return UpgradeObservation{} }}
	tx2, _ := newUpgradeTx(t, legs2)
	j := mustRunOK(t, tx2, "jellyfin-12.0", "jellyfin-12.1.0")
	if j.FromGeneration != "jellyfin-12.0" || j.ToGeneration != "jellyfin-12.1.0" {
		t.Fatalf("generations not frozen as declared: %+v", j)
	}
}

// --- 窗口 2:staging 下载、镜像拉取中 ----------------------------------------

func TestUpgradeWindow2PullFailure(t *testing.T) {
	legs := &scriptedLegs{
		pull: func() error { return errs.E(errs.CodeDependencyBlocked, "target image pull failed (scripted)") },
	}
	tx, _ := newUpgradeTx(t, legs)
	j, err := tx.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("pull failure must fail the upgrade")
	}
	// 调用方拿到腿错误的原码(为什么失败由腿说),结算事实在 journal 行。
	wantCode(t, err, errs.CodeDependencyBlocked)
	// 声明已放置(备份已证明)但拉取失败:资格 pre-start-rollback——从
	// 已证明备份恢复声明,旧世界仍在服务(cqi3 窗口 2 的轻清理)。
	wantState(t, j, PhasePrepared, OutcomeFailed, RecoveryPreStartRollback)
	// 拉取 ACK 不代表容器升级:失败时快照/停旧/起新一腿未发。
	for _, call := range legs.calls {
		if call == "snapshot" || call == "stop" || call == "start" {
			t.Fatalf("old world touched during the pull failure: %v", legs.calls)
		}
	}
	// 终态 journal 不可改写;重试是新事务(新证据链),不覆盖旧行。
	if j2, err := tx.Run(context.Background(), "g-old", "g-new"); err == nil {
		t.Fatal("retry after a failed pull must fail again")
	} else {
		if j2.ID == j.ID {
			t.Fatal("retry reused the settled journal row")
		}
		wantState(t, j2, PhasePrepared, OutcomeFailed, RecoveryPreStartRollback)
	}
	stored := readJournal(t, tx, j.ID)
	wantState(t, stored, PhasePrepared, OutcomeFailed, RecoveryPreStartRollback)
}

// --- 窗口 3:旧声明与 .env 备份未证明 ----------------------------------------

func TestUpgradeWindow3BackupNotProven(t *testing.T) {
	legs := &scriptedLegs{
		place: func() (bool, error) { return false, nil }, // 备份未绑定/未读回
	}
	tx, _ := newUpgradeTx(t, legs)
	j, err := tx.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("unproven backup must refuse to advance")
	}
	wantCode(t, err, errs.CodeInternal)
	// 证据未齐禁止停旧应用:资格 pre-start-rollback,相位未离开 authorized。
	wantState(t, j, PhaseAuthorized, OutcomeFailed, RecoveryPreStartRollback)
	for _, call := range legs.calls {
		if call == "snapshot" || call == "stop" || call == "start" {
			t.Fatalf("stop/start issued with unproven backup: %v", legs.calls)
		}
	}
}

// --- 窗口 4:停旧应用发出后 ACK 丢失 / 确证失败 ------------------------------

func TestUpgradeWindow4StopUnobservable(t *testing.T) {
	// ACK 丢失:known=false → parked uncertain,资格 restore-required
	// (停态不明、新未起);不得盲重发 stop,不得继续起新。
	legs := &scriptedLegs{stop: func() (bool, error) { return false, nil }}
	tx, _ := newUpgradeTx(t, legs)
	j, err := tx.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("unobservable stop must park the transaction")
	}
	wantCode(t, err, errs.CodeOperationUncertain)
	wantState(t, j, PhasePrepared, OutcomeUncertain, RecoveryRestoreRequired)
	for _, call := range legs.calls {
		if call == "start" || call == "verify" {
			t.Fatalf("continued past an unobservable stop: %v", legs.calls)
		}
	}
	// 只读观察后按世界结算(崩溃恢复同路径):旧仍在服务 → 旧世界完好,
	// 资格降为 pre-start-rollback。
	legs.observe = func() UpgradeObservation { return UpgradeObservation{OldServing: true} }
	j2, obs, rerr := tx.Recover(context.Background())
	if rerr != nil {
		t.Fatalf("recover: %v", rerr)
	}
	if !obs.OldServing {
		t.Fatalf("scripted observation lost: %+v", obs)
	}
	if j2.RecoveryEligibility != RecoveryPreStartRollback || !j2.Parked() {
		t.Fatalf("recovery eligibility = (%s,%s), want (pre-start-rollback,uncertain)",
			j2.RecoveryEligibility, j2.SettledOutcome)
	}

	// 确证失败(旧仍在服务,stop 明确报错):failed,资格 pre-start-rollback
	// ——旧世界完好,声明可从备份恢复。
	legs2 := &scriptedLegs{stop: func() (bool, error) {
		return true, errs.E(errs.CodeInternal, "container stop exited 1 (scripted)")
	}}
	tx2, _ := newUpgradeTx(t, legs2)
	j3, err := tx2.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("definite stop failure must fail the upgrade")
	}
	wantState(t, j3, PhasePrepared, OutcomeFailed, RecoveryPreStartRollback)
}

// TestUpgradeSettlePersistsRecoveryEligibility:naslo-txjm7——终态结算必须
// 把裁决出的恢复资格词写进 journal 行(failAt/Recover/Rollback 三路径)。
// 修复前 SettleUpgradeJournal 不写该列:失败/回退/崩溃恢复后行读回的是
// 上一次 advance 的旧词,「journal 行是事务唯一真相」被内存赋值绕开。
func TestUpgradeSettlePersistsRecoveryEligibility(t *testing.T) {
	// 确证失败(stop 明确报错,旧仍在服务):failed + pre-start-rollback。
	legs := &scriptedLegs{stop: func() (bool, error) {
		return true, errs.E(errs.CodeInternal, "container stop exited 1 (scripted)")
	}}
	tx, _ := newUpgradeTx(t, legs)
	j, err := tx.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("definite stop failure must fail the upgrade")
	}
	stored := readJournal(t, tx, j.ID)
	if stored.SettledOutcome != OutcomeFailed || stored.RecoveryEligibility != RecoveryPreStartRollback {
		t.Fatalf("stored row = (%s,%s), want (failed,pre-start-rollback) — the settle must persist the adjudicated eligibility",
			stored.SettledOutcome, stored.RecoveryEligibility)
	}

	// 崩溃恢复(停态不明 → parked restore-required → 只读观察 → 降级
	// pre-start-rollback):Recover 的 persistRecovery 同一 SQL 落资格词。
	legs2 := &scriptedLegs{stop: func() (bool, error) { return false, nil }}
	tx2, _ := newUpgradeTx(t, legs2)
	j2, err := tx2.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("unobservable stop must park")
	}
	storedParked := readJournal(t, tx2, j2.ID)
	if storedParked.RecoveryEligibility != RecoveryRestoreRequired {
		t.Fatalf("parked row eligibility = %s, want restore-required", storedParked.RecoveryEligibility)
	}
	legs2.observe = func() UpgradeObservation { return UpgradeObservation{OldServing: true} }
	j3, _, rerr := tx2.Recover(context.Background())
	if rerr != nil {
		t.Fatalf("recover: %v", rerr)
	}
	storedRecovered := readJournal(t, tx2, j3.ID)
	if storedRecovered.SettledOutcome != OutcomeUncertain || storedRecovered.RecoveryEligibility != RecoveryPreStartRollback {
		t.Fatalf("recovered row = (%s,%s), want (uncertain,pre-start-rollback)",
			storedRecovered.SettledOutcome, storedRecovered.RecoveryEligibility)
	}
}

// --- 窗口 5:数据快照未证明 --------------------------------------------------

func TestUpgradeWindow5SnapshotNotProven(t *testing.T) {
	// 文件备份不等于数据回滚资格。机制面:快照一致性不可证明时,事务
	// 如实记录"自动数据恢复保证被拒绝"(证据),并照常推进——是否阻断
	// 由装配层按调用方的独立确认裁决(域动词测试钉那一面)。
	legs := &scriptedLegs{
		snapshot: func() (bool, error) { return false, nil },
		observe:  func() UpgradeObservation { return UpgradeObservation{FilesAreNewGeneration: true} },
	}
	tx, _ := newUpgradeTx(t, legs)
	j, err := tx.Run(context.Background(), "g-old", "g-new")
	if err != nil {
		t.Fatalf("unproven snapshot is a recorded fact, not a transaction failure: %v", err)
	}
	if !j.Settled() || j.SettledOutcome != OutcomeSucceeded {
		t.Fatalf("journal = (%s,%s), want settled succeeded", j.Phase, j.SettledOutcome)
	}
	if !strings.Contains(j.Evidence, "automatic data restore refused") {
		t.Fatalf("refused rollback guarantee not recorded: %q", j.Evidence)
	}
	// 快照尝试本身失败(ENOSPC 等确定失败)仍然是阻断:停旧前拿不到任何
	// 恢复材料 = fail-closed。
	legs2 := &scriptedLegs{
		snapshot: func() (bool, error) { return false, errs.E(errs.CodeInternal, "snapshot write failed: no space left") },
		observe:  func() UpgradeObservation { return UpgradeObservation{FilesAreNewGeneration: true} },
	}
	tx2, _ := newUpgradeTx(t, legs2)
	j2, err := tx2.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("a failed snapshot attempt must block the upgrade")
	}
	wantCode(t, err, errs.CodeInternal)
	wantState(t, j2, PhasePrepared, OutcomeFailed, RecoveryPreStartRollback)
	for _, call := range legs2.calls {
		if call == "stop" || call == "start" {
			t.Fatalf("old application stopped after a failed snapshot attempt: %v", legs2.calls)
		}
	}
}

// --- 窗口 6:compose 与 .env 第一份放置后第二份之前(混合代际) ----------------

func TestUpgradeWindow6MixedGenerationCrash(t *testing.T) {
	// 半套新文件落盘时进程死亡:place 腿以不可观察结局返回(盘面是混合
	// 代际),journal 相位不得前进——禁止把半套新文件登记为确认基线。
	legs := &scriptedLegs{
		place: func() (bool, error) {
			return false, errs.E(errs.CodeOperationUncertain, "process died between the two files")
		},
		observe: func() UpgradeObservation { return UpgradeObservation{FilesAreNewGeneration: true} },
	}
	tx, _ := newUpgradeTx(t, legs)
	j, err := tx.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("mixed-generation place must park")
	}
	wantCode(t, err, errs.CodeOperationUncertain)
	// 相位停在最后完成处(authorized);资格 pre-start-rollback 由步骤声明。
	if j.Phase != PhaseAuthorized || !j.Parked() {
		t.Fatalf("journal = (%s,%s), want (authorized,uncertain)", j.Phase, j.SettledOutcome)
	}
	// 崩溃恢复:盘面已是新代际、新未服务 → 从已证明备份恢复(资格成立),
	// 且恢复只由调用方执行,事务不执行任何效果腿。
	before := len(legs.calls)
	j2, _, rerr := tx.Recover(context.Background())
	if rerr != nil {
		t.Fatalf("recover: %v", rerr)
	}
	if j2.RecoveryEligibility != RecoveryPreStartRollback {
		t.Fatalf("recovery eligibility = %s, want pre-start-rollback", j2.RecoveryEligibility)
	}
	for _, call := range legs.calls[before:] {
		if call != "observe" {
			t.Fatalf("recovery executed an effect leg: %v", legs.calls[before:])
		}
	}
}

// --- 窗口 7:相位推进的 CAS 冲突(n=0) ---------------------------------------

func TestUpgradeWindow7PhaseAdvanceConflict(t *testing.T) {
	// place 腿成功落盘,但相位持久化前 journal 被并发结算(另一动词/进程)
	// → UPDATE 影响 0 行 = typed 冲突,绝不把新声明当升级成功(纪律 2:
	// n==0 不是成功)。
	var tx *UpgradeTransaction
	legs := &scriptedLegs{
		observe: func() UpgradeObservation { return UpgradeObservation{FilesAreNewGeneration: true} },
	}
	legs.place = func() (bool, error) {
		open, oerr := tx.openJournal(context.Background())
		if oerr != nil {
			return false, oerr
		}
		settleBehindBack(t, tx, open.ID, OutcomeFailed)
		return true, nil
	}
	tx, _ = newUpgradeTx(t, legs)
	_, err := tx.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("concurrent settlement must conflict, not succeed")
	}
	if !isVersionConflict(err) {
		t.Fatalf("err = %v, want version conflict", err)
	}
	// 库里那一行是并发结算的事实(failed),不是本事务的相位。
	open, oerr := tx.openJournal(context.Background())
	if oerr != nil {
		t.Fatalf("open journal: %v", oerr)
	}
	if open.ID != "" {
		t.Fatalf("journal still active after the conflict: %+v", open)
	}
}

// --- 窗口 8:up 发出/回执丢失/部分服务新版本 ---------------------------------

func TestUpgradeWindow8StartUnobservable(t *testing.T) {
	// 回执丢失:known=false → parked,manual-recovery-required;不重发 up。
	legs := &scriptedLegs{
		start: func() (bool, error) { return false, nil },
		observe: func() UpgradeObservation {
			return UpgradeObservation{DataMigrationPossible: true}
		},
	}
	tx, _ := newUpgradeTx(t, legs)
	j, err := tx.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("unobservable start must park")
	}
	wantCode(t, err, errs.CodeOperationUncertain)
	wantState(t, j, PhaseStopped, OutcomeUncertain, RecoveryManualRecoveryRequired)
	for _, call := range legs.calls {
		if call == "verify" {
			t.Fatalf("verified an unobservable start: %v", legs.calls)
		}
	}

	// 部分服务半新半旧:VerifyNew 枚举镜像 digest 后确证失败——多服务
	// 混合代际整体不能 SUCCEEDED。
	legs2 := &scriptedLegs{
		verify: func() (string, error) {
			return "", errs.E(errs.CodeDependencyBlocked,
				"mixed generations: immich-server@new but immich-machine-learning@old; no SUCCEEDED")
		},
		observe: func() UpgradeObservation { return UpgradeObservation{DataMigrationPossible: true} },
	}
	tx2, _ := newUpgradeTx(t, legs2)
	j2, err := tx2.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("mixed-generation verify must fail")
	}
	wantState(t, j2, PhaseStarted, OutcomeFailed, RecoveryManualRecoveryRequired)
}

// --- 窗口 9:新应用启动后数据库迁移(不自动回退) ------------------------------

func TestUpgradeWindow9PostStartNoAutoRollback(t *testing.T) {
	// 新容器已起、未达 verified:进程在 verify 之前死亡。启动即可能改
	// 数据,旧 compose+旧镜像不足以回滚——人工资格,绝不 downgrade 数据。
	legs := &scriptedLegs{
		verify: func() (string, error) {
			return "", errs.E(errs.CodeOperationUncertain, "process died before verification")
		},
		observe: func() UpgradeObservation {
			return UpgradeObservation{DataMigrationPossible: true, NewServing: false, OldServing: false}
		},
	}
	tx, _ := newUpgradeTx(t, legs)
	j, err := tx.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("verify death must park")
	}
	if j.Phase != PhaseStarted || !j.Parked() {
		t.Fatalf("journal = (%s,%s), want (started,uncertain)", j.Phase, j.SettledOutcome)
	}
	// 崩溃恢复裁决:started 相位 → manual-recovery-required(无自动回退)。
	j2, _, rerr := tx.Recover(context.Background())
	if rerr != nil {
		t.Fatalf("recover: %v", rerr)
	}
	if j2.RecoveryEligibility != RecoveryManualRecoveryRequired || !j2.Parked() {
		t.Fatalf("eligibility = (%s,%s), want (manual-recovery-required,uncertain)",
			j2.RecoveryEligibility, j2.SettledOutcome)
	}
	// 恢复腿不可证 → 保持 parked,保留备份与占用(不得报道已恢复)。
	legs.rollback = func() (bool, error) { return false, nil }
	j3, rerr := tx.Rollback(context.Background())
	if rerr == nil {
		t.Fatal("unobservable rollback must not report recovery")
	}
	wantCode(t, rerr, errs.CodeOperationUncertain)
	if !j3.Parked() || j3.RecoveryEligibility != RecoveryManualRecoveryRequired {
		t.Fatalf("rollback state = (%s,%s), want parked manual-recovery-required",
			j3.SettledOutcome, j3.RecoveryEligibility)
	}
}

// --- 窗口 10:contract/隔离/核心读写验证期间 ---------------------------------

func TestUpgradeWindow10VerificationIncomplete(t *testing.T) {
	// 单项通过不足:契约版本/隔离/核心读写有一项不过 → 不得 verified。
	legs := &scriptedLegs{
		verify: func() (string, error) {
			return "", errs.E(errs.CodeDependencyBlocked,
				"backend_contract_mismatch: observed 12.1.3 outside the accepted contract line")
		},
		observe: func() UpgradeObservation { return UpgradeObservation{NewServing: true, DataMigrationPossible: true} },
	}
	tx, _ := newUpgradeTx(t, legs)
	j, err := tx.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("incomplete verification must fail")
	}
	wantCode(t, err, errs.CodeDependencyBlocked)
	// 新代际已起:资格 manual-recovery-required(数据迁移可能已发生);相位
	// 停在最后完成处(started——验证从未通过)。
	wantState(t, j, PhaseStarted, OutcomeFailed, RecoveryManualRecoveryRequired)
	if j.Phase == PhaseVerified {
		t.Fatal("phase advanced to verified with a failed verification leg")
	}
	// 确定性契约拒绝不自动无限重试(纪律 6):重试是新事务且同样失败,
	// 同一个 failed journal 行不被覆盖。
	j2, err := tx.Run(context.Background(), "g-old", "g-new")
	if err == nil {
		t.Fatal("retry of a deterministic refusal must fail again")
	}
	if j2.ID == j.ID {
		t.Fatal("retry reused the failed journal row")
	}
}

// --- 窗口 11:成功事实已可见但结算失败 ---------------------------------------

func TestUpgradeWindow11SettleFailureThenObserve(t *testing.T) {
	// 结算(持久化 succeeded)失败:世界已是新代际在服务。下一次动词只读
	// 重观察,不重复执行升级;证据齐 → 可观察结算 SUCCEEDED。
	legs := &scriptedLegs{
		observe: func() UpgradeObservation {
			return UpgradeObservation{NewServing: true, FilesAreNewGeneration: true}
		},
	}
	tx, _ := newUpgradeTx(t, legs)
	j := mustRunOK(t, tx, "g-old", "g-new")
	// 反造"verified 之后、settle 之前"的停机现场(进程死亡窗口):行回
	// 到 verified + 未结算,世界不变。
	plantRow(t, tx, j.ID, PhaseVerified, "verify-new",
		"contract+isolation+core-rw verified; process died before settle", "", RecoveryNone)
	before := len(legs.calls)
	j2, _, rerr := tx.Recover(context.Background())
	if rerr != nil {
		t.Fatalf("recover: %v", rerr)
	}
	if !j2.Settled() || j2.SettledOutcome != OutcomeSucceeded {
		t.Fatalf("recovered journal = (%s,%s), want settled succeeded", j2.Phase, j2.SettledOutcome)
	}
	// 不重复执行升级:恢复只读观察,不重放任何效果腿。
	for _, call := range legs.calls[before:] {
		if call != "observe" {
			t.Fatalf("recovery replayed an effect leg: %v", legs.calls[before:])
		}
	}
	// 终态后再入:Recover/Rollback 无活跃 journal 可恢复;Run 起新事务
	// (下一次升级),旧行证据链原样保留。
	if _, _, err := tx.Recover(context.Background()); err == nil {
		t.Fatal("recover on a settled journal must refuse")
	} else {
		wantCode(t, err, errs.CodeNotFound)
	}
	stored := readJournal(t, tx, j.ID)
	if !strings.Contains(stored.Evidence, "process died before settle") {
		t.Fatalf("settled row evidence rewritten: %q", stored.Evidence)
	}
}

// --- 窗口 12:回滚动作任意一腿失败 / 恢复成功 --------------------------------

func TestUpgradeWindow12RollbackLegs(t *testing.T) {
	// 恢复成功:旧代际重新服务被证明 → 本次升级整体 FAILED +
	// rollback_observed(证据链记录,不泄密)。
	legs := &scriptedLegs{
		stop: func() (bool, error) { return false, nil }, // 不可证停旧 → parked
		observe: func() UpgradeObservation {
			return UpgradeObservation{OldServing: false, NewServing: false, FilesAreNewGeneration: true}
		},
	}
	tx, _ := newUpgradeTx(t, legs)
	if _, err := tx.Run(context.Background(), "g-old", "g-new"); err == nil {
		t.Fatal("unobservable stop must park")
	}
	legs.rollback = func() (bool, error) { return true, nil }
	j, err := tx.Rollback(context.Background())
	if err == nil {
		t.Fatal("rollback of a failed upgrade reports the failure")
	}
	wantCode(t, err, errs.CodeInternal)
	if !j.Settled() || j.SettledOutcome != OutcomeFailed {
		t.Fatalf("journal = (%s,%s), want settled failed", j.Phase, j.SettledOutcome)
	}
	if !strings.Contains(j.Evidence, "rollback observed") ||
		!strings.Contains(j.Evidence, "the upgrade itself failed") {
		t.Fatalf("rollback evidence missing: %q", j.Evidence)
	}
	// 恢复腿确证失败(旧代际未恢复):不得报道已恢复,保留 parked。
	legs2 := &scriptedLegs{
		stop: func() (bool, error) { return false, nil },
		rollback: func() (bool, error) {
			return true, errs.E(errs.CodeInternal, "restore leg failed: old image refused to start")
		},
		observe: func() UpgradeObservation { return UpgradeObservation{} },
	}
	tx2, _ := newUpgradeTx(t, legs2)
	if _, err := tx2.Run(context.Background(), "g-old", "g-new"); err == nil {
		t.Fatal("expected parked journal")
	}
	j2, rerr := tx2.Rollback(context.Background())
	if rerr == nil {
		t.Fatal("failed rollback must not report recovery")
	}
	if !j2.Parked() {
		t.Fatalf("journal = (%s,%s), want parked (backup retained)", j2.Phase, j2.SettledOutcome)
	}
}

// --- 窗口 13:收尾/备份清理与终态不变性 --------------------------------------

func TestUpgradeWindow13TerminalStateImmutability(t *testing.T) {
	// 成功结算与清理分开:终态 journal 不接受任何相位/结算改写(恢复入口
	// 无活跃 journal 可 recover);下一次升级是新事务,旧行证据链只增不减
	// (非终态及 UNCERTAIN 不删恢复材料的机制面在此落定)。
	legs := &scriptedLegs{observe: func() UpgradeObservation {
		return UpgradeObservation{NewServing: true, FilesAreNewGeneration: true}
	}}
	tx, _ := newUpgradeTx(t, legs)
	j := mustRunOK(t, tx, "g-old", "g-new")
	if _, _, err := tx.Recover(context.Background()); err == nil {
		t.Fatal("recover on a settled journal must refuse")
	} else {
		wantCode(t, err, errs.CodeNotFound)
	}
	if _, err := tx.Rollback(context.Background()); err == nil {
		t.Fatal("rollback on a settled journal must refuse")
	} else {
		wantCode(t, err, errs.CodeNotFound)
	}
	// 行确实落库为终态(证据链可回查,不被后续动作改写)。
	stored := readJournal(t, tx, j.ID)
	if !stored.Settled() || stored.SettledOutcome != OutcomeSucceeded {
		t.Fatalf("stored journal = (%s,%s), want settled succeeded", stored.Phase, stored.SettledOutcome)
	}
	// 下一次升级是新事务(新证据链),不修改旧行。
	legs.calls = nil
	j2, err := tx.Run(context.Background(), "g-new", "g-newer")
	if err != nil {
		t.Fatalf("next upgrade: %v", err)
	}
	if j2.ID == j.ID {
		t.Fatal("next upgrade reused the settled journal row")
	}
	if !j2.Settled() || j2.SettledOutcome != OutcomeSucceeded {
		t.Fatalf("next journal = (%s,%s), want settled succeeded", j2.Phase, j2.SettledOutcome)
	}
	if again := readJournal(t, tx, j.ID); again.Evidence != stored.Evidence {
		t.Fatalf("settled row evidence changed: %q -> %q", stored.Evidence, again.Evidence)
	}
}

// --- 机制面:幂等重跑 / 观察门 / 一活跃 journal -----------------------------

func TestUpgradeHappyPathCallOrder(t *testing.T) {
	legs := &scriptedLegs{observe: func() UpgradeObservation { return UpgradeObservation{} }}
	tx, _ := newUpgradeTx(t, legs)
	j := mustRunOK(t, tx, "g-old", "g-new")
	wantCalls(t, legs.calls, []string{"observe", "place", "pull", "snapshot", "stop", "start", "verify"})
	if j.Phase != PhaseSettled || j.EffectIssued != "verify-new" {
		t.Fatalf("final journal = (%s,%s)", j.Phase, j.EffectIssued)
	}
	if !strings.Contains(j.Evidence, "upgrade settled after observation") {
		t.Fatalf("settle evidence missing: %q", j.Evidence)
	}
}

func TestUpgradeIdempotentResumeSkipsProvenEffects(t *testing.T) {
	// 进程在 snapshot 之后、stop 之前死亡:行留在 (prepared,
	// effect=snapshot-data)。重入驱动不得重放 place/snapshot(效果词在
	// 册),从 stop 继续。
	legs := &scriptedLegs{observe: func() UpgradeObservation {
		return UpgradeObservation{FilesAreNewGeneration: true, OldServing: true}
	}}
	tx, _ := newUpgradeTx(t, legs)
	j := mustRunOK(t, tx, "g-old", "g-new")
	// 反造停机现场:行回到 prepared,同相位三个效果词(place/pull/
	// snapshot)全部在册,进程死在停旧之前。
	plantRow(t, tx, j.ID, PhasePrepared, "place-files,pull-images,snapshot-data",
		"snapshot proven; process died before stop", "", RecoveryPreStartRollback)
	legs.calls = nil
	j2, err := tx.Run(context.Background(), "g-old", "g-new")
	if err != nil {
		t.Fatalf("resume run: %v", err)
	}
	if !j2.Settled() || j2.SettledOutcome != OutcomeSucceeded {
		t.Fatalf("resumed journal = (%s,%s), want settled succeeded", j2.Phase, j2.SettledOutcome)
	}
	// observe → stop → start → verify:place/snapshot 未重放。
	wantCalls(t, legs.calls, []string{"observe", "stop", "start", "verify"})
}

func TestUpgradeResumeGateRefusesDrift(t *testing.T) {
	// journal 记 prepared,但观察说盘面不是本次放置的新代际(外部改写)
	// → typed 拒绝:调用方先观察/恢复,不覆盖、不盲跑。
	legs := &scriptedLegs{
		observe: func() UpgradeObservation {
			return UpgradeObservation{FilesAreNewGeneration: false, OldServing: true}
		},
	}
	tx, _ := newUpgradeTx(t, legs)
	j := mustRunOK(t, tx, "g-old", "g-new")
	plantRow(t, tx, j.ID, PhasePrepared, "place-files",
		"files placed; process died before snapshot", "", RecoveryPreStartRollback)
	legs.calls = nil
	if _, err := tx.Run(context.Background(), "g-old", "g-new"); err == nil {
		t.Fatal("resume must refuse drifted files")
	} else {
		wantCode(t, err, errs.CodeOperationUncertain)
	}
	for _, call := range legs.calls {
		if call != "observe" {
			t.Fatalf("resume issued effects before the drift refusal: %v", legs.calls)
		}
	}
}

func TestUpgradeParkedJournalNoBlindResume(t *testing.T) {
	// parked(uncertain)journal 不盲续跑:Run 拒绝,先 Recover 观察。
	legs := &scriptedLegs{
		stop: func() (bool, error) { return false, nil },
		observe: func() UpgradeObservation {
			return UpgradeObservation{FilesAreNewGeneration: true, OldServing: true}
		},
	}
	tx, _ := newUpgradeTx(t, legs)
	if _, err := tx.Run(context.Background(), "g-old", "g-new"); err == nil {
		t.Fatal("expected parked journal")
	}
	// naslo-97y7t:重入先走只读恢复裁决(观察是唯一允许的调用),效果腿
	// 仍然零发放;裁决后仍 parked(旧代际在服务、文件已是新代际)→ typed
	// uncertain 拒绝,资格词进 details。
	legs.calls = nil
	if _, err := tx.Run(context.Background(), "g-old", "g-new"); err == nil {
		t.Fatal("blind resume of a parked journal must refuse")
	} else {
		wantCode(t, err, errs.CodeOperationUncertain)
		var pe *errs.Error
		if !errors.As(err, &pe) || pe.Details["recoveryEligibility"] == "" {
			t.Fatalf("parked refusal must carry the adjudicated eligibility, got %+v", pe)
		}
	}
	for _, call := range legs.calls {
		if call != "observe" {
			t.Fatalf("blind resume issued effect legs: %v", legs.calls)
		}
	}
}

// TestUpgradeParkedRunSettlesByObservation:naslo-97y7t——崩溃在 verify 后、
// settle 前留下的 parked/未结算 journal,下一次 Run 的恢复裁决把「世界已
// 完成升级」结算为 succeeded;再下一次 Run 开新事务,不永久卡死。
func TestUpgradeParkedRunSettlesByObservation(t *testing.T) {
	legs := &scriptedLegs{
		observe: func() UpgradeObservation {
			return UpgradeObservation{NewServing: true, FilesAreNewGeneration: true}
		},
	}
	tx, _ := newUpgradeTx(t, legs)
	j := mustRunOK(t, tx, "g-old", "g-new")
	plantRow(t, tx, j.ID, PhaseVerified, "verify-new",
		"contract+isolation+core-rw verified; process died before settle", OutcomeUncertain, RecoveryNone)

	_, err := tx.Run(context.Background(), "g-old2", "g-new2")
	if err == nil {
		t.Fatal("the recovering Run must refuse to continue in the same transaction")
	}
	wantCode(t, err, errs.CodeVersionConflict)
	stored := readJournal(t, tx, j.ID)
	if !stored.Settled() || stored.SettledOutcome != OutcomeSucceeded {
		t.Fatalf("row = (%s,%s), want settled succeeded by observation", stored.Phase, stored.SettledOutcome)
	}

	// 旧行已结算:下一次 Run 开新事务,升级不再被永久卡死。
	j3, err := tx.Run(context.Background(), "g-old2", "g-new2")
	if err != nil {
		t.Fatalf("fresh run after settled-by-observation: %v", err)
	}
	if j3.ID == j.ID {
		t.Fatal("the fresh run must open a new journal, not reuse the settled row")
	}
	wantState(t, j3, PhaseSettled, OutcomeSucceeded, RecoveryNone)
}

func TestUpgradeOneActiveJournalPerApp(t *testing.T) {
	// 一应用一活跃 journal:parked 时第二个事务拒绝双开(部分唯一索引 +
	// 显式检查),且不发出任何效果。
	legs := &scriptedLegs{
		stop: func() (bool, error) { return false, nil },
		observe: func() UpgradeObservation {
			return UpgradeObservation{FilesAreNewGeneration: true, OldServing: true}
		},
	}
	tx, appUID := newUpgradeTx(t, legs)
	if _, err := tx.Run(context.Background(), "g-old", "g-new"); err == nil {
		t.Fatal("expected parked journal")
	}
	// 同一 app 的第二个事务(另一进程形状,同一控制库):读到活跃
	// journal → 拒绝。
	legs2 := &scriptedLegs{observe: func() UpgradeObservation { return UpgradeObservation{} }}
	tx2 := NewUpgradeTransaction(tx.db, appUID, legs2.legs())
	if _, err := tx2.Run(context.Background(), "g-old", "g-new"); err == nil {
		t.Fatal("second transaction on the same app must refuse")
	} else {
		wantCode(t, err, errs.CodeOperationUncertain)
	}
	// naslo-97y7t:第二事务的 parked 拒绝先走只读恢复裁决——observe 是
	// 允许的唯一调用;效果腿(空 observe 之外)仍零发放。
	for _, call := range legs2.calls {
		if call != "observe" {
			t.Fatalf("second transaction issued effect legs: %v", legs2.calls)
		}
	}
}

// TestAdjudicateRecoveryTable 是恢复裁决纯函数的相位×观察矩阵(窗口 4/
// 6/9/11 的裁决面在此集中钉死)。
func TestAdjudicateRecoveryTable(t *testing.T) {
	cases := []struct {
		name        string
		phase       UpgradePhase
		obs         UpgradeObservation
		wantOutcome UpgradeOutcome
		wantElig    RecoveryEligibility
	}{
		{"authorized/no-new-server", PhaseAuthorized, UpgradeObservation{}, OutcomeUncertain, RecoveryNone},
		{"authorized/new-serving-before-start", PhaseAuthorized,
			UpgradeObservation{NewServing: true}, OutcomeUncertain, RecoveryManualRecoveryRequired},
		{"prepared/files-new", PhasePrepared,
			UpgradeObservation{FilesAreNewGeneration: true}, OutcomeUncertain, RecoveryPreStartRollback},
		{"stopped/old-still-serving", PhaseStopped,
			UpgradeObservation{OldServing: true}, OutcomeUncertain, RecoveryPreStartRollback},
		{"stopped/neither-serving", PhaseStopped, UpgradeObservation{}, OutcomeUncertain, RecoveryRestoreRequired},
		// naslo-tlnx5:journal 停在 stopped 而 start 效果先行落地、新代际
		// 已在服务(数据迁移可能已开始)——manual,不是 restore-required。
		{"stopped/new-serving-before-recorded-start", PhaseStopped,
			UpgradeObservation{NewServing: true}, OutcomeUncertain, RecoveryManualRecoveryRequired},
		{"stopped/new-and-old-serving", PhaseStopped,
			UpgradeObservation{NewServing: true, OldServing: true}, OutcomeUncertain, RecoveryManualRecoveryRequired},
		{"started/new-serving", PhaseStarted,
			UpgradeObservation{NewServing: true}, OutcomeUncertain, RecoveryManualRecoveryRequired},
		{"started/new-not-serving", PhaseStarted,
			UpgradeObservation{NewServing: false, DataMigrationPossible: true}, OutcomeUncertain, RecoveryManualRecoveryRequired},
		{"verified/new-serving", PhaseVerified,
			UpgradeObservation{NewServing: true}, OutcomeSucceeded, RecoveryNone},
		{"verified/new-not-serving", PhaseVerified,
			UpgradeObservation{NewServing: false}, OutcomeUncertain, RecoveryManualRecoveryRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			j := UpgradeJournal{ID: "upgj-test", Phase: tc.phase, RecoveryEligibility: RecoveryNone}
			got, err := AdjudicateRecovery(j, tc.obs)
			if err != nil {
				t.Fatalf("adjudicate: %v", err)
			}
			if got.SettledOutcome != tc.wantOutcome || got.RecoveryEligibility != tc.wantElig {
				t.Fatalf("adjudication = (%s,%s), want (%s,%s)",
					got.SettledOutcome, got.RecoveryEligibility, tc.wantOutcome, tc.wantElig)
			}
			if tc.wantOutcome == OutcomeSucceeded && got.Phase != PhaseSettled {
				t.Fatalf("succeeded adjudication phase = %s, want settled", got.Phase)
			}
			if tc.wantOutcome == OutcomeUncertain && got.Phase != tc.phase {
				t.Fatalf("parked adjudication moved the phase: %s -> %s", tc.phase, got.Phase)
			}
		})
	}
	// 终态 journal 不再裁决(settled 行不可改判)。
	if _, err := AdjudicateRecovery(UpgradeJournal{ID: "upgj-test", Phase: PhaseVerified, SettledOutcome: OutcomeSucceeded},
		UpgradeObservation{NewServing: true}); err == nil {
		t.Fatal("adjudicating a settled journal must refuse")
	} else {
		wantCode(t, err, errs.CodeVersionConflict)
	}
}

// --- 小工具 -----------------------------------------------------------------

func wantCalls(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("calls = %v, want %v", got, want)
		}
	}
}

// isVersionConflict 识别 typed 版本冲突(窗口 7 断言)。
func isVersionConflict(err error) bool {
	var e *errs.Error
	return errors.As(err, &e) && e.Code == errs.CodeVersionConflict
}
