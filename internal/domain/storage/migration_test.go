package storage

// 显式迁移钉测(naslo-d3z.2):三条红线 + 状态机全链。
//
//	红线 1:写入窗口不能证明外部写停止 → 保留源并 typed 拒绝
//		(MIGRATION_WRITE_WINDOW_OPEN;换挂效应零调用)。
//	红线 2:失败路径不丢数据——复制/格式化失败后源绑定与源文件
//		原样(源永不先毁;全链没有源删除动词)。
//	红线 3:复制前后摘要比对不一致 → 拒绝切换(MIGRATION_VERIFY_FAILED,
//		两串摘要都落台账可回查)。
//
// 真实复制效应用临时目录假后端钉:treeCopyEngine 真的遍历源树、真的写
// 目标树、真的做内容摘要(不必真盘;工程纪律:文件级 fake)。UNCERTAIN/
// COMMIT_UNCERTAIN 的恢复判定(Adjudicate)按观察结算,钉死「绝不盲结算」。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

const migTargetRef = "/dev/disk/by-id/wwn-W-32"

// migSourceDevice 是源盘观察(8:16,wwn W-16,已带 pool-fs 签名)。
func migSourceDevice() ObservedDevice {
	return gateObsDevice("8:16", "sdb", "pool-fs", "W-16", "S-16", "ext4", 1<<40)
}

// migTargetDevice 是目标盘观察(8:32,wwn W-32;uuid/fstype 随阶段变化)。
func migTargetDevice(uuid, fstype string) ObservedDevice {
	return gateObsDevice("8:32", "sdc", uuid, "W-32", "S-32", fstype, 1<<40)
}

// migScan 造一笔 COMPLETE 扫描:源盘恒在;productMountMM 非空时产品路径
// 由该设备承载(切前 = 8:16,切后 = 8:32,异客 = 9:9)。
func migScan(productPath, targetUUID, targetFstype, productMountMM string) *CommittedScan {
	devices := []ObservedDevice{migSourceDevice(), migTargetDevice(targetUUID, targetFstype)}
	var mounts []ObservedDeviceMount
	if productMountMM != "" {
		mounts = append(mounts, ObservedDeviceMount{Device: productMountMM, MountPoint: productPath, Fstype: "ext4"})
	}
	return gateScan(DeviceCoverageComplete, devices, mounts, []string{"254:1"})
}

// migReq 是与 migTargetDevice 逐字匹配的迁移请求。
func migReq(staging string) MigrateSpaceRequest {
	return MigrateSpaceRequest{
		DeviceMajorMinor: "8:32", DeviceRef: migTargetRef,
		ExpectedWWN: "W-32", ExpectedSerial: "S-32", ExpectedSizeBytes: 1 << 40,
		FSType: "ext4", StagingMountPoint: staging,
	}
}

// treeEntry 是摘要与复制共用的树条目。
type treeEntry struct {
	rel  string
	data []byte
}

// manifestDigest 是确定性清单摘要:按相对路径排序,逐条
// rel\0size\0sha256(content)\0 折叠(复制收据与 DigestTree 同一算法,
// 比较才成立)。
func manifestDigest(entries []treeEntry) string {
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })
	h := sha256.New()
	for _, en := range entries {
		sum := sha256.Sum256(en.data)
		fmt.Fprintf(h, "%s\x00%d\x00%s\x00", en.rel, len(en.data), hex.EncodeToString(sum[:]))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// readTree 真实遍历一棵树(文件内容进条目)。
func readTree(root string) ([]treeEntry, error) {
	var entries []treeEntry
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		entries = append(entries, treeEntry{rel: rel, data: data})
		return nil
	})
	return entries, err
}

// treeCopyEngine 是临时目录假后端:真的复制、真的摘要(corrupt 钉
// 「目标写坏」的校验不一致红;uncertain/copyErr/digestErr 钉三态)。
// afterCopy 在复制收据落定(entries 读窗已闭合、目标已写完)之后、
// CopyTree 返回之前回调——注入「复制读窗关闭后源侧仍收到写入」的缺口
// 场景(naslo-fnrs);digestErrByRoot 按根注入 DigestTree 读失败(钉
// 源摘要复核读不到的 fail-closed 腿)。
type treeCopyEngine struct {
	calls           int
	corrupt         bool
	copyErr         error
	uncertain       bool
	digestErr       error
	digestErrByRoot map[string]error
	afterCopy       func()
}

func (e *treeCopyEngine) CopyTree(_ context.Context, req CopyTreeRequest) (CopyReceipt, error) {
	e.calls++
	if e.uncertain {
		return CopyReceipt{}, errs.E(errs.CodeOperationUncertain, "copy outcome unknowable")
	}
	if e.copyErr != nil {
		return CopyReceipt{}, e.copyErr
	}
	entries, err := readTree(req.SourceRoot)
	if err != nil {
		return CopyReceipt{}, err
	}
	var files, bytes int64
	for _, en := range entries {
		dst := filepath.Join(req.TargetRoot, en.rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return CopyReceipt{}, err
		}
		out := en.data
		if e.corrupt {
			out = []byte("corrupted-by-fake-backend")
		}
		if err := os.WriteFile(dst, out, 0o644); err != nil {
			return CopyReceipt{}, err
		}
		files++
		bytes += int64(len(out))
	}
	receipt := CopyReceipt{Files: files, Bytes: bytes, SourceDigest: manifestDigest(entries)}
	if e.afterCopy != nil {
		e.afterCopy()
	}
	return receipt, nil
}

func (e *treeCopyEngine) DigestTree(_ context.Context, root string) (TreeDigest, error) {
	if e.digestErr != nil {
		return TreeDigest{}, e.digestErr
	}
	if err, ok := e.digestErrByRoot[root]; ok && err != nil {
		return TreeDigest{}, err
	}
	entries, err := readTree(root)
	if err != nil {
		return TreeDigest{}, err
	}
	return TreeDigest{Digest: manifestDigest(entries), Files: int64(len(entries))}, nil
}

// fakeQuiescenceProbe 是写入窗口证据端口替身。
type fakeQuiescenceProbe struct {
	proven        bool
	entrances     []string
	uncertainties []string
	err           error
	calls         int
}

func (p *fakeQuiescenceProbe) ProveQuiescent(_ context.Context, _ string) (QuiescenceEvidence, error) {
	p.calls++
	if p.err != nil {
		return QuiescenceEvidence{}, p.err
	}
	return QuiescenceEvidence{Proven: p.proven, PausedEntrances: p.entrances, Uncertainties: p.uncertainties}, nil
}

// fakeSwapEffect 是换挂效应替身(收据自带目标内核身份观察)。
type fakeSwapEffect struct {
	calls     []MountSwapRequest
	targetMM  string
	err       error
	uncertain bool
}

func (s *fakeSwapEffect) SwapMount(_ context.Context, req MountSwapRequest) (MountSwapReceipt, error) {
	s.calls = append(s.calls, req)
	if s.uncertain {
		return MountSwapReceipt{}, errs.E(errs.CodeOperationUncertain, "swap outcome unknowable")
	}
	if s.err != nil {
		return MountSwapReceipt{}, s.err
	}
	return MountSwapReceipt{Path: req.Path, TargetDeviceRef: req.TargetDeviceRef, TargetMajorMinor: s.targetMM}, nil
}

