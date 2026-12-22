package helper

// disk.format.<fs> 动作族的钉测（naslo-1pq）：argv builder 纯函数、
// 注册表编译期边界、payload 词形/证据形状、目标盘二次核验门（内核表
// /sysfs 只读事实缝注入 fixture）、blkid 读回解析、以及经真实服务端的
// 全链三态（runner 假实现，不执行任何真实 mkfs）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/errs"
)

// assertGateRefusal 断言一个 typed 门拒绝及其 reason token。
func assertGateRefusal(t *testing.T, err error, reason string) {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
		t.Fatalf("err = %v, want %s", err, CodeHelperGateRefused)
	}
	if e.Details["reason"] != reason {
		t.Fatalf("reason = %q, want %q", e.Details["reason"], reason)
	}
}

// fakeFileInfo 是 statDeviceNode 缝的替身（块设备节点或普通文件）。
type fakeFileInfo struct {
	name string
	mode os.FileMode
	rdev uint64
	dev  uint64 // 普通文件所在文件系统的设备（/proc/swaps 的 file 条目）
}

func (f fakeFileInfo) Name() string       { return f.name }
func (f fakeFileInfo) Size() int64        { return 0 }
func (f fakeFileInfo) Mode() os.FileMode  { return f.mode }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeFileInfo) Sys() any           { return &syscall.Stat_t{Rdev: f.rdev, Dev: f.dev} }

// majorMinorToRdev 编码内核 dev_t（与 deviceNumberOfRdev 互逆）。
func majorMinorToRdev(major, minor uint64) uint64 {
	return ((major & 0xfff) << 8) | ((major & ^uint64(0xfff)) << 32) |
		(minor & 0xff) | ((minor & ^uint64(0xff)) << 12)
}

// fakeDirEntry 是 sysfsBlockEntries 缝的替身。
type fakeDirEntry struct{ name string }

func (f fakeDirEntry) Name() string               { return f.name }
func (f fakeDirEntry) IsDir() bool                { return true }
func (f fakeDirEntry) Type() fs.FileMode          { return fs.ModeDir }
func (f fakeDirEntry) Info() (fs.FileInfo, error) { return nil, errors.New("not implemented") }

// worldFixture 是目标盘二次核验门消费的全部只读事实：sysfs 文件、
// mountinfo 文本、/proc/swaps 文本、设备节点表。
type worldFixture struct {
	sysfs     map[string]map[string]string // maj:min → leaf → 内容（缺席 = ENOENT）
	mountinfo string
	swaps     string
	nodes     map[string]fakeFileInfo // 设备引用 → stat 替身
	// symlinks 是词形解析替身（引用 → 真实节点）：install 的 stat 缝按
	// os.Stat 语义解析到目标节点的 FileInfo（生产绑定确实跟随由
	// TestStatDeviceNodeFollowsSymlinks 用真实文件系统对象钉死，fixture
	// 不重复承载）。
	symlinks map[string]string
}

// install 把事实缝换成本 fixture，返回还原函数。
func (w *worldFixture) install(t *testing.T) {
	t.Helper()
	origStatNode, origStatSwap := statDeviceNode, statDeviceKeyPath
	origFile, origEntries, origSwap := sysfsBlockFile, sysfsBlockEntries, swapTableSource
	origMount := mountTable
	statDeviceNode = func(path string) (os.FileInfo, error) {
		if target, ok := w.symlinks[path]; ok {
			path = target
		}
		if node, ok := w.nodes[path]; ok {
			return node, nil
		}
		return nil, fs.ErrNotExist
	}
	statDeviceKeyPath = statDeviceNode
	sysfsBlockFile = func(majMinor, leaf string) ([]byte, error) {
		files, ok := w.sysfs[majMinor]
		if !ok {
			return nil, fs.ErrNotExist
		}
		content, ok := files[leaf]
		if !ok {
			return nil, fs.ErrNotExist
		}
		return []byte(content), nil
	}
	sysfsBlockEntries = func(majMinor string) ([]os.DirEntry, error) {
		files, ok := w.sysfs[majMinor]
		if !ok {
			return nil, fs.ErrNotExist
		}
		var entries []os.DirEntry
		for leaf := range files {
			if name, found := strings.CutSuffix(leaf, "/partition"); found {
				entries = append(entries, fakeDirEntry{name})
			}
		}
		return entries, nil
	}
	swapTableSource = func() ([]byte, error) { return []byte(w.swaps), nil }
	mountTable = func() ([]byte, error) { return []byte(w.mountinfo), nil }
	t.Cleanup(func() {
		statDeviceNode, statDeviceKeyPath = origStatNode, origStatSwap
		sysfsBlockFile, sysfsBlockEntries, swapTableSource = origFile, origEntries, origSwap
		mountTable = origMount
	})
}

// blankWorld 是一块干净的空白盘（8:0，serial-a，1 MiB，无分区占用）。
func blankWorld(device string) *worldFixture {
	return &worldFixture{
		sysfs: map[string]map[string]string{
			"8:0": {
				"size":           "2048\n",
				"device/serial":  "serial-a\n",
				"sda1/partition": "1\n",
				"sda1/dev":       "8:1\n",
			},
		},
		mountinfo: "22 1 0:36 / /proc rw,nosuid,nodev,noexec,relatime - proc proc rw\n",
		swaps:     "Filename\t\t\t\tType\t\tSize\tUsed\tPriority\n",
		nodes: map[string]fakeFileInfo{
			device: {name: filepath.Base(device), mode: os.ModeDevice | 0o660, rdev: majorMinorToRdev(8, 0)},
		},
	}
}

