package storage

// 挂载持久化验收(naslo-te0):v009 台账生命周期(意图先行、终态
// CAS)+ 落盘前置观察(四拒码、目标一致性、fstab 可观察、盲挂词表)
// + fstab 命令面接线(fstab.add/remove 携带 expectedHash 乐观并发前置)。
// 核心验收:任何拒绝(探针/观察/命令)→ 零写:fstab 不被触碰、台账
// 保持 PENDING。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/sqlite"
)

// 测试用挂载表:8:16 已挂在 /mnt/tank(ext4)。
const testMountTable = "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
	"23 1 8:16 / /mnt/tank rw - ext4 /dev/sdb1 rw\n"

const testFstab = "# managed by user\n/dev/sdz9 /srv/other xfs defaults 0 0\n"

// fakeMountReader 是挂载表测试替身。
type fakeMountReader struct{ content string }

func (f fakeMountReader) ReadMountTable(context.Context) (string, error) { return f.content, nil }

// fakeBlock 是块设备 FileInfo(st_rdev = major:minor,与挂载表设备
// 字段同一编码)。
func fakeBlock(name string, major, minor int) os.FileInfo {
	return fakeFileInfo{name: name, mode: fs.ModeDevice | 0o660,
		sys: &syscall.Stat_t{Rdev: uint64(major)<<8 | uint64(minor)}}
}

func fakeDirInfo(name string) os.FileInfo { return fakeFileInfo{name: name, mode: fs.ModeDir | 0o755} }

// fakeFstabReader 是 fstab 读取缝替身。
func fakeFstabReader(content string) func(string) ([]byte, error) {
	return func(string) ([]byte, error) { return []byte(content), nil }
}

// recordingCaller 是 helper 命令面的记录替身(验收"拒绝即不写"时
// 断言零调用)。
type recordingCaller struct {
	actions  []string
	payload  json.RawMessage
	payloads []json.RawMessage
	result   string
	err      error
}

func (c *recordingCaller) Call(_ context.Context, action string, payload any) (json.RawMessage, error) {
	c.actions = append(c.actions, action)
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	c.payload = raw
	c.payloads = append(c.payloads, raw)
	if c.err != nil {
		return nil, c.err
	}
	result := c.result
	if action == helper.ActionMountpointEnsure {
		// ensure 收据按动作合成(与生产 helper 同形:收据携带锚定读回的
		// 事实——目标/属主/位形;域面核对收据指向记录的挂载点)。c.result
		// 是 fstab 形状的对端词,不覆盖 ensure 形状。
		var p helper.MountpointPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		ensured, err := json.Marshal(helper.MountpointResult{
			Target: p.Target, UID: p.UID, GID: p.GID, Mode: 0o755, Created: true})
		if err != nil {
			return nil, err
		}
		result = string(ensured)
	} else if result == "" {
		result = `{"path":"/etc/fstab","backupPath":"/etc/fstab.naslo-test.bak","changed":true}`
	}
	return json.RawMessage(result), nil
}

// testMountpointOwnerUID/GID 是测试装配的服务用户属主(naslo-bt4m 生产
// 形状的测试同形:装配从运行身份注入数字 id;ensure 的收据由
// recordingCaller 按 payload 合成,属主事实在 helper 包内独立钉)。
var (
	testMountpointOwnerUID = os.Getuid()
	testMountpointOwnerGID = os.Getgid()
)

// settleOpts 组装一套全缝注入的结算参数。
func settleOpts(fstab string) (MountApplyOptions, *recordingCaller) {
	caller := &recordingCaller{}
	opts := MountApplyOptions{
		FSTabPath: "/etc/fstab",
		LstatDevice: func(p string) (os.FileInfo, error) {
			if p == "/dev/sdb1" {
				return fakeBlock("sdb1", 8, 16), nil
			}
			return nil, fs.ErrNotExist
		},
		StatTarget: func(p string) (os.FileInfo, error) {
			if p == "/mnt/tank" {
				return fakeDirInfo("tank"), nil
			}
			return nil, fs.ErrNotExist
		},
		ReadFstab: fakeFstabReader(fstab),
		Caller:    caller,
		Stale:     &fakeInvalidator{},
	}
	return opts, caller
}

