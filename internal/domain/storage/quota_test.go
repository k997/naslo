package storage

// quota.go 的三层配额语义验收测试(naslo-d3z.5):
//   - Space 层:只有后端原生强制一种真实语义——能力端口签字支持才可登记;
//     默认零装配 fail-closed 全拒(typed UNSUPPORTED,不虚构空间限额);
//   - Shared Folder 层:登记要求 Active 目录真实存在,scope 从目录行派生;
//     读回执行范围 NAS_WRITE_FACE(诚实边界:协议直访不受限);
//   - User 层:按(用户, 空间)登记,主体必须是 ACTIVE 的 usr-;
//   - 超限闸 EvaluateWrite:纯判定,用量证据缺席/过期 fail-closed
//     (OBSERVATION_STALE),超限 typed QUOTA_EXCEEDED 带层归因;
//   - 嵌套裁决(naslo-d3z.5,architecture.md §5.1):NAS 写面闸不重复执行
//     空间上界——层集合由写面入口决定,闸只判定装载进来的层;一次写入须
//     同时通过所有已登记适用层(文件夹+用户);未登记层不限。
//
// 纪律对齐:两段式 RowsAffected;CAS stale → RESOURCE_VERSION_CONFLICT;
// 用量数字无实时性承诺(observedAt 携带,新鲜度预算由调用方声明)。

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// sqlTx 是测试播种用的写事务句柄别名。
type sqlTx = sql.Tx

// quotaErrDetail extracts one detail from a typed error (errs.Error.Details
// 是导出字段;经 errors.As 取回)。
func quotaErrDetail(t *testing.T, err error, key string) string {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("typed error required, got %T: %v", err, err)
	}
	return e.Details[key]
}

// stubSpaceQuotaCaps 是装配层能力声明的测试替身:provider → 是否原生强制
// 空间配额。生产侧由具体后端 Provider(ZFS,naslo-0t4.3 面)供给。
type stubSpaceQuotaCaps map[string]bool

func (s stubSpaceQuotaCaps) SupportsSpaceQuota(provider string) bool {
	return s[provider]
}

func mustAdoptBinding(t *testing.T, db *sqlite.DB, spaceUID, provider string) Binding {
	t.Helper()
	b, err := AdoptSpace(context.Background(), db, spaceUID, 1, BindingSpec{
		Provider: provider, FsUUID: "fsuuid-" + provider,
	})
	if err != nil {
		t.Fatalf("adopt binding %s on %s: %v", provider, spaceUID, err)
	}
	return b
}

func seedActiveFolder(t *testing.T, db *sqlite.DB, id, spaceUID, name string) {
	t.Helper()
	now := jsonx.FormatTime(time.Now())
	err := db.Mutate(context.Background(), func(tx *sqlTx) error {
		_, err := tx.ExecContext(context.Background(),
			`INSERT INTO shared_folders (id, name, space_id, path, read_only, status,
			    entity_version, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 0, 'Active', 1, ?, ?)`,
			id, name, spaceUID, "/mnt/data/"+name, now, now)
		return err
	})
	if err != nil {
		t.Fatalf("seed folder %s: %v", name, err)
	}
}

func seedTombstonedFolder(t *testing.T, db *sqlite.DB, id, spaceUID, name string) {
	t.Helper()
	now := jsonx.FormatTime(time.Now())
	err := db.Mutate(context.Background(), func(tx *sqlTx) error {
		_, err := tx.ExecContext(context.Background(),
			`INSERT INTO shared_folders (id, name, space_id, path, read_only, status,
			    entity_version, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 0, 'Deleted', 2, ?, ?)`,
			id, name, spaceUID, "/mnt/data/"+name, now, now)
		return err
	})
	if err != nil {
		t.Fatalf("seed tombstone %s: %v", name, err)
	}
}

// seedPrincipal 播一条任意 type/state 的 principals 行(GROUP 反例用)。
func seedPrincipal(t *testing.T, db *sqlite.DB, id, typ, state string) {
	t.Helper()
	now := jsonx.FormatTime(time.Now())
	err := db.Mutate(context.Background(), func(tx *sqlTx) error {
		_, err := tx.ExecContext(context.Background(),
			`INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
			 VALUES (?, 'LOCAL', ?, ?, ?, ?, ?)`,
			id, typ, "principal-"+id, state, now, now)
		return err
	})
	if err != nil {
		t.Fatalf("seed principal %s: %v", id, err)
	}
}

func seedUser(t *testing.T, db *sqlite.DB, id, state string) {
	t.Helper()
	now := jsonx.FormatTime(time.Now())
	err := db.Mutate(context.Background(), func(tx *sqlTx) error {
		_, err := tx.ExecContext(context.Background(),
			`INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
			 VALUES (?, 'LOCAL', 'USER', ?, ?, ?, ?)`,
			id, "user-"+id, state, now, now)
		return err
	})
	if err != nil {
		t.Fatalf("seed user %s: %v", id, err)
	}
}

