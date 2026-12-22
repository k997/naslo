package protection

// external_store_sqlite_test.go — SQLiteExternalRepoStore 的行为等价钉测
// (naslo-dpt.4 持久化补齐)。同一登记场景脚本分别跑 Memory 版与 SQLite
// 版,逐步断言两版 observable 结果全等(typed code + message + 行内
// 容 + List 顺序)——两版语义漂移即红,不需要人盯。
//
// 迁移入链由 internal/sqlite/migrations 的 TestChainContinuous(1..N 连
// 续无缺口)与本文件的真库测试共同承载:OpenControlClone 把整条链(含
// v033 的 external_backup_repos)迁移到尾版,任何一条 SQL 不成立这里的
// 第一个动词就会红。
//
// 密封信封生命周期(naslo-iwjf):停止管理在同一写事务摘
// external_backup_repos 行并销毁该行铸出的密封信封(secret_blobs,
// opdb.DeleteSecret + ErrNoRows 读回复核,sync DeleteEndpoint 的同款
// 机制 naslo-ggo4)——「登记已停、信封还在」在库内不可表示。
// naslo-iwjf 生效前删除的登记所留孤儿信封不再新增,既有残留只能靠
// 库外清理;等价钉测里 fabrication 的 ref(信封缺席)照常删除即钉
// 该容忍面。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/audit"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
	"naslo/internal/testutil"
)

type externalRepoAuditTestAppender struct{}

func (externalRepoAuditTestAppender) AppendExternalRepoAuditTx(ctx context.Context, tx *sql.Tx, event ExternalRepoAuditEvent) error {
	return audit.AppendTx(ctx, tx, audit.Event{
		Source:  audit.Source(event.Source),
		ActorID: event.ActorID,
		Action:  audit.Action(event.Action),
		Target:  event.Target,
		Result:  audit.Result(event.Result),
		Details: event.Details,
	})
}

// externalRegistryFixture is one scripted registration (well-formed on
// every axis the service produces: xrp- uid, restic engine, absolute
// location, sealed-ref-shaped secretRef, observed facts).
type externalRegistryFixture struct {
	uid      string
	engine   string
	location string
}

func TestExternalRepoLifecycleAuditIsTransactionalAndRedacted(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenControlClone(t)
	store := NewSQLiteExternalRepoStore(db, externalRepoAuditTestAppender{})
	base := time.Date(2026, 10, 17, 8, 0, 0, 0, time.UTC)
	entry := externalEntry(externalRegistryFixture{
		uid: ids.NewUID("xrp-"), engine: ExternalEngineRestic,
		location: "sftp://secret-user:secret-pass@example.test:2222/private/repo?token=secret-value",
	}, ExternalRepoIdentity{
		RepoID: "audit-repo-id", FormatVersion: 2, EngineSeries: "0.19", EngineVersion: "0.19.1", SnapshotCount: 1,
	}, base)
	caller := ExternalRepoAuditContext{Source: string(audit.SourceAPI), ActorID: "usr-external-admin"}

	caller.Action = string(audit.ActionProtectionExternalRegister)
	if err := store.Put(ctx, entry, caller); err != nil {
		t.Fatalf("register with audit: %v", err)
	}
	entry.Observed.EngineVersion = "0.19.2"
	entry.LastVerifiedAt = base.Add(time.Minute)
	caller.Action = string(audit.ActionProtectionExternalVerify)
	if err := store.Put(ctx, entry, caller); err != nil {
		t.Fatalf("verify with audit: %v", err)
	}
	caller.Action = string(audit.ActionProtectionExternalRemove)
	if err := store.Delete(ctx, entry.UID, caller); err != nil {
		t.Fatalf("remove with audit: %v", err)
	}

	type auditRow struct {
		Source, ActorID, Action, Result, Target, Details string
	}
	var rows []auditRow
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		got, err := q.QueryContext(ctx,
			`SELECT source, COALESCE(actor_id, ''), action, result, target, details_json
			 FROM audit_events WHERE target = ? ORDER BY at, id`, entry.UID)
		if err != nil {
			return err
		}
		defer got.Close()
		for got.Next() {
			var row auditRow
			if err := got.Scan(&row.Source, &row.ActorID, &row.Action, &row.Result, &row.Target, &row.Details); err != nil {
				return err
			}
			rows = append(rows, row)
		}
		return got.Err()
	}); err != nil {
		t.Fatalf("read lifecycle audit rows: %v", err)
	}
	wantActions := []string{
		string(audit.ActionProtectionExternalRegister),
		string(audit.ActionProtectionExternalVerify),
		string(audit.ActionProtectionExternalRemove),
	}
	if len(rows) != len(wantActions) {
		t.Fatalf("lifecycle audit rows = %d, want %d: %+v", len(rows), len(wantActions), rows)
	}
	for i, row := range rows {
		if row.Source != string(audit.SourceAPI) || row.ActorID != "usr-external-admin" ||
			row.Action != wantActions[i] || row.Result != string(audit.ResultOK) || row.Target != entry.UID {
			t.Fatalf("audit row %d = %+v", i, row)
		}
		var details map[string]string
		if err := json.Unmarshal([]byte(row.Details), &details); err != nil {
			t.Fatalf("decode audit details: %v", err)
		}
		if len(details) != 2 || details["engine"] != ExternalEngineRestic || details["location_origin"] != "sftp://example.test:2222" {
			t.Fatalf("audit details are not the safe origin projection: %#v", details)
		}
		for _, forbidden := range []string{"secret-user", "secret-pass", "private/repo", "token", "secret-value"} {
			if strings.Contains(row.Details, forbidden) {
				t.Fatalf("audit details leaked %q: %s", forbidden, row.Details)
			}
		}
	}

	rollback := externalEntry(externalRegistryFixture{
		uid: ids.NewUID("xrp-"), engine: ExternalEngineRestic, location: "/srv/ext/audit-rollback",
	}, entry.Observed, base.Add(2*time.Minute))
	caller.Action = "protection.external.unapproved"
	if err := store.Put(ctx, rollback, caller); err == nil {
		t.Fatal("unapproved audit action was accepted")
	}
	if _, err := store.Get(ctx, rollback.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("registration survived failed same-transaction audit: %v", err)
	}
}