// formatPayload 是合法 payload 的样板（对准 blankWorld 的 8:0 事实）。
func formatPayload(device string) FormatPayload {
	return FormatPayload{
		Device: device, FSType: "ext4",
		MajorMinor: "8:0", Serial: "serial-a", SizeBytes: 2048 * 512,
	}
}

func TestFormatArgvPinned(t *testing.T) {
	// argv builder 纯函数：只有目标引用。任何强制旗标（-f/-F/-I）都是
	// 本动作族的红线回归。
	device := "/dev/disk/by-id/test-serial"
	got := mkfsArgv(device)
	if len(got) != 1 || got[0] != device {
		t.Fatalf("mkfsArgv = %v, want exactly [%s]", got, device)
	}
	for _, arg := range got {
		if strings.HasPrefix(arg, "-") {
			t.Fatalf("mkfs argv must never carry a flag, got %q", arg)
		}
	}
}

func TestFormatRegistryBoundary(t *testing.T) {
	newTools := func(ext4, xfs, blkid string) FormatTools {
		tools := FormatTools{ProbeTool: blkid, MkfsTools: map[string]string{}}
		if ext4 != "" {
			tools.MkfsTools["ext4"] = ext4
		}
		if xfs != "" {
			tools.MkfsTools["xfs"] = xfs
		}
		return tools
	}
	t.Run("full family registers one action per tool", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		registered, err := r.RegisterFormatFamily(newTools(
			fakeTool(t, dir, "mkfs.ext4"), fakeTool(t, dir, "mkfs.xfs"), fakeTool(t, dir, "blkid")))
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		if fmt.Sprint(registered) != fmt.Sprint([]string{"disk.format.ext4", "disk.format.xfs"}) {
			t.Fatalf("registered = %v", registered)
		}
		if fmt.Sprint(r.Types()) != fmt.Sprint([]string{"disk.format.ext4", "disk.format.xfs"}) {
			t.Fatalf("Types() = %v (the machine-checkable boundary statement)", r.Types())
		}
	})
	t.Run("missing mkfs tool drops exactly its action", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		if _, err := r.RegisterFormatFamily(newTools(
			fakeTool(t, dir, "mkfs.ext4"), "", fakeTool(t, dir, "blkid"))); err != nil {
			t.Fatalf("register: %v", err)
		}
		if fmt.Sprint(r.Types()) != "[disk.format.ext4]" {
			t.Fatalf("Types() = %v, want ext4 only", r.Types())
		}
	})
	t.Run("missing probe tool drops the whole family (no read-back, no format)", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		registered, err := r.RegisterFormatFamily(newTools(
			fakeTool(t, dir, "mkfs.ext4"), fakeTool(t, dir, "mkfs.xfs"), ""))
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		if registered != nil || len(r.Types()) != 0 {
			t.Fatalf("family registered without its observation probe: %v", r.Types())
		}
	})
	t.Run("relative tool path is a boot config error", func(t *testing.T) {
		// 前提必须 env 无关（naslo-6tbiy）：探针要真的在场，注册才走得进
		// mkfs 的相对路径检查。此前钉在 Arch 的 /bin/blkid 上——Debian
		// 容器里该路径缺席，resolveTool 诚实"探针缺席整族不注册"返回
		// nil，相对路径检查根本没跑，断言塌掉。fakeTool 的 stub 不会被
		// 真执行（runner 是假的），mkfs 仍保持相对路径原样——被钉的断
		// 言不变。
		dir := t.TempDir()
		r := NewRegistry()
		_, err := r.RegisterFormatFamily(FormatTools{
			ProbeTool: fakeTool(t, dir, "blkid"), MkfsTools: map[string]string{"ext4": "mkfs.ext4"},
		})
		if !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want HELPER_CONFIG_INVALID", err)
		}
	})
}

func TestFormatPayloadValidation(t *testing.T) {
	p := formatPayload("/dev/disk/by-id/test-serial")
	cases := []struct {
		name   string
		mutate func(*FormatPayload)
		reason string
	}{
		{"fstype mismatch", func(p *FormatPayload) { p.FSType = "xfs" }, ReasonFormatFSTypeMismatch},
		{"relative device", func(p *FormatPayload) { p.Device = "sda" }, ReasonPathNotAbsolute},
		{"at-sign in device", func(p *FormatPayload) { p.Device = "/dev/disk/by-id/a@b" }, ReasonPathForbiddenChars},
		{"bad major:minor", func(p *FormatPayload) { p.MajorMinor = "sda" }, ReasonTargetIdentityMismatch},
		{"zero size", func(p *FormatPayload) { p.SizeBytes = 0 }, ReasonTargetIdentityMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := p
			tc.mutate(&payload)
			err := payload.validate("ext4")
			if err == nil {
				t.Fatalf("validate passed, want %s refusal", tc.reason)
			}
			assertGateRefusal(t, err, tc.reason)
		})
	}
	t.Run("well-formed payload passes validation", func(t *testing.T) {
		if err := p.validate("ext4"); err != nil {
			t.Fatalf("validate: %v", err)
		}
	})
}