func mustRecord(t *testing.T, db ControlDB, device, mountPoint, fsType, options string) MountRecord {
	t.Helper()
	rec, err := RecordMount(context.Background(), db, RecordMountSpec{
		SpaceID: "spc-test", Device: device, MountPoint: mountPoint, FSType: fsType, Options: options,
	})
	if err != nil {
		t.Fatalf("record mount %s -> %s: %v", device, mountPoint, err)
	}
	return rec
}

func TestRecordMountValidation(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	negative := []struct {
		name string
		spec RecordMountSpec
	}{
		{"blank space", RecordMountSpec{Device: "/dev/sdb1", MountPoint: "/mnt/tank", FSType: "ext4"}},
		{"relative device", RecordMountSpec{SpaceID: "s", Device: "dev/sdb1", MountPoint: "/mnt/tank", FSType: "ext4"}},
		{"whitespace device", RecordMountSpec{SpaceID: "s", Device: "/dev/sd b1", MountPoint: "/mnt/tank", FSType: "ext4"}},
		{"relative mountpoint", RecordMountSpec{SpaceID: "s", Device: "/dev/sdb1", MountPoint: "mnt/tank", FSType: "ext4"}},
		{"blank fsType", RecordMountSpec{SpaceID: "s", Device: "/dev/sdb1", MountPoint: "/mnt/tank"}},
		{"option outside vocabulary", RecordMountSpec{SpaceID: "s", Device: "/dev/sdb1", MountPoint: "/mnt/tank", FSType: "ext4", Options: "credentials=/root/.smb"}},
	}

	// naslo-fe1p:产品创建面挂载根钉扎的边界(fail-closed)。共享形态词形
	// normalizeMountPath 不变——migration 暂挂点与既有绑定路径照旧合法。
	t.Run("normalizeSpaceMountPath pins the root", func(t *testing.T) {
		root := "/srv/spaces"
		cases := []struct {
			name    string
			path    string
			wantErr bool
			want    string
		}{
			{"direct child", "/srv/spaces/media", false, "/srv/spaces/media"},
			{"nested child", "/srv/spaces/a/b", false, "/srv/spaces/a/b"},
			{"trailing slash cleans", "/srv/spaces/media/", false, "/srv/spaces/media"},
			{"dot segment cleans inside", "/srv/spaces/./media", false, "/srv/spaces/media"},
			{"root itself", "/srv/spaces", true, ""},
			{"root with slash", "/srv/spaces/", true, ""},
			{"prefix sibling", "/srv/spaces2/x", true, ""},
			{"dot-dot escape", "/srv/spaces/../etc", true, ""},
			{"outside", "/mnt/tank", true, ""},
			{"relative", "srv/spaces/x", true, ""},
			{"empty", "", true, ""},
		}
		for _, c := range cases {
			got, err := normalizeSpaceMountPath(c.path, root)
			if c.wantErr {
				if !errs.Is(err, errs.CodeSchemaInvalid) {
					t.Fatalf("%s: err = %v, want SCHEMA_INVALID", c.name, err)
				}
				continue
			}
			if err != nil || got != c.want {
				t.Fatalf("%s: got %q err=%v, want %q", c.name, got, err, c.want)
			}
		}
	})
	t.Run("spacesMountRoot resolves default and explicit", func(t *testing.T) {
		if got, err := spacesMountRoot(MountApplyOptions{}); err != nil || got != DefaultSpacesMountRoot {
			t.Fatalf("empty option root = %q err=%v, want product default %q", got, err, DefaultSpacesMountRoot)
		}
		if got, err := spacesMountRoot(MountApplyOptions{SpacesMountRoot: "/tmp/spaces-test/"}); err != nil || got != "/tmp/spaces-test" {
			t.Fatalf("explicit root = %q err=%v, want cleaned /tmp/spaces-test", got, err)
		}
		if _, err := spacesMountRoot(MountApplyOptions{SpacesMountRoot: "relative/root"}); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("relative root err = %v, want SCHEMA_INVALID", err)
		}
	})

	for _, c := range negative {
		if _, err := RecordMount(ctx, db, c.spec); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want SCHEMA_INVALID", c.name, err)
		}
	}
	records, err := ListMountRecords(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("rejected records: %+v", records)
	}
}