func TestSpaceQuotaRefusesWithoutBackendSupport(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := mustCreateSpace(t, db, "quota-space-a")

	// 无绑定:没有后端身份就谈不上"后端强制",登记拒绝。
	_, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSpace), SubjectUID: space.UID, LimitBytes: 1000,
	}, 0)
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("unbound space quota: want UNSUPPORTED, got %v", err)
	}

	// 有绑定但本机能力端口零装配(默认 fail-closed):同样拒绝,不虚构。
	mustAdoptBinding(t, db, space.UID, "single-disk")
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSpace), SubjectUID: space.UID, LimitBytes: 1000,
	}, 0)
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("unsupported backend quota: want UNSUPPORTED, got %v", err)
	}

	// 未知空间:typed NOT_FOUND。
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSpace), SubjectUID: ids.NewUID("spc-"), LimitBytes: 1000,
	}, 0)
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown space quota: want NOT_FOUND, got %v", err)
	}

	// 词汇与非正限额:SCHEMA_INVALID。
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: "DISK", SubjectUID: space.UID, LimitBytes: 1000,
	}, 0)
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bad layer: want SCHEMA_INVALID, got %v", err)
	}
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSpace), SubjectUID: space.UID, LimitBytes: 0,
	}, 0)
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("zero limit: want SCHEMA_INVALID, got %v", err)
	}
}

func TestSpaceQuotaSetReadBackAndCAS(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	SetSpaceQuotaCapabilities(stubSpaceQuotaCaps{"zfs": true})
	t.Cleanup(func() { SetSpaceQuotaCapabilities(failClosedSpaceQuotaCaps{}) })

	space := mustCreateSpace(t, db, "quota-space-b")
	mustAdoptBinding(t, db, space.UID, "zfs")

	// 支持的后端上可设置并读回:执行范围如实标 BACKEND,scope 派生为自身。
	created, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSpace), SubjectUID: space.UID, LimitBytes: 1000,
	}, 0)
	if err != nil {
		t.Fatalf("set space quota: %v", err)
	}
	if created.Enforcement() != QuotaEnforcementBackend {
		t.Fatalf("space quota enforcement = %q, want %q", created.Enforcement(), QuotaEnforcementBackend)
	}
	if created.ScopeUID != space.UID || created.EntityVersion != 1 || created.LimitBytes != 1000 {
		t.Fatalf("unexpected created quota: %+v", created)
	}

	// CAS 更新;stale 版本 typed RESOURCE_VERSION_CONFLICT。
	updated, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSpace), SubjectUID: space.UID, LimitBytes: 2000,
	}, 1)
	if err != nil {
		t.Fatalf("update space quota: %v", err)
	}
	if updated.EntityVersion != 2 || updated.LimitBytes != 2000 {
		t.Fatalf("unexpected updated quota: %+v", updated)
	}
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSpace), SubjectUID: space.UID, LimitBytes: 3000,
	}, 1)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale update: want RESOURCE_VERSION_CONFLICT, got %v", err)
	}

	got, err := GetQuota(ctx, db, QuotaLayerSpace, space.UID, space.UID)
	if err != nil {
		t.Fatalf("get quota: %v", err)
	}
	if got.Quota.LimitBytes != 2000 || got.Usage.Observed {
		t.Fatalf("unexpected read-back: %+v (usage observed=%v)", got.Quota, got.Usage.Observed)
	}
}

func TestSharedFolderQuotaSemantics(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := mustCreateSpace(t, db, "quota-space-c")
	folderUID := ids.NewUID("shf-")
	seedActiveFolder(t, db, folderUID, space.UID, "quota-share")

	// Active 目录上可登记;scope 从目录行派生(调用方 scope 必须一致或空)。
	created, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: folderUID, LimitBytes: 5000,
	}, 0)
	if err != nil {
		t.Fatalf("set folder quota: %v", err)
	}
	if created.ScopeUID != space.UID {
		t.Fatalf("folder quota scope = %q, want derived %q", created.ScopeUID, space.UID)
	}
	if created.Enforcement() != QuotaEnforcementNASWriteFace {
		t.Fatalf("folder quota enforcement = %q, want %q",
			created.Enforcement(), QuotaEnforcementNASWriteFace)
	}

	// 调用方 scope 与派生事实不一致:SCHEMA_INVALID(不静默改写调用方输入)。
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: folderUID,
		ScopeUID: ids.NewUID("spc-"), LimitBytes: 5000,
	}, created.EntityVersion)
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("mismatched scope: want SCHEMA_INVALID, got %v", err)
	}

	// 不存在的目录与墓碑目录:typed NOT_FOUND。
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: ids.NewUID("shf-"), LimitBytes: 5000,
	}, 0)
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown folder: want NOT_FOUND, got %v", err)
	}
	tombUID := ids.NewUID("shf-")
	seedTombstonedFolder(t, db, tombUID, space.UID, "dead-share")
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: tombUID, LimitBytes: 5000,
	}, 0)
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("deleted folder: want NOT_FOUND, got %v", err)
	}
}

