package storage

// Storage Space 领域模型与乐观并发的验收测试(naslo-i7z):
//   - 双 revision 生命周期:创建(External/Unknown/0/0/v1)→ 观察推进
//     observed → 基线确认追平 confirmed;
//   - drift 判定:Managed 且 confirmed != observed 才呈现变化;External
//     空间不产 drift(外部变化直接刷新);
//   - 乐观并发:stale entity_version 提交被 CAS 拒绝(typed
//     RESOURCE_VERSION_CONFLICT,携带当前版本),行不被改写;
//   - observed_revision 单调:迟到旧观察被拒;
//   - 词汇 CHECK 与创建默认;bridges 到 devicesweep/capacity 的投影。

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// mustOpenDB bootstraps a fresh control database (full migration chain
// including v5) and registers cleanup.
func mustOpenDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control-"+strings.ReplaceAll(t.Name(), "/", "_")+".db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustCreateSpace(t *testing.T, db *sqlite.DB, name string) Space {
	t.Helper()
	s, err := CreateSpace(context.Background(), db, SpaceSpec{Name: name})
	if err != nil {
		t.Fatalf("create space %q: %v", name, err)
	}
	return s
}

func TestSpaceLifecycleAndDrift(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	s := mustCreateSpace(t, db, "tank")
	// 创建默认:External(未纳管)+ Unknown(未观察)+ 双 revision 0 +
	// entity_version 1。
	if s.Management != ManagementExternal || s.Availability != AvailabilityUnknown {
		t.Fatalf("new space defaults: %+v", s)
	}
	if s.ConfirmedRevision != 0 || s.ObservedRevision != 0 || s.EntityVersion != 1 {
		t.Fatalf("new space counters: %+v", s)
	}
	// External 空间:即使两 revision 不等也不产 drift(§3.2 变化轴只对
	// Managed 比较基线;External 直接刷新)。先造出"不等"的初值:
	// 观察推进 observed 到 1。
	if err := ObserveSpace(ctx, db, s.UID, 1, AvailabilityAvailable, 1); err != nil {
		t.Fatalf("observe v1: %v", err)
	}
	got, err := GetSpace(ctx, db, s.UID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.EntityVersion != 2 {
		t.Fatalf("entity version after observe = %d, want 2", got.EntityVersion)
	}
	if SpaceDrift(got) {
		t.Fatal("External space must not present drift (observed moves directly, no user baseline to defend)")
	}

	// 纳管:External→Managed(授权入口见 space_bindings_test)。
	if _, err := AdoptSpace(ctx, db, s.UID, 2, BindingSpec{Provider: "fslocal", FsUUID: "uuid-a"}); err != nil {
		t.Fatalf("adopt: %v", err)
	}
	// 观察推进 observed(3)——Managed 且 confirmed(0) != observed(3):
	// drift 呈现"变化"。
	if err := ObserveSpace(ctx, db, s.UID, 3, AvailabilityAvailable, 3); err != nil {
		t.Fatalf("observe v3: %v", err)
	}
	got, _ = GetSpace(ctx, db, s.UID)
	if !SpaceDrift(got) {
		t.Fatalf("managed space with confirmed=%d observed=%d must drift", got.ConfirmedRevision, got.ObservedRevision)
	}
	// 用户接受当前状态 = 确认基线:追平后 drift 消失。
	if err := ConfirmBaseline(ctx, db, s.UID, got.EntityVersion); err != nil {
		t.Fatalf("confirm baseline: %v", err)
	}
	got, _ = GetSpace(ctx, db, s.UID)
	if got.ConfirmedRevision != 3 {
		t.Fatalf("confirmed revision = %d, want 3", got.ConfirmedRevision)
	}
	if SpaceDrift(got) {
		t.Fatal("confirmed == observed must clear drift")
	}
	// Managed 且相等:不 drift。Equal-Managed 已由上一断言覆盖;补一条
	// 显式相等检查(防 SpaceDrift 把 Managed 当作恒真)。
	got.ConfirmedRevision = got.ObservedRevision
	if SpaceDrift(got) {
		t.Fatal("managed with equal revisions must not drift")
	}
}

func TestSpaceStaleEntityVersionRejected(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	s := mustCreateSpace(t, db, "stale")

	// 并发赢家:以 v1 提交一次观察 → 行前进到 v2。
	if err := ObserveSpace(ctx, db, s.UID, 1, AvailabilityAvailable, 1); err != nil {
		t.Fatalf("winning observe: %v", err)
	}
	// 输家:仍拿 v1 提交(基于旧读)。CAS 必拒,typed
	// RESOURCE_VERSION_CONFLICT,并回传当前版本(§4.3)。
	err := ObserveSpace(ctx, db, s.UID, 5, AvailabilityAvailable, 1)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale observe err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	var e *errs.Error
	if !asErrs(err, &e) || e.Details["currentVersion"] != "2" || e.Details["expectedVersion"] != "1" {
		t.Fatalf("conflict details = %+v, want expected=1 current=2", e)
	}
	// 行未被改写:observed 仍是赢家的 1,版本仍是 2。
	got, _ := GetSpace(ctx, db, s.UID)
	if got.ObservedRevision != 1 || got.EntityVersion != 2 {
		t.Fatalf("loser mutated the row: %+v", got)
	}
	// 输家用当前版本重新提交(基于 B 的新基线):成功。
	if err := ObserveSpace(ctx, db, s.UID, 5, AvailabilityAvailable, 2); err != nil {
		t.Fatalf("resubmit at current version: %v", err)
	}
	got, _ = GetSpace(ctx, db, s.UID)
	if got.ObservedRevision != 5 || got.EntityVersion != 3 {
		t.Fatalf("resubmitted row: %+v", got)
	}
}

func TestSpaceObservedRevisionMonotonic(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	s := mustCreateSpace(t, db, "mono")

	if err := ObserveSpace(ctx, db, s.UID, 7, AvailabilityAvailable, 1); err != nil {
		t.Fatalf("observe 7: %v", err)
	}
	// 迟到的旧观察(observed=3 < 7):CAS 零行退出——typed 版本冲突,
	// 不得退休新事实(先落账者赢,§4.3 拒绝旧提交)。
	err := ObserveSpace(ctx, db, s.UID, 3, AvailabilityUnavailable, 2)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("late observe err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	got, _ := GetSpace(ctx, db, s.UID)
	if got.ObservedRevision != 7 || got.Availability != AvailabilityAvailable || got.EntityVersion != 2 {
		t.Fatalf("late observation mutated the row: %+v", got)
	}
}

func TestSpaceValidationAndVocabulary(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	// 名字规范化+非空。
	if _, err := CreateSpace(ctx, db, SpaceSpec{Name: "   "}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("blank name err = %v, want SCHEMA_INVALID", err)
	}
	// 词汇 CHECK:非法管理类别/可用性 typed SCHEMA_INVALID。
	if _, err := CreateSpace(ctx, db, SpaceSpec{Name: "a", Management: "Takeover"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bad management err = %v, want SCHEMA_INVALID", err)
	}
	if _, err := CreateSpace(ctx, db, SpaceSpec{Name: "a", Availability: "Fine"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bad availability err = %v, want SCHEMA_INVALID", err)
	}
	if err := ObserveSpace(ctx, db, "spc-nope", 1, "NotAState", 1); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("observe bad availability err = %v, want SCHEMA_INVALID", err)
	}
	// 重名 typed ALREADY_EXISTS(§3.2:名称不是身份,UNIQUE 在 DDL)。
	if _, err := CreateSpace(ctx, db, SpaceSpec{Name: "dup"}); err != nil {
		t.Fatalf("create dup: %v", err)
	}
	if _, err := CreateSpace(ctx, db, SpaceSpec{Name: "dup"}); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate name err = %v, want ALREADY_EXISTS", err)
	}
	// 缺失 UID 读取 typed NOT_FOUND(无生命周期枚举)。
	if _, err := GetSpace(ctx, db, "spc-missing0000000000"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing get err = %v, want NOT_FOUND", err)
	}
	// 对不存在行提交观察:NOT_FOUND,不是伪冲突。
	if err := ObserveSpace(ctx, db, "spc-missing0000000000", 1, AvailabilityAvailable, 1); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("observe missing err = %v, want NOT_FOUND", err)
	}
}

// naslo-fe1p 红测:域级穿越名 typed 拒。产品空间名是前端派生式挂载点
// /srv/spaces/<name> 的源(validLVMName 同精神、前端 spaceNameDefect 同
// 款词形),携带路径段/空白/选项形的名字必须在域面 typed SCHEMA_INVALID,
// 而不是落账成台账行。
func TestCreateSpaceRejectsTraversalName(t *testing.T) {
	db := mustOpenDB(t)
	for _, name := range []string{"../foo", "a/b", ".", "..", "-lead", "a b", strings.Repeat("a", 128)} {
		if _, err := CreateSpace(context.Background(), db, SpaceSpec{Name: name}); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("traversal-shaped name %q err = %v, want SCHEMA_INVALID", name, err)
		}
	}
}