func TestRecordOccupiesUntilAbandoned(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	if rec.State != MountStatePending || rec.BackupPath != "" {
		t.Fatalf("fresh record: %+v, want PENDING with empty backup", rec)
	}
	if rec.Options != "defaults" {
		t.Fatalf("options normalization: %q, want defaults", rec.Options)
	}
	if rec.CreatedAt.After(rec.UpdatedAt) {
		t.Fatalf("timestamps: %+v", rec)
	}
	// 活跃记录占用映射键:重复登记被挡(与 OPEN 导入意图同构)。
	if _, err := RecordMount(ctx, db, RecordMountSpec{SpaceID: "s", Device: "/dev/sdb1", MountPoint: "/mnt/tank", FSType: "ext4"}); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate active record err = %v, want ALREADY_EXISTS", err)
	}
	// Abandon 履行清理义务:OPEN→REMOVED,映射键随之释放。
	abandoned, err := AbandonMount(ctx, db, rec.UID)
	if err != nil {
		t.Fatal(err)
	}
	if abandoned.State != MountStateRemoved {
		t.Fatalf("abandoned: %+v", abandoned)
	}
	redone := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	if redone.UID == rec.UID {
		t.Fatal("re-record must mint a fresh uid")
	}
	// 终态不可逆:对 REMOVED 记录再 Abandon 是 lifecycle 冲突。
	if _, err := AbandonMount(ctx, db, rec.UID); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("re-abandon err = %v, want OPERATION_IN_PROGRESS", err)
	}
	// 不存在的记录:NOT_FOUND。
	if _, err := AbandonMount(ctx, db, "mnt-missing"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("abandon missing err = %v, want NOT_FOUND", err)
	}
}

// unmountedMountTable 是 /dev/sdb1 尚未挂载的挂载表(只有控制面根行)。
const unmountedMountTable = "22 1 254:2 / / rw - ext4 /dev/root rw\n"

// settleReader 在挂载效应前后切换世界:效应落地前无挂载证据,之后有
// (模拟 mount(8) 落盘后挂载表可见)。键是共享 caller——它记录到
// mount.add 的那一刻世界翻面。
func settleReader(caller *recordingCaller) MountTableReader {
	return readerFunc(func(context.Context) (string, error) {
		for _, a := range caller.actions {
			if a == helper.ActionMount {
				return testMountTable, nil
			}
		}
		return unmountedMountTable, nil
	})
}

type readerFunc func(context.Context) (string, error)

func (f readerFunc) ReadMountTable(ctx context.Context) (string, error) { return f(ctx) }

// 挂载效应腿:证据缺席(尚未挂载)时 SettleMount 先经 mount.add 补挂载,
// 再重探针闭合效应观察,然后才 fstab.add → APPLIED。"defaults" 是 fstab
// 对「无选项」的拼写,不进 mount 词表——载荷按空选项下发。
func TestSettleMountAppliesMountEffectWhenEvidenceAbsent(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := settleOpts(testFstab)
	opts.Reader = settleReader(caller)
	settled, _, err := SettleMount(ctx, db, rec.UID, opts)
	if err != nil {
		t.Fatalf("settle with the mount effect leg: %v", err)
	}
	if settled.State != MountStateApplied {
		t.Fatalf("settled state %q, want APPLIED", settled.State)
	}
	if len(caller.actions) != 2 || caller.actions[0] != helper.ActionMount || caller.actions[1] != helper.ActionFstabAdd {
		t.Fatalf("actions = %v, want [mount.add fstab.add]", caller.actions)
	}
	var payload helper.MountPayload
	if err := json.Unmarshal(caller.payloads[0], &payload); err != nil {
		t.Fatalf("mount payload: %v", err)
	}
	if payload.Source != "/dev/sdb1" || payload.Target != "/mnt/tank" || payload.FSType != "ext4" {
		t.Fatalf("mount payload = %+v, want source/target/fstype verbatim", payload)
	}
	if len(payload.Options) != 0 {
		t.Fatalf("mount options = %v, want empty (fstab \"defaults\" means no options)", payload.Options)
	}
}