// seedMigratableSpace 造一个可迁移空间:Managed + single-disk 绑定
// (fs_uuid pool-fs,path=srcDir)+ 源 APPLIED 挂载记录。
func seedMigratableSpace(t *testing.T, db *sqlite.DB, srcDir string) (Space, Binding, MountRecord) {
	t.Helper()
	ctx := context.Background()
	space := mustCreateSpace(t, db, "tank")
	binding, err := AdoptSpace(ctx, db, space.UID, space.EntityVersion,
		BindingSpec{Provider: ProviderSingleDisk, FsUUID: "pool-fs", WWN: "W-16", Serial: "S-16", Path: srcDir})
	if err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	rec, err := RecordMount(ctx, db, RecordMountSpec{SpaceID: space.UID,
		Device: testDeviceRef, MountPoint: srcDir, FSType: "ext4"})
	if err != nil {
		t.Fatalf("seed mount record: %v", err)
	}
	opts := MountApplyOptions{
		FSTabPath: "/etc/fstab",
		Reader: fakeMountReader{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
			"23 1 8:16 / " + srcDir + " rw - ext4 /dev/sdb1 rw\n"},
		LstatDevice: func(p string) (os.FileInfo, error) {
			if p == testDeviceRef {
				return fakeBlock("sdb", 8, 16), nil
			}
			return nil, fs.ErrNotExist
		},
		StatTarget: os.Stat,
		ReadFstab:  fakeFstabReader(testFstab),
		Caller:     &recordingCaller{},
		Stale:      &fakeInvalidator{},
	}
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); err != nil {
		t.Fatalf("seed settle mount: %v", err)
	}
	rec, err = GetMountRecord(ctx, db, rec.UID)
	if err != nil || rec.State != MountStateApplied {
		t.Fatalf("seed record state = %s err=%v, want APPLIED", rec.State, err)
	}
	return space, binding, rec
}

// newTestMigrator 组装全缝注入的迁移器(挂载表声称 8:32 已接管产品路径
// ——换挂效应之后的世界)。gate 变参透传给装配(缺省 = 迁移器自带私有
// 闸;显式传入 = 钉共享闸语义)。
func newTestMigrator(t *testing.T, db *sqlite.DB, scans []*CommittedScan,
	probe *fakeQuiescenceProbe, engine *treeCopyEngine, swap *fakeSwapEffect, productPath string, gate ...*CreateSerialGate) (*SpaceMigrator, *recordingCaller) {
	t.Helper()
	caller := &recordingCaller{}
	m, err := NewSpaceMigrator(db,
		&fakeScanSource{scans: scans},
		&fakeRefResolver{keys: map[string]string{testDeviceRef: "8:16", migTargetRef: "8:32"}},
		testForeignSource{},
		// 零值水位线替身:单步替身测试不承载效应前后世代语义(与
		// fakeInvalidator 的既有约定同款);水位线钉测在
		// TestMigratePostFormatMustPostdateWaterline 单独装配(naslo-m59d)。
		&fakeInvalidator{},
		&fakeFormatEffect{receipt: FormatReceipt{DeviceRef: migTargetRef, FSType: "ext4", FSUUID: "fresh-tgt"}},
		engine, probe, swap,
		MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader: fakeMountReader{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
				"23 1 8:32 / " + productPath + " rw - ext4 /dev/sdc1 rw\n"},
			LstatDevice: func(p string) (os.FileInfo, error) {
				switch p {
				case testDeviceRef:
					return fakeBlock("sdb", 8, 16), nil
				case migTargetRef:
					return fakeBlock("sdc", 8, 32), nil
				}
				return nil, fs.ErrNotExist
			},
			StatTarget: os.Stat,
			ReadFstab:  fakeFstabReader(testFstab),
			Caller:     caller,
			Stale:      &fakeInvalidator{},
		},
		gate...)
	if err != nil {
		t.Fatalf("new migrator: %v", err)
	}
	return m, caller
}

// seedSourceFiles 写入源树并返回内容基线(红线断言用:跑完逐字节比对)。
func seedSourceFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{"a.txt": "alpha\n", "sub/b.txt": "beta\n"}
	for rel, content := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir source: %v", err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("write source: %v", err)
		}
	}
	return files
}

// assertSourceIntact 是「失败不丢源」的落盘断言:源文件逐字节原样、
// 源绑定强字段未动、换挂效应零调用。
func assertSourceIntact(t *testing.T, db *sqlite.DB, srcDir string, wantFiles map[string]string, swap *fakeSwapEffect, spaceUID string) {
	t.Helper()
	got, err := readTree(srcDir)
	if err != nil {
		t.Fatalf("read source tree: %v", err)
	}
	if len(got) != len(wantFiles) {
		t.Fatalf("source tree = %d files, want %d (源文件不得被触碰)", len(got), len(wantFiles))
	}
	for _, en := range got {
		if string(en.data) != wantFiles[en.rel] {
			t.Fatalf("source file %s changed: %q (失败路径不丢数据)", en.rel, en.data)
		}
	}
	b, err := GetBinding(context.Background(), db, spaceUID)
	if err != nil || b.FsUUID != "pool-fs" {
		t.Fatalf("binding = %+v err=%v, want untouched pool-fs binding", b, err)
	}
	if len(swap.calls) != 0 {
		t.Fatalf("swap effect must not run on a refused/failed migration: %v", swap.calls)
	}
}

