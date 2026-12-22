package storage

// quota_walker_test.go — du 用量观察验收(naslo-4dt):
//   - du 聚合:替身目录 + 已知体积(真实文件/子目录/硬链接/跨树符号链),
//     期望值按 st_blocks 手算,并与真实 du(1) 输出对账(真竖切证据;
//     du 缺席的宿主按缺席跳过对账腿,语义断言不跳);
//   - observedAt:落账读回携带观察时刻(非零、不未来);
//   - 三态逐 scope:墓碑目录/无绑定/绑定路径缺席/目标是文件逐 typed skip
//     留痕,台账保持缺席(部分数字绝不冒充全量);
//   - 层词表:walker 的 du 词表 = SHARED_FOLDER 层(USER 层台账归写面
//     结算腿记账,naslo-ii0m;SPACE 层后端原生,登记也被过滤)。
//
// 全部跑在真实 sqlite(全迁移链)与真实目录树上;du(1) 对账是唯一外部
// 依赖,缺席时留痕跳过。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// seedWalkFolder 播一条 Active(或指定状态)shared_folders 行,路径指向
// 真实目录(SQL 直读先例,storage 不 import sharing)。id 必须 shf- 前缀
// (quota 主体前缀 CHECK 同源)。
func seedWalkFolder(t *testing.T, db *sqlite.DB, id, spaceUID, path, status string) {
	t.Helper()
	now := jsonx.FormatTime(time.Now())
	err := db.Mutate(context.Background(), func(tx *sqlTx) error {
		_, err := tx.ExecContext(context.Background(),
			`INSERT INTO shared_folders (id, name, space_id, path, read_only, status,
			    entity_version, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 0, ?, 1, ?, ?)`,
			id, "folder-"+id, spaceUID, path, status, now, now)
		return err
	})
	if err != nil {
		t.Fatalf("seed folder %s: %v", id, err)
	}
}

// blocksOf 按 walker 同一语义读单一路径的分配块字节(st_blocks*512)。
func blocksOf(t *testing.T, path string) int64 {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat %s: %v", path, err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("unsupported stat type %T", fi.Sys())
	}
	return st.Blocks * 512
}

// duBinary 是真实 du(1) 对账腿;缺席返回空串(宿主无 du 时留痕跳过)。
func duBinary(t *testing.T) string {
	t.Helper()
	if p, err := exec.LookPath("du"); err == nil {
		return p
	}
	t.Logf("du(1) not found on this host; the du cross-check leg is skipped (semantic assertions still run)")
	return ""
}

func TestWalkDUSemanticsOnRealTree(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	outside := t.TempDir()

	writeFile := func(dir, name string, size int64) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	fileA := writeFile(root, "a.bin", 4096) // 8 blocks
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	fileB := writeFile(sub, "b.bin", 1024) // 2 blocks
	big := writeFile(outside, "big.bin", 1<<20)
	if err := os.Link(fileA, filepath.Join(root, "a-hard")); err != nil { // 硬链接:去重
		t.Fatal(err)
	}
	symlink := filepath.Join(root, "to-outside")
	if err := os.Symlink(big, symlink); err != nil { // symlink:自身分配块计入(btrfs 4096B/tmpfs 0),目标绝不跟随
		t.Fatal(err)
	}

	want := blocksOf(t, root) + blocksOf(t, fileA) + blocksOf(t, sub) + blocksOf(t, fileB) +
		blocksOf(t, symlink)
	got, err := walkDU(ctx, root)
	if err != nil {
		t.Fatalf("walkDU: %v", err)
	}
	if got != want {
		t.Fatalf("walkDU = %d, want %d (root+fileA+sub+fileB+symlink blocks, hardlink deduped, target never followed)", got, want)
	}

	// 真竖切对账:与真实 du(1) -B512 一致(缺 du 的宿主留痕跳过)。
	if bin := duBinary(t); bin != "" {
		out, err := exec.Command(bin, "-B512", "-s", root).Output()
		if err != nil {
			t.Fatalf("du cross-check: %v", err)
		}
		var duBlocks int64
		if _, err := fmt.Sscanf(strings.TrimSpace(string(out)), "%d", &duBlocks); err != nil {
			t.Fatalf("du output %q: %v", string(out), err)
		}
		// du -B512 以 512B 块计数,与 st_blocks 单位一致。
		if duBlocks*512 != got {
			t.Fatalf("du(1) says %d bytes, walker says %d: semantics diverge", duBlocks*512, got)
		}
	}
}

