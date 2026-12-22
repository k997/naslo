package storage

// space_bindings 验收测试(naslo-i7z):
//   - 纳管授权:External→Managed 只经采纳腿 adoptSpaceTx(分步面
//     AdoptSpace 与原子登记面 CreateSpaceWithBinding 同走),绑定行与
//     类别迁移同一写事务;无强字段证据 typed SCHEMA_INVALID(缺证据
//     就拒绝,不静默建立无身份绑定);
//   - 停止管理(Managed→External 解绑)保留底层资源:绑定行被删除,
//     storage_spaces 行与其全部业务字段(名称、双 revision、时间戳)
//     原样保留——资源销毁不在本路径(docs/lessons/storage.md §3:
//     发现≠导入≠管理≠销毁);
//   - 重复纳管 typed ALREADY_EXISTS(纳管不是可重复授予的开关);
//   - stale entity_version 的纳管/解绑被 CAS 拒绝(typed 冲突),
//     绑定不被建立/不丢失;
//   - 字段 round-trip 与 created_at 定宽格式。

import (
	"context"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

func TestBindingRequiresStrongIdentityEvidence(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	s := mustCreateSpace(t, db, "bare")

	// 只有路径:位置不是身份(§3.2)——没有强字段就没有可核验的
	// 身份,绑定无从建立。
	_, err := AdoptSpace(ctx, db, s.UID, 1, BindingSpec{Provider: "fslocal", Path: "/mnt/data"})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("path-only adopt err = %v, want SCHEMA_INVALID", err)
	}
	// Provider 必填。
	if _, err := AdoptSpace(ctx, db, s.UID, 1, BindingSpec{FsUUID: "uuid-a"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("provider-less adopt err = %v, want SCHEMA_INVALID", err)
	}
	// 失败的尝试不得留下任何授权痕迹:类别、版本、绑定行全部原样。
	got, _ := GetSpace(ctx, db, s.UID)
	if got.Management != ManagementExternal || got.EntityVersion != 1 {
		t.Fatalf("rejected adopt mutated the space: %+v", got)
	}
	if _, err := GetBinding(ctx, db, s.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding left behind by rejected adopt: %v", err)
	}
}

func TestAdoptGrantsManagement(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	s := mustCreateSpace(t, db, "managed")

	binding, err := AdoptSpace(ctx, db, s.UID, 1, BindingSpec{
		Provider: "fslocal", FsUUID: "uuid-a", WWN: "wwn-1", Path: "/mnt/tank",
	})
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if binding.SpaceUID != s.UID || binding.Provider != "fslocal" ||
		binding.FsUUID != "uuid-a" || binding.WWN != "wwn-1" || binding.Path != "/mnt/tank" {
		t.Fatalf("binding round-trip: %+v", binding)
	}
	got, _ := GetSpace(ctx, db, s.UID)
	if got.Management != ManagementManaged {
		t.Fatalf("space management = %s, want Managed", got.Management)
	}
	if got.EntityVersion != 2 {
		t.Fatalf("adoption must bump entity_version: %+v", got)
	}
	// 字段 round-trip(读路径)。
	back, err := GetBinding(ctx, db, s.UID)
	if err != nil {
		t.Fatalf("get binding: %v", err)
	}
	if back.UID != binding.UID || back.Serial != binding.Serial {
		t.Fatalf("binding read mismatch: %+v vs %+v", back, binding)
	}
	var created string
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT created_at FROM space_bindings WHERE id = ?`, binding.UID).Scan(&created)
	}); err != nil {
		t.Fatalf("raw read: %v", err)
	}
	if len(created) != 30 {
		t.Fatalf("binding created_at %q not the 30-char canonical form", created)
	}
	if _, err := jsonx.ParseTime(created); err != nil {
		t.Fatalf("binding created_at not canonical: %v", err)
	}
	if _, err := jsonx.ParseTime(back.CreatedAt.Format(jsonx.TimeLayout)); err != nil {
		t.Fatalf("binding created_at round-trip: %v", err)
	}

	// 重复纳管:纳管不是可重复授予的开关(换后端走显式 rebind)。
	if _, err := AdoptSpace(ctx, db, s.UID, got.EntityVersion, BindingSpec{Provider: "p2", FsUUID: "uuid-b"}); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("repeat adopt err = %v, want ALREADY_EXISTS", err)
	}
}

func TestAdoptStaleVersionRejected(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	s := mustCreateSpace(t, db, "race")

	// 并发赢家:观察推进 v1→v2。输家基于 v1 提交纳管:CAS 必拒。
	if err := ObserveSpace(ctx, db, s.UID, 1, AvailabilityAvailable, 1); err != nil {
		t.Fatalf("winning observe: %v", err)
	}
	if _, err := AdoptSpace(ctx, db, s.UID, 1, BindingSpec{Provider: "fslocal", Serial: "SN-1"}); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale adopt err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	got, _ := GetSpace(ctx, db, s.UID)
	if got.Management != ManagementExternal || got.EntityVersion != 2 {
		t.Fatalf("stale adopt mutated the space: %+v", got)
	}
	if _, err := GetBinding(ctx, db, s.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("stale adopt left a binding row: %v", err)
	}
}

// 验收核心:停止管理(Managed→External 解绑)保留底层资源——绑定行
// 删除不影响空间行,资源销毁不在本路径。
func TestReleasePreservesUnderlyingResource(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	s := mustCreateSpace(t, db, "tank-a")

	if _, err := AdoptSpace(ctx, db, s.UID, 1, BindingSpec{Provider: "fslocal", FsUUID: "uuid-a"}); err != nil {
		t.Fatalf("adopt: %v", err)
	}
	// 纳管后继续观察与确认,留下丰富的资源事实。
	if err := ObserveSpace(ctx, db, s.UID, 4, AvailabilityAvailable, 2); err != nil {
		t.Fatalf("observe: %v", err)
	}
	if err := ConfirmBaseline(ctx, db, s.UID, 3); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	pre, _ := GetSpace(ctx, db, s.UID)

	// 停止管理:解绑。
	if err := ReleaseSpace(ctx, db, s.UID, pre.EntityVersion); err != nil {
		t.Fatalf("release: %v", err)
	}
	post, err := GetSpace(ctx, db, s.UID)
	if err != nil {
		t.Fatalf("space row vanished on unbind: %v", err)
	}
	// 资源(NAS 侧空间登记与其全部观察事实)原样保留:身份、名称、
	// 双 revision、创建/更新时间都不动;只有管理类别与并发版本前进。
	if post.UID != pre.UID || post.Name != pre.Name {
		t.Fatalf("unbind changed resource identity: %+v -> %+v", pre, post)
	}
	if post.ConfirmedRevision != 4 || post.ObservedRevision != 4 {
		t.Fatalf("unbind lost observation facts: %+v", post)
	}
	if !post.CreatedAt.Equal(pre.CreatedAt) {
		t.Fatalf("unbind rewrote created_at: %v -> %v", pre.CreatedAt, post.CreatedAt)
	}
	if post.Management != ManagementExternal {
		t.Fatalf("space after release: %+v, want External", post)
	}
	if post.EntityVersion != pre.EntityVersion+1 {
		t.Fatalf("release must bump entity_version exactly once: %+v", post)
	}
	// 绑定行已收回。
	if _, err := GetBinding(ctx, db, s.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding survived unbind: %v", err)
	}
	list, _ := ListBindings(ctx, db)
	if len(list) != 0 {
		t.Fatalf("bindings after unbind: %+v", list)
	}
	// 空间仍可观察(资源在,External 呈现)。
	if err := ObserveSpace(ctx, db, s.UID, 5, AvailabilityAvailable, post.EntityVersion); err != nil {
		t.Fatalf("external space not observable after unbind: %v", err)
	}

	// 对 External 空间解绑:显式拒绝,不是静默 no-op(409 Blocked)。
	if err := ReleaseSpace(ctx, db, s.UID, post.EntityVersion+1); !errs.Is(err, CodeSpaceNotManaged) {
		t.Fatalf("release of External space err = %v, want SPACE_NOT_MANAGED", err)
	}
}

func TestReleaseStaleVersionRejected(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	s := mustCreateSpace(t, db, "race2")

	if _, err := AdoptSpace(ctx, db, s.UID, 1, BindingSpec{Provider: "fslocal", WWN: "wwn-1"}); err != nil {
		t.Fatalf("adopt: %v", err)
	}
	// 并发赢家推进版本;输家基于 v2 解绑:CAS 必拒,绑定保留。
	if err := ObserveSpace(ctx, db, s.UID, 9, AvailabilityAvailable, 2); err != nil {
		t.Fatalf("winning observe: %v", err)
	}
	if err := ReleaseSpace(ctx, db, s.UID, 2); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale release err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	got, _ := GetSpace(ctx, db, s.UID)
	if got.Management != ManagementManaged {
		t.Fatalf("stale release changed management: %+v", got)
	}
	b, err := GetBinding(ctx, db, s.UID)
	if err != nil {
		t.Fatalf("stale release destroyed the binding: %v", err)
	}
	if b.WWN != "wwn-1" {
		t.Fatalf("binding tampered by stale release: %+v", b)
	}
	// 用当前版本重新提交:成功,时间戳前进。
	if err := ReleaseSpace(ctx, db, s.UID, got.EntityVersion); err != nil {
		t.Fatalf("resubmitted release: %v", err)
	}
	if _, err := GetBinding(ctx, db, s.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding survived successful unbind")
	}
}

// 词汇与 DDL 一致性:时间戳 CHECK 由迁移钉死;领域写入必须落在词汇内。
func TestBindingVocabularyAgainstDDL(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	s := mustCreateSpace(t, db, "vocab")
	_, err := AdoptSpace(ctx, db, s.UID, 1, BindingSpec{Provider: "fslocal", FsUUID: "x"})
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	// 时间戳经 jsonx 落库(与 DDL CHECK length=30 一致):
	var created string
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT created_at FROM space_bindings WHERE space_id = ?`, s.UID).Scan(&created)
	}); err != nil {
		t.Fatalf("read: %v", err)
	}
	if _, err := time.Parse(jsonx.TimeLayout, created); err != nil {
		t.Fatalf("non-canonical created_at %q", created)
	}
}
