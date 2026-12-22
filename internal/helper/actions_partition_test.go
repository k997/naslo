package helper

// disk.partition.* 动作族的钉测（naslo-n15i）：argv 渲染纯函数、注册表
// 编译期边界、payload 词形/证据形状、目标盘二次核验门（worldFixture 注
// 入）、sfdisk -d 读回解析（含真实 parted/sfdisk 二进制竖切——纪律 9：
// 解析对着真实工具的输出钉，不凭文档想象）、以及经真实服务端的全链三
// 态（scriptedRunner，不执行任何真实 parted）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// partitionPayload 是合法证据段的样板（对准 blankWorld 的 8:0 事实）。
func partitionEvidence(device string) PartitionEvidence {
	return PartitionEvidence{
		Device: device, MajorMinor: "8:0", Serial: "serial-a", SizeBytes: 2048 * 512,
	}
}

func TestPartitionArgvPinned(t *testing.T) {
	// argv 渲染纯函数：词形逐字钉死。任何强制/忽略类旗标都是本族的
	// 红线回归（parted -s 脚本词形 + mkpart 的 -a optimal 对齐声明之外
	// 不得多一个词）。
	device := "/dev/sdb"
	if got := mklabelArgv(device, "gpt"); fmt.Sprint(got) != fmt.Sprint([]string{"-s", device, "mklabel", "gpt"}) {
		t.Fatalf("mklabelArgv = %v", got)
	}
	if got := mklabelArgv(device, "dos"); fmt.Sprint(got) != fmt.Sprint([]string{"-s", device, "mklabel", "msdos"}) {
		t.Fatalf("mklabelArgv dos = %v (parted's tool word for MBR is msdos, real-binary pinned)", got)
	}
	// GPT 方案带分区名（payload 携带的现铸唯一词形,naslo-0cbx:固定
	// PARTLABEL 跨盘碰撞——跨盘绝不复用同一词形）；MBR 的对应参数是类型
	// 词 primary（payload 名词对 dos 不渲染）。0%→100% 是整盘单分区方案
	// 的固定词形。
	if got := mkpartArgv(device, "gpt", "naslo-0cb90cb90cb90cb9"); fmt.Sprint(got) != fmt.Sprint([]string{"-s", "-a", "optimal", device, "mkpart", "naslo-0cb90cb90cb90cb9", "0%", "100%"}) {
		t.Fatalf("mkpartArgv gpt = %v", got)
	}
	if got := mkpartArgv(device, "dos", ""); fmt.Sprint(got) != fmt.Sprint([]string{"-s", "-a", "optimal", device, "mkpart", "primary", "0%", "100%"}) {
		t.Fatalf("mkpartArgv dos = %v", got)
	}
	if got := rmArgv(device, 2); fmt.Sprint(got) != fmt.Sprint([]string{"-s", device, "rm", "2"}) {
		t.Fatalf("rmArgv = %v", got)
	}
	for _, argv := range [][]string{mklabelArgv(device, "gpt"), mkpartArgv(device, "gpt", "naslo-0cb90cb90cb90cb9"), rmArgv(device, 1)} {
		for _, arg := range argv {
			switch arg {
			case "-f", "-F", "-I", "--force", "--ignored":
				t.Fatalf("partition argv carries a force flag: %v", argv)
			}
		}
	}
}