func TestFormatTargetGate(t *testing.T) {
	device := "/dev/disk/by-id/test-serial"
	t.Run("clean blank disk passes", func(t *testing.T) {
		w := blankWorld(device)
		w.install(t)
		if err := gateFormatTarget(ptrTo(formatPayload(device))); err != nil {
			t.Fatalf("gate refused a clean blank disk: %v", err)
		}
	})
	t.Run("absent device node refuses as device absent", func(t *testing.T) {
		w := blankWorld(device)
		delete(w.nodes, device)
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetDeviceAbsent)
	})
	t.Run("non-block node refuses", func(t *testing.T) {
		w := blankWorld(device)
		w.nodes[device] = fakeFileInfo{name: "x", mode: 0o644}
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetNotBlockDevice)
	})
	t.Run("char device is not a block device", func(t *testing.T) {
		w := blankWorld(device)
		w.nodes[device] = fakeFileInfo{name: "null", mode: os.ModeDevice | os.ModeCharDevice | 0o666, rdev: majorMinorToRdev(1, 3)}
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetNotBlockDevice)
	})
	t.Run("rdev mismatch refuses as identity mismatch", func(t *testing.T) {
		w := blankWorld(device)
		w.nodes[device] = fakeFileInfo{name: "sdb", mode: os.ModeDevice | 0o660, rdev: majorMinorToRdev(8, 16)}
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetIdentityMismatch)
	})
	t.Run("size drift refuses as identity mismatch", func(t *testing.T) {
		w := blankWorld(device)
		w.sysfs["8:0"]["size"] = "4096\n"
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetIdentityMismatch)
	})
	t.Run("unreadable sysfs size refuses fail-closed", func(t *testing.T) {
		w := blankWorld(device)
		delete(w.sysfs["8:0"], "size")
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonStateUnreadable)
	})
	t.Run("serial mismatch refuses; serial absent on this host does not", func(t *testing.T) {
		w := blankWorld(device)
		w.sysfs["8:0"]["device/serial"] = "serial-b\n"
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetIdentityMismatch)

		w2 := blankWorld(device)
		delete(w2.sysfs["8:0"], "device/serial")
		w2.install(t)
		if err := gateFormatTarget(ptrTo(formatPayload(device))); err != nil {
			t.Fatalf("absent serial must not participate (domain identityFieldMismatch rule): %v", err)
		}
	})
	t.Run("empty payload serial never compares", func(t *testing.T) {
		w := blankWorld(device)
		w.install(t)
		payload := formatPayload(device)
		payload.Serial = ""
		if err := gateFormatTarget(&payload); err != nil {
			t.Fatalf("gate refused empty-evidence serial: %v", err)
		}
	})
	t.Run("device mounted right now refuses as in use", func(t *testing.T) {
		w := blankWorld(device)
		w.mountinfo = "33 2 8:0 / /mnt/data rw - ext4 /dev/sda rw\n"
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetInUse)
	})
	t.Run("partition of the target mounted refuses as in use", func(t *testing.T) {
		w := blankWorld(device)
		w.mountinfo = "34 2 8:1 / /mnt/data rw - ext4 /dev/sda1 rw\n"
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetInUse)
	})
	t.Run("btrfs member shows an anonymous dev number but its source path hits", func(t *testing.T) {
		// 多设备文件系统的 mountinfo 设备号是匿名 0:x;目标盘的占用证据
		// 在超块段的源设备路径上——第二腿必须接住。
		w := blankWorld(device)
		w.mountinfo = "35 2 0:36 / /mnt/btrfs rw,relatime - btrfs /dev/sda1 rw,subvol=/\n"
		w.nodes["/dev/sda1"] = fakeFileInfo{name: "sda1", mode: os.ModeDevice | 0o660, rdev: majorMinorToRdev(8, 1)}
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetInUse)
	})
	t.Run("swap on the target refuses as in use", func(t *testing.T) {
		w := blankWorld(device)
		w.swaps = "Filename\t\t\t\tType\t\tSize\tUsed\tPriority\n/dev/disk/by-id/test-serial\t partition\t1024\t0\t-2\n"
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetInUse)
	})
	t.Run("swap file on the target refuses via st_dev", func(t *testing.T) {
		w := blankWorld(device)
		w.swaps = "Filename\t\t\t\tType\t\tSize\tUsed\tPriority\n/swapfile\t\t\t\tfile\t\t1024\t0\t-2\n"
		w.nodes["/swapfile"] = fakeFileInfo{name: "swapfile", mode: 0o600, dev: majorMinorToRdev(8, 0)}
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetInUse)
	})
	t.Run("deleted swap path carries no device fact (mountinfo leg covers its fs)", func(t *testing.T) {
		// 已缺席的交换条目解不出设备键;它若还活着,其所在文件系统必然
		// 挂载在 mountinfo 上,由 mountinfo 腿兜住——不构成 fail-closed
		// 的缺口。
		w := blankWorld(device)
		w.swaps = "Filename\t\t\t\tType\t\tSize\tUsed\tPriority\n/gone\t\t\t\t\tfile\t\t1024\t0\t-2\n"
		w.install(t)
		if err := gateFormatTarget(ptrTo(formatPayload(device))); err != nil {
			t.Fatalf("deleted swap path must not refuse: %v", err)
		}
	})
	t.Run("swap on an unrelated disk does not hit", func(t *testing.T) {
		w := blankWorld(device)
		w.swaps = "Filename\t\t\t\tType\t\tSize\tUsed\tPriority\n/dev/sdz\t\t\t\tpartition\t1024\t0\t-2\n"
		w.nodes["/dev/sdz"] = fakeFileInfo{name: "sdz", mode: os.ModeDevice | 0o660, rdev: majorMinorToRdev(65, 48)}
		w.install(t)
		if err := gateFormatTarget(ptrTo(formatPayload(device))); err != nil {
			t.Fatalf("unrelated swap must not refuse: %v", err)
		}
	})
	t.Run("closure read failure refuses fail-closed", func(t *testing.T) {
		w := blankWorld(device)
		w.sysfs["8:0"]["sda1/dev"] = "" // exists but empty: closure key unprovable
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		if err == nil {
			t.Fatalf("gate must refuse when the closure cannot be enumerated")
		}
	})
}