// 全链竖切:PREPARE(闸+格式化+写后观察)→ COPY(真实复制)→ VERIFY
// (摘要一致)→ WRITE_WINDOW(证据)→ SWITCH(换挂+挂载台账+重绑)→
// VALIDATE(绑定回读+观察+引用)→ SUCCEEDED。稳定产品 ID 保留、后端身份
// 更新、源文件原样保留。
func TestMigrateHappyPath(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	srcDir, staging := t.TempDir(), t.TempDir()
	wantFiles := seedSourceFiles(t, srcDir)
	space, binding, srcRec := seedMigratableSpace(t, db, srcDir)

	scans := []*CommittedScan{
		migScan(srcDir, "", "", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:32"),
	}
	probe := &fakeQuiescenceProbe{proven: true, entrances: []string{"smb", "upload-sessions"}}
	engine := &treeCopyEngine{}
	swap := &fakeSwapEffect{targetMM: "8:32"}
	m, caller := newTestMigrator(t, db, scans, probe, engine, swap, srcDir)

	run, err := m.Migrate(ctx, space.UID, migReq(staging))
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	row := run.Migration
	if row.Outcome != string(MigrationOutcomeSucceeded) || row.Phase != string(MigrationPhaseValidate) {
		t.Fatalf("migration = %s/%s, want SUCCEEDED/VALIDATE", row.Outcome, row.Phase)
	}
	if row.SourceDigest == "" || row.TargetDigest != row.SourceDigest {
		t.Fatalf("digests = %q/%q, want equal non-empty pair", row.SourceDigest, row.TargetDigest)
	}
	if row.TargetFsUUID != "fresh-tgt" {
		t.Fatalf("target fs uuid = %q, want the receipt identity", row.TargetFsUUID)
	}
	// 稳定产品 ID 保留,后端身份更新并确认(§5.1)。
	if run.Space.UID != space.UID || run.Space.Management != ManagementManaged {
		t.Fatalf("space = %s/%s, want same UID still Managed", run.Space.UID, run.Space.Management)
	}
	if run.Binding.UID != binding.UID || run.Binding.FsUUID != "fresh-tgt" {
		t.Fatalf("binding = %s/%s, want same binding row rebound to fresh-tgt", run.Binding.UID, run.Binding.FsUUID)
	}
	// 每段恰好一次;写入窗口证据进台账。
	if engine.calls != 1 || len(swap.calls) != 1 || probe.calls != 1 {
		t.Fatalf("effect calls = copy %d swap %d probe %d, want 1/1/1", engine.calls, len(swap.calls), probe.calls)
	}
	for _, c := range swap.calls {
		if c.Path != srcDir || c.SourceDeviceRef != testDeviceRef || c.TargetDeviceRef != migTargetRef {
			t.Fatalf("swap request = %+v, want product path swap", c)
		}
	}
	if !containsToken(row.Note, "paused:smb") || !containsToken(row.Note, "upload-sessions") {
		t.Fatalf("note = %q, want paused entrances recorded", row.Note)
	}
	// 源文件原样保留(旧副本留待显式销毁动词,不在迁移路径)。
	got, err := readTree(srcDir)
	if err != nil || len(got) != len(wantFiles) {
		t.Fatalf("source tree = %d files err=%v, want untouched", len(got), err)
	}
	for _, en := range got {
		if string(en.data) != wantFiles[en.rel] {
			t.Fatalf("source file %s changed", en.rel)
		}
	}
	// 目标树真的收到了复制(临时目录假后端的真实复制效应)。
	staged, err := readTree(staging)
	if err != nil || len(staged) != len(wantFiles) {
		t.Fatalf("staged tree = %d files err=%v, want the copy", len(staged), err)
	}
	// 挂载台账:源条已撤(REMOVED),目标条已落(APPLIED @ 产品路径)。
	srcAfter, err := GetMountRecord(ctx, db, srcRec.UID)
	if err != nil || srcAfter.State != MountStateRemoved {
		t.Fatalf("source mount record = %s err=%v, want REMOVED", srcAfter.State, err)
	}
	records, err := ListMountRecords(ctx, db)
	var targetApplied *MountRecord
	for i := range records {
		r := records[i]
		if r.Device == migTargetRef && r.MountPoint == srcDir && r.State == MountStateApplied {
			targetApplied = &records[i]
		}
	}
	if targetApplied == nil {
		t.Fatalf("mount records = %+v, want APPLIED target record at the product path", records)
	}
	// fstab 动作族恰好两笔:remove(源)+ add(目标)。
	if len(caller.actions) != 2 {
		t.Fatalf("helper actions = %v, want fstab.remove + fstab.add", caller.actions)
	}
}

func containsToken(haystack, token string) bool {
	for _, part := range splitComma(haystack) {
		if part == token {
			return true
		}
	}
	return false
}

func splitComma(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}

// 红线 1:写入窗口不能证明外部写已停止 → 保留源并 typed 拒绝
// (MIGRATION_WRITE_WINDOW_OPEN;换挂效应零调用;probe 崩溃同归宿)。
func TestMigrateRefusesWhenWritesNotProvenStopped(t *testing.T) {
	cases := []struct {
		name  string
		probe *fakeQuiescenceProbe
	}{
		{
			name:  "probe answers not proven",
			probe: &fakeQuiescenceProbe{uncertainties: []string{"smb clients not provably idle"}},
		},
		{
			name:  "probe crashes (unobservable = not proven)",
			probe: &fakeQuiescenceProbe{err: errors.New("probe: ledger read failed")},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := mustOpenDB(t)
			ctx := context.Background()
			srcDir, staging := t.TempDir(), t.TempDir()
			wantFiles := seedSourceFiles(t, srcDir)
			space, _, _ := seedMigratableSpace(t, db, srcDir)
			scans := []*CommittedScan{
				migScan(srcDir, "", "", "8:16"),
				migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
			}
			engine := &treeCopyEngine{}
			swap := &fakeSwapEffect{targetMM: "8:32"}
			m, _ := newTestMigrator(t, db, scans, c.probe, engine, swap, srcDir)

			run, err := m.Migrate(ctx, space.UID, migReq(staging))
			if !errs.Is(err, CodeMigrationWriteWindowOpen) {
				t.Fatalf("err = %v, want MIGRATION_WRITE_WINDOW_OPEN", err)
			}
			if !hasDetailsReason(err, ReasonMigrationWriteWindowNotProven) {
				t.Fatalf("err details missing reason %s: %v", ReasonMigrationWriteWindowNotProven, err)
			}
			row := run.Migration
			if row.Outcome != string(MigrationOutcomeFailed) || row.FailReason != ReasonMigrationWriteWindowNotProven ||
				row.FailPhase != string(MigrationPhaseWriteWindow) {
				t.Fatalf("row = %s/%s/%s, want FAILED at WRITE_WINDOW with %s",
					row.Outcome, row.FailPhase, row.FailReason, ReasonMigrationWriteWindowNotProven)
			}
			assertSourceIntact(t, db, srcDir, wantFiles, swap, space.UID)
			// 拒绝证据进台账 note(不能证明的逐条原因)。
			if c.probe.err == nil && row.Note == "" {
				t.Fatalf("note = %q, want the uncertainties recorded", row.Note)
			}
		})
	}
}

// 默认装配的 fail-closed 探针:没有证据面时迁移如实拒绝,不假装静默。
func TestFailClosedProbeKeepsSource(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	srcDir, staging := t.TempDir(), t.TempDir()
	wantFiles := seedSourceFiles(t, srcDir)
	space, _, _ := seedMigratableSpace(t, db, srcDir)
	scans := []*CommittedScan{
		migScan(srcDir, "", "", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
	}
	swap := &fakeSwapEffect{targetMM: "8:32"}
	m, _ := newTestMigrator(t, db, scans, &fakeQuiescenceProbe{}, &treeCopyEngine{}, swap, srcDir)
	// 换掉探针为默认 fail-closed 装配(直接改造:同型端口)。
	m.probe = NewFailClosedWriteWindowProbe()
	_, err := m.Migrate(ctx, space.UID, migReq(staging))
	if !errs.Is(err, CodeMigrationWriteWindowOpen) {
		t.Fatalf("err = %v, want MIGRATION_WRITE_WINDOW_OPEN from the fail-closed probe", err)
	}
	assertSourceIntact(t, db, srcDir, wantFiles, swap, space.UID)
}

// 红线 2:失败路径不丢数据——格式化/复制失败(含 typed 不确定)后,
// 源绑定与源文件原样;换挂效应零调用。
func TestMigrateFailureKeepsSource(t *testing.T) {
	cases := []struct {
		name          string
		formatErr     error
		copyErr       error
		uncertainCopy bool
		wantCode      errs.Code
		wantStage     string
	}{
		{
			name:      "format effect fails",
			formatErr: errs.E(errs.CodeInternal, "mkfs crashed"),
			wantCode:  errs.CodeInternal,
			wantStage: ReasonMigrationPrepareFailed,
		},
		{
			name:      "copy fails",
			copyErr:   errs.E(errs.CodeInternal, "read error mid-copy"),
			wantCode:  errs.CodeInternal,
			wantStage: ReasonMigrationCopyFailed,
		},
		{
			name:          "copy uncertain",
			uncertainCopy: true,
			wantCode:      errs.CodeOperationUncertain,
			wantStage:     ReasonMigrationCopyUnproven,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := mustOpenDB(t)
			ctx := context.Background()
			srcDir, staging := t.TempDir(), t.TempDir()
			wantFiles := seedSourceFiles(t, srcDir)
			space, _, _ := seedMigratableSpace(t, db, srcDir)
			scans := []*CommittedScan{
				migScan(srcDir, "", "", "8:16"),
				migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
			}
			engine := &treeCopyEngine{copyErr: c.copyErr, uncertain: c.uncertainCopy}
			swap := &fakeSwapEffect{targetMM: "8:32"}
			m, _ := newTestMigrator(t, db, scans, &fakeQuiescenceProbe{}, engine, swap, srcDir)
			if c.formatErr != nil {
				// 用可注入错误的格式化替身:重造迁移器。
				m2, err := NewSpaceMigrator(db, m.scans, m.refs, m.foreign, &fakeInvalidator{},
					&fakeFormatEffect{err: c.formatErr}, engine, &fakeQuiescenceProbe{}, swap, m.mount)
				if err != nil {
					t.Fatalf("reassemble: %v", err)
				}
				m = m2
			}
			run, err := m.Migrate(ctx, space.UID, migReq(staging))
			if !errs.Is(err, c.wantCode) {
				t.Fatalf("err = %v, want %s", err, c.wantCode)
			}
			row := run.Migration
			if row.Outcome == string(MigrationOutcomeSucceeded) {
				t.Fatalf("outcome = SUCCEEDED, want a non-success settlement")
			}
			if row.FailReason != c.wantStage {
				t.Fatalf("fail reason = %s, want %s", row.FailReason, c.wantStage)
			}
			assertSourceIntact(t, db, srcDir, wantFiles, swap, space.UID)
		})
	}
}

