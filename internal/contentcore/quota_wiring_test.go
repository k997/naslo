package contentcore

// quota_wiring_test.go — 同空间跨目录 move 的 USER 层记账/零增长分类竖切
// (naslo-zditj;真实 sqlite + storage/sharing/identity 域真实函数):
//
//   - USER 限额行按 (user, space) 登记(internal/domain/storage/quota.go),
//     同空间内 move 对该台账是零增长;零增长判定曾借用 SHARED_FOLDER 层
//     的最深 folder 归因(loadWriteClaims 与 BookWriteFaceUsage 同判),
//     同空间两个不同 folder scope 之间的 move 被分类为增长,全额记入
//     USER 台账——USER 层无收敛腿,永久虚增,方向 fail-closed(用户被
//     提前误拒)。
//   - 修复后语义:src 与 dest 归因到同一空间时 USER 层归 zero;
//     SHARED_FOLDER 层判定语义保持不变(不同 folder 之间的 move 对
//     folder 层是真实增长,其 du 观察由 walker 收敛,本腿不记账)。
//
// 夹具真实落 folder 行(sharing.CreateFolder)与限额行(storage.SetQuota),
// 归因世界走缺省 ListSharingFolderHostRoots JOIN 装载,world.hitsUnder 的
// 归因实现全链路在测。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/domain/files"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/sqlite"
)

// sameSpaceMoveFixture 是一次同空间跨目录 move 竖切的夹具句柄。
type sameSpaceMoveFixture struct {
	db        *sqlite.DB
	root      string
	space     storage.Space
	folderA   sharing.Folder
	folderB   sharing.Folder
	principal identity.Principal
	userLimit storage.QuotaLimit
}

