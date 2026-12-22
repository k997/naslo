package blockshare

// persist_test.go — 持久层与对账钉测(naslo-5rqx,票面验收):
//   - 重启往返:动词快照逐腿落库 → 重建 Model 从控制库装载 → 记录逐字段
//     一致,与后端读回(saveconfig 模拟)对账零漂移;
//   - 墓碑跨重启:destroyed 记录装载后名字仍被占用(CreateTarget 同名
//     ALREADY_EXISTS)——「后端名永不复用」由控制库而非进程内存承诺;
//   - 同名不同 uid 的写入撞 name UNIQUE(typed ALREADY_EXISTS);
//   - 写入准入:record 全形校验逐腿拒绝(词形/序不变量/终态空集);
//   - 装载 fail-closed:腐坏行(名字词形外/JSON 词形外/不变量破坏)typed
//     INTERNAL,不静默丢行;
//   - 撤销链中途落账(published+零 ACL)是合法快照,装载不拒。

import (
	"context"
	"database/sql"
	"reflect"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

func mustOpenStoreDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      t.TempDir() + "/control.db",
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// saveconfigFacts 模拟 Provider 读面对装配的输入:后端全部 target 的观
// 察快照(LIO 侧即 saveconfig.json 快照的解析产物)。
func saveconfigFacts(bee *stubBackend) []TargetFacts {
	bee.mu.Lock()
	defer bee.mu.Unlock()
	out := make([]TargetFacts, 0, len(bee.state))
	for _, f := range bee.state {
		out = append(out, f.clone())
	}
	return out
}

// persist 快照落库(装配/服务票的组合形态:动词成功返回后落同一快照)。
func persist(t *testing.T, db *sqlite.DB, snap Target) {
	t.Helper()
	if err := PersistTarget(context.Background(), db, snap); err != nil {
		t.Fatalf("PersistTarget(%s): %v", snap.UID, err)
	}
}

// 验收:重启=重建 Model 后从控制库装载,记录与 saveconfig 读回对账一致。
func TestRestartRoundTripReconcilesWithBackendReadback(t *testing.T) {
	db := mustOpenStoreDB(t)
	ctx := context.Background()
	h := newHarness(t)

	created := h.mustCreate(nameIscsi)
	persist(t, db, created)
	mapped := h.mustMap(created.UID, 0, refOK)
	persist(t, db, mapped)
	published := h.mustGrant(created.UID, initiA)
	persist(t, db, published)

	// 重启:重建 Model,从控制库装载。
	restored, err := LoadModel(ctx, db, h.bee, h.vols)
	if err != nil {
		t.Fatalf("LoadModel: %v", err)
	}
	got, err := restored.GetTarget(ctx, published.UID)
	if err != nil {
		t.Fatalf("GetTarget after restart: %v", err)
	}
	if !reflect.DeepEqual(got, published) {
		t.Fatalf("record after restart = %+v, want %+v", got, published)
	}

	// 对账:装载记录 vs 后端读回,零漂移。
	if drifts := ReconcileRecords(mustLoadAll(t, db), saveconfigFacts(h.bee)); len(drifts) != 0 {
		t.Fatalf("clean restart must reconcile with zero drift, got %+v", drifts)
	}

	// 重启后继续生命周期:装载的 Model 能沿状态机推进并再次落库。
	after, err := restored.TearDown(ctx, published.UID)
	if err != nil {
		t.Fatalf("TearDown on restored model: %v", err)
	}
	persist(t, db, after)
	again, err := LoadModel(ctx, db, h.bee, h.vols)
	if err != nil {
		t.Fatalf("LoadModel after teardown: %v", err)
	}
	torn, err := again.GetTarget(ctx, published.UID)
	if err != nil {
		t.Fatalf("GetTarget tombstone: %v", err)
	}
	if torn.State != StateDestroyed || len(torn.LUNs) != 0 || len(torn.ACLs) != 0 {
		t.Fatalf("tombstone after restart = %+v", torn)
	}
	// 撤销后的正确终态:墓碑缺席后端,对账不产漂移。
	if drifts := ReconcileRecords(mustLoadAll(t, db), saveconfigFacts(h.bee)); len(drifts) != 0 {
		t.Fatalf("destroyed target absent from backend is the correct terminal, got drift %+v", drifts)
	}
}

// 验收(票面根因):墓碑承诺跨重启——重启装载后同名 CreateTarget 仍拒。
func TestTombstoneNameReservationSurvivesRestart(t *testing.T) {
	db := mustOpenStoreDB(t)
	ctx := context.Background()
	h := newHarness(t)

	created := h.mustCreate(nameIscsi)
	persist(t, db, created)
	if _, err := h.m.TearDown(ctx, created.UID); err != nil {
		t.Fatalf("TearDown: %v", err)
	}
	persist(t, db, mustGet(t, h.m, created.UID))

	restored, err := LoadModel(ctx, db, h.bee, h.vols)
	if err != nil {
		t.Fatalf("LoadModel: %v", err)
	}
	_, err = restored.CreateTarget(ctx, nameIscsi)
	wantCode(t, err, errs.CodeAlreadyExists)
	wantDetail(t, err, "name", nameIscsi)
}

func TestPersistTargetRejectsNameReuse(t *testing.T) {
	db := mustOpenStoreDB(t)
	h := newHarness(t)
	created := h.mustCreate(nameIscsi)
	persist(t, db, created)

	// 同名不同 uid(新的产品身份想复用旧后端名):库层 UNIQUE 拒绝。
	other := Target{UID: "bs-1111111111111111111111", Name: nameIscsi, Protocol: ProtocolISCSI, State: StateCreated}
	err := PersistTarget(context.Background(), db, other)
	wantCode(t, err, errs.CodeAlreadyExists)
	if !strings.Contains(err.Error(), "never reused") {
		t.Fatalf("name reuse rejection must state the promise, got %v", err)
	}

	// 原记录更新(同 uid 同名)照常落库。
	mapped := h.mustMap(created.UID, 0, refOK)
	persist(t, db, mapped)
}

func TestPersistTargetRejectsInvalidRecords(t *testing.T) {
	db := mustOpenStoreDB(t)
	base := Target{
		UID:      "bs-1111111111111111111111",
		Name:     nameIscsi,
		Protocol: ProtocolISCSI,
		State:    StateMapped,
		LUNs:     []LUNMap{{LUN: 0, Backing: refOK}},
	}
	cases := map[string]func(*Target){
		"uid word form":     func(t *Target) { t.UID = "bs-short" },
		"uid prefix":        func(t *Target) { t.UID = "xx-1111111111111111111111" },
		"name word form":    func(t *Target) { t.Name = "not-an-iqn"; t.Protocol = ProtocolISCSI },
		"protocol drift":    func(t *Target) { t.Protocol = ProtocolNVMeOF },
		"state vocabulary":  func(t *Target) { t.State = "half-torn" },
		"negative lun":      func(t *Target) { t.LUNs = []LUNMap{{LUN: -1, Backing: refOK}} },
		"lun order":         func(t *Target) { t.LUNs = []LUNMap{{LUN: 3, Backing: refOK}, {LUN: 1, Backing: refTwo}} },
		"backing word form": func(t *Target) { t.LUNs = []LUNMap{{LUN: 0, Backing: "has space"}} },
		"initiator family":  func(t *Target) { t.ACLs = []ACL{{Initiator: nameNvme}}; t.State = StatePublished },
		"acl order":         func(t *Target) { t.ACLs = []ACL{{Initiator: initiB}, {Initiator: initiA}} },
		"destroyed with sets": func(t *Target) {
			t.State = StateDestroyed
			t.LUNs = []LUNMap{{LUN: 0, Backing: refOK}}
		},
	}
	for label, mutate := range cases {
		rec := base
		mutate(&rec)
		err := PersistTarget(context.Background(), db, rec)
		if err == nil {
			t.Errorf("%s: want typed rejection, got nil", label)
			continue
		}
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: want SCHEMA_INVALID, got %v", label, err)
		}
	}
	// 全部拒绝腿都没有落库(写后必观察:装载读回为空)。
	if got := mustLoadAll(t, db); len(got) != 0 {
		t.Fatalf("rejected records must not persist, got %+v", got)
	}
}