// 红线 3:复制前后摘要比对不一致 → 拒绝切换(MIGRATION_VERIFY_FAILED),
// 两串摘要都落台账可回查;换挂效应零调用、源不动。
func TestMigrateRefusesDigestMismatch(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	srcDir, staging := t.TempDir(), t.TempDir()
	wantFiles := seedSourceFiles(t, srcDir)
	space, _, _ := seedMigratableSpace(t, db, srcDir)
	scans := []*CommittedScan{
		migScan(srcDir, "", "", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
	}
	engine := &treeCopyEngine{corrupt: true}
	swap := &fakeSwapEffect{targetMM: "8:32"}
	m, _ := newTestMigrator(t, db, scans, &fakeQuiescenceProbe{}, engine, swap, srcDir)

	run, err := m.Migrate(ctx, space.UID, migReq(staging))
	if !errs.Is(err, CodeMigrationVerifyFailed) {
		t.Fatalf("err = %v, want MIGRATION_VERIFY_FAILED", err)
	}
	if !hasDetailsReason(err, ReasonMigrationTargetDigestMismatch) {
		t.Fatalf("err details missing reason: %v", err)
	}
	row := run.Migration
	if row.Outcome != string(MigrationOutcomeFailed) || row.FailReason != ReasonMigrationTargetDigestMismatch {
		t.Fatalf("row = %s/%s, want FAILED with TARGET_DIGEST_MISMATCH", row.Outcome, row.FailReason)
	}
	if row.SourceDigest == "" || row.TargetDigest == "" || row.SourceDigest == row.TargetDigest {
		t.Fatalf("digests = %q/%q, want both recorded and divergent (证据可回查)", row.SourceDigest, row.TargetDigest)
	}
	assertSourceIntact(t, db, srcDir, wantFiles, swap, space.UID)
}

// 校验读不到目标摘要 = 证明不了校验通过:同样拒绝切换(typed
// OBSERVATION_STALE,fail closed——不能校验 ≠ 已校验)。
func TestMigrateRefusesUnreadableTargetDigest(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	srcDir, staging := t.TempDir(), t.TempDir()
	wantFiles := seedSourceFiles(t, srcDir)
	space, _, _ := seedMigratableSpace(t, db, srcDir)
	scans := []*CommittedScan{
		migScan(srcDir, "", "", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
	}
	engine := &treeCopyEngine{digestErr: errors.New("staging unmounted")}
	swap := &fakeSwapEffect{targetMM: "8:32"}
	m, _ := newTestMigrator(t, db, scans, &fakeQuiescenceProbe{}, engine, swap, srcDir)

	run, err := m.Migrate(ctx, space.UID, migReq(staging))
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE", err)
	}
	if run.Migration.FailReason != ReasonMigrationTargetDigestUnreadable {
		t.Fatalf("fail reason = %s, want %s", run.Migration.FailReason, ReasonMigrationTargetDigestUnreadable)
	}
	if !hasDetailsReason(err, ReasonMigrationTargetDigestUnreadable) {
		t.Fatalf("err details missing reason: %v", err)
	}
	assertSourceIntact(t, db, srcDir, wantFiles, swap, space.UID)
}

// naslo-fnrs 红线:静默证明只证「此刻起停写」,不证「复制以来无写」。
// 复制读窗关闭后、静默证明放行前,源侧收到一笔外部写入——校验段只比
// 对目标与复制读窗摘要,照样通过;若写入窗口不再对源做一次摘要复核,
// 这笔写入会留在被弃用的源盘上(切换后丢失)。断言:即使桩探针放行,
// 迁移必须 typed 拒绝切换(MIGRATION_WRITE_WINDOW_OPEN /
// SOURCE_DIGEST_DRIFTED),迟到写入原样留在被保留的源上。
func TestMigrateRefusesSourceWriteAfterCopy(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	srcDir, staging := t.TempDir(), t.TempDir()
	wantFiles := seedSourceFiles(t, srcDir)
	space, _, _ := seedMigratableSpace(t, db, srcDir)
	// 三笔扫描给足(与快乐路径同形):修前缺陷下,链会带着迟到写入一路
	// 跑到 SUCCEEDED——这正是要红的「静默丢数据」终态,不是半途报错。
	scans := []*CommittedScan{
		migScan(srcDir, "", "", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:32"),
	}
	const lateName, lateContent = "late-write.txt", "landed after the copy window\n"
	engine := &treeCopyEngine{afterCopy: func() {
		// 复制收据已按读窗内容落定(摘要只覆盖读窗内的 entries);此刻
		// 源侧新写入不在收据、不在目标——静默证明之后必须能暴露它。
		if err := os.WriteFile(filepath.Join(srcDir, lateName), []byte(lateContent), 0o644); err != nil {
			t.Fatalf("inject late source write: %v", err)
		}
	}}
	probe := &fakeQuiescenceProbe{proven: true, entrances: []string{"smb"}}
	swap := &fakeSwapEffect{targetMM: "8:32"}
	m, _ := newTestMigrator(t, db, scans, probe, engine, swap, srcDir)

	run, err := m.Migrate(ctx, space.UID, migReq(staging))
	if !errs.Is(err, CodeMigrationWriteWindowOpen) {
		t.Fatalf("err = %v, want MIGRATION_WRITE_WINDOW_OPEN (a post-copy source write must refuse the switch)", err)
	}
	if !hasDetailsReason(err, ReasonMigrationSourceDigestDrifted) {
		t.Fatalf("err details missing reason %s: %v", ReasonMigrationSourceDigestDrifted, err)
	}
	row := run.Migration
	if row.Outcome != string(MigrationOutcomeFailed) || row.FailPhase != string(MigrationPhaseWriteWindow) ||
		row.FailReason != ReasonMigrationSourceDigestDrifted {
		t.Fatalf("row = %s/%s/%s, want FAILED at WRITE_WINDOW with %s",
			row.Outcome, row.FailPhase, row.FailReason, ReasonMigrationSourceDigestDrifted)
	}
	// 复制本身忠实:两串摘要一致落台账;漂移的是源,不是副本。
	if row.SourceDigest == "" || row.TargetDigest != row.SourceDigest {
		t.Fatalf("digests = %q/%q, want equal non-empty pair (the copy was faithful; the source drifted)",
			row.SourceDigest, row.TargetDigest)
	}
	// 漂移后的源摘要进台账 note(证据可回查)。
	if !strings.Contains(row.Note, "sourceDrift:") {
		t.Fatalf("note = %q, want the drifted source digest recorded", row.Note)
	}
	// 探针确实放行过(拒绝来自源复核,不是探针没证明)。
	if probe.calls != 1 || engine.calls != 1 || len(swap.calls) != 0 {
		t.Fatalf("calls = probe %d copy %d swap %d, want 1/1/0 (probe proven, copy once, switch refused)",
			probe.calls, engine.calls, len(swap.calls))
	}
	// 源保留:原文件逐字节原样 + 迟到写入必须还在源上(这笔数据就是
	// 被拒绝的切换会丢掉的数据——保留源是它的唯一载体)。
	got, err := readTree(srcDir)
	if err != nil {
		t.Fatalf("read source tree: %v", err)
	}
	if len(got) != len(wantFiles)+1 {
		t.Fatalf("source tree = %d files, want %d (originals plus the late write; 源不得被触碰)", len(got), len(wantFiles)+1)
	}
	lateSeen := false
	for _, en := range got {
		if en.rel == lateName {
			lateSeen = string(en.data) == lateContent
			continue
		}
		if string(en.data) != wantFiles[en.rel] {
			t.Fatalf("source file %s changed: %q (失败路径不丢数据)", en.rel, en.data)
		}
	}
	if !lateSeen {
		t.Fatalf("late write %s must survive on the preserved source", lateName)
	}
	b, err := GetBinding(context.Background(), db, space.UID)
	if err != nil || b.FsUUID != "pool-fs" {
		t.Fatalf("binding = %+v err=%v, want untouched pool-fs binding", b, err)
	}
}

// 源摘要复核读不到 = 证明不了「复制以来无写」:与探针证明不了同一归宿
// ——保留源、typed 拒绝切换(fail closed;不能复核 ≠ 已复核)。
func TestMigrateRefusesUnreadableSourceRecheck(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	srcDir, staging := t.TempDir(), t.TempDir()
	wantFiles := seedSourceFiles(t, srcDir)
	space, _, _ := seedMigratableSpace(t, db, srcDir)
	scans := []*CommittedScan{
		migScan(srcDir, "", "", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:32"),
	}
	engine := &treeCopyEngine{digestErrByRoot: map[string]error{
		srcDir: errors.New("source filesystem wedged"),
	}}
	probe := &fakeQuiescenceProbe{proven: true, entrances: []string{"smb"}}
	swap := &fakeSwapEffect{targetMM: "8:32"}
	m, _ := newTestMigrator(t, db, scans, probe, engine, swap, srcDir)

	run, err := m.Migrate(ctx, space.UID, migReq(staging))
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE (an unreadable source digest cannot prove no drift)", err)
	}
	if !hasDetailsReason(err, ReasonMigrationSourceDigestUnreadable) {
		t.Fatalf("err details missing reason %s: %v", ReasonMigrationSourceDigestUnreadable, err)
	}
	row := run.Migration
	if row.Outcome != string(MigrationOutcomeFailed) || row.FailPhase != string(MigrationPhaseWriteWindow) ||
		row.FailReason != ReasonMigrationSourceDigestUnreadable {
		t.Fatalf("row = %s/%s/%s, want FAILED at WRITE_WINDOW with %s",
			row.Outcome, row.FailPhase, row.FailReason, ReasonMigrationSourceDigestUnreadable)
	}
	if probe.calls != 1 || len(swap.calls) != 0 {
		t.Fatalf("calls = probe %d swap %d, want 1/0 (probe proven, switch refused)", probe.calls, len(swap.calls))
	}
	assertSourceIntact(t, db, srcDir, wantFiles, swap, space.UID)
}

// 前提拒绝零行:External/无绑定、在途互斥、暂挂点=产品路径、词形、
// 源挂载记录缺席。
func TestMigratePreconditions(t *testing.T) {
	ctx := context.Background()
	t.Run("external space refused", func(t *testing.T) {
		db := mustOpenDB(t)
		space := mustCreateSpace(t, db, "plain")
		m, _, _ := assembleBareMigrator(t, db, t.TempDir())
		if _, err := m.Migrate(ctx, space.UID, migReq(t.TempDir())); !errs.Is(err, CodeSpaceNotManaged) {
			t.Fatalf("err = %v, want SPACE_NOT_MANAGED", err)
		}
		rows, _ := ListMigrationsBySpace(ctx, db, space.UID)
		if len(rows) != 0 {
			t.Fatalf("rows = %d, want zero (前提拒绝零行)", len(rows))
		}
	})
	t.Run("binding missing refused", func(t *testing.T) {
		db := mustOpenDB(t)
		space := mustCreateSpace(t, db, "nobody")
		m, _, _ := assembleBareMigrator(t, db, t.TempDir())
		if _, err := m.Migrate(ctx, space.UID, migReq(t.TempDir())); !errs.Is(err, CodeSpaceNotManaged) {
			t.Fatalf("err = %v, want SPACE_NOT_MANAGED", err)
		}
	})
	t.Run("open attempt is exclusive", func(t *testing.T) {
		db := mustOpenDB(t)
		srcDir := t.TempDir()
		space, _, _ := seedMigratableSpace(t, db, srcDir)
		if _, err := createMigrationRow(ctx, db, SpaceMigration{
			SpaceUID: space.UID, TargetDeviceRef: migTargetRef, TargetMajorMinor: "8:32",
			TargetFSType: "ext4", TargetStagingMount: t.TempDir(),
		}); err != nil {
			t.Fatalf("seed open row: %v", err)
		}
		m, _, _ := assembleBareMigrator(t, db, srcDir)
		if _, err := m.Migrate(ctx, space.UID, migReq(t.TempDir())); !errs.Is(err, errs.CodeAlreadyExists) {
			t.Fatalf("err = %v, want ALREADY_EXISTS (在途互斥)", err)
		}
	})
	t.Run("staging must differ from product path", func(t *testing.T) {
		db := mustOpenDB(t)
		srcDir := t.TempDir()
		space, _, _ := seedMigratableSpace(t, db, srcDir)
		m, _, _ := assembleBareMigrator(t, db, srcDir)
		req := migReq(srcDir)
		if _, err := m.Migrate(ctx, space.UID, req); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("err = %v, want SCHEMA_INVALID", err)
		}
		// 嵌套同样是重叠(naslo-lgec):产品挂载点之内的暂挂点让复制读窗
		// 读到自己的写入;包住产品路径的暂挂点让写入窗口的源卸载语义失去
		// 意义——两侧必须是不相交的根,嵌套 typed 拒绝且零台账行。
		nested := migReq(filepath.Join(srcDir, "stage"))
		if _, err := m.Migrate(ctx, space.UID, nested); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("staging inside the product mount: err = %v, want SCHEMA_INVALID", err)
		}
		enclosing := migReq(filepath.Dir(srcDir))
		if _, err := m.Migrate(ctx, space.UID, enclosing); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("staging enclosing the product mount: err = %v, want SCHEMA_INVALID", err)
		}
		rows, _ := ListMigrationsBySpace(ctx, db, space.UID)
		if len(rows) != 0 {
			t.Fatalf("rows = %d, want zero (词形拒绝零行)", len(rows))
		}
	})
	t.Run("word shape", func(t *testing.T) {
		db := mustOpenDB(t)
		srcDir := t.TempDir()
		space, _, _ := seedMigratableSpace(t, db, srcDir)
		m, _, _ := assembleBareMigrator(t, db, srcDir)
		bad := []struct {
			name string
			mut  func(*MigrateSpaceRequest)
		}{
			{"relative staging", func(r *MigrateSpaceRequest) { r.StagingMountPoint = "mnt/stage" }},
			{"blind-mount fstype", func(r *MigrateSpaceRequest) { r.FSType = "zfs" }},
			{"device name as maj:min", func(r *MigrateSpaceRequest) { r.DeviceMajorMinor = "sdc" }},
			{"relative device ref", func(r *MigrateSpaceRequest) { r.DeviceRef = "dev/disk/by-id/x" }},
		}
		for _, c := range bad {
			req := migReq(t.TempDir())
			c.mut(&req)
			if _, err := m.Migrate(ctx, space.UID, req); !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("%s: err = %v, want SCHEMA_INVALID", c.name, err)
			}
		}
	})
	t.Run("source mount record missing", func(t *testing.T) {
		db := mustOpenDB(t)
		srcDir := t.TempDir()
		space := mustCreateSpace(t, db, "tank")
		if _, err := AdoptSpace(ctx, db, space.UID, space.EntityVersion,
			BindingSpec{Provider: ProviderSingleDisk, FsUUID: "pool-fs", WWN: "W-16", Serial: "S-16", Path: srcDir}); err != nil {
			t.Fatalf("seed binding: %v", err)
		}
		m, _, _ := assembleBareMigrator(t, db, srcDir)
		_, err := m.Migrate(ctx, space.UID, migReq(t.TempDir()))
		if !errs.Is(err, errs.CodeNotFound) || !hasDetailsReason(err, ReasonMigrationSourceNotMounted) {
			t.Fatalf("err = %v, want NOT_FOUND with %s (源不经 NAS 挂载 = 写窗口无意义)", err, ReasonMigrationSourceNotMounted)
		}
		rows, _ := ListMigrationsBySpace(ctx, db, space.UID)
		if len(rows) != 0 {
			t.Fatalf("rows = %d, want zero", len(rows))
		}
	})
}