func TestPartitionRegistryBoundary(t *testing.T) {
	t.Run("full family registers exactly three actions", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		registered, err := r.RegisterPartitionFamily(PartitionTools{
			ProbeTool:  fakeTool(t, dir, "sfdisk"),
			PartedTool: fakeTool(t, dir, "parted"),
		})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		want := []string{ActionPartitionMkLabel, ActionPartitionMkPart, ActionPartitionRm}
		if fmt.Sprint(registered) != fmt.Sprint(want) {
			t.Fatalf("registered = %v, want %v", registered, want)
		}
		if fmt.Sprint(r.Types()) != fmt.Sprint(want) {
			t.Fatalf("Types() = %v (the machine-checkable boundary statement)", r.Types())
		}
	})
	t.Run("missing parted drops the whole family", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		registered, err := r.RegisterPartitionFamily(PartitionTools{
			ProbeTool:  fakeTool(t, dir, "sfdisk"),
			PartedTool: "",
		})
		if err != nil || registered != nil || len(r.Types()) != 0 {
			t.Fatalf("family registered without its tool: %v err=%v", r.Types(), err)
		}
	})
	t.Run("missing sfdisk probe drops the whole family (no read-back, no partition)", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		registered, err := r.RegisterPartitionFamily(PartitionTools{
			ProbeTool:  "",
			PartedTool: fakeTool(t, dir, "parted"),
		})
		if err != nil || registered != nil || len(r.Types()) != 0 {
			t.Fatalf("family registered without its observation probe: %v err=%v", r.Types(), err)
		}
	})
	t.Run("absent parted file drops the family (honest absence)", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		registered, err := r.RegisterPartitionFamily(PartitionTools{
			ProbeTool:  fakeTool(t, dir, "sfdisk"),
			PartedTool: filepath.Join(dir, "no-such-parted"),
		})
		if err != nil || registered != nil || len(r.Types()) != 0 {
			t.Fatalf("absent tool must not register: %v err=%v", r.Types(), err)
		}
	})
	t.Run("relative tool path is a boot config error", func(t *testing.T) {
		r := NewRegistry()
		_, err := r.RegisterPartitionFamily(PartitionTools{
			ProbeTool:  "/sbin/sfdisk",
			PartedTool: "parted",
		})
		if !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want HELPER_CONFIG_INVALID", err)
		}
	})
	t.Run("label vocabulary is the closed gpt/dos set", func(t *testing.T) {
		for _, label := range []string{"gpt", "dos"} {
			if !PartitionLabelSupported(label) {
				t.Fatalf("label %q must be supported", label)
			}
		}
		for _, label := range []string{"GPT", "MBR", "", "amiga", "mac", "gpt "} {
			if PartitionLabelSupported(label) {
				t.Fatalf("label %q must be outside the vocabulary", label)
			}
		}
	})
}