// 挂载效应失败(拒绝即零效应的效应侧半):mount.add 被拒 → typed 上抛,
// 台账保持 PENDING,fstab.add 绝不发生。
func TestSettleMountMountEffectFailureKeepsPending(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := settleOpts(testFstab)
	caller.err = errs.E(errs.CodeDependencyBlocked, "mount(8) refused: target missing")
	opts.Reader = settleReader(caller)
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("err = %v, want the mount effect's typed refusal verbatim", err)
	}
	if len(caller.actions) != 1 || caller.actions[0] != helper.ActionMount {
		t.Fatalf("actions = %v, want only the refused mount.add (no fstab write)", caller.actions)
	}
	got, err := GetMountRecord(ctx, db, rec.UID)
	if err != nil || got.State != MountStatePending {
		t.Fatalf("record state = %s err=%v, want PENDING (拒绝≠落盘≠终态)", got.State, err)
	}
}

// 效应「成功」而世界不认账(mount.add 应答可解、挂载表仍无证据)= 结果
// 不明:重探针拒绝,PENDING 保持,fstab.add 绝不发生(纪律 4:先观察,
// 绝不盲结算)。
func TestSettleMountEffectWithoutEvidenceStaysUncertain(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := settleOpts(testFstab)
	caller.result = "{}" // mount.add 的 probe-less 应答形状
	opts.Reader = fakeMountReader{content: unmountedMountTable}
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); !errs.Is(err, CodeMountTargetUnresolved) {
		t.Fatalf("err = %v, want MOUNT_TARGET_UNRESOLVED (re-probe honest answer)", err)
	}
	if len(caller.actions) != 1 || caller.actions[0] != helper.ActionMount {
		t.Fatalf("actions = %v, want only mount.add (no fstab write on an unconfirmed effect)", caller.actions)
	}
	got, err := GetMountRecord(ctx, db, rec.UID)
	if err != nil || got.State != MountStatePending {
		t.Fatalf("record state = %s err=%v, want PENDING", got.State, err)
	}
}

// 幂等重试:世界已证明挂载在案(PENDING 的前一次尝试效应已落)时,
// SettleMount 不再重发挂载效应,直接进 fstab 腿。
func TestSettleMountRetrySkipsMountEffect(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := settleOpts(testFstab)
	opts.Reader = fakeMountReader{content: testMountTable}
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if len(caller.actions) != 1 || caller.actions[0] != helper.ActionFstabAdd {
		t.Fatalf("actions = %v, want exactly [fstab.add] (evidence present, effect not re-sent)", caller.actions)
	}
}

func TestSettleMountSuccess(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := settleOpts(testFstab)
	opts.Reader = fakeMountReader{content: testMountTable}
	settled, backup, err := SettleMount(ctx, db, rec.UID, opts)
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled.State != MountStateApplied {
		t.Fatalf("settled state %q, want APPLIED", settled.State)
	}
	if backup != "/etc/fstab.naslo-test.bak" || settled.BackupPath != backup {
		t.Fatalf("backup attribution: %q / %q", backup, settled.BackupPath)
	}
	if strings.Join(caller.actions, ",") != helper.ActionFstabAdd {
		t.Fatalf("caller actions = %v, want [fstab.add]", caller.actions)
	}
	var payload helper.FstabAddPayload
	if err := json.Unmarshal(caller.payload, &payload); err != nil {
		t.Fatalf("payload decode: %v", err)
	}
	if payload.Path != "/etc/fstab" || payload.Device != "/dev/sdb1" ||
		payload.MountPoint != "/mnt/tank" || payload.FSType != "ext4" ||
		strings.Join(payload.Options, ",") != "defaults" {
		t.Fatalf("payload fields: %+v", payload)
	}
	if payload.ExpectedHash != helper.FstabHash(testFstab) {
		t.Fatalf("expectedHash %q, want the observed digest %q", payload.ExpectedHash, helper.FstabHash(testFstab))
	}
	// 终态不可逆:重复 settle 被挡,零新命令。
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("re-settle err = %v, want OPERATION_IN_PROGRESS", err)
	}
	if len(caller.actions) != 1 {
		t.Fatalf("blocked re-settle dispatched commands: %v", caller.actions)
	}
}