func TestWalkDURefusals(t *testing.T) {
	ctx := context.Background()
	if _, err := walkDU(ctx, filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Fatalf("absent target must fail the walk (no fabricated zero)")
	}
	// 目标是文件:解析事实漂移,拒绝不猜。
	single := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(single, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := walkDU(ctx, single); err == nil {
		t.Fatalf("file target must be refused")
	}
	// 取消的 ctx:走树失败,不产数字。
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := walkDU(cctx, t.TempDir()); err == nil {
		t.Fatalf("canceled walk must fail")
	}
}

func TestObserveQuotaUsageSharedFolderEndToEnd(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	host := t.TempDir()
	movies := filepath.Join(host, "movies")
	if err := os.Mkdir(movies, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movies, "data.bin"), make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(movies, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "s.bin"), make([]byte, 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	space := mustCreateSpace(t, db, "walk-space")
	mustAdoptBinding(t, db, space.UID, "filetree")

	// 绑定路径必须指向真实目录:直接更新绑定行的 path(AdoptSpace 的
	// spec.Path 即访问位置)。
	if err := db.Mutate(ctx, func(tx *sqlTx) error {
		_, err := tx.ExecContext(ctx, `UPDATE space_bindings SET path = ? WHERE space_id = ?`, host, space.UID)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	folderUID := ids.NewUID("shf-")
	seedWalkFolder(t, db, folderUID, space.UID, "movies", "Active")
	limit, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: folderUID, LimitBytes: 1 << 20,
	}, 0)
	if err != nil {
		t.Fatalf("set shared-folder quota: %v", err)
	}

	rep, err := ObserveQuotaUsage(ctx, db)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if len(rep.Observed) != 1 || len(rep.Skipped) != 0 {
		t.Fatalf("report = %+v, want one observation, zero skips", rep)
	}
	obs := rep.Observed[0]
	want := blocksOf(t, movies) + blocksOf(t, filepath.Join(movies, "data.bin")) +
		blocksOf(t, sub) + blocksOf(t, filepath.Join(sub, "s.bin"))
	if obs.Bytes != want || obs.Dir != movies ||
		obs.Layer != QuotaLayerSharedFolder || obs.SubjectUID != folderUID {
		t.Fatalf("observation = %+v, want bytes %d at %s", obs, want, movies)
	}
	// observedAt:非零、不未来(RecordUsage 契约);读回台账一致。
	if obs.ObservedAt.IsZero() || obs.ObservedAt.After(time.Now()) {
		t.Fatalf("observedAt = %v, want a real past timestamp", obs.ObservedAt)
	}
	usage, err := GetUsage(ctx, db, QuotaLayerSharedFolder, folderUID, limit.ScopeUID)
	if err != nil {
		t.Fatalf("get usage: %v", err)
	}
	if !usage.Observed || usage.Bytes != want || !usage.ObservedAt.Equal(obs.ObservedAt) {
		t.Fatalf("ledger = %+v, want observed %d bytes at %v", usage, want, obs.ObservedAt)
	}

	// 重观察(最新获胜,du 下降是真实事实):删掉文件,台账随之缩量。
	if err := os.Remove(filepath.Join(movies, "data.bin")); err != nil {
		t.Fatal(err)
	}
	if _, err := ObserveQuotaUsage(ctx, db); err != nil {
		t.Fatalf("re-observe: %v", err)
	}
	shrunk, err := GetUsage(ctx, db, QuotaLayerSharedFolder, folderUID, limit.ScopeUID)
	if err != nil {
		t.Fatal(err)
	}
	if !shrunk.Observed || shrunk.Bytes >= usage.Bytes {
		t.Fatalf("shrunk ledger = %+v, want a smaller number than %d (du descends, newest wins)", shrunk, usage.Bytes)
	}
}

func TestObserveQuotaUsageSkipsAreTypedAndHonest(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	// ① 墓碑目录:FOLDER_NOT_ACTIVE,台账缺席。登记面(d3z.5 准入)对非
	// Active 主体拒收新限额,所以这里的真实路径是「登记在先、目录事后
	// 墓碑」——配额行直插(quota_limits 的 DDL 形状),walker 是被测对象。
	tombUID := ids.NewUID("shf-")
	tombSpace := mustCreateSpace(t, db, "walk-tomb")
	mustAdoptBinding(t, db, tombSpace.UID, "filetree")
	seedWalkFolder(t, db, tombUID, tombSpace.UID, "gone", "Deleted")
	if err := db.Mutate(ctx, func(tx *sqlTx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO quota_limits (id, layer, subject_uid, scope_uid, limit_bytes,
			    entity_version, created_at, updated_at)
			 VALUES (?, 'SHARED_FOLDER', ?, ?, 1048576, 1, ?, ?)`,
			ids.NewUID("qta-"), tombUID, tombSpace.UID,
			jsonx.FormatTime(time.Now()), jsonx.FormatTime(time.Now()))
		return err
	}); err != nil {
		t.Fatalf("seed tomb quota row: %v", err)
	}

	// ② 无绑定空间:SPACE_NO_BINDING_PATH(先辅助导入空间,§4.1)。
	nobindUID := ids.NewUID("shf-")
	noBind := mustCreateSpace(t, db, "walk-nobind")
	seedWalkFolder(t, db, nobindUID, noBind.UID, "x", "Active")
	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: nobindUID, LimitBytes: 1 << 20,
	}, 0); err != nil {
		t.Fatalf("set nobind quota: %v", err)
	}

	// ③ 绑定路径缺席:WALK_FAILED,绝不落部分数字/虚构零。
	goneUID := ids.NewUID("shf-")
	goneSpace := mustCreateSpace(t, db, "walk-gone")
	mustAdoptBinding(t, db, goneSpace.UID, "filetree")
	if err := db.Mutate(ctx, func(tx *sqlTx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE space_bindings SET path = ? WHERE space_id = ?`,
			filepath.Join(t.TempDir(), "unmounted"), goneSpace.UID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	seedWalkFolder(t, db, goneUID, goneSpace.UID, "x", "Active")
	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: goneUID, LimitBytes: 1 << 20,
	}, 0); err != nil {
		t.Fatalf("set gone quota: %v", err)
	}

	// ④ USER 层限额在册:walker 词表之外(naslo-ii0m——USER 台账归写面
	// 结算腿记账,不走 du 走树),列表查询即过滤,零 skip 留痕。
	walkUserUID := ids.NewUID("usr-")
	seedUser(t, db, walkUserUID, "ACTIVE")
	if _, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerUser), SubjectUID: walkUserUID, ScopeUID: goneSpace.UID, LimitBytes: 1 << 20,
	}, 0); err != nil {
		t.Fatalf("set user quota: %v", err)
	}

	rep, err := ObserveQuotaUsage(ctx, db)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if len(rep.Observed) != 0 {
		t.Fatalf("no scope should be observable, got %+v", rep.Observed)
	}
	bySubject := map[string]UsageSkip{}
	for _, s := range rep.Skipped {
		bySubject[s.SubjectUID] = s
	}
	if len(bySubject) != 3 {
		t.Fatalf("want three typed skips, got %+v", rep.Skipped)
	}
	if s := bySubject[tombUID]; s.Reason != SkipFolderNotActive {
		t.Fatalf("tomb skip = %+v, want %s", s, SkipFolderNotActive)
	}
	if s := bySubject[nobindUID]; s.Reason != SkipSpaceNoBindingPath {
		t.Fatalf("nobind skip = %+v, want %s", s, SkipSpaceNoBindingPath)
	}
	if s := bySubject[goneUID]; s.Reason != SkipWalkFailed {
		t.Fatalf("gone skip = %+v, want %s", s, SkipWalkFailed)
	}
	if _, ok := bySubject[walkUserUID]; ok {
		t.Fatalf("user-layer limit must stay outside the walker vocabulary, got %+v", bySubject[walkUserUID])
	}
	// 台账保持缺席:闸(fail-closed 消费方)看到的是「从未观察」。USER
	// 层例外:登记即锚定(SetQuota 同事务播种记账零),台账在场。
	for _, key := range []struct {
		layer   QuotaLayer
		subject string
	}{
		{QuotaLayerSharedFolder, tombUID}, {QuotaLayerSharedFolder, nobindUID},
		{QuotaLayerSharedFolder, goneUID},
	} {
		u, err := GetUsage(ctx, db, key.layer, key.subject, bySubject[key.subject].ScopeUID)
		if err != nil {
			t.Fatalf("get usage %s: %v", key.subject, err)
		}
		if u.Observed {
			t.Fatalf("usage for %s must stay unobserved after skips, got %+v", key.subject, u)
		}
	}
	userUsage, err := GetUsage(ctx, db, QuotaLayerUser, walkUserUID, goneSpace.UID)
	if err != nil {
		t.Fatalf("get user usage: %v", err)
	}
	if !userUsage.Observed || userUsage.Bytes != 0 {
		t.Fatalf("user ledger = %+v, want the registration anchor (zero booked)", userUsage)
	}
}

