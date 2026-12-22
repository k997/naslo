package certs

// audit_test.go — §12 cert.* 审计发射钉测（naslo-i7ou.5）。
//
// 证据面：
//   - 动作字面量与 details 白名单逐字钉回 internal/domain/audit（域间零
//     import 的钉测模式；details 形状另经 audit.AppendTx 白名单实刀验证）；
//   - 成功轮换/导入/回滚：authorized + completed 两阶段、generation/
//     fingerprint 与盘上读回一致、初始代际写 "initial"、target 固定
//     nas:tls、source/actor 真实；
//   - 准入拒绝：单条 preflight/DENIED（带 typed reason），零授权事件、
//     零效果；
//   - 授权事件写失败：派发被阻止、锚零扰动、零事件；
//   - 结算事件写失败：宿主效果照常成立、操作结果不被伪装成失败、审计
//     失败经 OnAuditFailure 外溢；
//   - 指针切换后失败：UNCERTAIN + 切换所指代际，效果照常在盘上；
//   - 敏感材料绝不入 details（PEM/私钥片段逐字断言）。

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/audit"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

const certTestActor = "usr-admin"

// mustCertAuditDB 打开真实控制库（Bootstrap 迁移到链尾，含 audit_events
// DDL CHECK——本域词汇漂移会在插入时被 CHECK 拒绝）。
func mustCertAuditDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

type certAuditRow struct {
	Source  string
	Actor   string
	Action  string
	Result  string
	Target  string
	Details map[string]string
}

func readCertAuditEvents(t *testing.T, db *sqlite.DB) []certAuditRow {
	t.Helper()
	var events []certAuditRow
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(context.Background(),
			`SELECT source, actor_id, action, result, target, details_json FROM audit_events ORDER BY rowid`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row certAuditRow
			var actor sql.NullString
			var details string
			if err := rows.Scan(&row.Source, &actor, &row.Action, &row.Result, &row.Target, &details); err != nil {
				return err
			}
			if actor.Valid {
				row.Actor = actor.String
			}
			if err := json.Unmarshal([]byte(details), &row.Details); err != nil {
				return fmt.Errorf("decode audit details %q: %w", details, err)
			}
			events = append(events, row)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read cert audit events: %v", err)
	}
	return events
}

// assertCertAuditShape 钉住 §12 形状：source/actor/target 固定、details
// 键集全部落在白名单、值单行、且任何 PEM/私钥片段不入 details。
func assertCertAuditShape(t *testing.T, row certAuditRow, action string) {
	t.Helper()
	if row.Source != auditSourceCertAPI || row.Actor != certTestActor || row.Target != auditTargetNasTLS || row.Action != action {
		t.Fatalf("audit row lost fixed identity: %+v", row)
	}
	allowed := map[string]bool{
		"phase": true, "reason": true,
		"prior_generation": true, "generation": true,
		"prior_fingerprint": true, "fingerprint": true,
		"source": true, "selected_generation": true,
	}
	for key, value := range row.Details {
		if !allowed[key] {
			t.Fatalf("%s audit detail key %q is outside the §12 allowlist: %+v", action, key, row.Details)
		}
		if strings.ContainsAny(value, "\x00\r\n\t\x7f") || len(value) > 512 {
			t.Fatalf("%s audit detail %q is not a bounded single line: %q", action, key, value)
		}
	}
	encoded, _ := json.Marshal(row.Details)
	for _, fragment := range []string{"-----BEGIN", "PRIVATE KEY", "CERTIFICATE", "pem", "PEM"} {
		if strings.Contains(string(encoded), fragment) {
			t.Fatalf("%s audit details leaked sensitive material fragment %q: %s", action, fragment, encoded)
		}
	}
}

