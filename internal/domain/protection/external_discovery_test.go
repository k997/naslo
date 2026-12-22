package protection

// external_discovery_test.go — 发现/导入判定的域级钉测(naslo-dpt.9):
// 未接线 typed 禁用、接线纪律、判定表逐 reason 词、纯脚本只登记不执行
// (导入零 operation + 手动日程永不自排)、通道失败诚实降级。

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

func equalStrings(a, b []string) bool { return reflect.DeepEqual(a, b) }

// fakeDiscoverySource 是通道替身:预置行与状态,计数扫描次数。
type fakeDiscoverySource struct {
	channel string
	lines   []DiscoveredLine
	status  DiscoveryStatus
	err     error
	scans   int
}

func (f *fakeDiscoverySource) Channel() string { return f.channel }

func (f *fakeDiscoverySource) Scan(_ context.Context) ([]DiscoveredLine, DiscoveryStatus, error) {
	f.scans++
	if f.err != nil {
		return nil, DiscoveryStatus{Channel: f.channel}, f.err
	}
	return f.lines, f.status, nil
}

func newDiscoveryFixture(t *testing.T, sources []DiscoverySource) (*Service, *sqlite.DB) {
	t.Helper()
	db := testutil.OpenControlClone(t)
	eng := newFakeEngine()
	svc, err := NewService(db, eng, Config{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if sources != nil {
		if err := svc.EnableExternalDiscovery(sources); err != nil {
			t.Fatalf("EnableExternalDiscovery: %v", err)
		}
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return svc, db
}

func scriptLines(lines ...string) []DiscoveredLine {
	out := make([]DiscoveredLine, 0, len(lines))
	for _, l := range lines {
		out = append(out, DiscoveredLine{Origin: "/usr/local/sbin/backup-job", Line: l})
	}
	return out
}

func okStatus(channel string) DiscoveryStatus {
	return DiscoveryStatus{Channel: channel, OK: true, Reason: DiscoveryStatusAvailable}
}

func TestExternalDiscoveryUnwiredIsTypedDisabled(t *testing.T) {
	svc, _ := newDiscoveryFixture(t, nil)
	_, _, err := svc.ScanExternalBackups(t.Context())
	requireExternalCode(t, err, CodeExternalUnsupported, ReasonDiscoveryNotWired)
	_, err = svc.ImportDiscoveredBackup(t.Context(), "xbk-anything", "name")
	requireExternalCode(t, err, CodeExternalUnsupported, ReasonDiscoveryNotWired)
}

func TestExternalDiscoveryWiringDisciplines(t *testing.T) {
	db := testutil.OpenControlClone(t)
	defer db.Close()
	eng := newFakeEngine()
	svc, err := NewService(db, eng, Config{})
	if err != nil {
		t.Fatal(err)
	}
	// 空/nil 通道集是接线 bug,不是诚实缺席(缺席 = 不接线)。
	if err := svc.EnableExternalDiscovery(nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil wiring = %v, want typed internal", err)
	}
	if err := svc.EnableExternalDiscovery([]DiscoverySource{}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("empty wiring = %v, want typed internal", err)
	}
	// nil 通道成员是接线 bug。
	if err := svc.EnableExternalDiscovery([]DiscoverySource{nil}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil channel = %v, want typed internal", err)
	}
	// 重复通道词是接线 bug。
	dup := &fakeDiscoverySource{channel: DiscoveryChannelScriptPaths, status: okStatus(DiscoveryChannelScriptPaths)}
	if err := svc.EnableExternalDiscovery([]DiscoverySource{dup, dup}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("duplicate channel = %v, want typed internal", err)
	}
	// 必须先于 RegisterKinds。
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	src := &fakeDiscoverySource{channel: DiscoveryChannelScriptPaths, status: okStatus(DiscoveryChannelScriptPaths)}
	err = svc.EnableExternalDiscovery([]DiscoverySource{src})
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), "must precede RegisterKinds") {
		t.Fatalf("late wiring = %v, want must-precede refusal", err)
	}
}

func TestScanExternalBackupsJudgmentTable(t *testing.T) {
	src := &fakeDiscoverySource{
		channel: DiscoveryChannelScriptPaths,
		status:  okStatus(DiscoveryChannelScriptPaths),
		lines: scriptLines(
			"rsync -a /srv/data /backup/data",        // 镜像语义:只登记
			"rsync -a /srv/data",                     // 不可解析:纯登记
			"restic -r /srv/restic-repo backup /etc", // 可导入
			"RESTIC_PASSWORD_FILE=/etc/pw /usr/bin/restic -r /srv/restic backup /home", // 可导入
			"restic backup /data",                  // repo 词缺席
			"restic snapshots -r /srv/restic-repo", // 非 backup 任务
			"rclone sync /a remote:b",              // 未钉:只登记
		),
	}
	svc, _ := newDiscoveryFixture(t, []DiscoverySource{src})
	rows, statuses, err := svc.ScanExternalBackups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 7 {
		t.Fatalf("rows = %d (%v), want 7", len(rows), rows)
	}
	byLine := map[string]ExternalBackupDiscovery{}
	for _, r := range rows {
		byLine[r.Line] = r
	}
	want := []struct {
		line    string
		engine  string
		state   string
		verdict string
	}{
		{"rsync -a /srv/data /backup/data", "rsync", DiscoveryStateParsed, ReasonDiscoveryMirrorOnly},
		{"rsync -a /srv/data", "rsync", DiscoveryStateOpaque, ReasonDiscoveryNotUnderstood},
		{"restic -r /srv/restic-repo backup /etc", "restic", DiscoveryStateParsed, ReasonDiscoveryImportable},
		{"RESTIC_PASSWORD_FILE=/etc/pw /usr/bin/restic -r /srv/restic backup /home", "restic", DiscoveryStateParsed, ReasonDiscoveryImportable},
		{"restic backup /data", "restic", DiscoveryStateParsed, ReasonDiscoveryRepoFormAbsent},
		{"restic snapshots -r /srv/restic-repo", "restic", DiscoveryStateParsed, ReasonDiscoveryNotABackupTask},
		{"rclone sync /a remote:b", "rclone", DiscoveryStateOpaque, ReasonDiscoveryRcloneUnpinned},
	}
	for _, w := range want {
		row, ok := byLine[w.line]
		if !ok {
			t.Fatalf("line %q missing from the presentation", w.line)
		}
		if row.Engine != w.engine || row.State != w.state || row.ImportVerdict != w.verdict {
			t.Fatalf("row line=%q: engine=%q state=%q verdict=%q, want %+v",
				w.line, row.Engine, row.State, row.ImportVerdict, w)
		}
		if w.verdict == ReasonDiscoveryImportable != row.Importable {
			t.Fatalf("row line=%q importable=%v disagrees with verdict %q", w.line, row.Importable, w.verdict)
		}
		if row.ObservedAt.IsZero() {
			t.Fatalf("row line=%q carries no observation time", w.line)
		}
		if row.Origin != "/usr/local/sbin/backup-job" || row.Channel != DiscoveryChannelScriptPaths {
			t.Fatalf("row line=%q origin/channel = %q/%q", w.line, row.Origin, row.Channel)
		}
	}
	// 导入行形状:restic 仓词与单源逐字保留。
	if rows := byLine["restic -r /srv/restic-repo backup /etc"]; rows.Target != "/srv/restic-repo" || !equalStrings(rows.Sources, []string{"/etc"}) {
		t.Fatalf("importable row shape = %v/%v", rows.Target, rows.Sources)
	}
	// 通道盘点计数:7 行全部投影,零未识别(替身里没有无关命令)。
	if len(statuses) != 1 || statuses[0].LinesSeen != 7 || statuses[0].RowsEmitted != 7 || statuses[0].Unrecognized != 0 {
		t.Fatalf("statuses = %+v", statuses)
	}
	// 重扫 UID 稳定(现场不变 = 同一寻址)。
	rows2, _, err := svc.ScanExternalBackups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		if rows[i].UID != rows2[i].UID || !strings.HasPrefix(rows[i].UID, "xbk-") {
			t.Fatalf("uid drifted between scans: %q vs %q", rows[i].UID, rows2[i].UID)
		}
	}
}