func TestUserQuotaSemantics(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := mustCreateSpace(t, db, "quota-space-d")
	userUID := ids.NewUID("usr-")
	seedUser(t, db, userUID, "ACTIVE")

	created, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerUser), SubjectUID: userUID, ScopeUID: space.UID, LimitBytes: 7000,
	}, 0)
	if err != nil {
		t.Fatalf("set user quota: %v", err)
	}
	if created.Enforcement() != QuotaEnforcementNASWriteFace {
		t.Fatalf("user quota enforcement = %q, want %q",
			created.Enforcement(), QuotaEnforcementNASWriteFace)
	}

	// scope 必填且必须指向存在的空间。
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerUser), SubjectUID: userUID, LimitBytes: 7000,
	}, 0)
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("missing scope: want SCHEMA_INVALID, got %v", err)
	}
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerUser), SubjectUID: userUID,
		ScopeUID: ids.NewUID("spc-"), LimitBytes: 7000,
	}, 0)
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown scope space: want NOT_FOUND, got %v", err)
	}

	// 非 ACTIVE 主体与非 USER 主体:NOT_FOUND(不活跃主体不收新限额)。
	disabled := ids.NewUID("usr-")
	seedUser(t, db, disabled, "DISABLED")
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerUser), SubjectUID: disabled, ScopeUID: space.UID, LimitBytes: 7000,
	}, 0)
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("disabled user: want NOT_FOUND, got %v", err)
	}
	group := ids.NewUID("grp-")
	seedPrincipal(t, db, group, "GROUP", "ACTIVE")
	// 非 USER 主体首先被层前缀词表拒绝(形状错先于存在性查找)。
	_, err = SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerUser), SubjectUID: group, ScopeUID: space.UID, LimitBytes: 7000,
	}, 0)
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("group subject: want SCHEMA_INVALID, got %v", err)
	}
}

func TestEvaluateWriteQuotaRejections(t *testing.T) {
	now := time.Now()
	spaceUID := ids.NewUID("spc-")
	folderLimit := QuotaLimit{
		UID: ids.NewUID("qta-"), Layer: string(QuotaLayerSharedFolder),
		SubjectUID: ids.NewUID("shf-"), ScopeUID: spaceUID, LimitBytes: 1000,
	}
	// 900 已用,再写 200 超限:typed QUOTA_EXCEEDED,层归因逐字携带。
	folderClaim := QuotaClaim{
		Limit: folderLimit,
		Usage: Usage{Bytes: 900, ObservedAt: now.Add(-time.Second), Observed: true},
	}
	err := EvaluateWrite(now, time.Minute, 200, folderClaim)
	if !errs.Is(err, CodeStorageQuotaExceeded) {
		t.Fatalf("over-limit write: want QUOTA_EXCEEDED, got %v", err)
	}
	if layer := quotaErrDetail(t, err, "layer"); layer != string(QuotaLayerSharedFolder) {
		t.Fatalf("rejection layer detail = %q, want SHARED_FOLDER", layer)
	}

	// 恰好触顶(limit 是含值上界):放行。
	if err := EvaluateWrite(now, time.Minute, 100, folderClaim); err != nil {
		t.Fatalf("exact-limit write: want allow, got %v", err)
	}

	// User 层归因。
	userClaim := QuotaClaim{
		Limit: QuotaLimit{
			UID: ids.NewUID("qta-"), Layer: string(QuotaLayerUser),
			SubjectUID: ids.NewUID("usr-"), ScopeUID: spaceUID, LimitBytes: 500,
		},
		Usage: Usage{Bytes: 450, ObservedAt: now.Add(-time.Second), Observed: true},
	}
	err = EvaluateWrite(now, time.Minute, 100, userClaim)
	if !errs.Is(err, CodeStorageQuotaExceeded) {
		t.Fatalf("user over-limit: want QUOTA_EXCEEDED, got %v", err)
	}
	if layer := quotaErrDetail(t, err, "layer"); layer != string(QuotaLayerUser) {
		t.Fatalf("rejection layer detail = %q, want USER", layer)
	}

	// 组合规则:一次写入须同时通过所有已登记适用层;文件夹过、用户超 →
	// 以 USER 层拒绝。
	err = EvaluateWrite(now, time.Minute, 100, folderClaim, userClaim)
	if !errs.Is(err, CodeStorageQuotaExceeded) {
		t.Fatalf("conjunction: want QUOTA_EXCEEDED, got %v", err)
	}
	if layer := quotaErrDetail(t, err, "layer"); layer != string(QuotaLayerUser) {
		t.Fatalf("conjunction layer = %q, want USER", layer)
	}

	// 未登记层不限:空 claims 放行任意请求。
	if err := EvaluateWrite(now, time.Minute, 1<<40); err != nil {
		t.Fatalf("unregistered layers must not limit: got %v", err)
	}

	// 证据 fail-closed:从未观察 → OBSERVATION_STALE,不按"未超限"放行。
	unobserved := QuotaClaim{Limit: folderLimit}
	if err := EvaluateWrite(now, time.Minute, 1, unobserved); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("unobserved usage: want OBSERVATION_STALE, got %v", err)
	}
	// 证据超出调用方新鲜度预算 → OBSERVATION_STALE。
	stale := QuotaClaim{
		Limit: folderLimit,
		Usage: Usage{Bytes: 1, ObservedAt: now.Add(-2 * time.Minute), Observed: true},
	}
	if err := EvaluateWrite(now, time.Minute, 1, stale); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("stale usage: want OBSERVATION_STALE, got %v", err)
	}
	// 时钟倒挂(观察在未来)= 证据不可靠 → OBSERVATION_STALE。
	future := QuotaClaim{
		Limit: folderLimit,
		Usage: Usage{Bytes: 1, ObservedAt: now.Add(time.Minute), Observed: true},
	}
	if err := EvaluateWrite(now, time.Minute, 1, future); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("future usage: want OBSERVATION_STALE, got %v", err)
	}

	// 负请求与非负预算:SCHEMA_INVALID。
	if err := EvaluateWrite(now, time.Minute, -1, folderClaim); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("negative request: want SCHEMA_INVALID, got %v", err)
	}
	if err := EvaluateWrite(now, -time.Minute, 1, folderClaim); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("negative budget: want SCHEMA_INVALID, got %v", err)
	}
}