func externalEntry(f externalRegistryFixture, observed ExternalRepoIdentity, at time.Time) ExternalRepoEntry {
	return ExternalRepoEntry{
		UID:            f.uid,
		Engine:         f.engine,
		Location:       f.location,
		SecretRef:      ids.NewUID("sec-"),
		Observed:       observed,
		RegisteredAt:   at,
		LastVerifiedAt: at,
	}
}

// requireSameErr asserts both stores answered with the SAME typed code and
// message (or both nil). Message parity is part of the pin: 上屏文本是
// 行为的一部分,两版各说各话就是语义漂移。
func requireSameErr(t *testing.T, step string, memErr, sqlErr error) {
	t.Helper()
	if (memErr == nil) != (sqlErr == nil) {
		t.Fatalf("%s: error presence diverged: memory=%v sqlite=%v", step, memErr, sqlErr)
	}
	if memErr == nil {
		return
	}
	var me, se *errs.Error
	if !errors.As(memErr, &me) || !errors.As(sqlErr, &se) {
		t.Fatalf("%s: both stores must answer typed errors: memory=%T sqlite=%T", step, memErr, sqlErr)
	}
	if me.Code != se.Code || me.Message != se.Message {
		t.Fatalf("%s: typed answer diverged:\n  memory: %s: %s\n  sqlite: %s: %s",
			step, me.Code, me.Message, se.Code, se.Message)
	}
}