// newAuditedCertStore 组装已引导（初始对在盘）的审计证书存储。
func newAuditedCertStore(t *testing.T) (*AuditedStore, *sqlite.DB) {
	t.Helper()
	store, err := NewStore(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Ensure(); err != nil {
		t.Fatalf("bootstrap initial pair: %v", err)
	}
	db := mustCertAuditDB(t)
	audited, err := NewAuditedStore(store, db, func(error) {
		t.Errorf("unexpected audit failure on the happy path")
	})
	if err != nil {
		t.Fatal(err)
	}
	return audited, db
}

func TestCertAuditActionVocabularyMatchesAuditDomain(t *testing.T) {
	got := map[string]string{
		"rotate":   auditActionCertRotate,
		"import":   auditActionCertImport,
		"rollback": auditActionCertRollback,
	}
	want := map[string]string{
		"rotate":   string(audit.ActionCertRotate),
		"import":   string(audit.ActionCertImport),
		"rollback": string(audit.ActionCertRollback),
	}
	for name, action := range got {
		if action != want[name] {
			t.Errorf("%s action = %q, audit domain has %q", name, action, want[name])
		}
	}
	if auditTargetNasTLS != "nas:tls" {
		t.Errorf("cert audit target = %q, §12 fixes %q", auditTargetNasTLS, "nas:tls")
	}
}

// TestCertAuditDetailKeysMatchAuditDomain 把本域私有 per-action details 白
// 名单(与公共键副本)钉到 audit 域导出的单一事实源:逐 action 键集全等,
// 任一侧单方面扩键/缩键即红(naslo-5s1l;取代「本域自答」的白名单形状)。
func TestCertAuditDetailKeysMatchAuditDomain(t *testing.T) {
	for action, keys := range certAuditDetailKeys {
		want, scoped := audit.ManagementDetailKeys(audit.Action(action))
		if !scoped {
			t.Fatalf("certs audits %q, but the audit domain has no §12 entry for it", action)
		}
		for key := range keys {
			if _, ok := want[key]; !ok {
				t.Errorf("cert action %s allows key %q outside the audit domain §12 allowlist", action, key)
			}
		}
		for key := range want {
			if !keys[key] {
				t.Errorf("cert action %s is missing §12 allowlist key %q pinned by the audit domain", action, key)
			}
		}
	}
	public := audit.PublicManagementDetailKeys()
	for key := range certAuditPublicDetailKeys {
		if _, ok := public[key]; !ok {
			t.Errorf("cert public detail key %q is outside the audit domain public set", key)
		}
	}
	for key := range public {
		if !certAuditPublicDetailKeys[key] {
			t.Errorf("cert public detail key set is missing audit domain public key %q", key)
		}
	}
}

// TestCertAuditDetailsFitAuditDomainAllowlist 用 audit.AppendTx 的 §12
// 白名单实刀验证本域三个 action 的 completed details 键集（audit 域拒绝
// 即红：键集漂移不可能同时骗过两边）。
func TestCertAuditDetailsFitAuditDomainAllowlist(t *testing.T) {
	db := mustCertAuditDB(t)
	ctx := context.Background()
	shapes := map[string]map[string]string{
		auditActionCertRotate: {
			"phase": "completed", "prior_generation": "initial", "generation": "gen-a",
			"prior_fingerprint": "sha256:aa", "fingerprint": "sha256:bb", "source": "self-signed",
		},
		auditActionCertImport: {
			"phase": "completed", "prior_generation": "gen-a", "generation": "gen-b",
			"prior_fingerprint": "sha256:aa", "fingerprint": "sha256:bb", "source": "imported",
		},
		auditActionCertRollback: {
			"phase": "completed", "selected_generation": "gen-a", "prior_generation": "gen-b",
			"generation": "gen-a", "prior_fingerprint": "sha256:bb", "fingerprint": "sha256:aa",
			"source": "self-signed",
		},
	}
	for action, details := range shapes {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			return audit.AppendTx(ctx, tx, audit.Event{
				Source: audit.SourceAPI, ActorID: certTestActor,
				Action: audit.Action(action), Target: auditTargetNasTLS,
				Result: audit.ResultOK, Details: details,
			})
		})
		if err != nil {
			t.Fatalf("audit domain rejected %s details %v: %v", action, details, err)
		}
	}
}

