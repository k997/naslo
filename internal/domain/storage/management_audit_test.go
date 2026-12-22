package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/sqlite"
)

type managementAuditRow struct {
	actor   string
	result  string
	target  string
	details map[string]string
}

type auditCheckingFormatEffect struct {
	t                   *testing.T
	db                  *sqlite.DB
	receipt             FormatReceipt
	calls               int
	authorizationSeen   bool
	failCompletionAudit bool
}

func (f *auditCheckingFormatEffect) FormatDevice(_ context.Context, _ FormatRequest) (FormatReceipt, error) {
	f.t.Helper()
	rows := readManagementAuditRows(f.t, f.db, auditActionStorageMigrate)
	if len(rows) != 1 || rows[0].details["phase"] != "authorized" || rows[0].result != "OK" {
		f.t.Fatalf("format ran before durable migration authorization: %+v", rows)
	}
	f.authorizationSeen = true
	f.calls++
	if f.failCompletionAudit {
		if err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
			_, err := tx.ExecContext(context.Background(), "CREATE TRIGGER fail_migration_completion_audit\n"+
				"BEFORE INSERT ON audit_events\n"+
				"WHEN NEW.action = 'storage.migrate' AND instr(NEW.details_json, '\"phase\":\"completed\"') > 0\n"+
				"BEGIN SELECT RAISE(ABORT, 'injected completion audit failure'); END")
			return err
		}); err != nil {
			f.t.Fatalf("install completion audit failure trigger: %v", err)
		}
	}
	return f.receipt, nil
}

func readManagementAuditRows(t *testing.T, db *sqlite.DB, action string) []managementAuditRow {
	t.Helper()
	var rowsOut []managementAuditRow
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(context.Background(),
			`SELECT COALESCE(actor_id, ''), result, target, details_json FROM audit_events WHERE action = ? ORDER BY rowid`, action)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row managementAuditRow
			var raw string
			if err := rows.Scan(&row.actor, &row.result, &row.target, &raw); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(raw), &row.details); err != nil {
				return err
			}
			rowsOut = append(rowsOut, row)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read %s audit rows: %v", action, err)
	}
	return rowsOut
}