// 装载 fail-closed:库行不是调用方输入,腐坏行 typed INTERNAL,不静默丢。
// DDL CHECK 能挡的形状(json 非法/非数组)在种子腿就拒绝——那是 schema
// 门(文末单独钉);这里种的是 DDL 挡不住、装载校验必须拒绝的行。
func TestLoadTargetsRejectsCorruptRows(t *testing.T) {
	validID := "bs-aaaaaaaaaaaaaaaaaaaaaa"
	validTime := jsonx.FormatTime(storeEpoch)
	cases := []struct {
		label    string
		name     string
		state    string
		lunsJSON string
	}{
		{label: "name outside word form", name: "iqn is not a word", state: "mapped", lunsJSON: `[]`},
		{label: "luns unknown key", name: nameIscsi, state: "mapped", lunsJSON: `[{"lun":0,"backing":"vol-x","extra":1}]`},
		{label: "lun duplicate ids", name: nameIscsi, state: "mapped", lunsJSON: `[{"lun":0,"backing":"vol-x"},{"lun":0,"backing":"vol-y"}]`},
		{label: "destroyed with sets", name: nameIscsi, state: "destroyed", lunsJSON: `[{"lun":0,"backing":"vol-x"}]`},
	}
	for _, c := range cases {
		t.Run(c.label, func(t *testing.T) {
			db := mustOpenStoreDB(t)
			err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
				_, err := tx.Exec(`INSERT INTO blockshare_targets
					(id, name, state, luns_json, acls_json, created_at, updated_at)
					VALUES (?, ?, ?, ?, '[]', ?, ?)`,
					validID, c.name, c.state, c.lunsJSON, validTime, validTime)
				return err
			})
			if err != nil {
				t.Fatalf("seed corrupt row: %v", err)
			}
			_, err = LoadTargets(context.Background(), db)
			wantCode(t, err, errs.CodeInternal)
		})
	}
	// schema 门钉测:json_type 不是 array 的行在写入腿就被 DDL CHECK 拒绝
	// (装载层看不到这样的行,但门的在位需要钉)。
	db := mustOpenStoreDB(t)
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO blockshare_targets
			(id, name, state, luns_json, acls_json, created_at, updated_at)
			VALUES (?, ?, 'created', '{"lun":0}', '[]', ?, ?)`,
			validID, nameIscsi, validTime, validTime)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "CHECK constraint") {
		t.Fatalf("non-array luns set must be rejected by the DDL gate at write time, got %v", err)
	}
}

// 撤销链中途落账的快照(published+零 ACL)是合法行:逐腿证实逐腿持久化
// 的装配形态下,撤销中途的快照不得让下次装载拒绝启动。
func TestLoadAcceptsMidTeardownSnapshot(t *testing.T) {
	db := mustOpenStoreDB(t)
	rec := Target{
		UID:      "bs-1111111111111111111111",
		Name:     nameIscsi,
		Protocol: ProtocolISCSI,
		State:    StatePublished,
		LUNs:     []LUNMap{{LUN: 0, Backing: refOK}},
		ACLs:     nil,
	}
	persist(t, db, rec)
	got := mustLoadAll(t, db)
	if len(got) != 1 || !reflect.DeepEqual(got[0], rec) {
		t.Fatalf("mid-teardown snapshot must load verbatim, got %+v", got)
	}
}

// 对账纯函数:每种漂移词各一腿,干净输入零漂移。
func TestReconcileRecordsDriftClasses(t *testing.T) {
	record := Target{
		UID: "bs-1111111111111111111111", Name: nameIscsi,
		Protocol: ProtocolISCSI, State: StatePublished,
		LUNs: []LUNMap{{LUN: 0, Backing: refOK}, {LUN: 2, Backing: refTwo}},
		ACLs: []ACL{{Initiator: initiA}, {Initiator: initiB}},
	}
	present := TargetFacts{Name: nameIscsi, Present: true,
		LUNs: []LUNFact{{LUN: 0, Backing: backingPath}, {LUN: 2, Backing: "/var/lib/naslo/test-2.img"}},
		ACLs: []string{initiA, initiB}}

	if got := ReconcileRecords([]Target{record}, []TargetFacts{present}); got != nil {
		t.Fatalf("matching facts must yield zero drift, got %+v", got)
	}
	// backing 词形差异不是漂移(比对口径与 confirm* 一致,只结算单元号)。
	rewritten := present
	rewritten.LUNs = []LUNFact{{LUN: 0, Backing: "/dev/disk/by-id/renamed-1"}, {LUN: 2, Backing: "/var/renamed.img"}}
	if got := ReconcileRecords([]Target{record}, []TargetFacts{rewritten}); got != nil {
		t.Fatalf("backing word-form differences are not drift, got %+v", got)
	}

	cases := []struct {
		label  string
		record Target
		facts  []TargetFacts
		want   Drift
	}{
		{
			label:  "record ahead of backend",
			record: record,
			facts:  nil,
			want:   Drift{Kind: DriftTargetMissing, UID: record.UID, Name: record.Name},
		},
		{
			label:  "target absent from readback",
			record: record,
			facts:  []TargetFacts{{Name: nameIscsi, Present: false}},
			want:   Drift{Kind: DriftTargetMissing, UID: record.UID, Name: record.Name},
		},
		{
			label: "destroyed but lingering",
			record: func() Target {
				d := record
				d.State = StateDestroyed
				d.LUNs, d.ACLs = nil, nil
				return d
			}(),
			facts: []TargetFacts{present},
			want:  Drift{Kind: DriftTargetLingering, UID: record.UID, Name: record.Name},
		},
		{
			label:  "lun missing on backend",
			record: record,
			facts:  []TargetFacts{{Name: nameIscsi, Present: true, LUNs: []LUNFact{{LUN: 2, Backing: backingPath}}, ACLs: present.ACLs}},
			want:   Drift{Kind: DriftLUNMissing, UID: record.UID, Name: record.Name, LUN: 0},
		},
		{
			label:  "lun unexpected on backend",
			record: record,
			facts:  []TargetFacts{{Name: nameIscsi, Present: true, LUNs: append(append([]LUNFact(nil), present.LUNs...), LUNFact{LUN: 7, Backing: backingPath}), ACLs: present.ACLs}},
			want:   Drift{Kind: DriftLUNUnexpected, UID: record.UID, Name: record.Name, LUN: 7},
		},
		{
			label:  "acl missing on backend",
			record: record,
			facts:  []TargetFacts{{Name: nameIscsi, Present: true, LUNs: present.LUNs, ACLs: []string{initiA}}},
			want:   Drift{Kind: DriftACLMissing, UID: record.UID, Name: record.Name, Initiator: initiB},
		},
		{
			label:  "acl unexpected on backend",
			record: record,
			facts:  []TargetFacts{{Name: nameIscsi, Present: true, LUNs: present.LUNs, ACLs: []string{initiA, initiB, "iqn.1998-10.com.example:host-c"}}},
			want:   Drift{Kind: DriftACLUnexpected, UID: record.UID, Name: record.Name, Initiator: "iqn.1998-10.com.example:host-c"},
		},
		{
			label:  "unmanaged backend target",
			record: record,
			facts:  []TargetFacts{present, {Name: nameNvme, Present: true}},
			want:   Drift{Kind: DriftUnmanaged, Name: nameNvme},
		},
	}
	for _, c := range cases {
		t.Run(c.label, func(t *testing.T) {
			got := ReconcileRecords([]Target{c.record}, c.facts)
			// 每个场景只注入一腿漂移:期望恰好产一条,词与对象逐字段相等。
			if len(got) != 1 || got[0] != c.want {
				t.Fatalf("drift = %+v, want exactly one %+v", got, c.want)
			}
		})
	}
}

func mustLoadAll(t *testing.T, db *sqlite.DB) []Target {
	t.Helper()
	out, err := LoadTargets(context.Background(), db)
	if err != nil {
		t.Fatalf("LoadTargets: %v", err)
	}
	return out
}

func mustGet(t *testing.T, m *Model, uid string) Target {
	t.Helper()
	out, err := m.GetTarget(context.Background(), uid)
	if err != nil {
		t.Fatalf("GetTarget(%s): %v", uid, err)
	}
	return out
}

// storeEpoch 是落库种子行使用的定宽 UTC 时刻(30 字符时间戳纪律)。
var storeEpoch = time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