// seedSameSpaceMoveFixture 种一个带绑定挂载根的空间 + 两个已登记
// SHARED_FOLDER 限额的 folder scope(dir-a/dir-b)+ 一条 USER 层限额
// (登记即锚定 USER 台账零,naslo-ii0m)。dirs 落真实目录,dir-b 落一个
// 512 字节文件(SHARED_FOLDER 层 du 观察腿的真实证据)。
func seedSameSpaceMoveFixture(t *testing.T) sameSpaceMoveFixture {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	root := t.TempDir()
	space, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{Name: "move-space"})
	if err != nil {
		t.Fatalf("create space: %v", err)
	}
	if _, err := storage.AdoptSpace(ctx, db, space.UID, space.EntityVersion, storage.BindingSpec{
		Provider: "fslocal", FsUUID: "uuid-move-fixture", Path: root,
	}); err != nil {
		t.Fatalf("adopt space binding: %v", err)
	}
	folderA, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "move-dir-a", SpaceUID: space.UID, Path: "dir-a"})
	if err != nil {
		t.Fatalf("create folder a: %v", err)
	}
	folderB, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "move-dir-b", SpaceUID: space.UID, Path: "dir-b"})
	if err != nil {
		t.Fatalf("create folder b: %v", err)
	}
	for _, f := range []sharing.Folder{folderA, folderB} {
		if _, err := storage.SetQuota(ctx, db, storage.QuotaSpec{
			Layer: string(storage.QuotaLayerSharedFolder), SubjectUID: f.UID, LimitBytes: 1 << 20,
		}, 0); err != nil {
			t.Fatalf("set shared-folder quota %s: %v", f.UID, err)
		}
	}
	principal, err := identity.CreatePrincipal(ctx, db, identity.PrincipalSpec{
		Source: identity.SourceLocal, Type: identity.TypeUser, Name: "move-mover",
	})
	if err != nil {
		t.Fatalf("create principal: %v", err)
	}
	userLimit, err := storage.SetQuota(ctx, db, storage.QuotaSpec{
		Layer: string(storage.QuotaLayerUser), SubjectUID: principal.UID,
		ScopeUID: space.UID, LimitBytes: 1 << 20,
	}, 0)
	if err != nil {
		t.Fatalf("set user quota: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "dir-a"), 0o755); err != nil {
		t.Fatalf("mkdir dir-a: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "dir-b"), 0o755); err != nil {
		t.Fatalf("mkdir dir-b: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "dir-b", "blob.bin"),
		make([]byte, 512), 0o644); err != nil {
		t.Fatalf("write dir-b blob: %v", err)
	}
	return sameSpaceMoveFixture{
		db: db, root: root, space: space, folderA: folderA, folderB: folderB,
		principal: principal, userLimit: userLimit,
	}
}

// observeFolderUsageOrSkip 是 SHARED_FOLDER 层 du 观察腿的测试包装:结局
// 三态在夹具上只有「已落账」一种合法(缺席事实 = 夹具错误)。
func observeFolderUsageOrSkip(t *testing.T, db *sqlite.DB, folderUID string) storage.UsageObservation {
	t.Helper()
	obs, skip, err := storage.ObserveFolderUsage(context.Background(), db, folderUID)
	if err != nil {
		t.Fatalf("observe folder usage %s: %v", folderUID, err)
	}
	if skip != nil || obs == nil {
		t.Fatalf("observe folder usage %s: unexpected skip %+v", folderUID, skip)
	}
	return *obs
}

// moveWrite 构造同空间跨目录 move 的一笔写面闸输入:src 在 dir-a,dest
// 在 dir-b,同一空间绑定根之下。
func (fx sameSpaceMoveFixture) moveWrite(requested int64, holder string) files.QuotaWrite {
	return files.QuotaWrite{
		DestAbs:        filepath.Join(fx.root, "dir-b", "blob.bin"),
		SrcAbs:         filepath.Join(fx.root, "dir-a", "blob.bin"),
		Principal:      fx.principal.UID,
		RequestedBytes: requested,
		Holder:         holder,
	}
}

// TestQuotaBookingSameSpaceCrossFolderMoveBooksZeroUserLedger 钉结算记账腿
// (BookWriteFaceUsage):同空间跨目录 move 对 USER 台账((user, space))
// 是零增长,零记账;SHARED_FOLDER 层台账不在本腿记账(du 观察腿照常收敛
// 增长)。修复前:最深 folder 归因不同(dir-a ≠ dir-b)被分类为增长,
// 512 字节全额误记 USER 台账,永久虚增。
func TestQuotaBookingSameSpaceCrossFolderMoveBooksZeroUserLedger(t *testing.T) {
	fx := seedSameSpaceMoveFixture(t)
	ctx := context.Background()

	// folder 层台账以真实 du 观察落基线(真实 walker 证据,非直插)。
	baseline := observeFolderUsageOrSkip(t, fx.db, fx.folderB.UID)
	if baseline.Bytes == 0 {
		t.Fatalf("du baseline of %s is zero; fixture file missing", fx.folderB.UID)
	}
	userBefore, err := storage.GetUsage(ctx, fx.db, storage.QuotaLayerUser, fx.principal.UID, fx.space.UID)
	if err != nil {
		t.Fatalf("read user ledger baseline: %v", err)
	}
	if !userBefore.Observed || userBefore.Bytes != 0 {
		t.Fatalf("user ledger baseline = %+v, want anchored zero (SetQuota seeding)", userBefore)
	}

	fx.gate().BookWriteFaceUsage(ctx, fx.moveWrite(512, "book-holder"))

	userAfter, err := storage.GetUsage(ctx, fx.db, storage.QuotaLayerUser, fx.principal.UID, fx.space.UID)
	if err != nil {
		t.Fatalf("read user ledger after booking: %v", err)
	}
	if userAfter.Bytes != 0 {
		t.Fatalf("same-space cross-folder move booked %d bytes into the USER ledger (scope %s), want zero growth (naslo-zditj)",
			userAfter.Bytes-userBefore.Bytes, fx.space.UID)
	}
	folderAfter, err := storage.GetUsage(ctx, fx.db, storage.QuotaLayerSharedFolder, fx.folderB.UID, fx.space.UID)
	if err != nil {
		t.Fatalf("read folder ledger after booking: %v", err)
	}
	if !folderAfter.Observed || folderAfter.Bytes != baseline.Bytes {
		t.Fatalf("SHARED_FOLDER ledger of dest folder changed by the booking leg: %+v, want du baseline %+v untouched",
			folderAfter, baseline)
	}

	// du 收敛腿照常增长:dir-b 新增内容后真实走树,台账按 du 上升——
	// folder 层语义未被本修复触碰。
	if err := os.WriteFile(filepath.Join(fx.root, "dir-b", "extra.bin"),
		make([]byte, 256), 0o644); err != nil {
		t.Fatalf("write dir-b extra: %v", err)
	}
	after := observeFolderUsageOrSkip(t, fx.db, fx.folderB.UID)
	if after.Bytes <= baseline.Bytes {
		t.Fatalf("du observation of %s did not grow after new content: %d, want > %d",
			fx.folderB.UID, after.Bytes, baseline.Bytes)
	}
}

// TestQuotaReserveZeroClassifiesSameSpaceCrossFolderMove 钉受理零分类路径
// (loadWriteClaims / ReserveWrite):同空间跨目录 move 的 USER 层 claim 归
// zero 批(零在途占用),目标 folder 的 SHARED_FOLDER 层 claim 保持 growth
// 批(folder 层真实增长语义不变)。修复前:USER claim 因最深 folder 归因
// 不同被分进 growth 批,声明量被计入 USER 层在途账目。
func TestQuotaReserveZeroClassifiesSameSpaceCrossFolderMove(t *testing.T) {
	fx := seedSameSpaceMoveFixture(t)
	ctx := context.Background()

	// 目标 folder 层台账以真实 du 观察落新鲜证据(growth 批判定需要)。
	observeFolderUsageOrSkip(t, fx.db, fx.folderB.UID)

	gate := fx.gate()
	w := fx.moveWrite(512, "reserve-holder")

	growth, zero, err := gate.loadWriteClaims(ctx, w)
	if err != nil {
		t.Fatalf("loadWriteClaims: %v", err)
	}
	userClaim := findQuotaClaim(zero, string(storage.QuotaLayerUser), fx.principal.UID)
	if userClaim == nil {
		t.Fatalf("USER claim (subject %s, scope %s) classified into growth %v / zero %v; want zero batch on same-space move (naslo-zditj)",
			fx.principal.UID, fx.space.UID, claimLayers(growth), claimLayers(zero))
	}
	if userClaim.Limit.ScopeUID != fx.space.UID {
		t.Fatalf("USER claim scope = %s, want space %s", userClaim.Limit.ScopeUID, fx.space.UID)
	}
	if findQuotaClaim(growth, string(storage.QuotaLayerSharedFolder), fx.folderB.UID) == nil {
		t.Fatalf("dest folder claim (subject %s) missing from growth batch %v; folder-layer growth semantics must not change (naslo-zditj)",
			fx.folderB.UID, claimLayers(growth))
	}
	if findQuotaClaim(zero, string(storage.QuotaLayerSharedFolder), fx.folderB.UID) != nil {
		t.Fatalf("dest folder claim (subject %s) classified zero; a cross-folder move is real growth for the folder layer",
			fx.folderB.UID)
	}

	if err := gate.ReserveWrite(ctx, w); err != nil {
		t.Fatalf("ReserveWrite: %v", err)
	}
	folderKey := quotaClaimKey(storage.QuotaClaim{Limit: storage.QuotaLimit{
		Layer: string(storage.QuotaLayerSharedFolder), SubjectUID: fx.folderB.UID, ScopeUID: fx.space.UID}})
	userKey := quotaClaimKey(storage.QuotaClaim{Limit: storage.QuotaLimit{
		Layer: string(storage.QuotaLayerUser), SubjectUID: fx.principal.UID, ScopeUID: fx.space.UID}})
	if got := gate.rs.scoped[folderKey]; got != 512 {
		t.Fatalf("in-flight on dest folder claim = %d, want 512 (folder layer books the declared growth)", got)
	}
	if got := gate.rs.scoped[userKey]; got != 0 {
		t.Fatalf("in-flight on USER claim = %d, want 0 on same-space move (naslo-zditj)", got)
	}
	if _, ok := gate.rs.holds["reserve-holder"][userKey]; ok {
		t.Fatalf("holder book reserved USER-layer bytes on a same-space move; zero claims must judge without holding")
	}

	// 受理不记账:USER 台账仍锚定零(记账只走结算腿 BookWriteFaceUsage)。
	userUsage, err := storage.GetUsage(ctx, fx.db, storage.QuotaLayerUser, fx.principal.UID, fx.space.UID)
	if err != nil {
		t.Fatalf("read user ledger after reserve: %v", err)
	}
	if userUsage.Bytes != 0 {
		t.Fatalf("USER ledger grew during reserve: %d, want 0", userUsage.Bytes)
	}
}

// gate 构造被测闸:真实 DB 装载(缺省归因世界 JOIN 读),预留引擎启用,
// wake 缝未接线(台账按周期节律收敛的测试形状)。
func (fx sameSpaceMoveFixture) gate() filesQuotaGate {
	return filesQuotaGate{db: fx.db, rs: newQuotaReservations()}
}

// findQuotaClaim 按自然键(层, 主体)在一个批里找 claim;缺席返回 nil。
func findQuotaClaim(claims []storage.QuotaClaim, layer, subjectUID string) *storage.QuotaClaim {
	for i := range claims {
		if claims[i].Limit.Layer == layer && claims[i].Limit.SubjectUID == subjectUID {
			return &claims[i]
		}
	}
	return nil
}

// claimLayers 是分类批的证据呈现(层/主体列表,失败信息可回查)。
func claimLayers(claims []storage.QuotaClaim) []string {
	out := make([]string, 0, len(claims))
	for _, c := range claims {
		out = append(out, c.Limit.Layer+"/"+c.Limit.SubjectUID)
	}
	return out
}