// TestEvaluateWriteLimitArithmeticNeverOverflows 钉极限量级判定(naslo-b3jl):
// 加法形式 usage+requested 翻过 MaxInt64 即溢出为负、恒假放行(修前红);
// 减法判定对非负输入永不溢出,MaxInt64 量级照拒、触顶照放、已越限照拒。
func TestEvaluateWriteLimitArithmeticNeverOverflows(t *testing.T) {
	now := time.Now()
	spaceUID := ids.NewUID("spc-")
	maxClaim := QuotaClaim{
		Limit: QuotaLimit{
			UID: ids.NewUID("qta-"), Layer: string(QuotaLayerSharedFolder),
			SubjectUID: ids.NewUID("shf-"), ScopeUID: spaceUID, LimitBytes: math.MaxInt64,
		},
		Usage: Usage{Bytes: math.MaxInt64 - 10, ObservedAt: now.Add(-time.Second), Observed: true},
	}
	// 剩余额度 10,再写 20:加法形式 (MaxInt64-10)+20 溢出为负放行(修前
	// 红腿);减法判定 20 > 10 → typed QUOTA_EXCEEDED。
	if err := EvaluateWrite(now, time.Minute, 20, maxClaim); !errs.Is(err, CodeStorageQuotaExceeded) {
		t.Fatalf("max-scale over-limit write: want QUOTA_EXCEEDED, got %v", err)
	}
	// 触顶照放:恰用满剩余 10 字节。
	if err := EvaluateWrite(now, time.Minute, 10, maxClaim); err != nil {
		t.Fatalf("max-scale exact-limit write: want allow, got %v", err)
	}
	// 台账已越限(usage > limit,如限额调低后):差值为负,任何请求照拒。
	over := maxClaim
	over.Limit.LimitBytes = 1000
	over.Usage.Bytes = 1200
	if err := EvaluateWrite(now, time.Minute, 1, over); !errs.Is(err, CodeStorageQuotaExceeded) {
		t.Fatalf("already-over-limit write: want QUOTA_EXCEEDED, got %v", err)
	}
}

func TestRecordUsageLedger(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := mustCreateSpace(t, db, "quota-space-e")
	folderUID := ids.NewUID("shf-")
	seedActiveFolder(t, db, folderUID, space.UID, "usage-share")

	// 没有登记限额的观察对象:NOT_FOUND(用量跟着限额走,本台账不服务
	// 通用审计)。
	err := RecordUsage(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID,
		Usage{Bytes: 10, ObservedAt: time.Now()})
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("usage without limit: want NOT_FOUND, got %v", err)
	}

	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: folderUID, LimitBytes: 5000,
	}, 0); err != nil {
		t.Fatalf("set folder quota: %v", err)
	}

	t1 := time.Now().Add(-time.Hour)
	if err := RecordUsage(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID,
		Usage{Bytes: 100, ObservedAt: t1}); err != nil {
		t.Fatalf("record usage: %v", err)
	}
	got, err := GetUsage(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID)
	if err != nil || !got.Observed || got.Bytes != 100 {
		t.Fatalf("usage after record: %+v err=%v", got, err)
	}

	// du 语义可下降(删除缩量):最新观察获胜,无单调钳制。
	t2 := time.Now()
	if err := RecordUsage(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID,
		Usage{Bytes: 40, ObservedAt: t2}); err != nil {
		t.Fatalf("record shrink: %v", err)
	}
	got, err = GetUsage(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID)
	if err != nil || got.Bytes != 40 || !got.ObservedAt.Equal(t2) {
		t.Fatalf("latest-wins usage: %+v err=%v", got, err)
	}

	// 负数、零时刻、未来时刻、未知层:SCHEMA_INVALID。
	if err := RecordUsage(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID,
		Usage{Bytes: -1, ObservedAt: time.Now()}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("negative bytes: want SCHEMA_INVALID, got %v", err)
	}
	if err := RecordUsage(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID,
		Usage{Bytes: 1}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("zero time: want SCHEMA_INVALID, got %v", err)
	}
	if err := RecordUsage(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID,
		Usage{Bytes: 1, ObservedAt: time.Now().Add(time.Hour)}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("future time: want SCHEMA_INVALID, got %v", err)
	}
	if err := RecordUsage(ctx, db, "TREE", folderUID, space.UID,
		Usage{Bytes: 1, ObservedAt: time.Now()}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unknown layer: want SCHEMA_INVALID, got %v", err)
	}
}