func TestScanExternalBackupsCrontabFlavorAndOpaqueRegistration(t *testing.T) {
	src := &fakeDiscoverySource{
		channel: DiscoveryChannelCrontab,
		status:  okStatus(DiscoveryChannelCrontab),
		lines: []DiscoveredLine{
			{Origin: "/etc/cron.d/naslo-fixture", UserColumn: true,
				Line: "30 3 * * * root restic -r /srv/restic-repo backup /etc"},
			{Origin: "/etc/cron.d/broken", UserColumn: true,
				Line: "0 2 * * *; rm -rf / rsync -a /a /b"},
		},
	}
	svc, _ := newDiscoveryFixture(t, []DiscoverySource{src})
	rows, _, err := svc.ScanExternalBackups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2 (不可解析行也登记外部信息)", len(rows))
	}
	byLine := map[string]ExternalBackupDiscovery{}
	for _, r := range rows {
		byLine[r.Line] = r
	}
	good, bad := byLine["30 3 * * * root restic -r /srv/restic-repo backup /etc"], byLine["0 2 * * *; rm -rf / rsync -a /a /b"]
	if good.UID == "" || bad.UID == "" {
		t.Fatalf("rows = %+v", rows)
	}
	if good.ScheduleWord != "30 3 * * *" || good.Engine != "restic" || !good.Importable {
		t.Fatalf("good row = %+v", good)
	}
	if !equalStrings(good.Sources, []string{"/etc"}) || good.Target != "/srv/restic-repo" {
		t.Fatalf("good row shape = %v/%v", good.Sources, good.Target)
	}
	// 拆不开的整行:原样登记,State OPAQUE,零执行语义。
	if bad.Line != "0 2 * * *; rm -rf / rsync -a /a /b" || bad.State != DiscoveryStateOpaque ||
		bad.Engine != "" || bad.Importable || bad.ImportVerdict != ReasonDiscoveryNotUnderstood {
		t.Fatalf("opaque registration = %+v", bad)
	}
}