// assembleBareMigrator 是最小装配(默认探针放行;扫描源给一笔源侧扫描)。
func assembleBareMigrator(t *testing.T, db *sqlite.DB, productPath string) (*SpaceMigrator, *treeCopyEngine, *fakeSwapEffect) {
	t.Helper()
	engine := &treeCopyEngine{}
	swap := &fakeSwapEffect{targetMM: "8:32"}
	m, _ := newTestMigrator(t, db, []*CommittedScan{migScan(productPath, "", "", "8:16")},
		&fakeQuiescenceProbe{proven: true, entrances: []string{"smb"}}, engine, swap, productPath)
	return m, engine, swap
}

// UNCERTAIN 交恢复判定:格式化后观察不一致 → UNCERTAIN(效应已发生而
// 观察证明不了)→ Adjudicate 按观察结算,绝不盲结算。
func TestAdjudicateUncertainPrepare(t *testing.T) {
	ctx := context.Background()
	t.Run("target confirmed carrying the receipt fs → FAILED (attempt abandoned, target not blank)", func(t *testing.T) {
		db := mustOpenDB(t)
		srcDir, staging := t.TempDir(), t.TempDir()
		wantFiles := seedSourceFiles(t, srcDir)
		space, _, _ := seedMigratableSpace(t, db, srcDir)
		scans := []*CommittedScan{
			migScan(srcDir, "", "", "8:16"),
			// 格式化后观察:目标带别人的签名(观察与收据互斥)。有界重观察
			// 窗(naslo-m59d 与创建/销毁链同形)内三笔全不认账,才按结果
			// 不明交恢复判定——瞬态传播窗的如实形状。
			migScan(srcDir, "someone-elses", "ext4", "8:16"),
			migScan(srcDir, "someone-elses", "ext4", "8:16"),
			migScan(srcDir, "someone-elses", "ext4", "8:16"),
			// 恢复判定观察:收据身份出现在目标上(效应其实落地了)。
			migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
		}
		swap := &fakeSwapEffect{targetMM: "8:32"}
		m, _ := newTestMigrator(t, db, scans, &fakeQuiescenceProbe{}, &treeCopyEngine{}, swap, srcDir)
		run, err := m.Migrate(ctx, space.UID, migReq(staging))
		if !errs.Is(err, errs.CodeObservationStale) {
			t.Fatalf("err = %v, want OBSERVATION_STALE (结果不明先观察)", err)
		}
		if run.Migration.Outcome != string(MigrationOutcomeUncertain) || run.Migration.TargetFsUUID != "fresh-tgt" {
			t.Fatalf("row = %s target=%s, want UNCERTAIN with receipt uuid recorded",
				run.Migration.Outcome, run.Migration.TargetFsUUID)
		}
		assertSourceIntact(t, db, srcDir, wantFiles, swap, space.UID)
		adj, err := m.Adjudicate(ctx, run.Migration.UID)
		if err != nil {
			t.Fatalf("adjudicate: %v", err)
		}
		if adj.Migration.Outcome != string(MigrationOutcomeFailed) ||
			adj.Migration.FailReason != ReasonMigrationPrepareConfirmed {
			t.Fatalf("adjudication = %s/%s, want FAILED/%s",
				adj.Migration.Outcome, adj.Migration.FailReason, ReasonMigrationPrepareConfirmed)
		}
		// 源依旧完好;目标已被格式化(下一次尝试的空白盘闸会如实拒绝)。
		assertSourceIntact(t, db, srcDir, wantFiles, swap, space.UID)
	})
	t.Run("target still blank → FAILED (effect never landed)", func(t *testing.T) {
		db := mustOpenDB(t)
		srcDir, staging := t.TempDir(), t.TempDir()
		space, _, _ := seedMigratableSpace(t, db, srcDir)
		scans := []*CommittedScan{
			migScan(srcDir, "", "", "8:16"),
			migScan(srcDir, "", "", "8:16"),
		}
		swap := &fakeSwapEffect{targetMM: "8:32"}
		m, _ := newTestMigrator(t, db, scans, &fakeQuiescenceProbe{}, &treeCopyEngine{}, swap, srcDir)
		// 格式化效应报 typed 不确定。
		m2, err := NewSpaceMigrator(db, m.scans, m.refs, m.foreign, &fakeInvalidator{},
			&fakeFormatEffect{err: errs.E(errs.CodeOperationUncertain, "mkfs outcome unknowable")},
			&treeCopyEngine{}, &fakeQuiescenceProbe{}, swap, m.mount)
		if err != nil {
			t.Fatalf("reassemble: %v", err)
		}
		run, err := m2.Migrate(ctx, space.UID, migReq(staging))
		if !errs.Is(err, errs.CodeOperationUncertain) {
			t.Fatalf("err = %v, want OPERATION_UNCERTAIN verbatim", err)
		}
		if run.Migration.Outcome != string(MigrationOutcomeUncertain) {
			t.Fatalf("outcome = %s, want UNCERTAIN", run.Migration.Outcome)
		}
		adj, err := m2.Adjudicate(ctx, run.Migration.UID)
		if err != nil {
			t.Fatalf("adjudicate: %v", err)
		}
		if adj.Migration.Outcome != string(MigrationOutcomeFailed) ||
			adj.Migration.FailReason != ReasonMigrationPrepareUnproven {
			t.Fatalf("adjudication = %s/%s, want FAILED/%s",
				adj.Migration.Outcome, adj.Migration.FailReason, ReasonMigrationPrepareUnproven)
		}
	})
}