// runExternalRegistryScript executes the identical scenario against one
// store and reports every observable outcome through t (typed codes and
// messages are compared by the caller via captured errors, row contents by
// deep equality on the returned entries).
func runExternalRegistryScript(t *testing.T, label string, store ExternalRepoStore) map[string]error {
	t.Helper()
	ctx := context.Background()
	out := map[string]error{}
	base := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)

	repoA := externalRegistryFixture{uid: ids.NewUID("xrp-"), engine: ExternalEngineRestic, location: "/srv/ext/a"}
	repoB := externalRegistryFixture{uid: ids.NewUID("xrp-"), engine: ExternalEngineRestic, location: "/srv/ext/b"}

	// (1) 首次登记 A;读回等于受理行。
	entryA := externalEntry(repoA, ExternalRepoIdentity{
		RepoID: "a-repo-id", FormatVersion: 2, EngineSeries: "0.19", EngineVersion: "0.19.1", SnapshotCount: 3,
	}, base)
	out["putA"] = store.Put(ctx, entryA)
	gotA, err := store.Get(ctx, repoA.uid)
	out["getA"] = err
	// Content comparisons run through the same equality helper the SQLite
	// read-back uses (.Equal on timestamps — a persistence round-trip
	// strips monotonic clock readings; == would report false drift on the
	// SQLite leg only). Memory and SQLite are held to ONE standard.
	if err == nil && !externalRepoEntriesEqual(gotA, entryA) {
		t.Fatalf("%s: get after put diverged from the accepted row:\n got %+v\n want %+v", label, gotA, entryA)
	}

	// (2) 同 UID 同键重放 = 验证刷新:替换读回。
	refreshedA := entryA
	refreshedA.Observed = ExternalRepoIdentity{
		RepoID: "a-repo-id", FormatVersion: 2, EngineSeries: "0.19", EngineVersion: "0.19.2", SnapshotCount: 5,
	}
	refreshedA.LastVerifiedAt = base.Add(time.Minute)
	out["putARefresh"] = store.Put(ctx, refreshedA)
	gotA, err = store.Get(ctx, repoA.uid)
	out["getARefresh"] = err
	if err == nil && !externalRepoEntriesEqual(gotA, refreshedA) {
		t.Fatalf("%s: verify refresh did not replace the row:\n got %+v\n want %+v", label, gotA, refreshedA)
	}

	// (3) 同 UID 携不同 (engine, location):typed INTERNAL(UID 复用)。
	uidReuse := refreshedA
	uidReuse.Location = "/srv/ext/a-moved"
	out["putUIDReuse"] = store.Put(ctx, uidReuse)

	// (4) 另一 UID 持同 (engine, location):typed ALREADY_EXISTS(去重)。
	cloneA := externalEntry(externalRegistryFixture{
		uid: ids.NewUID("xrp-"), engine: repoA.engine, location: repoA.location,
	}, refreshedA.Observed, base.Add(2*time.Minute))
	out["putDuplicate"] = store.Put(ctx, cloneA)

	// (5) 第二台仓库 B 落账;List 全序读回(时间单调 → 插入序)。
	entryB := externalEntry(repoB, ExternalRepoIdentity{
		RepoID: "b-repo-id", FormatVersion: 2, EngineSeries: "0.19", EngineVersion: "0.19.1", SnapshotCount: 0,
	}, base.Add(3*time.Minute))
	out["putB"] = store.Put(ctx, entryB)
	listed, err := store.List(ctx)
	out["list"] = err
	if err == nil {
		if len(listed) != 2 {
			t.Fatalf("%s: list = %d rows, want 2", label, len(listed))
		}
		if !externalRepoEntriesEqual(listed[0], refreshedA) || !externalRepoEntriesEqual(listed[1], entryB) {
			t.Fatalf("%s: list order/content diverged:\n got %+v\n want [%+v %+v]", label, listed, refreshedA, entryB)
		}
	}

	// (6) 未知 uid:Get 与 Delete 都 typed NOT_FOUND。
	out["getUnknown"] = func() error { _, err := store.Get(ctx, ids.NewUID("xrp-")); return err }()
	out["deleteUnknown"] = store.Delete(ctx, ids.NewUID("xrp-"))

	// (7) 停止管理:只摘 A 一行;B 原样;A 再读 typed NOT_FOUND;重复
	// 删除第二答 NOT_FOUND(Memory 版同语义)。
	out["deleteA"] = store.Delete(ctx, repoA.uid)
	_, err = store.Get(ctx, repoA.uid)
	out["getADeleted"] = err
	out["deleteAAgain"] = store.Delete(ctx, repoA.uid)
	listed, err = store.List(ctx)
	out["listAfterDelete"] = err
	if err == nil && (len(listed) != 1 || !externalRepoEntriesEqual(listed[0], entryB)) {
		t.Fatalf("%s: list after delete diverged: %+v", label, listed)
	}
	return out
}