func TestQuotaManagementAuditPersistsReadbackAndRollsBack(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	space := mustCreateSpace(t, db, "quota-audit")
	folderUID := ids.NewUID("shf-")
	seedActiveFolder(t, db, folderUID, space.UID, "quota-audit-folder")
	actor := "usr-quota-admin"

	created, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: folderUID, LimitBytes: 4096,
	}, 0, WithQuotaAudit(actor))
	if err != nil {
		t.Fatalf("set quota: %v", err)
	}
	updated, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: folderUID, LimitBytes: 8192,
	}, created.EntityVersion, WithQuotaAudit(actor))
	if err != nil {
		t.Fatalf("update quota: %v", err)
	}
	if err := DeleteQuota(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID,
		updated.EntityVersion, WithQuotaAudit(actor)); err != nil {
		t.Fatalf("remove quota: %v", err)
	}
	setRows := readManagementAuditRows(t, db, auditActionStorageQuotaSet)
	if len(setRows) != 2 {
		t.Fatalf("quota set events = %d, want create and update", len(setRows))
	}
	if row := setRows[0]; row.actor != actor || row.result != "OK" || row.target != created.UID ||
		row.details["prior_limit_bytes"] != "absent" || row.details["limit_bytes"] != "4096" ||
		row.details["layer"] != "SHARED_FOLDER" || row.details["subject_uid"] != folderUID ||
		row.details["scope_uid"] != space.UID || row.details["enforcement"] != "NAS_WRITE_FACE" {
		t.Fatalf("quota creation event does not reflect persisted row: %+v", row)
	}
	if row := setRows[1]; row.actor != actor || row.target != created.UID ||
		row.details["prior_limit_bytes"] != "4096" || row.details["limit_bytes"] != "8192" {
		t.Fatalf("quota update event does not reflect actual before/after rows: %+v", row)
	}
	removeRows := readManagementAuditRows(t, db, auditActionStorageQuotaRemove)
	if len(removeRows) != 1 || removeRows[0].actor != actor || removeRows[0].target != created.UID ||
		removeRows[0].details["prior_limit_bytes"] != "8192" || removeRows[0].details["enforcement"] != "NAS_WRITE_FACE" {
		t.Fatalf("quota removal event does not reflect deleted row: %+v", removeRows)
	}
	if _, err := GetQuota(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("quota remains after removal: %v", err)
	}

	rollbackDB := mustOpenDB(t)
	rollbackSpace := mustCreateSpace(t, rollbackDB, "quota-audit-rollback")
	rollbackFolder := ids.NewUID("shf-")
	seedActiveFolder(t, rollbackDB, rollbackFolder, rollbackSpace.UID, "quota-audit-rollback-folder")
	dropAuditEvents(t, rollbackDB)
	if _, err := SetQuota(ctx, rollbackDB, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: rollbackFolder, LimitBytes: 100,
	}, 0, WithQuotaAudit(actor)); err == nil {
		t.Fatal("set quota succeeded after audit_events was removed")
	}
	if _, err := GetQuota(ctx, rollbackDB, QuotaLayerSharedFolder, rollbackFolder, rollbackSpace.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("quota insert survived audit failure: %v", err)
	}

	deleteDB := mustOpenDB(t)
	deleteSpace := mustCreateSpace(t, deleteDB, "quota-delete-rollback")
	deleteFolder := ids.NewUID("shf-")
	seedActiveFolder(t, deleteDB, deleteFolder, deleteSpace.UID, "quota-delete-rollback-folder")
	before, err := SetQuota(ctx, deleteDB, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: deleteFolder, LimitBytes: 200,
	}, 0)
	if err != nil {
		t.Fatalf("seed quota for failed delete: %v", err)
	}
	dropAuditEvents(t, deleteDB)
	if err := DeleteQuota(ctx, deleteDB, QuotaLayerSharedFolder, deleteFolder, deleteSpace.UID,
		before.EntityVersion, WithQuotaAudit(actor)); err == nil {
		t.Fatal("quota delete succeeded after audit_events was removed")
	}
	current, err := GetQuota(ctx, deleteDB, QuotaLayerSharedFolder, deleteFolder, deleteSpace.UID)
	if err != nil || current.Quota.LimitBytes != 200 {
		t.Fatalf("quota removal survived audit failure: %+v err=%v", current, err)
	}
}