// COMMIT_UNCERTAIN 交恢复判定:换挂效应不确定(标记已越过)→ 行保持
// COMMIT_UNCERTAIN;恢复判定按产品路径的观察结算三岔:
// 目标在位 → 补完结算 SUCCEEDED;源在位/空 → FAILED SWITCH_NOT_LANDED;
// 异客 → typed 拒绝保持原状。
func TestAdjudicateCommitUncertainSwitch(t *testing.T) {
	ctx := context.Background()
	newUncertainRun := func(t *testing.T, db *sqlite.DB, srcDir, staging string, later *CommittedScan) (MigrationRun, *fakeSwapEffect, map[string]string, *SpaceMigrator) {
		t.Helper()
		wantFiles := seedSourceFiles(t, srcDir)
		space, _, _ := seedMigratableSpace(t, db, srcDir)
		scans := []*CommittedScan{
			migScan(srcDir, "", "", "8:16"),
			migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
		}
		if later != nil {
			scans = append(scans, later)
		}
		swap := &fakeSwapEffect{targetMM: "8:32", uncertain: true}
		m, _ := newTestMigrator(t, db, scans, &fakeQuiescenceProbe{proven: true}, &treeCopyEngine{}, swap, srcDir)
		run, err := m.Migrate(ctx, space.UID, migReq(staging))
		if !errs.Is(err, errs.CodeOperationUncertain) {
			t.Fatalf("migrate err = %v, want OPERATION_UNCERTAIN", err)
		}
		if run.Migration.Outcome != string(MigrationOutcomeCommitUncertain) ||
			run.Migration.Phase != string(MigrationPhaseSwitch) {
			t.Fatalf("row = %s@%s, want COMMIT_UNCERTAIN@SWITCH", run.Migration.Outcome, run.Migration.Phase)
		}
		return run, swap, wantFiles, m
	}
	t.Run("target landed → settlement completes the switch", func(t *testing.T) {
		db := mustOpenDB(t)
		srcDir, staging := t.TempDir(), t.TempDir()
		landed := migScan(srcDir, "fresh-tgt", "ext4", "8:32")
		run, swap, wantFiles, m := newUncertainRun(t, db, srcDir, staging, landed)
		// 标记之后的不确定换挂确实发生了(恰好一次,证据如实);源文件
		// 与绑定未被此后的任何事触碰。
		if len(swap.calls) != 1 {
			t.Fatalf("swap calls = %d, want 1 (uncertain attempt recorded)", len(swap.calls))
		}
		assertSourceIntact(t, db, srcDir, wantFiles, &fakeSwapEffect{}, run.Migration.SpaceUID)
		adj, err := m.Adjudicate(ctx, run.Migration.UID)
		if err != nil {
			t.Fatalf("adjudicate: %v", err)
		}
		if adj.Migration.Outcome != string(MigrationOutcomeSucceeded) {
			t.Fatalf("adjudication = %s, want SUCCEEDED", adj.Migration.Outcome)
		}
		if adj.Binding.FsUUID != "fresh-tgt" || adj.Space.UID != run.Migration.SpaceUID {
			t.Fatalf("binding/space = %s/%s, want rebound identity on the same product id", adj.Binding.FsUUID, adj.Space.UID)
		}
		records, _ := ListMountRecords(ctx, db)
		var srcState, tgtState string
		for _, r := range records {
			if r.Device == testDeviceRef && r.MountPoint == srcDir {
				srcState = r.State
			}
			if r.Device == migTargetRef && r.MountPoint == srcDir {
				tgtState = r.State
			}
		}
		if srcState != MountStateRemoved || tgtState != MountStateApplied {
			t.Fatalf("mount ledger after adjudication: src=%s tgt=%s, want REMOVED/APPLIED", srcState, tgtState)
		}
	})
	t.Run("source still mounted → FAILED, source confirmed intact", func(t *testing.T) {
		db := mustOpenDB(t)
		srcDir, staging := t.TempDir(), t.TempDir()
		notLanded := migScan(srcDir, "fresh-tgt", "ext4", "8:16")
		run, swap, wantFiles, m := newUncertainRun(t, db, srcDir, staging, notLanded)
		adj, err := m.Adjudicate(ctx, run.Migration.UID)
		if err != nil {
			t.Fatalf("adjudicate: %v", err)
		}
		if adj.Migration.Outcome != string(MigrationOutcomeFailed) ||
			adj.Migration.FailReason != ReasonMigrationSwitchNotLanded {
			t.Fatalf("adjudication = %s/%s, want FAILED/%s",
				adj.Migration.Outcome, adj.Migration.FailReason, ReasonMigrationSwitchNotLanded)
		}
		// 不确定的那次换挂确实发生过(恰好一次,证据如实)。
		if len(swap.calls) != 1 {
			t.Fatalf("swap calls = %d, want 1 (uncertain attempt recorded)", len(swap.calls))
		}
		// 绑定仍在源上;源文件原样。
		assertSourceIntact(t, db, srcDir, wantFiles, &fakeSwapEffect{}, run.Migration.SpaceUID)
	})
	t.Run("stranger at the path → typed refusal, row unchanged", func(t *testing.T) {
		db := mustOpenDB(t)
		srcDir, staging := t.TempDir(), t.TempDir()
		stranger := migScan(srcDir, "fresh-tgt", "ext4", "9:9")
		run, _, _, m := newUncertainRun(t, db, srcDir, staging, stranger)
		before, _ := GetMigration(ctx, db, run.Migration.UID)
		if _, err := m.Adjudicate(ctx, run.Migration.UID); !errs.Is(err, errs.CodeObservationStale) {
			t.Fatalf("err = %v, want OBSERVATION_STALE (证明不了就不结算)", err)
		}
		after, _ := GetMigration(ctx, db, run.Migration.UID)
		if after.Outcome != before.Outcome || after.EntityVersion != before.EntityVersion {
			t.Fatalf("row moved on a refused adjudication: %s v%d → %s v%d",
				before.Outcome, before.EntityVersion, after.Outcome, after.EntityVersion)
		}
	})
	t.Run("nothing mounted → FAILED (switch did not land)", func(t *testing.T) {
		db := mustOpenDB(t)
		srcDir, staging := t.TempDir(), t.TempDir()
		empty := migScan(srcDir, "fresh-tgt", "ext4", "")
		run, _, wantFiles, m := newUncertainRun(t, db, srcDir, staging, empty)
		_ = wantFiles
		adj, err := m.Adjudicate(ctx, run.Migration.UID)
		if err != nil {
			t.Fatalf("adjudicate: %v", err)
		}
		if adj.Migration.Outcome != string(MigrationOutcomeFailed) ||
			adj.Migration.FailReason != ReasonMigrationSwitchNotLanded {
			t.Fatalf("adjudication = %s/%s, want FAILED/%s",
				adj.Migration.Outcome, adj.Migration.FailReason, ReasonMigrationSwitchNotLanded)
		}
	})
}