func TestPartitionPayloadValidation(t *testing.T) {
	ev := partitionEvidence("/dev/disk/by-id/test-serial")
	t.Run("well-formed payloads pass", func(t *testing.T) {
		mk := PartitionMkLabelPayload{PartitionEvidence: ev, Label: "gpt"}
		if err := mk.validate(); err != nil {
			t.Fatalf("mklabel validate: %v", err)
		}
		mp := PartitionMkPartPayload{PartitionEvidence: ev, Label: "dos"}
		if err := mp.validate(); err != nil {
			t.Fatalf("mkpart validate: %v", err)
		}
		mpGpt := PartitionMkPartPayload{PartitionEvidence: ev, Label: "gpt", Name: "naslo-0cb90cb90cb90cb9"}
		if err := mpGpt.validate(); err != nil {
			t.Fatalf("mkpart gpt validate: %v", err)
		}
		rm := PartitionRmPayload{PartitionEvidence: ev, Number: 1}
		if err := rm.validate(); err != nil {
			t.Fatalf("rm validate: %v", err)
		}
	})
	t.Run("label outside the closed vocabulary refuses", func(t *testing.T) {
		mk := PartitionMkLabelPayload{PartitionEvidence: ev, Label: "MBR"}
		err := mk.validate()
		if err == nil {
			t.Fatalf("validate passed, want %s refusal", ReasonPartitionLabelUnsupported)
		}
		assertGateRefusal(t, err, ReasonPartitionLabelUnsupported)
	})
	t.Run("gpt partition name must carry the minted product word shape", func(t *testing.T) {
		// naslo-0cbx:分区名是 by-partlabel 稳定引用的键,固定词形跨盘碰撞
		// ——本族只收链内现铸的唯一词形(naslo- + 16 小写 hex);词表外
		// (含旧固定词 naslo-p1)一律拒绝,绝不静默渲染进 argv。
		for _, name := range []string{
			"", "naslo-p1", "naslo-short", "naslo-0CB90CB90CB90CB9",
			"naslo-0cb90cb90cb90cb", "naslo-0cb90cb90cb90cb99",
			"partlabel", "naslo-0cb90cb90cb90cbg",
		} {
			mp := PartitionMkPartPayload{PartitionEvidence: ev, Label: "gpt", Name: name}
			err := mp.validate()
			if err == nil {
				t.Fatalf("partition name %q must be refused", name)
			}
			assertGateRefusal(t, err, ReasonPartitionNameInvalid)
		}
	})
	t.Run("dos partition name must stay empty", func(t *testing.T) {
		mp := PartitionMkPartPayload{PartitionEvidence: ev, Label: "dos", Name: "naslo-0cb90cb90cb90cb9"}
		err := mp.validate()
		if err == nil {
			t.Fatalf("a named partition with an MBR table must be refused")
		}
		assertGateRefusal(t, err, ReasonPartitionNameInvalid)
	})
	t.Run("minted word shape is accepted verbatim", func(t *testing.T) {
		if !ValidGPTPartitionName("naslo-0cb90cb90cb90cb9") {
			t.Fatalf("the minted word shape must validate")
		}
	})
	t.Run("evidence shape legs mirror the format family", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*PartitionEvidence)
			reason string
		}{
			{"relative device", func(p *PartitionEvidence) { p.Device = "sda" }, ReasonPathNotAbsolute},
			{"at-sign in device", func(p *PartitionEvidence) { p.Device = "/dev/disk/by-id/a@b" }, ReasonPathForbiddenChars},
			{"bad major:minor", func(p *PartitionEvidence) { p.MajorMinor = "sda" }, ReasonTargetIdentityMismatch},
			{"zero size", func(p *PartitionEvidence) { p.SizeBytes = 0 }, ReasonTargetIdentityMismatch},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				payload := ev
				tc.mutate(&payload)
				mk := PartitionMkLabelPayload{PartitionEvidence: payload, Label: "gpt"}
				err := mk.validate()
				if err == nil {
					t.Fatalf("validate passed, want %s refusal", tc.reason)
				}
				assertGateRefusal(t, err, tc.reason)
			})
		}
	})
	t.Run("rm partition number is 1-based", func(t *testing.T) {
		rm := PartitionRmPayload{PartitionEvidence: ev, Number: 0}
		err := rm.validate()
		if err == nil {
			t.Fatalf("validate passed, want a zero-number refusal")
		}
		assertGateRefusal(t, err, ReasonTargetIdentityMismatch)
	})
}

func TestPartitionTargetGate(t *testing.T) {
	device := "/dev/disk/by-id/test-serial"
	t.Run("clean blank disk passes", func(t *testing.T) {
		w := blankWorld(device)
		w.install(t)
		p := partitionEvidence(device)
		if err := gateBlockTarget(p.Device, p.MajorMinor, p.Serial, p.SizeBytes); err != nil {
			t.Fatalf("gate refused a clean blank disk: %v", err)
		}
	})
	t.Run("mounted closure refuses as TARGET_IN_USE", func(t *testing.T) {
		w := blankWorld(device)
		w.mountinfo = "22 1 8:1 / /mnt/data rw - ext4 /dev/sda1 rw\n"
		w.install(t)
		p := partitionEvidence(device)
		err := gateBlockTarget(p.Device, p.MajorMinor, p.Serial, p.SizeBytes)
		assertGateRefusal(t, err, ReasonTargetInUse)
	})
	t.Run("identity drift refuses", func(t *testing.T) {
		w := blankWorld(device)
		w.sysfs["8:0"]["size"] = "4096\n"
		w.install(t)
		p := partitionEvidence(device)
		err := gateBlockTarget(p.Device, p.MajorMinor, p.Serial, p.SizeBytes)
		assertGateRefusal(t, err, ReasonTargetIdentityMismatch)
	})
}