func TestBaselineManagementAuditUsesReadbackAndRollsBack(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	space := mustCreateSpace(t, db, "baseline-audit")
	if _, err := AdoptSpace(ctx, db, space.UID, space.EntityVersion, BindingSpec{Provider: "fslocal", FsUUID: "baseline-fs"}); err != nil {
		t.Fatalf("adopt space: %v", err)
	}
	managed, err := GetSpace(ctx, db, space.UID)
	if err != nil {
		t.Fatalf("read managed space: %v", err)
	}
	if err := ObserveSpace(ctx, db, space.UID, 7, AvailabilityAvailable, managed.EntityVersion); err != nil {
		t.Fatalf("observe space: %v", err)
	}
	observed, err := GetSpace(ctx, db, space.UID)
	if err != nil {
		t.Fatalf("read observed space: %v", err)
	}
	if err := ConfirmBaseline(ctx, db, space.UID, observed.EntityVersion, WithBaselineAudit("usr-baseline-admin")); err != nil {
		t.Fatalf("confirm baseline: %v", err)
	}
	confirmed, err := GetSpace(ctx, db, space.UID)
	if err != nil {
		t.Fatalf("read confirmed space: %v", err)
	}
	rows := readManagementAuditRows(t, db, auditActionStorageBaselineConfirm)
	if len(rows) != 1 || rows[0].actor != "usr-baseline-admin" || rows[0].result != "OK" || rows[0].target != space.UID ||
		rows[0].details["observed_revision"] != "7" || rows[0].details["prior_confirmed_revision"] != "0" ||
		rows[0].details["confirmed_revision"] != "7" || confirmed.ConfirmedRevision != 7 {
		t.Fatalf("baseline event and readback mismatch: rows=%+v confirmed=%+v", rows, confirmed)
	}
	rollbackDB := mustOpenDB(t)
	rollback := mustCreateSpace(t, rollbackDB, "baseline-audit-rollback")
	if _, err := AdoptSpace(ctx, rollbackDB, rollback.UID, rollback.EntityVersion, BindingSpec{Provider: "fslocal", FsUUID: "rollback-fs"}); err != nil {
		t.Fatalf("adopt rollback space: %v", err)
	}
	rollbackManaged, err := GetSpace(ctx, rollbackDB, rollback.UID)
	if err != nil {
		t.Fatalf("read managed rollback space: %v", err)
	}
	if err := ObserveSpace(ctx, rollbackDB, rollback.UID, 9, AvailabilityAvailable, rollbackManaged.EntityVersion); err != nil {
		t.Fatalf("observe rollback space: %v", err)
	}
	before, err := GetSpace(ctx, rollbackDB, rollback.UID)
	if err != nil {
		t.Fatalf("read rollback baseline: %v", err)
	}
	dropAuditEvents(t, rollbackDB)
	if err := ConfirmBaseline(ctx, rollbackDB, rollback.UID, before.EntityVersion, WithBaselineAudit("usr-baseline-admin")); err == nil {
		t.Fatal("baseline confirmation succeeded after audit_events was removed")
	}
	after, err := GetSpace(ctx, rollbackDB, rollback.UID)
	if err != nil {
		t.Fatalf("read baseline after audit failure: %v", err)
	}
	if after.ConfirmedRevision != before.ConfirmedRevision || after.EntityVersion != before.EntityVersion {
		t.Fatalf("baseline write survived audit failure: before=%+v after=%+v", before, after)
	}
}