func TestFormatDeviceNumberRoundTrip(t *testing.T) {
	for _, tc := range []struct{ major, minor uint64 }{
		{8, 0}, {8, 1}, {259, 0}, {1, 3}, {254, 65535}, {7, 200},
	} {
		rdev := majorMinorToRdev(tc.major, tc.minor)
		if got := deviceNumberOfRdev(rdev); got != fmt.Sprintf("%d:%d", tc.major, tc.minor) {
			t.Fatalf("deviceNumberOfRdev(%x) = %s, want %d:%d", rdev, got, tc.major, tc.minor)
		}
	}
}

func TestParseBlkidExport(t *testing.T) {
	expected := FormatResult{Device: "/dev/disk/by-id/x", MajorMinor: "8:0", FSType: "ext4"}
	const probed = "/dev/sda" // 探针 argv 的内核规范名（DEVNAME 自指认核对对象）
	t.Run("golden export parses into the receipt", func(t *testing.T) {
		stdout := "DEVNAME=" + probed + "\nUUID=1111-2222\nTYPE=ext4\nUSAGE=filesystem\n"
		result, err := parseBlkidExport(stdout, probed, expected)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if result.FSUUID != "1111-2222" || result.FSType != "ext4" || result.MajorMinor != "8:0" {
			t.Fatalf("receipt = %+v", result)
		}
		if result.Device != expected.Device {
			t.Fatalf("receipt Device = %q, want the caller locator echo %q", result.Device, expected.Device)
		}
	})
	t.Run("uuid absent is a refusal", func(t *testing.T) {
		if _, err := parseBlkidExport("DEVNAME="+probed+"\nTYPE=ext4\n", probed, expected); err == nil {
			t.Fatalf("parse must refuse a receipt without identity")
		}
	})
	t.Run("wrong fs type is a refusal (read-back does not confirm)", func(t *testing.T) {
		_, err := parseBlkidExport("UUID=1\nTYPE=xfs\n", probed, expected)
		if err == nil || !strings.Contains(err.Error(), "xfs") {
			t.Fatalf("err = %v, want a type mismatch naming xfs", err)
		}
	})
	t.Run("foreign devname is a refusal", func(t *testing.T) {
		_, err := parseBlkidExport("DEVNAME=/dev/sdb\nUUID=1\nTYPE=ext4\n", probed, expected)
		if err == nil {
			t.Fatalf("parse must refuse a probe answer for another device")
		}
	})
	t.Run("malformed line is a refusal", func(t *testing.T) {
		if _, err := parseBlkidExport("garbage line\n", probed, expected); err == nil {
			t.Fatalf("parse must refuse malformed export")
		}
	})
}

// scriptedRunner 按序回放 spawn 结果（全链三态测试用）。
type scriptedRunner struct {
	plans []SpawnPlan
	steps []scriptedStep
}

type scriptedStep struct {
	inv Invocation
	err error
}

func (r *scriptedRunner) Run(_ context.Context, plan SpawnPlan) (Invocation, error) {
	r.plans = append(r.plans, plan)
	if len(r.steps) == 0 {
		return Invocation{}, errors.New("script exhausted")
	}
	step := r.steps[0]
	r.steps = r.steps[1:]
	return step.inv, step.err
}

// formatServer 起一个只注册 format 族的真服务端（假 runner、假工具）。
func formatServer(t *testing.T, runner Runner) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	r := NewRegistry()
	if _, err := r.RegisterFormatFamily(FormatTools{
		ProbeTool: fakeTool(t, dir, "blkid"),
		MkfsTools: map[string]string{"ext4": fakeTool(t, dir, "mkfs.ext4")},
	}); err != nil {
		t.Fatalf("register format family: %v", err)
	}
	srv, err := Serve(ServerConfig{
		SocketPath: filepath.Join(dir, "helper.sock"),
		AllowUIDs:  []int{os.Getuid()},
		Registry:   r,
		Runner:     runner,
		Audit:      func(string) {},
	})
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, dir
}

func callFormat(t *testing.T, srv *Server, payload FormatPayload) (json.RawMessage, error) {
	t.Helper()
	client := NewClient(srv.SocketPath())
	return client.Call(context.Background(), FormatActionName("ext4"), payload)
}