func TestObserveQuotaUsageEmptyLedgerIsZeroWork(t *testing.T) {
	db := mustOpenDB(t)
	rep, err := ObserveQuotaUsage(context.Background(), db)
	if err != nil {
		t.Fatalf("observe on empty ledger: %v", err)
	}
	if len(rep.Observed) != 0 || len(rep.Skipped) != 0 {
		t.Fatalf("empty ledger = %+v, want zero work", rep)
	}
	// SPACE 层不进本 walker 词表:登记成功也被过滤(后端原生语义)。
	space := mustCreateSpace(t, db, "walk-space-layer")
	mustAdoptBinding(t, db, space.UID, "zfs-local")
	if err := db.Mutate(context.Background(), func(tx *sqlTx) error {
		_, err := tx.ExecContext(context.Background(), `UPDATE space_bindings SET path = ? WHERE space_id = ?`, t.TempDir(), space.UID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	orig := spaceQuotaCaps
	spaceQuotaCaps = stubSpaceQuotaCaps{"zfs-local": true}
	t.Cleanup(func() { spaceQuotaCaps = orig })
	if _, err := SetQuota(context.Background(), db, QuotaSpec{
		Layer: string(QuotaLayerSpace), SubjectUID: space.UID, LimitBytes: 1 << 30,
	}, 0); err != nil {
		t.Fatalf("set space quota: %v", err)
	}
	rep, err = ObserveQuotaUsage(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Observed) != 0 || len(rep.Skipped) != 0 {
		t.Fatalf("space-layer quota must stay outside the walker, got %+v", rep)
	}
}

// 闸衔接钉测(6d0 消费方契约的观察半边):台账就绪后,EvaluateWrite 对
// 新鲜证据放行未超限写入——walker 落的账就是闸吃的证据。
func TestObservedUsageFeedsEvaluateWrite(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	host := t.TempDir()
	movies := filepath.Join(host, "movies")
	if err := os.Mkdir(movies, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movies, "f.bin"), make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	space := mustCreateSpace(t, db, "walk-gate")
	mustAdoptBinding(t, db, space.UID, "filetree")
	if err := db.Mutate(ctx, func(tx *sqlTx) error {
		_, err := tx.ExecContext(ctx, `UPDATE space_bindings SET path = ? WHERE space_id = ?`, host, space.UID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	gateUID := ids.NewUID("shf-")
	seedWalkFolder(t, db, gateUID, space.UID, "movies", "Active")
	limit, err := SetQuota(ctx, db, QuotaSpec{
		Layer: string(QuotaLayerSharedFolder), SubjectUID: gateUID, LimitBytes: 1 << 20,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ObserveQuotaUsage(ctx, db); err != nil {
		t.Fatal(err)
	}
	usage, err := GetUsage(ctx, db, QuotaLayerSharedFolder, gateUID, limit.ScopeUID)
	if err != nil || !usage.Observed {
		t.Fatalf("usage = %+v err=%v, want observed", usage, err)
	}
	// 闸纯函数面(d3z.5 四轴钉测已就绪):新鲜证据 + 未超限 → 放行。
	if err := EvaluateWrite(time.Now(), time.Minute, 512,
		QuotaClaim{Limit: limit, Usage: usage}); err != nil {
		t.Fatalf("fresh evidence must pass the gate: %v", err)
	}
	// 证据缺席(从未观察)→ OBSERVATION_STALE fail-closed:walker 是闸的
	// 唯一证据源,缺口即钎死(诚实,不是可用性假象)。
	if err := EvaluateWrite(time.Now(), time.Minute, 512,
		QuotaClaim{Limit: limit, Usage: Usage{}}); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("absent evidence = %v, want OBSERVATION_STALE", err)
	}
}