func TestMigrationManagementAuditAuthorizationPrecedesFormatAndCompletionIsObserved(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	srcDir, staging := t.TempDir(), t.TempDir()
	space, _, _ := seedMigratableSpace(t, db, srcDir)
	scans := []*CommittedScan{
		migScan(srcDir, "", "", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:32"),
	}
	swap := &fakeSwapEffect{targetMM: "8:32"}
	m, _ := newTestMigrator(t, db, scans, &fakeQuiescenceProbe{proven: true}, &treeCopyEngine{}, swap, srcDir)
	format := &auditCheckingFormatEffect{t: t, db: db, receipt: FormatReceipt{
		DeviceRef: migTargetRef, FSType: "ext4", FSUUID: "fresh-tgt",
	}}
	m, err := NewSpaceMigrator(db, m.scans, m.refs, m.foreign, &fakeInvalidator{}, format, m.copy, m.probe, m.swap, m.mount)
	if err != nil {
		t.Fatalf("reassemble migrator: %v", err)
	}
	run, err := m.Migrate(ctx, space.UID, migReq(staging), WithMigrationAudit("usr-migration-admin"))
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if format.calls != 1 || !format.authorizationSeen {
		t.Fatalf("format calls = %d authorizationSeen=%t, want one format after durable authorization", format.calls, format.authorizationSeen)
	}
	rows := readManagementAuditRows(t, db, auditActionStorageMigrate)
	if len(rows) != 2 {
		t.Fatalf("migration audit events = %d, want one authorization and one completion", len(rows))
	}
	authorized, completed := rows[0], rows[1]
	if authorized.actor != "usr-migration-admin" || authorized.result != "OK" || authorized.target != space.UID ||
		authorized.details["phase"] != "authorized" || authorized.details["migration_id"] != run.Migration.UID ||
		authorized.details["source_identity"] == "" || authorized.details["target_identity"] == "" ||
		len(authorized.details["scope_digest"]) != 64 {
		t.Fatalf("authorization event is missing observed identity/scope facts: %+v", authorized)
	}
	if strings.Contains(authorized.details["source_identity"], srcDir) || strings.Contains(authorized.details["target_identity"], migTargetRef) {
		t.Fatalf("migration identities must not contain device or mount paths: %+v", authorized.details)
	}
	if completed.actor != "usr-migration-admin" || completed.result != "OK" || completed.target != space.UID ||
		completed.details["phase"] != "completed" || completed.details["migration_id"] != run.Migration.UID ||
		completed.details["migration_phase"] != string(MigrationPhaseValidate) ||
		completed.details["outcome"] != string(MigrationOutcomeSucceeded) ||
		!strings.Contains(completed.details["target_identity"], "fresh-tgt") {
		t.Fatalf("completion event does not reflect final observed outcome: %+v", completed)
	}

	completionFailureDB := mustOpenDB(t)
	completionFailureSrc, completionFailureStage := t.TempDir(), t.TempDir()
	completionFailureSpace, _, _ := seedMigratableSpace(t, completionFailureDB, completionFailureSrc)
	completionFailureScans := []*CommittedScan{
		migScan(completionFailureSrc, "", "", "8:16"),
		migScan(completionFailureSrc, "fresh-tgt", "ext4", "8:16"),
		migScan(completionFailureSrc, "fresh-tgt", "ext4", "8:32"),
		migScan(completionFailureSrc, "fresh-tgt", "ext4", "8:32"),
	}
	completionFailureBase, _ := newTestMigrator(t, completionFailureDB, completionFailureScans,
		&fakeQuiescenceProbe{proven: true}, &treeCopyEngine{}, &fakeSwapEffect{targetMM: "8:32"}, completionFailureSrc)
	completionFailureFormat := &auditCheckingFormatEffect{t: t, db: completionFailureDB, failCompletionAudit: true,
		receipt: FormatReceipt{DeviceRef: migTargetRef, FSType: "ext4", FSUUID: "fresh-tgt"}}
	completionFailureMigrator, err := NewSpaceMigrator(completionFailureDB, completionFailureBase.scans,
		completionFailureBase.refs, completionFailureBase.foreign, &fakeInvalidator{}, completionFailureFormat,
		completionFailureBase.copy, completionFailureBase.probe, completionFailureBase.swap, completionFailureBase.mount)
	if err != nil {
		t.Fatalf("reassemble completion-failure migrator: %v", err)
	}
	completionFailureRun, completionFailureErr := completionFailureMigrator.Migrate(ctx, completionFailureSpace.UID,
		migReq(completionFailureStage), WithMigrationAudit("usr-migration-admin"))
	if completionFailureErr != nil || !completionFailureFormat.authorizationSeen ||
		completionFailureRun.Migration.Outcome != string(MigrationOutcomeUncertain) ||
		completionFailureRun.Migration.FailReason != "COMPLETION_AUDIT_NOT_PERSISTED" ||
		completionFailureRun.Binding.FsUUID != "fresh-tgt" ||
		completionFailureRun.Space.UID != completionFailureSpace.UID {
		t.Fatalf("completion audit failure must return UNCERTAIN after host readback: run=%+v err=%v", completionFailureRun.Migration, completionFailureErr)
	}
	observedCompletionFailure, err := GetMigration(ctx, completionFailureDB, completionFailureRun.Migration.UID)
	if err != nil || observedCompletionFailure.Outcome != string(MigrationOutcomeRunning) ||
		observedCompletionFailure.Phase != string(MigrationPhaseValidate) {
		t.Fatalf("completion audit failure must roll back terminal CAS and retain a recoverable row: %+v err=%v", observedCompletionFailure, err)
	}
	migrateAuditRows := readManagementAuditRows(t, completionFailureDB, auditActionStorageMigrate)
	if len(migrateAuditRows) != 1 || migrateAuditRows[0].details["phase"] != "authorized" {
		t.Fatalf("failed completed event must roll back while authorization remains: %+v", migrateAuditRows)
	}
	if err := completionFailureDB.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DROP TRIGGER fail_migration_completion_audit")
		return err
	}); err != nil {
		t.Fatalf("remove completion audit failure trigger: %v", err)
	}
	completionRecovery, err := completionFailureMigrator.Adjudicate(ctx, observedCompletionFailure.UID,
		WithMigrationAudit("usr-migration-admin"))
	if err != nil || completionRecovery.Migration.Outcome != string(MigrationOutcomeSucceeded) {
		t.Fatalf("adjudicate actual mounted target after audit rollback: run=%+v err=%v", completionRecovery.Migration, err)
	}
	adjudicationRows := readManagementAuditRows(t, completionFailureDB, auditActionStorageMigrationAdjudicate)
	if len(adjudicationRows) != 1 || adjudicationRows[0].actor != "usr-migration-admin" ||
		adjudicationRows[0].result != "OK" ||
		adjudicationRows[0].details["prior_outcome"] != string(MigrationOutcomeRunning) ||
		adjudicationRows[0].details["outcome"] != string(MigrationOutcomeSucceeded) ||
		adjudicationRows[0].details["evidence_reason"] != "TARGET_MOUNTED_AND_VALIDATED" {
		t.Fatalf("adjudication event does not reflect the committed fresh observation: %+v", adjudicationRows)
	}

	blockedDB := mustOpenDB(t)
	blockedSrc, blockedStaging := t.TempDir(), t.TempDir()
	blockedSpace, _, _ := seedMigratableSpace(t, blockedDB, blockedSrc)
	blockedM, _ := newTestMigrator(t, blockedDB,
		[]*CommittedScan{migScan(blockedSrc, "", "", "8:16")},
		&fakeQuiescenceProbe{}, &treeCopyEngine{}, &fakeSwapEffect{targetMM: "8:32"}, blockedSrc)
	blockedFormat := &fakeFormatEffect{receipt: FormatReceipt{DeviceRef: migTargetRef, FSType: "ext4", FSUUID: "fresh-tgt"}}
	blockedM, err = NewSpaceMigrator(blockedDB, blockedM.scans, blockedM.refs, blockedM.foreign,
		&fakeInvalidator{}, blockedFormat, blockedM.copy, blockedM.probe, blockedM.swap, blockedM.mount)
	if err != nil {
		t.Fatalf("reassemble blocked migrator: %v", err)
	}
	dropAuditEvents(t, blockedDB)
	blockedRun, blockedErr := blockedM.Migrate(ctx, blockedSpace.UID, migReq(blockedStaging), WithMigrationAudit("usr-migration-admin"))
	if blockedErr == nil || len(blockedFormat.calls) != 0 || blockedRun.Migration.Outcome != string(MigrationOutcomeFailed) ||
		blockedRun.Migration.FailReason != "MIGRATION_AUTHORIZATION_NOT_PERSISTED" {
		t.Fatalf("unrecorded authorization must stop format: run=%+v calls=%d err=%v", blockedRun.Migration, len(blockedFormat.calls), blockedErr)
	}
}