func TestFormatEndToEndThreeStates(t *testing.T) {
	device := "/dev/disk/by-id/test-serial"
	const canonical = "/dev/sda" // 内核对 8:0 的规范命名（uevent DEVNAME；argv 单源，naslo-ff01）
	payload := formatPayload(device)

	world := blankWorld(device)
	world.sysfs["8:0"]["uevent"] = "MAJOR=8\nMINOR=0\nDEVNAME=sda\n"
	world.install(t) // 门的事实缝在进程级：真服务端在同一个进程里复核

	goldenExport := "DEVNAME=" + canonical + "\nUUID=fresh-fs-uuid\nTYPE=ext4\n"

	t.Run("observed success answers the blkid-read receipt", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			{inv: Invocation{ExitCode: 2}},                           // 写前空白重观察:缺席终态,唯一放行词形(naslo-dfua)
			{inv: Invocation{ExitCode: 0}},                           // mkfs
			{inv: Invocation{ExitCode: 0, StdoutTail: goldenExport}}, // blkid
		}}
		srv, _ := formatServer(t, runner)
		raw, err := callFormat(t, srv, payload)
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		var result FormatResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("decode result %s: %v", raw, err)
		}
		if result.FSUUID != "fresh-fs-uuid" || result.FSType != "ext4" || result.MajorMinor != "8:0" {
			t.Fatalf("receipt = %+v", result)
		}
		if result.Device != device {
			t.Fatalf("receipt Device = %q, want the caller locator echo %q (wire shape unchanged)", result.Device, device)
		}
		plans := runner.plans
		if len(plans) != 3 {
			t.Fatalf("runner saw %d plans, want preflight blkid, mkfs, then blkid", len(plans))
		}
		// 计划序:写前空白重观察 → mkfs → 写后 blkid 读回。写前腿先于破坏
		// 性 spawn,顺序由 execute 钉死(与 wipe 族写前 FSUUID 匹配门同机械)。
		// 设备词恒为内核规范名(naslo-ff01):三腿 argv 由 sysfs uevent 派生,
		// 不吃调用方词形。
		if fmt.Sprint(plans[0].Args) != fmt.Sprint([]string{"-p", "-o", "export", canonical}) {
			t.Fatalf("preflight blkid argv = %v", plans[0].Args)
		}
		if !plans[0].CaptureStdout {
			t.Fatalf("preflight must declare stdout capture")
		}
		if plans[0].Timeout != formatProbeTimeout {
			t.Fatalf("preflight timeout = %v, want the probe budget", plans[0].Timeout)
		}
		if fmt.Sprint(plans[1].Args) != fmt.Sprint([]string{canonical}) {
			t.Fatalf("mkfs argv = %v (never any flag)", plans[1].Args)
		}
		if plans[1].CaptureStdout {
			t.Fatalf("mkfs must not capture stdout")
		}
		if plans[1].Timeout != formatFamilyTimeout || plans[2].Timeout != formatProbeTimeout {
			t.Fatalf("declared timeouts = %v/%v, want family/probe", plans[1].Timeout, plans[2].Timeout)
		}
		if fmt.Sprint(plans[2].Args) != fmt.Sprint([]string{"-p", "-o", "export", canonical}) {
			t.Fatalf("blkid argv = %v", plans[2].Args)
		}
		if !plans[2].CaptureStdout {
			t.Fatalf("probe must declare stdout capture")
		}
		if plans[1].Env == nil || len(plans[1].Env) != 0 {
			t.Fatalf("spawn env = %v, want the literal empty environment", plans[1].Env)
		}
	})

	t.Run("mkfs observed failure is terminal, probe never runs", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			{inv: Invocation{ExitCode: 2}},                      // 写前空白重观察放行
			{inv: Invocation{ExitCode: 1, StderrTail: " boom"}}, // mkfs
		}}
		srv, _ := formatServer(t, runner)
		_, err := callFormat(t, srv, payload)
		if !errs.Is(err, CodeInvocationFailed) {
			t.Fatalf("err = %v, want INVOCATION_FAILED", err)
		}
		if len(runner.plans) != 2 {
			t.Fatalf("probe must not run after an observed mkfs failure")
		}
	})

	t.Run("mkfs outcome unknowable is UNCERTAIN", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			{inv: Invocation{ExitCode: 2}}, // 写前空白重观察放行
			{inv: Invocation{Uncertain: true, UncertainReason: "not reaped"}},
		}}
		srv, _ := formatServer(t, runner)
		_, err := callFormat(t, srv, payload)
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("err = %v, want INVOCATION_UNCERTAIN", err)
		}
	})

	t.Run("spawn never happened is a deterministic failure", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			{inv: Invocation{ExitCode: 2}}, // 写前空白重观察放行
			{err: errors.New("exec: no such file")},
		}}
		srv, _ := formatServer(t, runner)
		_, err := callFormat(t, srv, payload)
		if !errs.Is(err, CodeInvocationFailed) {
			t.Fatalf("err = %v, want INVOCATION_FAILED", err)
		}
	})

	t.Run("probe refusing to confirm is UNCERTAIN (effect landed, evidence missing)", func(t *testing.T) {
		for name, step := range map[string]scriptedStep{
			"probe fails to start":  {err: errors.New("blkid vanished")},
			"probe exits non-zero":  {inv: Invocation{ExitCode: 2}},
			"probe stdout is junk":  {inv: Invocation{ExitCode: 0, StdoutTail: "garbage"}},
			"probe sees another fs": {inv: Invocation{ExitCode: 0, StdoutTail: "UUID=old\nTYPE=swap\n"}},
		} {
			t.Run(name, func(t *testing.T) {
				runner := &scriptedRunner{steps: []scriptedStep{
					{inv: Invocation{ExitCode: 2}}, // 写前空白重观察放行
					{inv: Invocation{ExitCode: 0}}, // mkfs 成功
					step,
				}}
				srv, _ := formatServer(t, runner)
				_, err := callFormat(t, srv, payload)
				var e *errs.Error
				if !errors.As(err, &e) || e.Code != CodeInvocationUncertain {
					t.Fatalf("err = %v, want INVOCATION_UNCERTAIN", err)
				}
				if e.Details["reason"] != ReasonPostFormatUnproven {
					t.Fatalf("reason = %q, want %q", e.Details["reason"], ReasonPostFormatUnproven)
				}
			})
		}
	})

	t.Run("gate refusal never reaches the runner", func(t *testing.T) {
		runner := &scriptedRunner{}
		srv, _ := formatServer(t, runner)
		bad := payload
		bad.MajorMinor = "65:48" // 不是 fixture 世界的身份
		_, err := callFormat(t, srv, bad)
		if !errs.Is(err, CodeHelperGateRefused) {
			t.Fatalf("err = %v, want HELPER_GATE_REFUSED", err)
		}
		assertGateRefusal(t, err, ReasonTargetIdentityMismatch)
		if len(runner.plans) != 0 {
			t.Fatalf("a refused format must not spawn; runner saw %d plans", len(runner.plans))
		}
	})
}