func TestCertRotateAuditMatchesDiskReadBack(t *testing.T) {
	audited, db := newAuditedCertStore(t)
	ctx := context.Background()
	prior, err := audited.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	id, err := audited.RotateSelfSigned(ctx, certTestActor)
	if err != nil {
		t.Fatalf("audited rotate: %v", err)
	}
	after, err := audited.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if id.Generation != after.Active.Generation || id.Fingerprint != after.Active.Fingerprint {
		t.Fatalf("rotate identity %s/%s differs from disk read-back %s/%s",
			id.Generation, id.Fingerprint, after.Active.Generation, after.Active.Fingerprint)
	}

	events := readCertAuditEvents(t, db)
	if len(events) != 2 {
		t.Fatalf("rotate audit events = %d (%+v), want authorized and completed", len(events), events)
	}
	authorized, completed := events[0], events[1]
	if authorized.Details["phase"] != "authorized" || authorized.Result != auditResultOKCert {
		t.Fatalf("authorized event = %+v", authorized)
	}
	if authorized.Details["prior_generation"] != TargetInitial ||
		authorized.Details["prior_fingerprint"] != prior.Active.Fingerprint {
		t.Fatalf("authorized prior facts = %+v, want initial pair %s", authorized.Details, prior.Active.Fingerprint)
	}
	assertCertAuditShape(t, completed, auditActionCertRotate)
	if completed.Details["phase"] != "completed" || completed.Result != auditResultOKCert {
		t.Fatalf("completed event = %+v", completed)
	}
	if completed.Details["generation"] != id.Generation ||
		completed.Details["fingerprint"] != id.Fingerprint ||
		completed.Details["source"] != string(SourceSelfSigned) {
		t.Fatalf("completed facts = %+v, want read-back %s/%s", completed.Details, id.Generation, id.Fingerprint)
	}
	if completed.Details["prior_generation"] != TargetInitial ||
		completed.Details["prior_fingerprint"] != prior.Active.Fingerprint {
		t.Fatalf("completed prior facts = %+v, want initial %s", completed.Details, prior.Active.Fingerprint)
	}
}