func TestMigrationAdjudicationAuditRollsBackDecision(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	srcDir := t.TempDir()
	space, _, _ := seedMigratableSpace(t, db, srcDir)
	row, err := createMigrationRow(ctx, db, SpaceMigration{
		SpaceUID: space.UID, TargetDeviceRef: migTargetRef, TargetMajorMinor: "8:32",
		TargetFSType: "ext4", TargetStagingMount: t.TempDir(), SourceMajorMinor: "8:16",
		SourceDeviceRef: testDeviceRef,
	})
	if err != nil {
		t.Fatalf("create uncertain row: %v", err)
	}
	row, err = saveMigration(ctx, db, row, func(updated *SpaceMigration) {
		updated.Outcome = string(MigrationOutcomeUncertain)
		updated.TargetFsUUID = "fresh-tgt"
	})
	if err != nil {
		t.Fatalf("mark uncertain row: %v", err)
	}
	m, _ := newTestMigrator(t, db, []*CommittedScan{migScan(srcDir, "fresh-tgt", "ext4", "8:16")},
		&fakeQuiescenceProbe{}, &treeCopyEngine{}, &fakeSwapEffect{targetMM: "8:32"}, srcDir)
	dropAuditEvents(t, db)
	if _, err := m.Adjudicate(ctx, row.UID, WithMigrationAudit("usr-migration-admin")); err == nil {
		t.Fatal("adjudication succeeded after audit_events was removed")
	}
	after, err := GetMigration(ctx, db, row.UID)
	if err != nil {
		t.Fatalf("read migration after audit failure: %v", err)
	}
	if after.Outcome != row.Outcome || after.EntityVersion != row.EntityVersion {
		t.Fatalf("adjudication decision survived audit failure: before=%s v%d after=%s v%d",
			row.Outcome, row.EntityVersion, after.Outcome, after.EntityVersion)
	}
}