func TestScanExternalBackupsUnrecognizedLinesAreCountedNotProjected(t *testing.T) {
	src := &fakeDiscoverySource{
		channel: DiscoveryChannelSystemdTimer,
		status:  okStatus(DiscoveryChannelSystemdTimer),
		lines: []DiscoveredLine{
			{Origin: "/usr/lib/systemd/system/paccache.service", Line: "/usr/bin/paccache -r $PACCACHE_ARGS"},
			{Origin: "/usr/lib/systemd/system/paccache.service", Line: "/usr/bin/paccache -r $PACCACHE_ARGS"},
		},
	}
	svc, _ := newDiscoveryFixture(t, []DiscoverySource{src})
	rows, statuses, err := svc.ScanExternalBackups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows = %v, want none (无关命令不投影)", rows)
	}
	if statuses[0].LinesSeen != 2 || statuses[0].Unrecognized != 2 || statuses[0].RowsEmitted != 0 {
		t.Fatalf("status = %+v, want the skips counted honestly", statuses[0])
	}
}

func TestScanExternalBackupsChannelFailureDegradesOnlyThatChannel(t *testing.T) {
	broken := &fakeDiscoverySource{channel: DiscoveryChannelRcloneConfig, err: errors.New("probe exploded")}
	good := &fakeDiscoverySource{
		channel: DiscoveryChannelScriptPaths,
		status:  okStatus(DiscoveryChannelScriptPaths),
		lines:   scriptLines("restic -r /srv/restic-repo backup /etc"),
	}
	svc, _ := newDiscoveryFixture(t, []DiscoverySource{broken, good})
	rows, statuses, err := svc.ScanExternalBackups(t.Context())
	if err != nil {
		t.Fatalf("one broken channel must not fail the inventory: %v", err)
	}
	if len(rows) != 1 || !rows[0].Importable {
		t.Fatalf("rows = %v", rows)
	}
	if len(statuses) != 2 {
		t.Fatalf("statuses = %+v", statuses)
	}
	byChannel := map[string]DiscoveryChannelStatus{}
	for _, st := range statuses {
		byChannel[st.Channel] = st
	}
	if byChannel[DiscoveryChannelRcloneConfig].Available ||
		byChannel[DiscoveryChannelRcloneConfig].Reason != DiscoveryStatusScanFailed {
		t.Fatalf("broken channel status = %+v", byChannel[DiscoveryChannelRcloneConfig])
	}
	if !byChannel[DiscoveryChannelScriptPaths].Available || byChannel[DiscoveryChannelScriptPaths].RowsEmitted != 1 {
		t.Fatalf("healthy channel status = %+v", byChannel[DiscoveryChannelScriptPaths])
	}
}