// 终态与活跃执行者不接恢复判定(MIGRATION_NOT_ADJUDICABLE;终态不复活,
// 活跃 runner 的空间闸阻止其与恢复判定并发)。
func TestAdjudicateRefusesTerminalAndRunning(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	srcDir, staging := t.TempDir(), t.TempDir()
	space, _, _ := seedMigratableSpace(t, db, srcDir)
	scans := []*CommittedScan{
		migScan(srcDir, "", "", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:32"),
	}
	m, _ := newTestMigrator(t, db, scans, &fakeQuiescenceProbe{proven: true}, &treeCopyEngine{},
		&fakeSwapEffect{targetMM: "8:32"}, srcDir)
	done, err := m.Migrate(ctx, space.UID, migReq(staging))
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := m.Adjudicate(ctx, done.Migration.UID); !errs.Is(err, CodeMigrationNotAdjudicable) {
		t.Fatalf("terminal row: err = %v, want MIGRATION_NOT_ADJUDICABLE", err)
	}
	open, err := createMigrationRow(ctx, db, SpaceMigration{
		SpaceUID: space.UID, TargetDeviceRef: migTargetRef, TargetMajorMinor: "8:32",
		TargetFSType: "ext4", TargetStagingMount: staging,
	})
	if err != nil {
		t.Fatalf("seed running row: %v", err)
	}
	releaseAttempt := m.attempts.acquire(space.UID)
	if releaseAttempt == nil {
		t.Fatal("test could not hold active migration attempt")
	}
	_, err = m.Adjudicate(ctx, open.UID)
	releaseAttempt()
	if !errs.Is(err, CodeMigrationNotAdjudicable) || !hasDetailsReason(err, ReasonMigrationRunClaimed) {
		t.Fatalf("active running row: err = %v, want MIGRATION_NOT_ADJUDICABLE with %s", err, ReasonMigrationRunClaimed)
	}
	if _, err := m.Adjudicate(ctx, "smig-nonexistent0000000000"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing row: err = %v, want NOT_FOUND", err)
	}
}

// 串行闸(naslo-lgec;naslo-jl8k 并入源键):目标/源设备键被在飞
// create/迁移持有(共享装配闸)时,Migrate 与 create 链同一 busy 语义
// typed 拒绝——占用点在源定位之后(被拒者多付一次观察)、零效应、零
// 台账行;链出口释放后串行重放不被误伤(照 create_gate.go 的语义)。
// 并发 create+Migrate 同盘双格式化的 dvd6 缺陷族在迁移面收口。
func TestMigrateRefusesWhileSerialGateHoldsTarget(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	srcDir, staging := t.TempDir(), t.TempDir()
	space, _, _ := seedMigratableSpace(t, db, srcDir)
	gate := NewCreateSerialGate()
	scans := []*CommittedScan{migScan(srcDir, "", "", "8:16")}
	format := &fakeFormatEffect{receipt: FormatReceipt{DeviceRef: migTargetRef, FSType: "ext4", FSUUID: "fresh-tgt"}}
	engine := &treeCopyEngine{}
	swap := &fakeSwapEffect{targetMM: "8:32"}
	m, _ := newTestMigrator(t, db, scans, &fakeQuiescenceProbe{proven: true}, engine, swap, srcDir, gate)
	// 换入本测试的格式化替身(与 TestFailClosedProbeKeepsSource 换探针同
	// 款做法):效应调用次数是闸语义的观测缝。
	m.format = format

	// 共享闸持有目标键:后到者 typed 拒绝(OPERATION_IN_PROGRESS),
	// 零效应、零台账——占用点在源定位之后,被拒者付一次观察(naslo-jl8k
	// 起键集 = {目标∪源},销毁链 (2.5) 同款)。
	release, err := gate.Acquire([]string{"8:32"})
	if err != nil {
		t.Fatalf("acquire target key on the shared gate: %v", err)
	}
	if _, err := m.Migrate(ctx, space.UID, migReq(staging)); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("err = %v, want OPERATION_IN_PROGRESS (busy 语义与 create 链一致)", err)
	}
	rows, _ := ListMigrationsBySpace(ctx, db, space.UID)
	if len(rows) != 0 {
		t.Fatalf("rows = %d, want zero (闸拒绝零台账行)", len(rows))
	}
	if len(format.calls) != 0 {
		t.Fatalf("format calls = %d, want zero (闸拒绝零效应)", len(format.calls))
	}
	// 链出口释放:前一持有结束后的串行重放进闸不被误伤,照常走完整链
	// (单笔扫描替身下,链在格式化后的重观察腿按结果不明拒绝——格式化
	// 效应确实只发生了一次,这次拒绝不是闸给的)。
	release()
	_, err = m.Migrate(ctx, space.UID, migReq(staging))
	if errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("err = %v, want the released gate to admit the serial replay", err)
	}
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("replay err = %v, want the chain past the gate (OBSERVATION_STALE on the single-scan stub)", err)
	}
	if len(format.calls) != 1 {
		t.Fatalf("format calls = %d, want exactly one (replay ran the chain, not a second gate refusal)", len(format.calls))
	}
}