func TestMigrationAdjudicationAuditIsEmittedOnceAtDecisionCommit(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	srcDir := t.TempDir()
	space, _, _ := seedMigratableSpace(t, db, srcDir)
	row, err := createMigrationRow(ctx, db, SpaceMigration{
		SpaceUID: space.UID, TargetDeviceRef: migTargetRef, TargetMajorMinor: "8:32",
		TargetFSType: "ext4", TargetStagingMount: t.TempDir(), SourceMajorMinor: "8:16",
		SourceDeviceRef: testDeviceRef,
	})
	if err != nil {
		t.Fatalf("create uncertain row: %v", err)
	}
	row, err = saveMigration(ctx, db, row, func(updated *SpaceMigration) {
		updated.Outcome = string(MigrationOutcomeUncertain)
		updated.TargetFsUUID = "fresh-tgt"
	})
	if err != nil {
		t.Fatalf("mark uncertain row: %v", err)
	}
	m, _ := newTestMigrator(t, db, []*CommittedScan{migScan(srcDir, "fresh-tgt", "ext4", "8:16")},
		&fakeQuiescenceProbe{}, &treeCopyEngine{}, &fakeSwapEffect{targetMM: "8:32"}, srcDir)
	actor := "usr-migration-admin"
	if _, err := m.Adjudicate(ctx, row.UID, WithMigrationAudit(actor)); err != nil {
		t.Fatalf("adjudicate: %v", err)
	}
	rows := readManagementAuditRows(t, db, auditActionStorageMigrationAdjudicate)
	if len(rows) != 1 || rows[0].actor != actor || rows[0].result != "OK" || rows[0].target != row.UID ||
		rows[0].details["migration_id"] != row.UID || rows[0].details["prior_outcome"] != string(MigrationOutcomeUncertain) ||
		rows[0].details["outcome"] != string(MigrationOutcomeFailed) ||
		rows[0].details["evidence_reason"] != ReasonMigrationPrepareConfirmed {
		t.Fatalf("adjudication audit does not reflect committed evidence: %+v", rows)
	}
	if _, err := m.Adjudicate(ctx, row.UID, WithMigrationAudit(actor)); !errs.Is(err, CodeMigrationNotAdjudicable) {
		t.Fatalf("repeat adjudication = %v, want MIGRATION_NOT_ADJUDICABLE", err)
	}
	if got := countAuditRows(t, db, auditActionStorageMigrationAdjudicate); got != 1 {
		t.Fatalf("adjudication events = %d after replay, want exactly one", got)
	}
}