func TestSettleMountRefusuresWriteNothing(t *testing.T) {
	ctx := context.Background()
	// 拒绝腿逐一钉死:状态保持 PENDING(验收"拒绝即不写")。挂载效应
	// 缺席(设备未挂载)自 naslo-w10 复跑取证起不再是拒绝腿——它是
	// mount.add 效应的触发条件,由挂载效应专项测试钉死;这里保留它作
	// 「效应已发而世界仍无证据」的不确定腿:恰好一次 mount.add、零
	// fstab 命令。其余腿零命令调用。
	cases := []struct {
		name        string
		mutate      func(*MountApplyOptions)
		code        errs.Code
		reason      string
		wantActions []string
	}{
		{"no reader (wiring)", func(o *MountApplyOptions) { o.Reader = nil }, errs.CodeSchemaInvalid, "", nil},
		{"no caller (wiring)", func(o *MountApplyOptions) { o.Caller = nil }, errs.CodeSchemaInvalid, "", nil},
		{"device not mounted stays unproven", func(o *MountApplyOptions) {
			o.Reader = fakeMountReader{content: "23 1 8:99 / /mnt/tank rw - ext4 /dev/sdz1 rw"}
		}, CodeMountTargetUnresolved, ReasonMountTargetNoEvidence, []string{helper.ActionMount}},
		{"ambiguous mount points", func(o *MountApplyOptions) {
			o.Reader = fakeMountReader{content: "23 1 8:16 / /mnt/tank rw - ext4 /dev/sdb1 rw\n24 1 8:16 / /mnt/two rw - ext4 /dev/sdb1 rw"}
		}, CodeMountTargetUnresolved, ReasonMountTargetAmbiguous, nil},
		{"mount table unreadable", func(o *MountApplyOptions) {
			o.Reader = failingMountTableReader{}
		}, CodeMountTargetUnresolved, ReasonMountTargetUnobservable, nil},
		{"target stat permission", func(o *MountApplyOptions) {
			o.StatTarget = func(string) (os.FileInfo, error) { return nil, syscall.EACCES }
		}, CodeMountTargetUnresolved, ReasonMountTargetPermission, nil},
		{"fstab unreadable", func(o *MountApplyOptions) {
			o.ReadFstab = func(string) ([]byte, error) {
				return nil, &os.PathError{Op: "open", Path: "/etc/fstab", Err: syscall.EACCES}
			}
		}, CodeMountTargetUnresolved, helper.ReasonFstabUnreadable, nil},
		{"device mounted elsewhere", func(o *MountApplyOptions) {
			o.Reader = fakeMountReader{content: "23 1 8:16 / /mnt/elsewhere rw - ext4 /dev/sdb1 rw"}
			// 目标可观察(存在),探针成功——拒绝发生在 settle 的
			// 目标一致性比对,不是探针。
			o.StatTarget = func(p string) (os.FileInfo, error) {
				if p == "/mnt/elsewhere" {
					return fakeDirInfo("elsewhere"), nil
				}
				return nil, fs.ErrNotExist
			}
		}, CodeMountTargetUnresolved, ReasonMountTargetMismatch, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := mustOpenDB(t) // 每场景独立台账:活跃键互不占用
			rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
			opts, caller := settleOpts(testFstab)
			opts.Reader = fakeMountReader{content: testMountTable}
			c.mutate(&opts)
			_, _, err := SettleMount(ctx, db, rec.UID, opts)
			if err == nil {
				t.Fatal("settle accepted, want refusal")
			}
			if !errs.Is(err, c.code) {
				t.Fatalf("err = %v, want code %s", err, c.code)
			}
			if c.reason != "" {
				var e *errs.Error
				if !errors.As(err, &e) || e.Details["reason"] != c.reason {
					t.Fatalf("reason = %v, want %s", err, c.reason)
				}
			}
			if len(caller.actions) != len(c.wantActions) {
				t.Fatalf("refused settle dispatched commands %v, want %v", caller.actions, c.wantActions)
			}
			for i, want := range c.wantActions {
				if caller.actions[i] != want {
					t.Fatalf("refused settle dispatched commands %v, want %v", caller.actions, c.wantActions)
				}
			}
			after, err := GetMountRecord(ctx, db, rec.UID)
			if err != nil {
				t.Fatal(err)
			}
			if after.State != MountStatePending || after.BackupPath != "" {
				t.Fatalf("refused settle altered the record: %+v", after)
			}
		})
	}
}

// failingMountTableReader 模拟挂载表不可读。
type failingMountTableReader struct{}

func (failingMountTableReader) ReadMountTable(context.Context) (string, error) {
	return "", &os.PathError{Op: "open", Path: "/proc/self/mountinfo", Err: syscall.EACCES}
}