// 构造闸:端口缺一即拒(纪律 7;写入窗口探针缺席不是可选装饰)。
func TestNewSpaceMigratorFailsClosed(t *testing.T) {
	db := mustOpenDB(t)
	scans := &fakeScanSource{}
	refs := &fakeRefResolver{keys: map[string]string{}}
	foreign := testForeignSource{}
	stale := &fakeInvalidator{}
	format := &fakeFormatEffect{}
	engine := &treeCopyEngine{}
	probe := &fakeQuiescenceProbe{}
	swap := &fakeSwapEffect{}
	opts, _ := settleOpts(testFstab)
	negatives := []struct {
		name string
		new  func() (*SpaceMigrator, error)
	}{
		{"nil db", func() (*SpaceMigrator, error) {
			return NewSpaceMigrator(nil, scans, refs, foreign, stale, format, engine, probe, swap, opts)
		}},
		{"nil scans", func() (*SpaceMigrator, error) {
			return NewSpaceMigrator(db, nil, refs, foreign, stale, format, engine, probe, swap, opts)
		}},
		{"nil refs", func() (*SpaceMigrator, error) {
			return NewSpaceMigrator(db, scans, nil, foreign, stale, format, engine, probe, swap, opts)
		}},
		{"nil foreign", func() (*SpaceMigrator, error) {
			return NewSpaceMigrator(db, scans, refs, nil, stale, format, engine, probe, swap, opts)
		}},
		{"nil scan invalidator", func() (*SpaceMigrator, error) {
			return NewSpaceMigrator(db, scans, refs, foreign, nil, format, engine, probe, swap, opts)
		}},
		{"nil format", func() (*SpaceMigrator, error) {
			return NewSpaceMigrator(db, scans, refs, foreign, stale, nil, engine, probe, swap, opts)
		}},
		{"nil copy engine", func() (*SpaceMigrator, error) {
			return NewSpaceMigrator(db, scans, refs, foreign, stale, format, nil, probe, swap, opts)
		}},
		{"nil write-window probe", func() (*SpaceMigrator, error) {
			return NewSpaceMigrator(db, scans, refs, foreign, stale, format, engine, nil, swap, opts)
		}},
		{"nil swap", func() (*SpaceMigrator, error) {
			return NewSpaceMigrator(db, scans, refs, foreign, stale, format, engine, probe, nil, opts)
		}},
		{"mount opts without caller", func() (*SpaceMigrator, error) {
			bad := opts
			bad.Caller = nil
			return NewSpaceMigrator(db, scans, refs, foreign, stale, format, engine, probe, swap, bad)
		}},
		{"nil serial gate", func() (*SpaceMigrator, error) {
			return NewSpaceMigrator(db, scans, refs, foreign, stale, format, engine, probe, swap, opts, nil)
		}},
	}
	for _, c := range negatives {
		if _, err := c.new(); !errs.Is(err, errs.CodeInternal) && !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want a typed construction refusal", c.name, err)
		}
	}
}

// RebindSpace 单元:External 空间 typed 拒绝;Managed 换绑不动产品身份。
func TestRebindSpaceDirect(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := mustCreateSpace(t, db, "tank")
	if _, _, err := RebindSpace(ctx, db, space.UID, space.EntityVersion,
		BindingSpec{Provider: ProviderSingleDisk, FsUUID: "x"}); !errs.Is(err, CodeSpaceNotManaged) {
		t.Fatalf("external rebind: err = %v, want SPACE_NOT_MANAGED", err)
	}
	binding, err := AdoptSpace(ctx, db, space.UID, space.EntityVersion,
		BindingSpec{Provider: ProviderSingleDisk, FsUUID: "old-fs", WWN: "W-16", Path: "/mnt/tank"})
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	cur, _ := GetSpace(ctx, db, space.UID)
	rebound, after, err := RebindSpace(ctx, db, space.UID, cur.EntityVersion,
		BindingSpec{Provider: ProviderSingleDisk, FsUUID: "new-fs", WWN: "W-32", Path: "/mnt/tank"})
	if err != nil {
		t.Fatalf("rebind: %v", err)
	}
	if rebound.UID != binding.UID || rebound.FsUUID != "new-fs" || rebound.WWN != "W-32" {
		t.Fatalf("rebound = %+v, want same row new identity", rebound)
	}
	if after.UID != space.UID || after.Management != ManagementManaged || after.EntityVersion != cur.EntityVersion+1 {
		t.Fatalf("space after = %+v, want same product id, version advanced", after)
	}
}

// 编译期钉:迁移面消费的端口形状(装配层实现这些口)。
var (
	_ WriteWindowProbe = (*fakeQuiescenceProbe)(nil)
	_ CopyEngine       = (*treeCopyEngine)(nil)
	_ MountSwapEffect  = (*fakeSwapEffect)(nil)
	_ WriteWindowProbe = failClosedWriteWindowProbe{}
)