func TestPartitionCanonicalDevice(t *testing.T) {
	t.Run("renders the kernel DEVNAME", func(t *testing.T) {
		w := blankWorld("/dev/disk/by-id/test-serial")
		w.sysfs["8:0"]["uevent"] = "MAJOR=8\nMINOR=0\nDEVNAME=sdb\n"
		w.install(t)
		got, err := canonicalDevice("8:0")
		if err != nil || got != "/dev/sdb" {
			t.Fatalf("canonicalDevice = %q err=%v, want /dev/sdb", got, err)
		}
	})
	t.Run("unreadable uevent refuses fail-closed", func(t *testing.T) {
		w := blankWorld("/dev/disk/by-id/test-serial")
		w.install(t) // fixture 没有 uevent 叶子
		_, err := canonicalDevice("8:0")
		assertGateRefusal(t, err, ReasonStateUnreadable)
	})
	t.Run("uevent without DEVNAME refuses fail-closed", func(t *testing.T) {
		w := blankWorld("/dev/disk/by-id/test-serial")
		w.sysfs["8:0"]["uevent"] = "MAJOR=8\nMINOR=0\n"
		w.install(t)
		_, err := canonicalDevice("8:0")
		assertGateRefusal(t, err, ReasonStateUnreadable)
	})
}

func TestParseSfdiskDump(t *testing.T) {
	t.Run("gpt single entry", func(t *testing.T) {
		dump, err := parseSfdiskDump(strings.Join([]string{
			"label: gpt",
			"label-id: F37F9B4A-EAAE-4778-9D44-DE09E5E5F683",
			"device: /dev/sdb",
			"unit: sectors",
			"first-lba: 2048",
			"last-lba: 131038",
			"sector-size: 512",
			"",
			"/dev/sdb1 : start=        2048, size=      128512, type=0FC63DAF-8483-4772-8E79-3D69D8477DE4, uuid=0EB1B013-435E-4218-9ACF-97657EFD0B3D, name=\"naslo-p1\"",
			"",
		}, "\n"))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if dump.Label != "gpt" || dump.Device != "/dev/sdb" || len(dump.Entries) != 1 {
			t.Fatalf("dump = %+v", dump)
		}
		e := dump.Entries[0]
		if e.NodePath != "/dev/sdb1" || e.Number != 1 || e.StartSector != 2048 || e.SizeSector != 128512 {
			t.Fatalf("entry = %+v", e)
		}
	})
	t.Run("dos entry without a name parses and numbers by trailing digits", func(t *testing.T) {
		dump, err := parseSfdiskDump(strings.Join([]string{
			"label: dos",
			"label-id: 0xa015817a",
			"device: /dev/sdc",
			"unit: sectors",
			"/dev/sdc1 : start=        2048, size=      126976, type=83",
		}, "\n"))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if dump.Label != "dos" || len(dump.Entries) != 1 || dump.Entries[0].Number != 1 {
			t.Fatalf("dump = %+v", dump)
		}
	})
	t.Run("nvme partition naming numbers by the trailing segment", func(t *testing.T) {
		dump, err := parseSfdiskDump(strings.Join([]string{
			"label: gpt",
			"device: /dev/nvme0n1",
			"unit: sectors",
			"/dev/nvme0n1p2 : start=        4096, size=      999680, type=0FC63DAF-8483-4772-8E79-3D69D8477DE4",
		}, "\n"))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if len(dump.Entries) != 1 || dump.Entries[0].Number != 2 || dump.Entries[0].NodePath != "/dev/nvme0n1p2" {
			t.Fatalf("dump = %+v", dump)
		}
	})
	t.Run("empty table parses with zero entries", func(t *testing.T) {
		dump, err := parseSfdiskDump("label: gpt\ndevice: /dev/sdb\nunit: sectors\nfirst-lba: 2048\n")
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if dump.Label != "gpt" || len(dump.Entries) != 0 {
			t.Fatalf("dump = %+v", dump)
		}
	})
	t.Run("missing label line is a refusal", func(t *testing.T) {
		if _, err := parseSfdiskDump("device: /dev/sdb\nunit: sectors\n"); err == nil {
			t.Fatalf("parse must refuse a dump without a label")
		}
	})
	t.Run("foreign label vocabulary is a refusal", func(t *testing.T) {
		if _, err := parseSfdiskDump("label: amiga\ndevice: /dev/sdb\n"); err == nil {
			t.Fatalf("parse must refuse a label outside the family vocabulary")
		}
	})
	t.Run("entry with start but no size is a refusal", func(t *testing.T) {
		_, err := parseSfdiskDump("label: gpt\n/dev/sdb1 : start=2048, type=0FC63DAF\n")
		if err == nil {
			t.Fatalf("parse must refuse an entry without its size leg")
		}
	})
	t.Run("entry node without a trailing number is a refusal", func(t *testing.T) {
		_, err := parseSfdiskDump("label: gpt\n/dev/sdb : start=2048, size=128512, type=x\n")
		if err == nil {
			t.Fatalf("parse must refuse an entry without a partition number")
		}
	})
}