func TestBookUserWriteFaceUsageLedger(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := mustCreateSpace(t, db, "quota-space-book")
	writer := ids.NewUID("usr-")
	seedUser(t, db, writer, "ACTIVE")

	// 没有登记限额的记账对象:NOT_FOUND(台账跟着限额走,结算时限额已
	// 删则该笔不记账,调用方留痕)。
	err := BookUserWriteFaceUsage(ctx, db, writer, space.UID, 100, time.Now())
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("booking without limit: want NOT_FOUND, got %v", err)
	}

	// 登记即锚定:记账自零起,逐笔累加(增量记账,读回逐笔核对)。
	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerUser), SubjectUID: writer, ScopeUID: space.UID, LimitBytes: 1 << 20,
	}, 0); err != nil {
		t.Fatalf("set user quota: %v", err)
	}
	anchored, err := GetUsage(ctx, db, QuotaLayerUser, writer, space.UID)
	if err != nil || !anchored.Observed || anchored.Bytes != 0 {
		t.Fatalf("anchor ledger = %+v err=%v, want observed zero", anchored, err)
	}
	t1 := time.Now().Add(-time.Minute)
	if err := BookUserWriteFaceUsage(ctx, db, writer, space.UID, 300, t1); err != nil {
		t.Fatalf("book first write: %v", err)
	}
	t2 := time.Now()
	if err := BookUserWriteFaceUsage(ctx, db, writer, space.UID, 200, t2); err != nil {
		t.Fatalf("book second write: %v", err)
	}
	got, err := GetUsage(ctx, db, QuotaLayerUser, writer, space.UID)
	if err != nil || !got.Observed || got.Bytes != 500 || !got.ObservedAt.Equal(t2) {
		t.Fatalf("booked ledger = %+v err=%v, want accumulated 500 at the latest booking", got, err)
	}

	// 非正增量、零时刻、未来时刻:SCHEMA_INVALID(调用方 bug,不折算)。
	if err := BookUserWriteFaceUsage(ctx, db, writer, space.UID, 0, time.Now()); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("zero delta: want SCHEMA_INVALID, got %v", err)
	}
	if err := BookUserWriteFaceUsage(ctx, db, writer, space.UID, -5, time.Now()); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("negative delta: want SCHEMA_INVALID, got %v", err)
	}
	if err := BookUserWriteFaceUsage(ctx, db, writer, space.UID, 1, time.Time{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("zero time: want SCHEMA_INVALID, got %v", err)
	}
	if err := BookUserWriteFaceUsage(ctx, db, writer, space.UID, 1, time.Now().Add(time.Hour)); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("future time: want SCHEMA_INVALID, got %v", err)
	}

	// 删除限额:台账同事务移除(与 du 层同一生命周期,重登记重新锚定)。
	limit, err := GetQuota(ctx, db, QuotaLayerUser, writer, space.UID)
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteQuota(ctx, db, QuotaLayerUser, writer, space.UID, limit.Quota.EntityVersion); err != nil {
		t.Fatalf("delete user quota: %v", err)
	}
	got, err = GetUsage(ctx, db, QuotaLayerUser, writer, space.UID)
	if err != nil || got.Observed {
		t.Fatalf("ledger after delete = %+v err=%v, want absent", got, err)
	}
}

func TestDeleteQuotaRemovesUsage(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := mustCreateSpace(t, db, "quota-space-f")
	folderUID := ids.NewUID("shf-")
	seedActiveFolder(t, db, folderUID, space.UID, "delete-share")

	created, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: folderUID, LimitBytes: 5000,
	}, 0)
	if err != nil {
		t.Fatalf("set folder quota: %v", err)
	}
	if err := RecordUsage(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID,
		Usage{Bytes: 10, ObservedAt: time.Now()}); err != nil {
		t.Fatalf("record usage: %v", err)
	}

	// CAS 删除;stale 版本冲突。
	if err := DeleteQuota(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID, 99); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale delete: want RESOURCE_VERSION_CONFLICT, got %v", err)
	}
	if err := DeleteQuota(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID, created.EntityVersion); err != nil {
		t.Fatalf("delete quota: %v", err)
	}
	if _, err := GetQuota(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("deleted quota read: want NOT_FOUND, got %v", err)
	}
	// 用量观察随限额一起移除(台账只服务配额闸)。
	usage, err := GetUsage(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID)
	if err != nil || usage.Observed {
		t.Fatalf("usage after delete: %+v err=%v", usage, err)
	}
	if err := DeleteQuota(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID, 1); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("double delete: want NOT_FOUND, got %v", err)
	}
}

func TestListQuotasBySubject(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := mustCreateSpace(t, db, "quota-space-g")
	folderA := ids.NewUID("shf-")
	folderB := ids.NewUID("shf-")
	seedActiveFolder(t, db, folderA, space.UID, "list-a")
	seedActiveFolder(t, db, folderB, space.UID, "list-b")

	for _, uid := range []string{folderA, folderB} {
		if _, err := SetQuota(ctx, db, QuotaSpec{
			Layer: string(QuotaLayerSharedFolder), SubjectUID: uid, LimitBytes: 123,
		}, 0); err != nil {
			t.Fatalf("set quota %s: %v", uid, err)
		}
	}
	if err := RecordUsage(ctx, db, QuotaLayerSharedFolder, folderA, space.UID,
		Usage{Bytes: 7, ObservedAt: time.Now()}); err != nil {
		t.Fatalf("record usage: %v", err)
	}

	list, err := ListQuotas(ctx, db, QuotaLayerSharedFolder, space.UID)
	if err != nil {
		t.Fatalf("list quotas: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list length = %d, want 2", len(list))
	}
	bySubject := map[string]QuotaWithUsage{}
	for _, q := range list {
		bySubject[q.Quota.SubjectUID] = q
	}
	if q := bySubject[folderA]; !q.Usage.Observed || q.Usage.Bytes != 7 {
		t.Fatalf("folderA usage = %+v, want observed 7", q.Usage)
	}
	if q := bySubject[folderB]; q.Usage.Observed {
		t.Fatalf("folderB usage should be unobserved, got %+v", q.Usage)
	}

	// 空集是空切片不是 nil(诚实呈现)。
	none, err := ListQuotas(ctx, db, QuotaLayerUser, ids.NewUID("usr-"))
	if err != nil || none == nil || len(none) != 0 {
		t.Fatalf("empty list: %v nil=%t", err, none == nil)
	}
}