// TestFormatArgvSingleSource（naslo-ff01）：设备身份三腿单源。payload
// Device（by-id 符号链接词形，调用方可控字符串）只作定位输入——gate 按
// 跟随解析核 rdev == 证据 major:minor；此后 preflight/mkfs/写后 blkid 的
// argv 一律由 sysfs uevent 派生的内核规范名（canonicalDevice）渲染，绝不
// 二次 VFS 解析调用方词形。红测（修前）：Device 为指向真块节点的 symlink
// 通过全部门后，三腿 argv 携带调用方原文——窗口内把 symlink 换靶系统盘，
// mkfs 落在换靶后的设备上；逐字 FAIL 见 /tmp/red-ff01.txt。
func TestFormatArgvSingleSource(t *testing.T) {
	ref := "/dev/disk/by-id/sacrificial-disk" // 调用方可控词形（symlink → 真块节点）
	const canonical = "/dev/sda"              // 内核对 8:0 的规范命名（uevent DEVNAME）
	newWorld := func() *worldFixture {
		w := blankWorld(ref)
		delete(w.nodes, ref) // 该词形只以符号链接存在
		w.symlinks = map[string]string{ref: canonical}
		w.nodes[canonical] = fakeFileInfo{name: "sda", mode: os.ModeDevice | 0o660, rdev: majorMinorToRdev(8, 0)}
		w.sysfs["8:0"]["uevent"] = "MAJOR=8\nMINOR=0\nDEVNAME=sda\n"
		return w
	}
	formatEntry := func(t *testing.T) actionEntry {
		t.Helper()
		dir := t.TempDir()
		r := NewRegistry()
		if _, err := r.RegisterFormatFamily(FormatTools{
			ProbeTool: fakeTool(t, dir, "blkid"),
			MkfsTools: map[string]string{"ext4": fakeTool(t, dir, "mkfs.ext4")},
		}); err != nil {
			t.Fatalf("register format family: %v", err)
		}
		entry, ok := r.lookup(FormatActionName("ext4"))
		if !ok {
			t.Fatalf("action %s is not registered", FormatActionName("ext4"))
		}
		return entry
	}

	t.Run("symlink word form passes the gate on the resolved identity, argv renders the canonical name", func(t *testing.T) {
		newWorld().install(t)
		eff, err := formatEntry(t).prepare(mustJSON(t, formatPayload(ref)))
		if err != nil {
			t.Fatalf("gate must pass for a symlink ref resolving to the evidenced node (locating input): %v", err)
		}
		if eff.preflight == nil || eff.spawn == nil || eff.probe == nil {
			t.Fatalf("effect = %+v, want preflight+spawn+probe", eff)
		}
		for name, args := range map[string][]string{
			"preflight": eff.preflight.Args,
			"spawn":     eff.spawn.Args,
			"probe":     eff.probe.Args,
		} {
			for _, a := range args {
				if a == ref {
					t.Fatalf("%s argv %v carries the caller word form %q: the three legs must re-render the sysfs canonical name, not re-resolve the caller string (symlink re-targeting races every leg)", name, args, ref)
				}
			}
		}
		if got := eff.preflight.Args; fmt.Sprint(got) != fmt.Sprint([]string{"-p", "-o", "export", canonical}) {
			t.Fatalf("preflight argv = %v, want the canonical kernel name %s", got, canonical)
		}
		if got := eff.spawn.Args; fmt.Sprint(got) != fmt.Sprint([]string{canonical}) {
			t.Fatalf("mkfs argv = %v, want the canonical kernel name %s (never any flag)", got, canonical)
		}
		if got := eff.probe.Args; fmt.Sprint(got) != fmt.Sprint([]string{"-p", "-o", "export", canonical}) {
			t.Fatalf("probe argv = %v, want the canonical kernel name %s", got, canonical)
		}
	})
	t.Run("uevent unreadable refuses fail-closed with zero spawn (a disk the helper cannot name)", func(t *testing.T) {
		w := newWorld()
		delete(w.sysfs["8:0"], "uevent")
		w.install(t)
		_, err := formatEntry(t).prepare(mustJSON(t, formatPayload(ref)))
		assertGateRefusal(t, err, ReasonStateUnreadable)
	})
}

// ptrTo 是 FormatPayload 指针的语法糖（gate 以 *FormatPayload 消费）。
func ptrTo(p FormatPayload) *FormatPayload { return &p }