// TestPartitionParseAgainstRealBinaries 是解析腿的真实二进制竖切（纪律
// 9）：真实 parted 建表/建分区、真实 sfdisk -d 读回，parseSfdiskDump 对
// 着真实输出认账。文件回环镜像即可，不需要 root/losetup（parted/sfdisk
// 对常规文件照常工作）；宿主缺 parted/sfdisk 时跳过并留痕（环境门，
// journal_vertical_test.go 同姿势）。
func TestPartitionParseAgainstRealBinaries(t *testing.T) {
	parted := findBin(t, "parted", "/usr/sbin/parted", "/sbin/parted")
	sfdisk := findBin(t, "sfdisk", "/usr/sbin/sfdisk", "/sbin/sfdisk")

	for _, label := range []string{"gpt", "dos"} {
		t.Run("real "+label+" round trip", func(t *testing.T) {
			img := filepath.Join(t.TempDir(), "disk.img")
			if err := os.WriteFile(img, make([]byte, 64<<20), 0o644); err != nil {
				t.Fatal(err)
			}
			runBin := func(args ...string) string {
				t.Helper()
				cmd := exec.Command(parted, append([]string{"-s"}, args...)...)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("parted %v: %v\n%s", args, err, out)
				}
				return string(out)
			}
			// parted 的工具词:MBR 是 msdos(实机钉:parted 对 "dos" 答
			// 「无效的字组」);sfdisk 读回词仍是 dos。
			partedWord := map[string]string{"gpt": "gpt", "dos": "msdos"}[label]
			runBin(img, "mklabel", partedWord)
			// 建表后：零条目。
			dump := realSfdiskDump(t, sfdisk, img)
			if dump.Label != label || len(dump.Entries) != 0 {
				t.Fatalf("after mklabel: label=%q entries=%d, want %q/0", dump.Label, len(dump.Entries), label)
			}
			// 分区名用产品现铸词形(naslo-0cbx):真实 parted 对名字参数的
			// 接受性随本竖切持续作证(旧固定词 naslo-p1 已退出产品词形)。
			runBin("-a", "optimal", img, "mkpart", map[string]string{"gpt": "naslo-0cb90cb90cb90cb9", "dos": "primary"}[label], "0%", "100%")
			dump = realSfdiskDump(t, sfdisk, img)
			if dump.Label != label || len(dump.Entries) != 1 {
				t.Fatalf("after mkpart: label=%q entries=%d, want %q/1", dump.Label, len(dump.Entries), label)
			}
			e := dump.Entries[0]
			if e.StartSector <= 0 || e.SizeSector <= 0 {
				t.Fatalf("entry extents = %+v; a partition without extents is not a created partition", e)
			}
			if e.Number != 1 {
				t.Fatalf("entry number = %d, want 1", e.Number)
			}
			// 删除腿：条目缺席。
			runBin(img, "rm", "1")
			dump = realSfdiskDump(t, sfdisk, img)
			if len(dump.Entries) != 0 {
				t.Fatalf("after rm: entries=%d, want 0", len(dump.Entries))
			}
		})
	}
}