func TestWriteFaceClaimsLoadsRegisteredLayersOnly(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := mustCreateSpace(t, db, "claims-space")
	folderUID := ids.NewUID("shf-")
	seedWalkFolder(t, db, folderUID, space.UID, "docs", "Active")
	writer := ids.NewUID("usr-")
	seedUser(t, db, writer, "ACTIVE")
	otherUser := ids.NewUID("usr-")
	seedUser(t, db, otherUser, "ACTIVE")

	// 无登记:claims 空(未登记层不施加限制,不是拒绝)。
	claims, err := WriteFaceClaims(ctx, db, []string{folderUID}, writer)
	if err != nil {
		t.Fatalf("claims on unregistered scope: %v", err)
	}
	if len(claims) != 0 {
		t.Fatalf("claims = %+v, want empty", claims)
	}

	// 只登记目录层:恰好一条,携带最新用量观察。
	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: folderUID, LimitBytes: 5000,
	}, 0); err != nil {
		t.Fatalf("set folder quota: %v", err)
	}
	if err := RecordUsage(ctx, db, QuotaLayerSharedFolder, folderUID, space.UID,
		Usage{Bytes: 2000, ObservedAt: time.Now()}); err != nil {
		t.Fatalf("record usage: %v", err)
	}
	claims, err = WriteFaceClaims(ctx, db, []string{folderUID}, writer)
	if err != nil {
		t.Fatalf("claims with folder quota: %v", err)
	}
	if len(claims) != 1 || claims[0].Limit.Layer != string(QuotaLayerSharedFolder) ||
		claims[0].Limit.SubjectUID != folderUID || claims[0].Limit.ScopeUID != space.UID ||
		claims[0].Limit.LimitBytes != 5000 || !claims[0].Usage.Observed || claims[0].Usage.Bytes != 2000 {
		t.Fatalf("claims = %+v, want one fresh folder claim", claims)
	}

	// 目录 + 写入者两层都在册:合取装载(恰好两条;顺序确定但判定与
	// 顺序无关,这里按集合断言)。其他用户的 USER 限额不属于本写入者。
	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerUser), SubjectUID: otherUser, ScopeUID: space.UID, LimitBytes: 7000,
	}, 0); err != nil {
		t.Fatalf("set other-user quota: %v", err)
	}
	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerUser), SubjectUID: writer, ScopeUID: space.UID, LimitBytes: 8000,
	}, 0); err != nil {
		t.Fatalf("set writer quota: %v", err)
	}
	claims, err = WriteFaceClaims(ctx, db, []string{folderUID}, writer)
	if err != nil {
		t.Fatalf("claims with both layers: %v", err)
	}
	layers := map[string]int{}
	for _, c := range claims {
		layers[c.Limit.Layer]++
	}
	if len(claims) != 2 || layers[string(QuotaLayerSharedFolder)] != 1 || layers[string(QuotaLayerUser)] != 1 {
		t.Fatalf("claims = %+v, want one claim per layer", claims)
	}
	for _, c := range claims {
		if c.Limit.Layer == string(QuotaLayerUser) &&
			(c.Limit.SubjectUID != writer || c.Limit.LimitBytes != 8000) {
			t.Fatalf("user claim = %+v, want the writer's own limit", c.Limit)
		}
	}

	// USER 层 claims 如实:登记即锚定(naslo-ii0m)——用量行在场、记账
	// 零(写面结算腿记账前),装载后交给 EvaluateWrite 随其余层放行;
	// 台账随写面增长(记账腿钉测见 cmd/nasd 装配面)。
	for _, c := range claims {
		if c.Limit.Layer == string(QuotaLayerUser) &&
			(!c.Usage.Observed || c.Usage.Bytes != 0 || c.Usage.ObservedAt.IsZero()) {
			t.Fatalf("user usage = %+v, want the registration anchor (zero booked)", c.Usage)
		}
	}
	if err := EvaluateWrite(time.Now(), time.Hour, 1, claims...); err != nil {
		t.Fatalf("evaluate with anchored claims: want allow, got %v", err)
	}

	// 墓碑目录:typed NOT_FOUND fail-closed(证据缺席,不是"无限额")。
	tombUID := ids.NewUID("shf-")
	seedWalkFolder(t, db, tombUID, space.UID, "dead", "Deleted")
	if _, err := WriteFaceClaims(ctx, db, []string{tombUID}, writer); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("tombstoned folder claims: want NOT_FOUND, got %v", err)
	}
	// 缺席目录:同一 fail-closed。
	if _, err := WriteFaceClaims(ctx, db, []string{ids.NewUID("shf-")}, writer); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent folder claims: want NOT_FOUND, got %v", err)
	}
}