func TestImportDiscoveredBackupRefusalsAreTypedWithTheVerdictReason(t *testing.T) {
	src := &fakeDiscoverySource{
		channel: DiscoveryChannelScriptPaths,
		status:  okStatus(DiscoveryChannelScriptPaths),
		lines: scriptLines(
			"rsync -a /srv/data /backup/data",
			"rclone sync /a remote:b",
			"restic backup /data",
			"restic snapshots -r /repo",
			"garbage line that names no tool",
		),
	}
	svc, _ := newDiscoveryFixture(t, []DiscoverySource{src})
	rows, _, err := svc.ScanExternalBackups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byLine := map[string]ExternalBackupDiscovery{}
	for _, r := range rows {
		byLine[r.Line] = r
	}
	cases := []struct {
		line, reason string
	}{
		{"rsync -a /srv/data /backup/data", ReasonDiscoveryMirrorOnly},
		{"rclone sync /a remote:b", ReasonDiscoveryRcloneUnpinned},
		{"restic backup /data", ReasonDiscoveryRepoFormAbsent},
		{"restic snapshots -r /repo", ReasonDiscoveryNotABackupTask},
	}
	for _, tc := range cases {
		row := byLine[tc.line]
		_, err := svc.ImportDiscoveredBackup(t.Context(), row.UID, "imported")
		requireExternalCode(t, err, CodeExternalUnsupported, tc.reason)
	}
	// 未知/漂移寻址是 typed NOT_FOUND(现场重推导,不猜)。
	_, err = svc.ImportDiscoveredBackup(t.Context(), "xbk-gone", "imported")
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("stale uid = %v, want NOT_FOUND", err)
	}
}

func TestImportDiscoveredBackupCreatesManualTaskWithoutAnyExecution(t *testing.T) {
	src := &fakeDiscoverySource{
		channel: DiscoveryChannelCrontab,
		status:  okStatus(DiscoveryChannelCrontab),
		lines: []DiscoveredLine{
			{Origin: "/etc/cron.d/naslo-fixture", UserColumn: true,
				Line: "30 3 * * * root restic -r /srv/restic-repo backup /etc"},
		},
	}
	svc, db := newDiscoveryFixture(t, []DiscoverySource{src})
	rows, _, err := svc.ScanExternalBackups(t.Context())
	if err != nil || len(rows) != 1 {
		t.Fatalf("scan = %v/%d rows", err, len(rows))
	}
	row := rows[0]

	task, err := svc.ImportDiscoveredBackup(t.Context(), row.UID, "adopted nightly")
	if err != nil {
		t.Fatal(err)
	}
	// 写后必观察:GetTask 读回落库行。
	stored, err := GetTask(t.Context(), db, task.UID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Source != "/etc" || stored.Target != "/srv/restic-repo" {
		t.Fatalf("imported task = %s → %s", stored.Source, stored.Target)
	}
	// 导入裁决:日程恒手动(crontab 是宿主本地时间,内部词汇是 UTC
	// 墙钟——静默换算是时区谎),保留恒关闭。发现行原文里的 "30 3 * * *"
	// 永不自动变成 NAS 的自排日程。
	if !stored.Schedule.Manual() {
		t.Fatalf("imported task schedule = %+v, want manual-only", stored.Schedule)
	}
	if _, due := stored.Schedule.LatestDueSlot(time.Now()); due {
		t.Fatalf("manual schedule must never self-schedule")
	}
	if stored.Retention.KeepLast != 0 || stored.Retention.Enabled() {
		t.Fatalf("imported task retention = %+v, want disabled", stored.Retention)
	}
	// 不取得脚本执行授权:扫描+导入零 operation 产生,用户脚本零触碰。
	var ops int
	err = db.Read(t.Context(), func(q sqlite.Querier) error {
		return q.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM operations`).Scan(&ops)
	})
	if err != nil {
		t.Fatal(err)
	}
	if ops != 0 {
		t.Fatalf("import produced %d operations; the discovery face never executes", ops)
	}
}

func TestImportedScheduleWordStaysExternalInfo(t *testing.T) {
	// 发现行的调度词是外部信息:导入后行里保留原词,任务里没有它。
	src := &fakeDiscoverySource{
		channel: DiscoveryChannelCrontab,
		status:  okStatus(DiscoveryChannelCrontab),
		lines: []DiscoveredLine{
			{Origin: "/etc/cron.d/naslo-fixture", UserColumn: true,
				Line: "30 3 * * * root restic -r /srv/restic-repo backup /etc"},
		},
	}
	svc, _ := newDiscoveryFixture(t, []DiscoverySource{src})
	rows, _, _ := svc.ScanExternalBackups(t.Context())
	if rows[0].ScheduleWord != "30 3 * * *" {
		t.Fatalf("schedule word = %q, want the raw external word", rows[0].ScheduleWord)
	}
	b, err := ParseSchedule([]byte(importedScheduleJSON))
	if err != nil || !b.Manual() {
		t.Fatalf("imported schedule vocabulary = %v/%v", b, err)
	}
}