func realSfdiskDump(t *testing.T, sfdisk, img string) partitionTableDump {
	t.Helper()
	out, err := exec.Command(sfdisk, "-d", img).Output()
	if err != nil {
		t.Fatalf("sfdisk -d %s: %v", img, err)
	}
	dump, err := parseSfdiskDump(string(out))
	if err != nil {
		t.Fatalf("parse real sfdisk output %q: %v", string(out), err)
	}
	return dump
}

func findBin(t *testing.T, name string, paths ...string) string {
	t.Helper()
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	t.Skipf("no %s binary on this host; the real-binary pin needs it (environment gate, honestly skipped)", name)
	return ""
}

// partitionServer 起一个只注册分区族的真服务端（假 runner、假工具）。
func partitionServer(t *testing.T, runner Runner) *Server {
	t.Helper()
	dir := t.TempDir()
	r := NewRegistry()
	if _, err := r.RegisterPartitionFamily(PartitionTools{
		ProbeTool:  fakeTool(t, dir, "sfdisk"),
		PartedTool: fakeTool(t, dir, "parted"),
	}); err != nil {
		t.Fatalf("register partition family: %v", err)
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
	return srv
}

func TestPartitionEndToEndThreeStates(t *testing.T) {
	device := "/dev/disk/by-id/test-serial"
	world := blankWorld(device)
	world.sysfs["8:0"]["uevent"] = "MAJOR=8\nMINOR=0\nDEVNAME=sdb\n"
	world.install(t) // 门的事实缝在进程级：真服务端在同一个进程里复核

	emptyGPT := "label: gpt\ndevice: /dev/sdb\nunit: sectors\nfirst-lba: 2048\n"
	oneEntryGPT := "label: gpt\ndevice: /dev/sdb\nunit: sectors\n" +
		"/dev/sdb1 : start=        2048, size=      128512, type=0FC63DAF-8483-4772-8E79-3D69D8477DE4\n"

	t.Run("mklabel observed success answers the sfdisk-read receipt", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			{inv: Invocation{ExitCode: 0}},                       // parted mklabel
			{inv: Invocation{ExitCode: 0, StdoutTail: emptyGPT}}, // sfdisk -d
		}}
		srv := partitionServer(t, runner)
		client := NewClient(srv.SocketPath())
		raw, err := client.Call(context.Background(), ActionPartitionMkLabel, PartitionMkLabelPayload{
			PartitionEvidence: partitionEvidence(device), Label: "gpt",
		})
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		var result PartitionMkLabelResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("decode result %s: %v", raw, err)
		}
		if result.Label != "gpt" || result.MajorMinor != "8:0" {
			t.Fatalf("receipt = %+v", result)
		}
		plans := runner.plans
		if len(plans) != 2 {
			t.Fatalf("spawn plans = %d, want mklabel+probe", len(plans))
		}
		// argv 前门复核：设备词是内核规范名（uevent DEVNAME），不是引用。
		if got := plans[0].Args; fmt.Sprint(got) != fmt.Sprint([]string{"-s", "/dev/sdb", "mklabel", "gpt"}) {
			t.Fatalf("mklabel argv = %v, want the canonical kernel name", got)
		}
		if fmt.Sprint(plans[1].Args) != fmt.Sprint([]string{"-d", "/dev/sdb"}) {
			t.Fatalf("probe argv = %v", plans[1].Args)
		}
	})

	t.Run("mkpart observed success answers the entry receipt", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			{inv: Invocation{ExitCode: 0}},                          // parted mkpart
			{inv: Invocation{ExitCode: 0, StdoutTail: oneEntryGPT}}, // sfdisk -d
		}}
		srv := partitionServer(t, runner)
		client := NewClient(srv.SocketPath())
		raw, err := client.Call(context.Background(), ActionPartitionMkPart, PartitionMkPartPayload{
			PartitionEvidence: partitionEvidence(device), Label: "gpt", Name: "naslo-0cb90cb90cb90cb9",
		})
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		var result PartitionMkPartResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("decode result %s: %v", raw, err)
		}
		if result.NodePath != "/dev/sdb1" || result.Number != 1 || result.StartSector != 2048 || result.SizeSector != 128512 {
			t.Fatalf("receipt = %+v", result)
		}
	})

	t.Run("rm observed success confirms the absence", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			{inv: Invocation{ExitCode: 0}},                       // parted rm
			{inv: Invocation{ExitCode: 0, StdoutTail: emptyGPT}}, // sfdisk -d
		}}
		srv := partitionServer(t, runner)
		client := NewClient(srv.SocketPath())
		raw, err := client.Call(context.Background(), ActionPartitionRm, PartitionRmPayload{
			PartitionEvidence: partitionEvidence(device), Number: 1,
		})
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		var result PartitionRmResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("decode result %s: %v", raw, err)
		}
		if !true || result.Removed != 1 {
			t.Fatalf("receipt = %+v", result)
		}
	})

	t.Run("probe read-back that does not confirm folds to UNCERTAIN", func(t *testing.T) {
		// mklabel 后 sfdisk 仍读到旧表（或表词不符）：parted exit 0 不是
		// 证据——读回不认账一律结果不明。
		runner := &scriptedRunner{steps: []scriptedStep{
			{inv: Invocation{ExitCode: 0}},
			{inv: Invocation{ExitCode: 0, StdoutTail: oneEntryGPT}}, // 表里有一条分区:不是空表
		}}
		srv := partitionServer(t, runner)
		client := NewClient(srv.SocketPath())
		_, err := client.Call(context.Background(), ActionPartitionMkLabel, PartitionMkLabelPayload{
			PartitionEvidence: partitionEvidence(device), Label: "gpt",
		})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeInvocationUncertain {
			t.Fatalf("err = %v, want %s", err, CodeInvocationUncertain)
		}
		if e.Details["reason"] != ReasonPostPartitionUnproven {
			t.Fatalf("reason = %v, want %s", e.Details["reason"], ReasonPostPartitionUnproven)
		}
	})

	t.Run("parted observed failure is a terminal INVOCATION_FAILED", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			{inv: Invocation{ExitCode: 1, StderrTail: "parted: error"}},
		}}
		srv := partitionServer(t, runner)
		client := NewClient(srv.SocketPath())
		_, err := client.Call(context.Background(), ActionPartitionMkLabel, PartitionMkLabelPayload{
			PartitionEvidence: partitionEvidence(device), Label: "gpt",
		})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeInvocationFailed {
			t.Fatalf("err = %v, want %s", err, CodeInvocationFailed)
		}
	})

	t.Run("gate refusal fires before any spawn", func(t *testing.T) {
		world := blankWorld(device)
		world.mountinfo = "22 1 8:1 /mnt/x rw - ext4 /dev/sda1 rw\n"
		world.install(t)
		runner := &scriptedRunner{}
		srv := partitionServer(t, runner)
		client := NewClient(srv.SocketPath())
		_, err := client.Call(context.Background(), ActionPartitionMkPart, PartitionMkPartPayload{
			PartitionEvidence: partitionEvidence(device), Label: "gpt", Name: "naslo-0cb90cb90cb90cb9",
		})
		assertGateRefusal(t, err, ReasonTargetInUse)
		if len(runner.plans) != 0 {
			t.Fatalf("gate refusal must not spawn: %v", runner.plans)
		}
	})
}