// TestWriteFaceClaimsConjoinsNestedFolderLayers — naslo-1sij 域半边:多层
// 合取装载。folderUIDs 是写面入口归因命中的全部 Active 目录(目标在最
// 前、祖先/中间层随后),每个已登记目录层各自进 claims(§5.1「一次经
// NAS 的写入须同时通过所有已登记适用层」,与观察面 du 的跨嵌套挂载计
// 数同一口径);USER 层按首元素(目标目录)的 scope 空间装载,嵌套不改
// scope 派生;任一归因目录缺席/墓碑 = typed NOT_FOUND fail-closed。
func TestWriteFaceClaimsConjoinsNestedFolderLayers(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	spaceA := mustCreateSpace(t, db, "claims-nested-outer")
	spaceB := mustCreateSpace(t, db, "claims-nested-inner")
	fa := ids.NewUID("shf-") // 祖先层:空间 A 的目录
	fb := ids.NewUID("shf-") // 目标层:嵌套空间 B 的目录
	seedWalkFolder(t, db, fa, spaceA.UID, "docs", "Active")
	seedWalkFolder(t, db, fb, spaceB.UID, "media", "Active")
	writer := ids.NewUID("usr-")
	seedUser(t, db, writer, "ACTIVE")
	outerWriter := ids.NewUID("usr-")
	seedUser(t, db, outerWriter, "ACTIVE")

	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: fa, LimitBytes: 5000,
	}, 0); err != nil {
		t.Fatalf("set ancestor quota: %v", err)
	}
	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: fb, LimitBytes: 3000,
	}, 0); err != nil {
		t.Fatalf("set target quota: %v", err)
	}
	if err := RecordUsage(ctx, db, QuotaLayerSharedFolder, fa, spaceA.UID,
		Usage{Bytes: 100, ObservedAt: time.Now()}); err != nil {
		t.Fatalf("record ancestor usage: %v", err)
	}
	if err := RecordUsage(ctx, db, QuotaLayerSharedFolder, fb, spaceB.UID,
		Usage{Bytes: 200, ObservedAt: time.Now()}); err != nil {
		t.Fatalf("record target usage: %v", err)
	}

	// 两层目录都在册:claims 按归因序装载(目标 fb 在前、祖先 fa 随后)。
	claims, err := WriteFaceClaims(ctx, db, []string{fb, fa}, writer)
	if err != nil {
		t.Fatalf("nested claims: %v", err)
	}
	if len(claims) != 2 {
		t.Fatalf("claims = %+v, want one claim per registered folder layer", claims)
	}
	if claims[0].Limit.SubjectUID != fb || claims[0].Usage.Bytes != 200 ||
		claims[1].Limit.SubjectUID != fa || claims[1].Usage.Bytes != 100 {
		t.Fatalf("claims = %+v, want [fb(200), fa(100)] in attribution order", claims)
	}
	// 合取:目标层超限即拒(祖先层富余)——两层都过才放行。
	if err := EvaluateWrite(time.Now(), time.Hour, 2900, claims...); !errs.Is(err, CodeStorageQuotaExceeded) {
		t.Fatalf("target-layer over-limit: want QUOTA_EXCEEDED, got %v", err)
	}
	if err := EvaluateWrite(time.Now(), time.Hour, 50, claims...); err != nil {
		t.Fatalf("within both layers: want allow, got %v", err)
	}

	// USER 层按目标目录(首元素 fb)的 scope 空间装载:writer 的限额登记
	// 在嵌套空间 B → 进 claims;登记在外层空间 A 的 outerWriter → 不进
	// (dest scope 是 spaceB,跨空间不聚合)。
	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerUser), SubjectUID: writer, ScopeUID: spaceB.UID, LimitBytes: 1000,
	}, 0); err != nil {
		t.Fatalf("set writer quota on the nested space: %v", err)
	}
	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerUser), SubjectUID: outerWriter, ScopeUID: spaceA.UID, LimitBytes: 1000,
	}, 0); err != nil {
		t.Fatalf("set outer writer quota on the outer space: %v", err)
	}
	claims, err = WriteFaceClaims(ctx, db, []string{fb, fa}, writer)
	if err != nil {
		t.Fatalf("nested claims with user layer: %v", err)
	}
	if len(claims) != 3 || claims[2].Limit.Layer != string(QuotaLayerUser) ||
		claims[2].Limit.SubjectUID != writer || claims[2].Limit.ScopeUID != spaceB.UID {
		t.Fatalf("claims = %+v, want the writer's USER claim on the nested space last", claims)
	}
	outerClaims, err := WriteFaceClaims(ctx, db, []string{fb, fa}, outerWriter)
	if err != nil {
		t.Fatalf("outer writer claims: %v", err)
	}
	if len(outerClaims) != 2 {
		t.Fatalf("outer writer claims = %+v, want no USER claim (the outer-space limit is not the dest scope)", outerClaims)
	}

	// 祖先归因目录缺席/墓碑:typed NOT_FOUND(证据缺席,不是"无限额")。
	tomb := ids.NewUID("shf-")
	seedWalkFolder(t, db, tomb, spaceA.UID, "gone", "Deleted")
	if _, err := WriteFaceClaims(ctx, db, []string{fb, tomb}, writer); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("tombstoned ancestor claims: want NOT_FOUND, got %v", err)
	}
	if _, err := WriteFaceClaims(ctx, db, []string{fb, ids.NewUID("shf-")}, writer); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent ancestor claims: want NOT_FOUND, got %v", err)
	}
	// 空归因集:归因未命中,空 claims。
	if claims, err := WriteFaceClaims(ctx, db, nil, writer); err != nil || claims != nil {
		t.Fatalf("empty attribution claims = (%v, %v), want (nil, nil)", claims, err)
	}
}