// TestSQLiteExternalRepoStoreMatchesMemory pins the SQLite registry to the
// Memory registry's observable behavior, step by step.
func TestSQLiteExternalRepoStoreMatchesMemory(t *testing.T) {
	db := testutil.OpenControlClone(t)
	memOut := runExternalRegistryScript(t, "memory", NewMemoryExternalRepoStore())
	sqlOut := runExternalRegistryScript(t, "sqlite", NewSQLiteExternalRepoStore(db, externalRepoAuditTestAppender{}))

	steps := []string{
		"putA", "getA", "putARefresh", "getARefresh",
		"putUIDReuse", "putDuplicate", "putB", "list",
		"getUnknown", "deleteUnknown",
		"deleteA", "getADeleted", "deleteAAgain", "listAfterDelete",
	}
	for _, step := range steps {
		requireSameErr(t, step, memOut[step], sqlOut[step])
	}

	// The pinned typed answers themselves (self-describing failure if the
	// scenario stops producing the documented vocabulary).
	for _, store := range []string{"memory", "sqlite"} {
		out := memOut
		if store == "sqlite" {
			out = sqlOut
		}
		if err := out["putUIDReuse"]; !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("%s putUIDReuse = %v, want INTERNAL", store, err)
		}
		if err := out["putDuplicate"]; !errs.Is(err, errs.CodeAlreadyExists) {
			t.Fatalf("%s putDuplicate = %v, want ALREADY_EXISTS", store, err)
		}
		if err := out["getUnknown"]; !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("%s getUnknown = %v, want NOT_FOUND", store, err)
		}
		if err := out["deleteAAgain"]; !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("%s deleteAAgain = %v, want NOT_FOUND", store, err)
		}
	}
}

// TestDeleteExternalRepoDestroysSealedEnvelope — naslo-iwjf 验收竖切
// (sync DeleteEndpoint 同形,endpoints_credential_destroy_test.go 同款):
// 真密封设施(identity secret store,真 master key 真 secret_blobs 行)
// 铸信封 → 登记行指向它 → 停止管理 → 登记行与信封行同事务消失,产品
// 开封路径按 NOT_FOUND 拒绝;「登记已停、信封还在」在库内不可表示。
// 密封机制本身是 identity 域的事——本文件用真 identity.SealSecret/
// OpenSecret 只为钉「行删=信封删」的同生共死,不复刻密封语义断言。
func TestDeleteExternalRepoDestroysSealedEnvelope(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenControlClone(t)
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(t.TempDir(), identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	store := NewSQLiteExternalRepoStore(db, externalRepoAuditTestAppender{})

	// 登记时刻的服务面形状:Seal 铸新 ref(nasd externalSealer 同款),
	// 信封落 secret_blobs,登记行只持 ref。
	ref := ids.NewUID("sec-")
	if _, err := identity.SealSecret(ctx, db, mk, ref, ExternalSecretPurpose, []byte(externalTestPassword)); err != nil {
		t.Fatalf("seal credential: %v", err)
	}
	base := time.Date(2026, 10, 20, 8, 0, 0, 0, time.UTC)
	entry := externalEntry(externalRegistryFixture{
		uid: ids.NewUID("xrp-"), engine: ExternalEngineRestic, location: "/srv/ext/destroy",
	}, ExternalRepoIdentity{
		RepoID: "destroy-repo-id", FormatVersion: 2, EngineSeries: "0.19", EngineVersion: "0.19.1", SnapshotCount: 1,
	}, base)
	entry.SecretRef = ref
	if err := store.Put(ctx, entry); err != nil {
		t.Fatalf("put: %v", err)
	}
	// 前置事实:信封在库且产品开封路径可达(后面的消失不是空对空)。
	if _, err := identity.OpenSecret(ctx, db, mk, ref, ExternalSecretPurpose); err != nil {
		t.Fatalf("the sealed credential must be openable while the registration exists: %v", err)
	}

	if err := store.Delete(ctx, entry.UID); err != nil {
		t.Fatalf("delete: %v", err)
	}

	// 行已删:typed NOT_FOUND。
	if _, err := store.Get(ctx, entry.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("the deleted registration must answer typed NOT_FOUND, got %v", err)
	}
	// 信封同事务消失:存储级行读回 ErrNoRows。
	err = db.Read(ctx, func(q sqlite.Querier) error {
		_, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetSecret(ctx, ref)
		return err
	})
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("the sealed envelope row must be gone in the same transaction, got %v", err)
	}
	// 产品开封路径:NOT_FOUND(缺 ref),不是坏信封/错钥匙的词。
	if _, err := identity.OpenSecret(ctx, db, mk, ref, ExternalSecretPurpose); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("opening the destroyed credential must refuse typed NOT_FOUND, got %v", err)
	}

	// 二次删除:未知 UID typed NOT_FOUND(幂等拒绝,不静默成功)。
	if err := store.Delete(ctx, entry.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("the second delete must refuse typed NOT_FOUND, got %v", err)
	}
}

