package storage

// 迁移链效应后重观察缝钉测(naslo-m59d):phasePrepare 的格式化效应与
// 单盘/冗余链的 mkfs 是同一破坏性动作族,「写后必观察」同规——效应落盘
// 先经 ScanInvalidator 宣告既有观察全部退休,再取新鲜观察;水位线是域级
// 兜底钉:观察面不诚实(配额内合并效应进行中扫描、复读效应前台账)时,
// 效应前 COMPLETE 不得冒充效应后世界的确认。

import (
	"context"
	"io/fs"
	"os"
	"testing"
	"time"

	"naslo/internal/errs"
)

// TestMigratePostFormatMustPostdateWaterline:域级兜底——phasePrepare 效应
// 后拿到的观察若采集不晚于退休水位线,typed OBSERVATION_STALE、尝试行
// UNCERTAIN(MIGRATION_PREPARE_UNCONFIRMED),即使该观察已"确认"了收据
// 身份(「复用效应前观察」确认新 fs 的路径全部堵死,确认谓词不再有
// 陈旧世界可借)。
func TestMigratePostFormatMustPostdateWaterline(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	srcDir, staging := t.TempDir(), t.TempDir()
	wantFiles := seedSourceFiles(t, srcDir)
	space, _, _ := seedMigratableSpace(t, db, srcDir)

	// 效应前观察(目标空白)与"效应后"观察(目标已带收据签名):后者
	// 的采集时刻不晚于水位线——观察面把效应进行中采集的扫描当新鲜端出
	// (不诚实观察面的最小替身形状,与冗余链水位线钉测同形)。
	pre := migScan(srcDir, "", "", "8:16")
	after := migScan(srcDir, "fresh-tgt", "ext4", "8:16")
	collected := time.Now()
	pre.CollectedAt = collected.Add(-time.Minute)
	after.CollectedAt = collected // 效应"进行中"采集的观察:早于水位线
	format := &fakeFormatEffect{receipt: FormatReceipt{DeviceRef: migTargetRef, FSType: "ext4", FSUUID: "fresh-tgt"}}
	engine := &treeCopyEngine{}
	swap := &fakeSwapEffect{targetMM: "8:32"}
	stale := &fakeInvalidator{watermark: collected.Add(time.Minute)} // 退休水位线晚于效应后观察的采集时刻
	m, err := NewSpaceMigrator(db,
		&fakeScanSource{scans: []*CommittedScan{pre, after}},
		&fakeRefResolver{keys: map[string]string{testDeviceRef: "8:16", migTargetRef: "8:32"}},
		testForeignSource{},
		stale,
		format, engine, &fakeQuiescenceProbe{}, swap,
		MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader: fakeMountReader{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
				"23 1 8:32 / " + srcDir + " rw - ext4 /dev/sdc1 rw\n"},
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
			Caller:     &recordingCaller{},
			Stale:      &fakeInvalidator{},
		})
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}

	run, err := m.Migrate(ctx, space.UID, migReq(staging))
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE (a pre-waterline observation cannot confirm the post-effect world)", err)
	}
	if !hasDetailsReason(err, ReasonMigrationPrepareUnconfirmed) {
		t.Fatalf("err details missing reason %s: %v", ReasonMigrationPrepareUnconfirmed, err)
	}
	row := run.Migration
	if row.Outcome != string(MigrationOutcomeUncertain) || row.TargetFsUUID != "fresh-tgt" {
		t.Fatalf("row = %s target=%s, want UNCERTAIN with the receipt uuid recorded for adjudication",
			row.Outcome, row.TargetFsUUID)
	}
	// 缝必须真的被宣告过:效应后先退休既有观察,再取新鲜观察。
	if stale.calls == 0 {
		t.Fatal("ScanInvalidator.ForceRefresh was never called after the format effect: the seam is plumbed but unused (naslo-m59d)")
	}
	if len(format.calls) != 1 {
		t.Fatalf("format calls = %d, want exactly one (the refusal never retries the effect)", len(format.calls))
	}
	assertSourceIntact(t, db, srcDir, wantFiles, swap, space.UID)
}