// 时间戳纪律:行时间戳以定宽 30 字符 jsonx 格式落库(DDL CHECK 兜底,
// 这里验证写入侧真的产生了该形状),ListSpaces 确定性返回。
func TestSpaceTimestampsCanonical(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	s := mustCreateSpace(t, db, "ts")
	got, err := GetSpace(ctx, db, s.UID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	var created, updated string
	err = db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT created_at, updated_at FROM storage_spaces WHERE id = ?`, s.UID).
			Scan(&created, &updated)
	})
	if err != nil {
		t.Fatalf("read raw timestamps: %v", err)
	}
	for _, ts := range []string{created, updated} {
		if len(ts) != 30 {
			t.Fatalf("stored timestamp %q is not the 30-char canonical form", ts)
		}
		if _, err := time.Parse(jsonx.TimeLayout, ts); err != nil {
			t.Fatalf("stored timestamp %q not canonical: %v", ts, err)
		}
	}
	// ListSpaces 确定性返回。
	list, err := ListSpaces(ctx, db)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].UID != s.UID {
		t.Fatalf("list = %+v", list)
	}
	// round-trip 保真。
	if !got.CreatedAt.Equal(list[0].CreatedAt) {
		t.Fatal("created_at round-trip drift")
	}
}

// 衔接投影:devicesweep 台账的 ObservedDevice → 身份证据;强字段进入
// wwn/serial/fs_uuid,设备名是别名从不进入;挂载 → 位置证据;capacity
// 双轴 → 可用性(Unknown 优先,不 fail-open)。
func TestObservationBridges(t *testing.T) {
	dev := ObservedDevice{
		MajorMinor: "8:1", Name: "sda", Fstype: "ext4",
		UUID: "fs-uuid-1", WWN: "wwn-9", Serial: "S/N-9",
	}
	ev := EvidenceFromObservedDevice(dev)
	if ev.Device != "8:1" || ev.FSUUID != "fs-uuid-1" || ev.WWN != "wwn-9" || ev.Serial != "S/N-9" || ev.Fstype != "ext4" {
		t.Fatalf("evidence projection: %+v", ev)
	}
	if strings.Contains(ev.Device, "sda") {
		t.Fatal("device name leaked into identity evidence (alias, not identity)")
	}
	loc := LocationFromDeviceMount(ObservedDeviceMount{Device: "8:1", MountPoint: "/mnt/tank"})
	if loc.Device != "8:1" || loc.Path != "/mnt/tank" {
		t.Fatalf("location projection: %+v", loc)
	}
	// 可用性折叠。
	cases := []struct {
		bytes, inodes FactState
		want          string
	}{
		{FactTrue, FactTrue, AvailabilityAvailable},
		{FactFalse, FactTrue, AvailabilityUnavailable},
		{FactTrue, FactFalse, AvailabilityUnavailable},
		{FactUnknown, FactTrue, AvailabilityUnknown},
		{FactTrue, FactUnknown, AvailabilityUnknown},
		{FactFalse, FactUnknown, AvailabilityUnknown}, // Unknown 优先于故障呈现
	}
	for _, c := range cases {
		if got := AvailabilityFromCapacity(c.bytes, c.inodes); got != c.want {
			t.Fatalf("AvailabilityFromCapacity(%s,%s) = %s, want %s", c.bytes, c.inodes, got, c.want)
		}
	}
}

// asErrs extracts the typed *errs.Error for detail assertions.
func asErrs(err error, target **errs.Error) bool {
	return errors.As(err, target)
}