func TestCertImportAuditReadBackAndPreflightDenial(t *testing.T) {
	audited, db := newAuditedCertStore(t)
	ctx := context.Background()
	prior, err := audited.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := mintSelfSigned(time.Now)
	if err != nil {
		t.Fatal(err)
	}
	id, err := audited.Import(ctx, certTestActor, certPEM, keyPEM)
	if err != nil {
		t.Fatalf("audited import: %v", err)
	}
	after, err := audited.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if id.Generation != after.Active.Generation || id.Fingerprint != after.Active.Fingerprint {
		t.Fatalf("import identity %s/%s differs from disk read-back", id.Generation, id.Fingerprint)
	}

	events := readCertAuditEvents(t, db)
	if len(events) != 2 {
		t.Fatalf("import audit events = %+v, want authorized and completed", events)
	}
	assertCertAuditShape(t, events[1], auditActionCertImport)
	completed := events[1]
	if completed.Details["generation"] != id.Generation ||
		completed.Details["fingerprint"] != id.Fingerprint ||
		completed.Details["source"] != string(SourceImported) ||
		completed.Details["prior_generation"] != TargetInitial ||
		completed.Details["prior_fingerprint"] != prior.Active.Fingerprint {
		t.Fatalf("import completed facts = %+v, want read-back %s/%s over initial", completed.Details, id.Generation, id.Fingerprint)
	}

	// 准入拒绝（pair 不匹配）：单条 preflight/DENIED，零授权事件、零效果。
	_, otherKeyPEM, err := mintSelfSigned(time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := audited.Import(ctx, certTestActor, certPEM, otherKeyPEM); !errs.Is(err, CodeCertMaterialInvalid) {
		t.Fatalf("mismatched import error = %v, want CERT_MATERIAL_INVALID", err)
	}
	events = readCertAuditEvents(t, db)
	if len(events) != 3 {
		t.Fatalf("rejected import produced %+v, want exactly one extra event", events)
	}
	denied := events[2]
	assertCertAuditShape(t, denied, auditActionCertImport)
	if denied.Result != auditResultDeniedCert || denied.Details["phase"] != "preflight" ||
		denied.Details["reason"] != string(CodeCertMaterialInvalid) {
		t.Fatalf("denied event = %+v", denied)
	}
	still, err := audited.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if still.Active.Generation != id.Generation || still.Active.Fingerprint != id.Fingerprint {
		t.Fatalf("rejected import disturbed the anchor: %s/%s", still.Active.Generation, still.Active.Fingerprint)
	}
}

func TestCertRollbackAuditSelectedPriorGenerationAndDenials(t *testing.T) {
	audited, db := newAuditedCertStore(t)
	ctx := context.Background()
	gen1, err := audited.RotateSelfSigned(ctx, certTestActor)
	if err != nil {
		t.Fatalf("rotate 1: %v", err)
	}
	gen2, err := audited.RotateSelfSigned(ctx, certTestActor)
	if err != nil {
		t.Fatalf("rotate 2: %v", err)
	}
	if len(readCertAuditEvents(t, db)) != 4 {
		t.Fatalf("two rotates should emit four events so far")
	}

	// 回滚到 gen1：authorized 携带 selected_generation=gen1 + prior=gen2；
	// completed 的 generation/fingerprint 与盘上读回一致。
	if _, err := audited.Rollback(ctx, certTestActor, gen1.Generation); err != nil {
		t.Fatalf("rollback to gen1: %v", err)
	}
	events := readCertAuditEvents(t, db)
	authorized, completed := events[4], events[5]
	assertCertAuditShape(t, completed, auditActionCertRollback)
	if authorized.Details["phase"] != "authorized" ||
		authorized.Details["selected_generation"] != gen1.Generation ||
		authorized.Details["prior_generation"] != gen2.Generation ||
		authorized.Details["prior_fingerprint"] != gen2.Fingerprint {
		t.Fatalf("rollback authorized = %+v", authorized.Details)
	}
	if completed.Result != auditResultOKCert ||
		completed.Details["generation"] != gen1.Generation ||
		completed.Details["selected_generation"] != gen1.Generation ||
		completed.Details["prior_generation"] != gen2.Generation ||
		completed.Details["source"] != string(SourceSelfSigned) {
		t.Fatalf("rollback completed = %+v", completed.Details)
	}
	after, err := audited.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if after.Active.Generation != gen1.Generation || completed.Details["fingerprint"] != gen1.Fingerprint {
		t.Fatalf("rollback completed fingerprint %q differs from disk %s/%s",
			completed.Details["fingerprint"], after.Active.Generation, after.Active.Fingerprint)
	}

	// 回撤到初始对：selected/generation 都写 "initial"（§12），prior=gen1。
	if _, err := audited.Rollback(ctx, certTestActor, TargetInitial); err != nil {
		t.Fatalf("rollback to initial: %v", err)
	}
	events = readCertAuditEvents(t, db)
	initialCompleted := events[7]
	assertCertAuditShape(t, initialCompleted, auditActionCertRollback)
	if initialCompleted.Details["selected_generation"] != TargetInitial ||
		initialCompleted.Details["generation"] != TargetInitial ||
		initialCompleted.Details["prior_generation"] != gen1.Generation {
		t.Fatalf("rollback-to-initial completed = %+v", initialCompleted.Details)
	}

	// 语义拒绝：未知目标（NOT_FOUND）、指针缺席（SCHEMA_INVALID）——各一条
	// preflight/DENIED，零授权事件、零效果。
	if _, err := audited.Rollback(ctx, certTestActor, "gen-missing"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown rollback target error = %v, want NOT_FOUND", err)
	}
	if _, err := audited.Rollback(ctx, certTestActor, gen2.Generation); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("rollback without pointer error = %v, want SCHEMA_INVALID", err)
	}
	events = readCertAuditEvents(t, db)
	if len(events) != 10 {
		t.Fatalf("denials produced %+v, want exactly two extra events", events)
	}
	for _, denied := range events[8:] {
		assertCertAuditShape(t, denied, auditActionCertRollback)
		if denied.Result != auditResultDeniedCert || denied.Details["phase"] != "preflight" || denied.Details["reason"] == "" {
			t.Fatalf("denied rollback event = %+v", denied)
		}
	}
	if events[8].Details["reason"] != string(errs.CodeNotFound) || events[9].Details["reason"] != string(errs.CodeSchemaInvalid) {
		t.Fatalf("denial reasons = %q / %q", events[8].Details["reason"], events[9].Details["reason"])
	}
}