// TestFormatPreflightBlank 钉写前空白重观察腿（naslo-dfua，与 wipe 族写
// 前 FSUUID 匹配门 naslo-n1wb 同机械、期望方向相反）：物理门全过（同一
// rdev/容量/serial）而域闸放行后、mkfs 启动前的窗口里盘上出现可观察签名
// 时，helper typed 拒绝且 mkfs 永不启动；缺席终态（exit 2）是唯一放行词
// 形；读取失败/超时腿按 STATE_UNREADABLE 分词。零破坏性效应 = mkfs 计划
// 从未到达 runner（preflight 是只读观察，可先行）。
func TestFormatPreflightBlank(t *testing.T) {
	device := "/dev/disk/by-id/test-serial"
	const canonical = "/dev/sda" // 探针 argv 的内核规范名（blkid 逐字回显它）
	payload := formatPayload(device)
	world := blankWorld(device)
	world.sysfs["8:0"]["uevent"] = "MAJOR=8\nMINOR=0\nDEVNAME=sda\n"
	world.install(t) // 物理门全过：拒绝只能来自写前空白腿，不是物理门

	t.Run("absent signature is the only pass-through to mkfs", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			{inv: Invocation{ExitCode: 2}}, // blkid：无签名，缺席终态
			{inv: Invocation{ExitCode: 0}}, // mkfs
			{inv: Invocation{ExitCode: 0,
				StdoutTail: "DEVNAME=" + canonical + "\nUUID=fresh\nTYPE=ext4\n"}},
		}}
		srv, _ := formatServer(t, runner)
		if _, err := callFormat(t, srv, payload); err != nil {
			t.Fatalf("a blank preflight must proceed: %v", err)
		}
		if len(runner.plans) != 3 {
			t.Fatalf("runner saw %d plans, want preflight then the mkfs chain", len(runner.plans))
		}
	})

	// 分区节点的 PART_ENTRY_* 簿记不构成使用签名（naslo-5nhu）：内核在
	// 分区设备上恒暴露 PART_ENTRY_SCHEME/TYPE/NUMBER/OFFSET/SIZE——它们
	// 是承载分区的表的事实，不是目标上曾有文件系统的证据。disk-init 链
	// mkpart→mkfs 的窗口内这些键必然在场；实机证据：tests/vm
	// disk-init-vertical 20261022-073115 腿2 全程 422 FORMAT_TARGET_NOT_
	// BLANK。放行词形 = 仅 DEVNAME 自指 + PART_ENTRY_* 簿记。
	t.Run("partition-table bookkeeping on a partition node is not a use signature", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			{inv: Invocation{ExitCode: 0, StdoutTail: "DEVNAME=" + canonical + "\n" +
				"PART_ENTRY_SCHEME=gpt\nPART_ENTRY_TYPE=0fc63daf-8483-4772-8e79-3d69d8477de4\n" +
				"PART_ENTRY_NUMBER=1\nPART_ENTRY_OFFSET=2048\nPART_ENTRY_SIZE=16775168\n" +
				"PART_ENTRY_DISK=8:32\n"}},
			{inv: Invocation{ExitCode: 0}}, // mkfs
			{inv: Invocation{ExitCode: 0,
				StdoutTail: "DEVNAME=" + canonical + "\nUUID=fresh\nTYPE=ext4\n"}},
		}}
		srv, _ := formatServer(t, runner)
		if _, err := callFormat(t, srv, payload); err != nil {
			t.Fatalf("a partition node carrying only partition-table bookkeeping must proceed: %v", err)
		}
		if len(runner.plans) != 3 {
			t.Fatalf("runner saw %d plans, want preflight then the mkfs chain", len(runner.plans))
		}
	})

	// 同一物理节点上内容签名仍然拒绝：PART_ENTRY_* 的豁免不扩大到
	// 文件系统/内容键（TYPE/UUID 并存 = 分区上有过文件系统）。
	cases := []struct {
		name   string
		step   scriptedStep
		reason string
	}{
		{"filesystem appeared after the gate",
			scriptedStep{inv: Invocation{ExitCode: 0,
				StdoutTail: "DEVNAME=" + canonical + "\nUUID=someone\nTYPE=ext4\n"}},
			ReasonFormatTargetNotBlank},
		{"partition node still carrying a filesystem",
			scriptedStep{inv: Invocation{ExitCode: 0,
				StdoutTail: "DEVNAME=" + canonical + "\nPART_ENTRY_SCHEME=gpt\nUUID=used\nTYPE=xfs\n"}},
			ReasonFormatTargetNotBlank},
		{"partition table only",
			scriptedStep{inv: Invocation{ExitCode: 0,
				StdoutTail: "DEVNAME=" + canonical + "\nPTTYPE=gpt\n"}},
			ReasonFormatTargetNotBlank},
		{"foreign devname answering for another device",
			scriptedStep{inv: Invocation{ExitCode: 0,
				StdoutTail: "DEVNAME=/dev/sdz\nUUID=x\nTYPE=ext4\n"}},
			ReasonFormatTargetNotBlank},
		{"malformed export line",
			scriptedStep{inv: Invocation{ExitCode: 0, StdoutTail: "garbage line\n"}},
			ReasonFormatTargetNotBlank},
		{"exit zero with no interpretable export",
			scriptedStep{inv: Invocation{ExitCode: 0}},
			ReasonFormatTargetNotBlank},
		// 读取失败/超时腿（STATE_UNREADABLE）：判不了 ≠ 可以格式化。
		{"preflight fails to start",
			scriptedStep{err: errors.New("blkid vanished")},
			ReasonStateUnreadable},
		{"preflight killed by its declared budget (timeout)",
			scriptedStep{inv: Invocation{Signaled: true, Signal: "killed", Killed: true}},
			ReasonStateUnreadable},
		{"preflight outcome cannot be reaped",
			scriptedStep{inv: Invocation{Uncertain: true, UncertainReason: "not reaped"}},
			ReasonStateUnreadable},
		{"preflight usage error exit",
			scriptedStep{inv: Invocation{ExitCode: 4}},
			ReasonStateUnreadable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &scriptedRunner{steps: []scriptedStep{tc.step}}
			srv, _ := formatServer(t, runner)
			_, err := callFormat(t, srv, payload)
			assertGateRefusal(t, err, tc.reason)
			// 零破坏性效应：只读 preflight 一支计划到达 runner，mkfs 永不启动。
			if len(runner.plans) != 1 {
				t.Fatalf("runner saw %d plans, want the read-only preflight only (mkfs must not start)", len(runner.plans))
			}
			if fmt.Sprint(runner.plans[0].Args) != fmt.Sprint([]string{"-p", "-o", "export", canonical}) {
				t.Fatalf("the single plan must be the read-only blkid observation, got %v", runner.plans[0].Args)
			}
		})
	}
}

// ===== 设备词形（naslo-0vl）：设备引用的解析必须跟随符号链接 =====
//
// /dev/disk/by-id/* 是产品面的标准引用形态，是指向真实设备节点的
// symlink；helper 侧解析必须落到目标节点的事实（与 nasd 侧
// resolveDeviceRefByRdev 的 os.Stat 同语义，两世界一致），悬空 symlink
// 与缺席路径同词形（fs.ErrNotExist → TARGET_DEVICE_ABSENT，fail-closed
// 保持）。生产绑定本身（statDeviceNode/statDeviceKeyPath = 跟随式 stat）
// 用真实文件系统对象钉死，不经 fixture——fixture 替换的正是这个缝，
// 替身无法自证生产绑定。