func TestSettleMountBlindMountVocabulary(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	// zfs 直接登记:SCHEMA_INVALID(域侧词表先验,单一来源 helper)。
	if _, err := RecordMount(ctx, db, RecordMountSpec{SpaceID: "s", Device: "/dev/sdb1", MountPoint: "/mnt/tank", FSType: "zfs"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("zfs record err = %v, want SCHEMA_INVALID", err)
	}
	// 历史行携带 fstab 词表外类型(v009 只钉非空,词汇权威在命令面):
	// settle 落 fstab 前被 UNSUPPORTED 挡住,零命令。
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE mount_records SET fs_type = 'reiserfs' WHERE id = ?`, rec.UID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	opts, caller := settleOpts(testFstab)
	opts.Reader = fakeMountReader{content: testMountTable}
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("reiserfs settle err = %v, want UNSUPPORTED", err)
	}
	if len(caller.actions) != 0 {
		t.Fatalf("vocabulary refusal dispatched commands: %v", caller.actions)
	}
}

func TestSettleMountFstabCommandRefusalKeepsPending(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "noatime, nosuid")
	opts, caller := settleOpts(testFstab)
	opts.Reader = fakeMountReader{content: testMountTable}
	// 命令面门拒绝(here FSTAB_STALE):fstab 在观察与落盘之间被外部
	// 改动——helper 端按 expectedHash 挡下,领域侧状态保持 PENDING。
	caller.err = errs.E(helper.CodeHelperGateRefused, "fstab changed under the caller", "reason", helper.ReasonFstabStale)
	_, _, err := SettleMount(ctx, db, rec.UID, opts)
	if err == nil {
		t.Fatal("fstab refusal accepted, want error")
	}
	after, err := GetMountRecord(ctx, db, rec.UID)
	if err != nil {
		t.Fatal(err)
	}
	if after.State != MountStatePending || after.BackupPath != "" {
		t.Fatalf("command refusal altered the record: %+v", after)
	}
	// 选项归一:登记输入的空白被清洗,落盘 payload 按序拆 token。
	opts2, caller2 := settleOpts(testFstab)
	opts2.Reader = fakeMountReader{content: testMountTable}
	rec2 := mustRecord(t, db, "/dev/sdc1", "/mnt/tank2", "ext4", "noatime, nosuid")
	opts2.LstatDevice = func(p string) (os.FileInfo, error) {
		if p == "/dev/sdc1" {
			return fakeBlock("sdc1", 8, 17), nil
		}
		return nil, fs.ErrNotExist
	}
	opts2.StatTarget = func(p string) (os.FileInfo, error) {
		if p == "/mnt/tank2" {
			return fakeDirInfo("tank2"), nil
		}
		return nil, fs.ErrNotExist
	}
	opts2.Reader = fakeMountReader{content: "23 1 8:17 / /mnt/tank2 rw - ext4 /dev/sdc1 rw"}
	if _, _, err := SettleMount(ctx, db, rec2.UID, opts2); err != nil {
		t.Fatalf("settle with options: %v", err)
	}
	var payload helper.FstabAddPayload
	if err := json.Unmarshal(caller2.payload, &payload); err != nil {
		t.Fatal(err)
	}
	if strings.Join(payload.Options, "|") != "noatime|nosuid" {
		t.Fatalf("options %q -> %v", rec2.Options, payload.Options)
	}
}

func TestSettleMountRejectsUnparseableResult(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := settleOpts(testFstab)
	opts.Reader = fakeMountReader{content: testMountTable}
	caller.result = `{"path": 123}`
	_, _, err := SettleMount(ctx, db, rec.UID, opts)
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("bad result err = %v, want OPERATION_UNCERTAIN", err)
	}
	after, _ := GetMountRecord(ctx, db, rec.UID)
	if after.State != MountStatePending {
		t.Fatalf("uncertain outcome moved state to %q", after.State)
	}
}

func TestRemoveMountFlow(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := settleOpts(testFstab)
	opts.Reader = fakeMountReader{content: testMountTable}
	// PENDING 记录没有 fstab 条可撤:remove 被挡。
	if _, _, err := RemoveMount(ctx, db, rec.UID, opts); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("remove PENDING err = %v, want OPERATION_IN_PROGRESS", err)
	}
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); err != nil {
		t.Fatalf("settle: %v", err)
	}
	removed, backup, err := RemoveMount(ctx, db, rec.UID, opts)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	if removed.State != MountStateRemoved {
		t.Fatalf("removed state %q", removed.State)
	}
	if backup != "/etc/fstab.naslo-test.bak" {
		t.Fatalf("remove backup %q", backup)
	}
	if strings.Join(caller.actions, ",") != helper.ActionFstabAdd+","+helper.ActionFstabRemove {
		t.Fatalf("caller actions = %v", caller.actions)
	}
	var payload helper.FstabRemovePayload
	if err := json.Unmarshal(caller.payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Device != "/dev/sdb1" || payload.MountPoint != "/mnt/tank" ||
		payload.ExpectedHash != helper.FstabHash(testFstab) {
		t.Fatalf("remove payload: %+v", payload)
	}
	// 终态不可逆:对 REMOVED 记录二次撤条被挡。
	if _, _, err := RemoveMount(ctx, db, rec.UID, opts); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("re-remove err = %v, want OPERATION_IN_PROGRESS", err)
	}
}

func TestGetAndListMountRecords(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	first := mustRecord(t, db, "/dev/sdb1", "/mnt/one", "ext4", "")
	second := mustRecord(t, db, "/dev/sdc1", "/mnt/two", "xfs", "noatime")
	got, err := GetMountRecord(ctx, db, first.UID)
	if err != nil {
		t.Fatal(err)
	}
	if got.UID != first.UID || got.SpaceID != "spc-test" || got.Options != "defaults" {
		t.Fatalf("get round-trip: %+v", got)
	}
	if _, err := GetMountRecord(ctx, db, "mnt-missing"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing get err = %v, want NOT_FOUND", err)
	}
	all, err := ListMountRecords(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].UID != first.UID || all[1].UID != second.UID {
		t.Fatalf("list: %+v", all)
	}
	if all[0].CreatedAt.After(all[1].CreatedAt.Add(time.Second)) {
		t.Fatalf("list not ordered by created_at: %+v", all)
	}
	if all[1].Options != "noatime" {
		t.Fatalf("second record options %q", all[1].Options)
	}
}

// ===== 卸载腿聚合成员集钉测(naslo-2bot,与创建链 SettleMount 同形状)=====

// 聚合世界的固定事实:双成员 btrfs(8:16=成员A、8:32=成员B,同 fs uuid),
// 记录设备是 by-uuid 引用(lstat 缝解析到成员 A),挂载行的设备号字段是
// 匿名 0:59,超块段源路径只指向成员 B——单成员 rdev 匹配天然判不了
// (by-uuid 按 udev 事件序指向任意成员,tr4p run 7/11 竞态逐字在案)。
const (
	aggRecordDevice = "/dev/disk/by-uuid/agg-fs"
	aggMountPoint   = "/mnt/agg"
	// aggAnonMountTable 是卸载腿的挂载世界:匿名行,源路径=成员 B。
	aggAnonMountTable = "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
		"23 1 0:59 / " + aggMountPoint + " rw - btrfs /dev/disk/by-id/member-b rw\n"
	// aggUmountedTable 是卸载效应后的世界(挂载证据缺席)。
	aggUmountedTable = "22 1 254:2 / / rw - ext4 /dev/root rw\n"
	// aggSettledTable 是结算腿的世界:成员 A 的真实设备号行(结算探针
	// 经 by-uuid→A 直判;成员集接线归创建链传参,这里只铺 APPLIED 台账)。
	aggSettledTable = "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
		"23 1 8:16 / " + aggMountPoint + " rw - btrfs /dev/disk/by-id/member-a rw\n"
)

// aggLstat 是聚合世界的设备引用 lstat 缝:by-uuid→成员 A,/dev/block/→
// 两个成员,by-id/member-b→成员 B。
func aggLstat(p string) (os.FileInfo, error) {
	switch p {
	case aggRecordDevice, "/dev/block/8:16", "/dev/disk/by-id/member-a":
		return fakeBlock("sdb", 8, 16), nil
	case "/dev/block/8:32", "/dev/disk/by-id/member-b":
		return fakeBlock("sdd", 8, 32), nil
	}
	return nil, fs.ErrNotExist
}

// seedAggApplied 造一条 APPLIED 聚合挂载记录(结算腿走成员 A 的真实
// 设备号行,零挂载效应;销毁链的成员集接线在卸载腿单独钉)。
func seedAggApplied(t *testing.T, db *sqlite.DB) MountRecord {
	t.Helper()
	rec := mustRecord(t, db, aggRecordDevice, aggMountPoint, "btrfs", "")
	opts, _ := settleOpts(testFstab)
	opts.Reader = fakeMountReader{content: aggSettledTable}
	opts.LstatDevice = aggLstat
	opts.StatTarget = aggStatTarget
	if _, _, err := SettleMount(context.Background(), db, rec.UID, opts); err != nil {
		t.Fatalf("seed settle: %v", err)
	}
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateApplied {
		t.Fatalf("seed record = %s err=%v, want APPLIED", got.State, err)
	}
	return rec
}

// aggSeqReader 按序回放挂载表(卸载探针→重探针各消费一张,最后一张复用)。
type aggSeqReader struct {
	tables []string
	n      int
}

func (r *aggSeqReader) ReadMountTable(context.Context) (string, error) {
	i := r.n
	if i >= len(r.tables) {
		i = len(r.tables) - 1
	}
	r.n++
	return r.tables[i], nil
}

// aggStatTarget 是聚合挂载点的可达性 stat 缝(探针观察腿最后一站)。
func aggStatTarget(p string) (os.FileInfo, error) {
	if p == aggMountPoint {
		return fakeDirInfo("agg"), nil
	}
	return nil, fs.ErrNotExist
}

// 红形钉(naslo-2bot 缺陷本体):卸载腿不携带成员集时,匿名行的源成员
// (成员 B)不在「记录设备」单成员判定集内——探针 NO_EVIDENCE,umount
// 被幂等跳过。记录照常撤条,但挂载效应从未发生(销毁链的 helper 擦除门
// 会挡住源成员、放行兄弟成员——VM 红轮:预检先拒,词形见
// tests/vm/build/destroy-redundant-vertical-*.log)。
func TestDetachMountWithoutMemberSetSkipsTheAnonymousRow(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := seedAggApplied(t, db)
	opts, caller := settleOpts(testFstab)
	opts.Reader = &aggSeqReader{tables: []string{aggAnonMountTable, aggUmountedTable}}
	opts.LstatDevice = aggLstat
	opts.StatTarget = aggStatTarget
	if _, err := DetachMount(ctx, db, rec.UID, opts); err != nil {
		t.Fatalf("detach: %v", err)
	}
	if actionIndex(caller.actions, helper.ActionUmount) >= 0 {
		t.Fatalf("a single-member allowed set must not see the anonymous row: %v", caller.actions)
	}
	got, err := GetMountRecord(ctx, db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("record = %s err=%v, want REMOVED (the fstab leg still runs)", got.State, err)
	}
}

// 绿形钉:聚合成员集随卸载腿交予探针——挂载证据按「记录设备 ∪ 成员集」
// 判定,匿名行的源成员(成员 B)构成证据,umount 落地、重探针证明缺席、
// 撤条收官。单盘链零传参零漂移(TestDestroyDetachesMountedDiskBeforeWipe
// 与本文件既有卸载钉测不传参照跑)。
func TestDetachMountWiresTheAggregateMemberSet(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := seedAggApplied(t, db)
	opts, caller := settleOpts(testFstab)
	opts.Reader = &aggSeqReader{tables: []string{aggAnonMountTable, aggUmountedTable}}
	opts.LstatDevice = aggLstat
	opts.StatTarget = aggStatTarget
	if _, err := DetachMount(ctx, db, rec.UID, opts, "/dev/block/8:16", "/dev/block/8:32"); err != nil {
		t.Fatalf("detach: %v", err)
	}
	umountAt := actionIndex(caller.actions, helper.ActionUmount)
	if umountAt < 0 {
		t.Fatalf("the member-set evidence must trigger the umount: %v", caller.actions)
	}
	var payload helper.UmountPayload
	if err := json.Unmarshal(caller.payloads[umountAt], &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Target != aggMountPoint {
		t.Fatalf("umount target = %q, want the recorded %q", payload.Target, aggMountPoint)
	}
	if actionIndex(caller.actions, helper.ActionFstabRemove) < 0 {
		t.Fatalf("the fstab leg must follow the umount: %v", caller.actions)
	}
	got, err := GetMountRecord(ctx, db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("record = %s err=%v, want REMOVED", got.State, err)
	}
}