// failingAuditDB 让第 n 次之后的 Mutate 全部失败（审计写失败路径）。
type failingAuditDB struct {
	inner  *sqlite.DB
	failAt int // 第 failAt 次调用起失败（1 基）
	calls  int
}

func (f *failingAuditDB) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	f.calls++
	if f.calls >= f.failAt {
		return fmt.Errorf("audit db refused write %d", f.calls)
	}
	return f.inner.Mutate(ctx, fn)
}

func TestCertAuditAuthorizedWriteFailureBlocksDispatch(t *testing.T) {
	store, err := NewStore(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Ensure(); err != nil {
		t.Fatal(err)
	}
	prior, err := store.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	db := mustCertAuditDB(t)
	failing := &failingAuditDB{inner: db, failAt: 1}
	audited, err := NewAuditedStore(store, failing, func(error) {
		t.Errorf("authorization-stage audit failure is a dispatch block, not a swallowed settlement loss")
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := audited.RotateSelfSigned(context.Background(), certTestActor); err == nil {
		t.Fatal("rotate with a failing authorization audit unexpectedly dispatched")
	} else if !strings.Contains(err.Error(), "persist cert.rotate authorization") {
		t.Fatalf("blocked rotate error = %v, want the authorization-persistence cause", err)
	}
	after, err := store.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if after.Active.Fingerprint != prior.Active.Fingerprint || len(after.Retained) != len(prior.Retained) {
		t.Fatalf("blocked rotate disturbed the anchor: %s -> %s (%d retained)",
			prior.Active.Fingerprint, after.Active.Fingerprint, len(after.Retained))
	}
	if events := readCertAuditEvents(t, db); len(events) != 0 {
		t.Fatalf("blocked rotate left events: %+v", events)
	}
}

func TestCertAuditSettlementFailureDoesNotDisguiseEffect(t *testing.T) {
	store, err := NewStore(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Ensure(); err != nil {
		t.Fatal(err)
	}
	db := mustCertAuditDB(t)
	failing := &failingAuditDB{inner: db, failAt: 2} // 授权事件成功，结算事件失败
	var auditFailures []error
	audited, err := NewAuditedStore(store, failing, func(err error) { auditFailures = append(auditFailures, err) })
	if err != nil {
		t.Fatal(err)
	}
	id, err := audited.RotateSelfSigned(context.Background(), certTestActor)
	if err != nil {
		t.Fatalf("rotate with a failing settlement audit reported failure: %v", err)
	}
	after, err := store.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if after.Active.Generation != id.Generation || after.Active.Fingerprint != id.Fingerprint {
		t.Fatalf("settled effect missing on disk: %s/%s", after.Active.Generation, after.Active.Fingerprint)
	}
	if len(auditFailures) != 1 {
		t.Fatalf("settlement audit failures observed = %d, want exactly one surfaced", len(auditFailures))
	}
	events := readCertAuditEvents(t, db)
	if len(events) != 1 || events[0].Details["phase"] != "authorized" {
		t.Fatalf("events after settlement failure = %+v, want only the authorization event", events)
	}
}

func TestCertAuditUncertainAfterPointerSwitch(t *testing.T) {
	audited, db := newAuditedCertStore(t)
	ctx := context.Background()
	gen1, err := audited.RotateSelfSigned(ctx, certTestActor)
	if err != nil {
		t.Fatalf("rotate 1: %v", err)
	}
	gen2, err := audited.RotateSelfSigned(ctx, certTestActor)
	if err != nil {
		t.Fatalf("rotate 2: %v", err)
	}
	dir := audited.Store.dir
	realSync := syncDir
	defer func() { syncDir = realSync }()
	syncDir = func(path string) error {
		if path == dir {
			return fmt.Errorf("store directory fsync refused")
		}
		return realSync(path)
	}
	// 指针 rename 已成功、目录 fsync 失败：效果已进入执行且持久性不可
	// 证明 → UNCERTAIN（typed INTERNAL），绝不是 FAILED。
	if _, err := audited.Rollback(ctx, certTestActor, gen1.Generation); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("post-switch rollback error = %v, want typed INTERNAL", err)
	}
	// 效果在盘上：指针已指回 gen1，材料完整可读（诚实结算不把已生效效果
	// 报成失败，也不伪造读回）。
	after, err := audited.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if after.Active.Generation != gen1.Generation || after.Active.Fingerprint != gen1.Fingerprint {
		t.Fatalf("switched anchor = %s/%s, want gen1", after.Active.Generation, after.Active.Fingerprint)
	}
	events := readCertAuditEvents(t, db)
	if len(events) != 6 {
		t.Fatalf("events = %+v, want two rotates plus authorized+completed rollback", events)
	}
	uncertain := events[5]
	assertCertAuditShape(t, uncertain, auditActionCertRollback)
	if uncertain.Result != auditResultUncertainCert || uncertain.Details["phase"] != "completed" {
		t.Fatalf("settlement event = %+v, want completed UNCERTAIN", uncertain)
	}
	if uncertain.Details["generation"] != gen1.Generation ||
		uncertain.Details["selected_generation"] != gen1.Generation ||
		uncertain.Details["prior_generation"] != gen2.Generation ||
		uncertain.Details["reason"] == "" {
		t.Fatalf("uncertain event = %+v, want switched/prior generations and a typed reason", uncertain.Details)
	}
	if _, has := uncertain.Details["fingerprint"]; has {
		t.Fatalf("uncertain event must not claim an unproven fingerprint: %+v", uncertain.Details)
	}

	// 轮换侧的同型失败：切换后 fsync 失败同样 UNCERTAIN，generation 指向
	// 指针实际命中的新代际（promote 的孤儿清理会移除代际目录——指针所指
	// 即为已发生的切换事实，读回以 readPointer 钉住）。
	syncDir = func(path string) error {
		if path == dir {
			return fmt.Errorf("store directory fsync refused")
		}
		return realSync(path)
	}
	if _, err := audited.RotateSelfSigned(ctx, certTestActor); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("post-switch rotate error = %v, want typed INTERNAL", err)
	}
	events = readCertAuditEvents(t, db)
	if len(events) != 8 {
		t.Fatalf("events = %+v, want authorized+completed for the second rotate too", events)
	}
	switchedRotate := events[7]
	assertCertAuditShape(t, switchedRotate, auditActionCertRotate)
	if switchedRotate.Result != auditResultUncertainCert {
		t.Fatalf("rotated settlement = %+v, want UNCERTAIN", switchedRotate)
	}
	pointerTarget, present, err := readPointer(audited.Store.dir)
	if err != nil || !present {
		t.Fatalf("read pointer after switched rotate: present=%t err=%v", present, err)
	}
	if switchedRotate.Details["generation"] != pointerTarget {
		t.Fatalf("uncertain rotate generation %q differs from the pointer target %q",
			switchedRotate.Details["generation"], pointerTarget)
	}
}

func TestCertAuditWithoutActorRefusesDispatch(t *testing.T) {
	audited, db := newAuditedCertStore(t)
	prior, err := audited.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := audited.RotateSelfSigned(context.Background(), ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("actor-less rotate error = %v, want SCHEMA_INVALID", err)
	}
	after, err := audited.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if after.Active.Fingerprint != prior.Active.Fingerprint {
		t.Fatal("actor-less rotate disturbed the anchor")
	}
	if events := readCertAuditEvents(t, db); len(events) != 0 {
		t.Fatalf("actor-less rotate left events: %+v", events)
	}
}