func TestStatDeviceNodeFollowsSymlinks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Run("device-node stat resolves to the target's facts", func(t *testing.T) {
		fi, err := statDeviceNode(link)
		if err != nil {
			t.Fatalf("stat: %v", err)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("statDeviceNode answered the symlink itself (mode %v), not the resolved node: a by-id ref would be refused as %s", fi.Mode(), ReasonTargetNotBlockDevice)
		}
		if !fi.Mode().IsRegular() {
			t.Fatalf("mode = %v, want the resolved target's facts (regular file)", fi.Mode())
		}
	})
	t.Run("device-key stat resolves to the target's facts", func(t *testing.T) {
		fi, err := statDeviceKeyPath(link)
		if err != nil {
			t.Fatalf("stat: %v", err)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("statDeviceKeyPath answered the symlink itself (mode %v): swap/mountinfo source word forms would mis-key the in-use closure", fi.Mode())
		}
	})
	t.Run("dangling symlink is fs.ErrNotExist (same word form as an absent path)", func(t *testing.T) {
		dangling := filepath.Join(dir, "dangling")
		if err := os.Symlink(filepath.Join(dir, "gone"), dangling); err != nil {
			t.Fatal(err)
		}
		if _, err := statDeviceNode(dangling); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("err = %v, want fs.ErrNotExist (the gate's fail-closed %s arm)", err, ReasonTargetDeviceAbsent)
		}
		if _, err := statDeviceKeyPath(dangling); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("err = %v, want fs.ErrNotExist", err)
		}
	})
}

// TestFormatGateDanglingSymlinkRefusesDeviceAbsent:悬空 by-id 引用在门里
// 答 TARGET_DEVICE_ABSENT（可证明不指目标），不是 TARGET_NOT_BLOCK_DEVICE
// ——词形跟随之前 Lstat 会把 symlink 自身答成"存在但不是块设备"，与 nasd
// 侧"悬空 = NotExist"的分类不一致。真实文件系统对象；悬空臂在 stat 一步
// 就拒，sysfs/挂载表缝一步都够不到。
func TestFormatGateDanglingSymlinkRefusesDeviceAbsent(t *testing.T) {
	dir := t.TempDir()
	dangling := filepath.Join(dir, "dangling-by-id")
	if err := os.Symlink(filepath.Join(dir, "gone-node"), dangling); err != nil {
		t.Fatal(err)
	}
	err := gateFormatTarget(ptrTo(formatPayload(dangling)))
	assertGateRefusal(t, err, ReasonTargetDeviceAbsent)
}

// TestFormatGateSymlinkWordForms:fixture 建模 os.Stat 语义（解析到目标
// 节点的事实）后，门对 by-id 词形的裁决——放行腿跑在真实节点的身份上，
// 悬空/异体/身份漂移臂逐条 fail-closed。生产绑定"确实跟随"由
// TestStatDeviceNodeFollowsSymlinks 单独钉死，fixture 不重复承载。
func TestFormatGateSymlinkWordForms(t *testing.T) {
	t.Run("by-id symlink to the evidenced node passes on the resolved identity", func(t *testing.T) {
		device := "/dev/disk/by-id/test-serial"
		w := blankWorld(device)
		w.symlinks = map[string]string{device: "/dev/sda"}
		w.nodes["/dev/sda"] = fakeFileInfo{name: "sda", mode: os.ModeDevice | 0o660, rdev: majorMinorToRdev(8, 0)}
		w.install(t)
		if err := gateFormatTarget(ptrTo(formatPayload(device))); err != nil {
			t.Fatalf("gate refused a by-id ref resolving to the evidenced node: %v", err)
		}
	})
	t.Run("by-id symlink resolving to another disk refuses on the resolved rdev", func(t *testing.T) {
		device := "/dev/disk/by-id/test-serial"
		w := blankWorld(device)
		w.symlinks = map[string]string{device: "/dev/sdb"}
		w.nodes["/dev/sdb"] = fakeFileInfo{name: "sdb", mode: os.ModeDevice | 0o660, rdev: majorMinorToRdev(8, 16)}
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetIdentityMismatch)
	})
	t.Run("by-id symlink resolving to a non-node refuses", func(t *testing.T) {
		device := "/dev/disk/by-id/test-serial"
		w := blankWorld(device)
		w.symlinks = map[string]string{device: "/etc/hostname"}
		w.nodes["/etc/hostname"] = fakeFileInfo{name: "hostname", mode: 0o644}
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetNotBlockDevice)
	})
	t.Run("dangling by-id symlink (fixture mode) refuses as device absent", func(t *testing.T) {
		device := "/dev/disk/by-id/test-serial"
		w := blankWorld(device)
		w.symlinks = map[string]string{device: "/dev/gone"}
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetDeviceAbsent)
	})
	t.Run("swap entry in symlink word form hits the in-use closure", func(t *testing.T) {
		// /proc/swaps 与 mountinfo 超块段的源也可以是 symlink 词形;解析到
		// 真实节点的设备键,占用复核才接得住。
		device := "/dev/disk/by-id/test-serial"
		w := blankWorld(device)
		w.nodes["/dev/sda"] = fakeFileInfo{name: "sda", mode: os.ModeDevice | 0o660, rdev: majorMinorToRdev(8, 0)}
		w.swaps = "Filename\t\t\t\tType\t\tSize\tUsed\tPriority\n/dev/disk/by-id/swap-part\t partition\t1024\t0\t-2\n"
		w.symlinks = map[string]string{"/dev/disk/by-id/swap-part": "/dev/sda"}
		w.install(t)
		err := gateFormatTarget(ptrTo(formatPayload(device)))
		assertGateRefusal(t, err, ReasonTargetInUse)
	})
}
