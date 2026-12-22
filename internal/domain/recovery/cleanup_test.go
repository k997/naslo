package recovery

// cleanup_test.go — 卸载资源盘点/清理的判定钉测(naslo-so9.4):
//   - ownership 分类是本票的核心裁决:APPLIED 台账行 ↔ fstab managed 行
//     精确双字段命中 = NAS 创建(可清);无台账命中 = 外部(保留,显式列出);
//     opaque 行逐字节保留;
//   - fail-closed:mount_records 不可读 = 全部条目无归属证据 → 保留,
//     绝不退回"按名字形状猜 ownership"(诚实降级,不 fail-open);
//   - 执行面:只动 CLEANUP 项,外部行逐字节保留,写后必观察,幂等可重入;
//   - 备份命名标记(.naslo-*.bak)是 NAS 创建的充分证据(与 helper
//     actions_fstab.go 的落盘命名同源);非该命名的 .bak 不在清理词表内。

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// sqlTx 是事务形参的本地别名(行宽礼貌)。
type sqlTx = sql.Tx

// writeFileForTest 落一个定权限的测试文件。
func writeFileForTest(t *testing.T, path string, content any, perm os.FileMode) {
	t.Helper()
	var b []byte
	switch v := content.(type) {
	case string:
		b = []byte(v)
	case []byte:
		b = v
	default:
		t.Fatalf("writeFileForTest: unsupported content type %T", content)
	}
	if err := os.WriteFile(path, b, perm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	// os.WriteFile 对已存在文件不改权限;显式 chmod 把权限钉死。
	if err := os.Chmod(path, perm); err != nil {
		t.Fatalf("chmod %s: %v", path, err)
	}
}

// lstatForTest 是存在性观察的测试简写(存在=nil error)。
func lstatForTest(path string) (os.FileInfo, error) { return os.Lstat(path) }

// claimRow 是 mount_records 的一行测试输入(列形状与 v009 迁移逐字对齐)。
type claimRow struct {
	UID        string
	Device     string
	MountPoint string
	State      string
}

// seedClaims 把台账行插入真迁移链造出的控制库(CHECK 约束在库侧钉着,
// 插错形状直接失败——fixture 用真 schema,不造假表)。
func seedClaims(t *testing.T, db *sqlite.DB, rows []claimRow) {
	t.Helper()
	ctx := context.Background()
	stamp := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC).Format("2006-01-02T15:04:05.000000000Z")
	for _, r := range rows {
		err := db.Mutate(ctx, func(tx *sqlTx) error {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO mount_records (id, space_id, device, mount_point, fs_type, options, state, backup_path, created_at, updated_at)
				 VALUES (?, '', ?, ?, 'ext4', 'defaults', ?, '', ?, ?)`,
				r.UID, r.Device, r.MountPoint, r.State, stamp, stamp)
			return err
		})
		if err != nil {
			t.Fatalf("seed claim %s: %v", r.UID, err)
		}
	}
}

// cleanupFSTabFixture:NAS 写入的行是 renderFstabLine 的规范形态(单空格
// 六字段——只有这种行能通过逐字节往返判定,才是 managed);对齐多空格
// 的行是 opaque(用户手写对齐的常见形态),盘点不列、清理永不触碰。
// cleanupFSTabFixture:NAS 写入的行是 renderFstabLine 的规范形态(单空格
// 六字段——只有这种行能通过逐字节往返判定,才是 managed);对齐多空格
// 的行是 opaque(用户手写对齐的常见形态),盘点不列、清理永不触碰。
// 含 \040 转义挂载点的行是外部写的(managed 可解析但无台账命中 →
// RETAINED):生产不变量是 APPLIED 台账声明永不含空白(SettleMount 的
// helper 词形门在落盘前拒绝),所以"声明 ↔ 转义行"的命中面只剩设备名
// 反斜杠转义(mnt-escaped ↔ /dev/back\134slash)——由它钉往返。
const cleanupFSTabFixture = `# /etc/fstab: static file system information.
/dev/sda1 / ext4 noatime 0 1
/dev/disk/by-id/ata-fake /srv/naslo/space1 ext4 defaults,nofail 0 0
nas.example:/pub /mnt/nfs nfs4 soft,noatime 0 0
/dev/back\134slash /srv/naslo/escaped ext4 defaults 0 0
/dev/disk/by-id/ata-other /srv/naslo/my\040space ext4 defaults 0 0
/dev/sdz9   /mnt/aligned   ext4   defaults   0   2
`

// newCleanupEnv 造一套演练现场:真管理控制库(mount_records 台账所在,
// 两进程拓扑 §1.1)+ 台账行 + fstab + 备份标记。
func newCleanupEnv(t *testing.T, rows []claimRow) (dataDir, fstab string) {
	t.Helper()
	dataDir = t.TempDir()
	db := testutil.OpenControlCloneAt(t, dataDir+"/"+ManagerDBFileName)
	seedClaims(t, db, rows)
	if err := db.Close(); err != nil {
		t.Fatalf("close seeded db: %v", err)
	}
	fstab = dataDir + "/etc-fstab"
	writeFileForTest(t, fstab, cleanupFSTabFixture, 0o644)
	return dataDir, fstab
}

func TestPlanCleanupClassifiesOwnership(t *testing.T) {
	dataDir, fstabPath := newCleanupEnv(t, []claimRow{
		{UID: "mnt-applied-present", Device: "/dev/disk/by-id/ata-fake", MountPoint: "/srv/naslo/space1", State: "APPLIED"},
		{UID: "mnt-applied-stale", Device: "/dev/disk/by-id/ata-gone", MountPoint: "/srv/naslo/gone", State: "APPLIED"},
		// 设备名反斜杠经 fstab 八进制转义落盘(\134):唯一生产可达的
		// "声明 ↔ 转义行"往返面(APPLIED 声明永不含空白,settle 门保证)。
		{UID: "mnt-applied-escaped", Device: `/dev/back\slash`, MountPoint: "/srv/naslo/escaped", State: "APPLIED"},
		{UID: "mnt-pending", Device: "/dev/disk/by-id/ata-pend", MountPoint: "/srv/naslo/pend", State: "PENDING"},
		{UID: "mnt-removed", Device: "/dev/disk/by-id/ata-old", MountPoint: "/srv/naslo/old", State: "REMOVED"},
	})
	// 备份标记:两份 NAS 命名形态 + 一份外部 .bak(不在 NAS 词表内)。
	for _, name := range []string{"fstab.naslo-20260101T000000000000000Z.bak", "fstab.naslo-20260102T000000000000000Z.bak"} {
		writeFileForTest(t, dataDir+"/etc-"+name, "old\n", 0o600)
	}
	writeFileForTest(t, dataDir+"/etc-fstab.user.bak", "user backup\n", 0o600)

	plan, err := PlanCleanup(context.Background(), dataDir, fstabPath)
	if err != nil {
		t.Fatalf("PlanCleanup: %v", err)
	}
	if len(plan.Warnings) != 0 {
		t.Fatalf("healthy env must plan without warnings, got %v", plan.Warnings)
	}

	got := map[string]CleanupStatus{}
	for _, it := range plan.Items {
		got[it.Kind+"|"+it.Key()] = it.Status
	}
	// APPLIED+在场 = CLEANUP(fstab-entry,以 device|mountpoint 为键)。
	if s := got["fstab-entry|/dev/disk/by-id/ata-fake|/srv/naslo/space1"]; s != CleanupRemove {
		t.Fatalf("applied+present claim: want CLEANUP, got %s", s)
	}
	// APPLIED+设备名转义往返命中(台账 /dev/back\slash ↔ 行内 \134)。
	if s := got["fstab-entry|/dev/back\\slash|/srv/naslo/escaped"]; s != CleanupRemove {
		t.Fatalf("escaped device claim: want CLEANUP, got %s", s)
	}
	// APPLIED+条目已被撤 = NO_EFFECT(stale 台账,无宿主效应可清)。
	if s := got["fstab-entry|/dev/disk/by-id/ata-gone|/srv/naslo/gone"]; s != CleanupNoEffect {
		t.Fatalf("stale applied claim: want NO_EFFECT, got %s", s)
	}
	// PENDING(从未落盘)/REMOVED(已撤)= NO_EFFECT。
	if s := got["fstab-entry|/dev/disk/by-id/ata-pend|/srv/naslo/pend"]; s != CleanupNoEffect {
		t.Fatalf("pending claim: want NO_EFFECT, got %s", s)
	}
	if s := got["fstab-entry|/dev/disk/by-id/ata-old|/srv/naslo/old"]; s != CleanupNoEffect {
		t.Fatalf("removed claim: want NO_EFFECT, got %s", s)
	}
	// 外部 canonical 条目(无台账命中)逐条显式列出 = RETAINED;含
	// 转义挂载点的行(可解析、无声明)同样是外部。
	for _, ext := range []string{
		"/dev/sda1|/",
		"nas.example:/pub|/mnt/nfs",
		"/dev/disk/by-id/ata-other|/srv/naslo/my space",
	} {
		if s := got["fstab-entry|"+ext]; s != CleanupRetained {
			t.Fatalf("external entry %s: want RETAINED, got %s", ext, s)
		}
	}
	// 备份:NAS 命名 = CLEANUP。
	for _, name := range []string{"fstab.naslo-20260101T000000000000000Z.bak", "fstab.naslo-20260102T000000000000000Z.bak"} {
		if s := got["fstab-backup|"+dataDir+"/etc-"+name]; s != CleanupRemove {
			t.Fatalf("nas backup %s: want CLEANUP, got %s", name, s)
		}
	}
	// 外部 .bak 与外部条目不在可清集合里(整个 plan 只有两个 CLEANUP fstab-entry)。
	removable := 0
	for _, it := range plan.Items {
		if it.Status == CleanupRemove {
			removable++
		}
	}
	if removable != 4 { // 2 fstab entries + 2 backups
		t.Fatalf("removable items: want 4, got %d (items: %+v)", removable, plan.Items)
	}
	// 对齐多空格的行是 opaque(用户手写对齐的常见形态):盘点不列出、
	// 清理永不触碰;其逐字节存活在执行面用例再验一次。
	for _, it := range plan.Items {
		if it.Kind == KindFstabEntry && strings.Contains(it.Device, "sdz9") {
			t.Fatalf("opaque aligned line must not be listed as an entry item: %+v", it)
		}
	}
}

func TestPlanCleanupUnreadableClaimsFailClosed(t *testing.T) {
	dataDir := t.TempDir()
	fstabPath := dataDir + "/etc-fstab"
	writeFileForTest(t, fstabPath, cleanupFSTabFixture, 0o644)
	writeFileForTest(t, dataDir+"/etc-fstab.naslo-20260101T000000000000000Z.bak", "old\n", 0o600)
	// 库文件是垃圾字节:分类 unreadable,台账不可读。
	writeFileForTest(t, dataDir+"/"+ManagerDBFileName, []byte("this is not a database"), 0o600)

	plan, err := PlanCleanup(context.Background(), dataDir, fstabPath)
	if err != nil {
		t.Fatalf("PlanCleanup: %v", err)
	}
	if len(plan.Warnings) == 0 {
		t.Fatal("unreadable claims must surface a warning (fail-closed, not silent)")
	}
	for _, it := range plan.Items {
		if it.Kind == "fstab-entry" && it.Status == CleanupRemove {
			t.Fatalf("unreadable claims: no fstab entry may be CLEANUP, got %+v", it)
		}
	}
	// 备份按命名标记仍可清(命名是 NAS 创建的充分证据,不依赖库)。
	found := false
	for _, it := range plan.Items {
		if it.Kind == "fstab-backup" && it.Status == CleanupRemove {
			found = true
		}
	}
	if !found {
		t.Fatal("name-marked backups must stay CLEANUP even when claims are unreadable")
	}
}

func TestPlanCleanupToleratesAbsentSurface(t *testing.T) {
	dataDir := t.TempDir() // 无库、无 fstab
	plan, err := PlanCleanup(context.Background(), dataDir, dataDir+"/etc-fstab")
	if err != nil {
		t.Fatalf("PlanCleanup on bare surface: %v", err)
	}
	for _, it := range plan.Items {
		if it.Status == CleanupRemove {
			t.Fatalf("bare surface: nothing may be CLEANUP, got %+v", it)
		}
	}
}

func TestApplyCleanupRemovesOnlyOwnedAndVerifies(t *testing.T) {
	dataDir, fstabPath := newCleanupEnv(t, []claimRow{
		{UID: "mnt-applied-present", Device: "/dev/disk/by-id/ata-fake", MountPoint: "/srv/naslo/space1", State: "APPLIED"},
	})
	nasBackup := dataDir + "/etc-fstab.naslo-20260101T000000000000000Z.bak"
	writeFileForTest(t, nasBackup, "pre-nas-edit state\n", 0o600)
	foreignBak := dataDir + "/etc-fstab.user.bak"
	writeFileForTest(t, foreignBak, "user backup\n", 0o600)

	plan, err := PlanCleanup(context.Background(), dataDir, fstabPath)
	if err != nil {
		t.Fatalf("PlanCleanup: %v", err)
	}
	if _, err := ApplyCleanup(context.Background(), plan); err != nil {
		t.Fatalf("ApplyCleanup: %v", err)
	}

	// 写后必观察:重读实际状态。
	after := mustRead(t, fstabPath)
	lines := strings.Split(string(after), "\n")
	for _, line := range lines {
		if strings.Contains(line, "ata-fake") {
			t.Fatalf("NAS entry survived cleanup: %q", line)
		}
	}
	// 外部条目(含规范、转义与对齐形态)与 opaque 行逐字节保留(顺序、
	// 字段、注释原样)。
	wantKept := []string{
		"# /etc/fstab: static file system information.",
		"/dev/sda1 / ext4 noatime 0 1",
		"nas.example:/pub /mnt/nfs nfs4 soft,noatime 0 0",
		`/dev/back\134slash /srv/naslo/escaped ext4 defaults 0 0`,
		"/dev/disk/by-id/ata-other /srv/naslo/my\\040space ext4 defaults 0 0",
		"/dev/sdz9   /mnt/aligned   ext4   defaults   0   2",
	}
	joined := string(after)
	for _, want := range wantKept {
		if !strings.Contains(joined, want) {
			t.Fatalf("external/opaque line altered or missing: %q\nfull:\n%s", want, joined)
		}
	}
	// NAS 备份已清,外部 .bak 零触碰。
	if _, err := lstatForTest(nasBackup); err == nil {
		t.Fatal("NAS backup survived cleanup")
	}
	if b := mustRead(t, foreignBak); string(b) != "user backup\n" {
		t.Fatalf("foreign .bak touched: %q", b)
	}
	// 清理自身也先备份(precleanup 快照 0600,含清理前完整内容)。
	matches := nasloBackupPaths(fstabPath)
	preCleanup := 0
	for _, p := range matches {
		if b := mustRead(t, p); strings.Contains(string(b), "ata-fake") {
			preCleanup++
		}
	}
	if preCleanup == 0 {
		t.Fatal("cleanup left no pre-cleanup backup of the fstab")
	}
	// 收敛语义:清理自身留下的 pre-cleanup 备份也是 NAS 创建的(诚实
	// 列表),下一次确认运行清掉它;fstab 条目已不在 → 零写入。再下一
	// 轮盘点必须为空(收敛完成,逐字钉死)。
	plan2, err := PlanCleanup(context.Background(), dataDir, fstabPath)
	if err != nil {
		t.Fatalf("re-PlanCleanup: %v", err)
	}
	for _, it := range plan2.Items {
		if it.Kind == KindFstabEntry && it.Status == CleanupRemove {
			t.Fatalf("re-plan must have no removable fstab entries, got %+v", it)
		}
	}
	receipt, err := ApplyCleanup(context.Background(), plan2)
	if err != nil {
		t.Fatalf("re-ApplyCleanup: %v", err)
	}
	if receipt.FSTabEntries != 0 {
		t.Fatalf("re-run fstab actions must be zero, got %+v", receipt)
	}
	plan3, err := PlanCleanup(context.Background(), dataDir, fstabPath)
	if err != nil {
		t.Fatalf("plan3: %v", err)
	}
	for _, it := range plan3.Items {
		if it.Status == CleanupRemove {
			t.Fatalf("converged site must have nothing left to remove, got %+v", it)
		}
	}
}

func TestApplyCleanupUnreadableClaimsRetainsEntries(t *testing.T) {
	dataDir := t.TempDir()
	fstabPath := dataDir + "/etc-fstab"
	writeFileForTest(t, fstabPath, cleanupFSTabFixture, 0o644)
	writeFileForTest(t, dataDir+"/"+ControlDBFileName, []byte("not a database"), 0o600)

	plan, err := PlanCleanup(context.Background(), dataDir, fstabPath)
	if err != nil {
		t.Fatalf("PlanCleanup: %v", err)
	}
	receipt, err := ApplyCleanup(context.Background(), plan)
	if err != nil {
		t.Fatalf("ApplyCleanup: %v", err)
	}
	if receipt.FSTabEntries != 0 {
		t.Fatalf("unproven entries must not be removed, receipt: %+v", receipt)
	}
	// fstab 原样(逐字节)。
	if got := mustRead(t, fstabPath); string(got) != cleanupFSTabFixture {
		t.Fatalf("fstab must be untouched when claims are unreadable:\n%s", got)
	}
}