// TestDeleteExternalRepoToleratesLegacyAbsentEnvelope — 域面对「信封本就
// 缺席」的既有行照常删除(终态一致:行与信封都不在),不因销毁撞空而拒
// 绝;销毁的证成来自读回的缺席,不来自删除动作的影响行数(sync 同款
// 裁决,等价钉测的 fabrication ref 场景同此面)。
func TestDeleteExternalRepoToleratesLegacyAbsentEnvelope(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenControlClone(t)
	store := NewSQLiteExternalRepoStore(db, externalRepoAuditTestAppender{})
	base := time.Date(2026, 10, 20, 8, 0, 0, 0, time.UTC)
	entry := externalEntry(externalRegistryFixture{
		uid: ids.NewUID("xrp-"), engine: ExternalEngineRestic, location: "/srv/ext/legacy",
	}, ExternalRepoIdentity{
		RepoID: "legacy-repo-id", FormatVersion: 2, EngineSeries: "0.19", EngineVersion: "0.19.1", SnapshotCount: 0,
	}, base)
	if err := store.Put(ctx, entry); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := store.Delete(ctx, entry.UID); err != nil {
		t.Fatalf("registration deletion must not depend on envelope presence, got %v", err)
	}
	if _, err := store.Get(ctx, entry.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("the registration must be gone, got %v", err)
	}
}

// TestSQLiteExternalRepoStoreSurvivesReopen is the property the Memory
// store cannot have: registrations persist across a full close/open cycle
// (重启不丢登记——本票的存在理由). The delete path leaves exactly the one
// row (and its envelope) gone and nothing else (信封销毁面见文件头注释).
func TestSQLiteExternalRepoStoreSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.db")
	// Fresh path: Bootstrap true (missing-file-without-bootstrap is a
	// typed RECOVERY_REQUIRED refusal — the store test needs a born DB).
	db, err := sqlite.Open(sqlite.Config{Path: path, Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	store := NewSQLiteExternalRepoStore(db, externalRepoAuditTestAppender{})

	base := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)
	entry := externalEntry(externalRegistryFixture{
		uid: ids.NewUID("xrp-"), engine: ExternalEngineRestic, location: "/srv/ext/persist",
	}, ExternalRepoIdentity{
		RepoID: "persist-repo-id", FormatVersion: 2, EngineSeries: "0.19", EngineVersion: "0.19.1", SnapshotCount: 1,
	}, base)
	if err := store.Put(ctx, entry); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := sqlite.Open(sqlite.Config{Path: path})
	if err != nil {
		t.Fatalf("reopen control db: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	after := NewSQLiteExternalRepoStore(reopened, externalRepoAuditTestAppender{})

	got, err := after.Get(ctx, entry.UID)
	if err != nil {
		t.Fatalf("get after reopen: %v", err)
	}
	if !externalRepoEntriesEqual(got, entry) {
		t.Fatalf("row drifted across reopen:\n got %+v\n want %+v", got, entry)
	}
	listed, err := after.List(ctx)
	if err != nil || len(listed) != 1 || !externalRepoEntriesEqual(listed[0], entry) {
		t.Fatalf("list after reopen = %+v (err %v), want the single registration", listed, err)
	}

	// 停止管理跨重启同样成立:再开再删,行只少不多。
	if err := after.Delete(ctx, entry.UID); err != nil {
		t.Fatalf("delete after reopen: %v", err)
	}
	if _, err := after.Get(ctx, entry.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("get after delete after reopen = %v, want NOT_FOUND", err)
	}
}