func TestObserveFolderUsageRecordsAndSkips(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	// 真实目录树:绑定挂载根 + 空间内路径(walker 的同源事实)。
	host := t.TempDir()
	docs := filepath.Join(host, "docs")
	if err := os.Mkdir(docs, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docs, "a.bin"), make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	space := mustCreateSpace(t, db, "observe-space")
	mustAdoptBinding(t, db, space.UID, "filetree")
	if err := db.Mutate(ctx, func(tx *sqlTx) error {
		_, err := tx.ExecContext(ctx, `UPDATE space_bindings SET path = ? WHERE space_id = ?`, host, space.UID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	folderUID := ids.NewUID("shf-")
	seedWalkFolder(t, db, folderUID, space.UID, "docs", "Active")
	limit, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: folderUID, LimitBytes: 1 << 20,
	}, 0)
	if err != nil {
		t.Fatalf("set quota: %v", err)
	}

	// 写后观察:obs 非 nil,bytes = du 语义聚合(walkDU 同源),台账读回一致。
	obs, skip, err := ObserveFolderUsage(ctx, db, folderUID)
	if err != nil || skip != nil || obs == nil {
		t.Fatalf("observe = (%v, %v, %v), want one observation", obs, skip, err)
	}
	want := blocksOf(t, docs) + blocksOf(t, filepath.Join(docs, "a.bin"))
	if obs.Bytes != want || obs.Dir != docs || obs.SubjectUID != folderUID ||
		obs.ScopeUID != space.UID || obs.Layer != QuotaLayerSharedFolder {
		t.Fatalf("observation = %+v, want %d bytes at %s", obs, want, docs)
	}
	if obs.ObservedAt.IsZero() || obs.ObservedAt.After(time.Now()) {
		t.Fatalf("observedAt = %v, want a real past timestamp", obs.ObservedAt)
	}
	usage, err := GetUsage(ctx, db, QuotaLayerSharedFolder, folderUID, limit.ScopeUID)
	if err != nil || !usage.Observed || usage.Bytes != want {
		t.Fatalf("ledger read-back = %+v (%v), want observed %d", usage, err, want)
	}

	// 墓碑目录:typed skip,台账保持旧值(绝不落部分数字)。
	tombUID := ids.NewUID("shf-")
	seedWalkFolder(t, db, tombUID, space.UID, "gone", "Deleted")
	obs, skip, err = ObserveFolderUsage(ctx, db, tombUID)
	if err != nil || obs != nil || skip == nil || skip.Reason != SkipFolderNotActive {
		t.Fatalf("tombstone observe = (%v, %v, %v), want %s skip", obs, skip, err, SkipFolderNotActive)
	}

	// 无绑定空间:typed skip SPACE_NO_BINDING_PATH。
	noBind := mustCreateSpace(t, db, "observe-nobind")
	noBindFolder := ids.NewUID("shf-")
	seedWalkFolder(t, db, noBindFolder, noBind.UID, "x", "Active")
	obs, skip, err = ObserveFolderUsage(ctx, db, noBindFolder)
	if err != nil || obs != nil || skip == nil || skip.Reason != SkipSpaceNoBindingPath {
		t.Fatalf("no-binding observe = (%v, %v, %v), want %s skip", obs, skip, err, SkipSpaceNoBindingPath)
	}

	// 走树失败(目录缺席):typed skip WALK_FAILED。
	goneHost := mustCreateSpace(t, db, "observe-gone")
	mustAdoptBinding(t, db, goneHost.UID, "filetree")
	if err := db.Mutate(ctx, func(tx *sqlTx) error {
		_, err := tx.ExecContext(ctx, `UPDATE space_bindings SET path = ? WHERE space_id = ?`,
			filepath.Join(t.TempDir(), "unmounted"), goneHost.UID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	goneFolder := ids.NewUID("shf-")
	seedWalkFolder(t, db, goneFolder, goneHost.UID, "y", "Active")
	obs, skip, err = ObserveFolderUsage(ctx, db, goneFolder)
	if err != nil || obs != nil || skip == nil || skip.Reason != SkipWalkFailed {
		t.Fatalf("gone-dir observe = (%v, %v, %v), want %s skip", obs, skip, err, SkipWalkFailed)
	}

	// 落账时限额已删(登记面删除竞态):typed skip LIMIT_GONE,台账缺席。
	raceFolder := ids.NewUID("shf-")
	seedWalkFolder(t, db, raceFolder, space.UID, "docs", "Active")
	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: raceFolder, LimitBytes: 1 << 20,
	}, 0); err != nil {
		t.Fatalf("set race quota: %v", err)
	}
	if err := db.Mutate(ctx, func(tx *sqlTx) error {
		_, err := tx.ExecContext(ctx,
			`DELETE FROM quota_limits WHERE layer = ? AND subject_uid = ?`,
			string(QuotaLayerSharedFolder), raceFolder)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	obs, skip, err = ObserveFolderUsage(ctx, db, raceFolder)
	if err != nil || obs != nil || skip == nil || skip.Reason != SkipLimitGone {
		t.Fatalf("limit-gone observe = (%v, %v, %v), want %s skip", obs, skip, err, SkipLimitGone)
	}
}
