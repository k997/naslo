package hw

// Coverage 折叠与 sysfs 源的测试：部分探测失败不假装 FULL（缺哪项在
// SourceErrs 可查）；两主源都失败才是 FAILED；ENOENT = 合法缺席；退化
// 信号是轴自己的证据（记入 DegradationErrs，不降 Coverage）；计数缺席
// 保持 Unknown（nil，不填零）。全部 IO 走注入 seam——测试不触碰真实设备。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"syscall"
	"testing"
)

// deviceTreeFixture 是一个真实感的三盘 lsblk 答案：sda 带 ext4 根分区与
// swap 分区，sdb 组进 md 阵列（其分区在树上是 md0 的孩子），sdc 空盘，
// 外加一个伪装成 disk 的 zram0。
const deviceTreeFixture = `{"blockdevices":[
	{"name":"sda","maj:min":"8:0","type":"disk","size":8589934592,"ro":false,
	 "children":[
	   {"name":"sda1","maj:min":"8:1","type":"part","size":6442450944,"fstype":"ext4","uuid":"uuid-root","label":"rootfs"},
	   {"name":"sda2","maj:min":"8:2","type":"part","size":2147483648,"fstype":"swap"}]},
	{"name":"sdb","maj:min":"8:16","type":"disk","size":8589934592,"ro":false,
	 "children":[
	   {"name":"md0","maj:min":"9:0","type":"md","size":4294967296,
	    "children":[
	      {"name":"sdb1","maj:min":"8:17","type":"part","size":4294967296,"fstype":"ext4","uuid":"uuid-md"}]}]},
	{"name":"sdc","maj:min":"8:32","type":"disk","size":8589934592,"ro":false},
	{"name":"zram0","maj:min":"252:0","type":"disk","size":2147483648,"ro":false}
]}`

// seamSwap 安装罐头 seam 并在 cleanup 时恢复。
func seamSwap(t *testing.T, mounts func() ([]Mount, error), sysfs func(string) ([]byte, error),
	readLink func(string) (string, error)) {
	t.Helper()
	oldMounts, oldSysfs, oldLink := readMountinfoFn, sysfsReadFile, sysfsReadLink
	readMountinfoFn, sysfsReadFile, sysfsReadLink = mounts, sysfs, readLink
	t.Cleanup(func() {
		readMountinfoFn, sysfsReadFile, sysfsReadLink = oldMounts, oldSysfs, oldLink
	})
}

// okMounts 用 btrfs 挂载做绿基线：ext4 错误计数源对它不适用（不是错误、
// 无事实），让各测试只面对自己注入的源。需要 ext4 源的测试自建挂载。
func okMounts() ([]Mount, error) {
	return []Mount{{Device: "8:1", MountPoint: "/", Fstype: "btrfs"}}, nil
}

func ext4Mounts() ([]Mount, error) {
	return []Mount{{Device: "8:1", MountPoint: "/", Fstype: "ext4"}}, nil
}

func absentSysfs(string) ([]byte, error) { return nil, fs.ErrNotExist }

func absentReadLink(string) (string, error) { return "", fs.ErrNotExist }

func brokenMounts() ([]Mount, error) { return nil, errors.New("mountinfo unreadable") }

// hasSourceErr 报告 SourceErrs 里是否有以 prefix 开头的源记录（缺哪项可查）。
func hasSourceErr(obs *Observation, prefix string) bool {
	for _, se := range obs.SourceErrs {
		if strings.HasPrefix(se.Source, prefix) {
			return true
		}
	}
	return false
}

// TestObserveCoverageFold 钉死统一观察的 Coverage 折叠：每行只允许一个
// 主源失败 → PARTIAL（另一主源的子集必须保留）；两主源都失败 → FAILED；
// 辅助源（statfs/ioerrors）失败 → PARTIAL；全绿 → FULL。
func TestObserveCoverageFold(t *testing.T) {
	t.Run("all sources green is FULL", func(t *testing.T) {
		seamSwap(t, okMounts, absentSysfs, absentReadLink)
		r := &Real{Runner: &recordingRunner{stdout: []byte(deviceTreeFixture)}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		if obs.Coverage != CoverageFull || len(obs.SourceErrs) != 0 {
			t.Fatalf("coverage = %s errs = %v, want FULL with no source errors", obs.Coverage, obs.SourceErrs)
		}
	})
	t.Run("mountinfo gap keeps the topology as PARTIAL", func(t *testing.T) {
		seamSwap(t, brokenMounts, absentSysfs, absentReadLink)
		r := &Real{Runner: &recordingRunner{stdout: []byte(deviceTreeFixture)}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		if obs.Coverage != CoveragePartial || len(obs.Nodes) == 0 {
			t.Fatalf("coverage = %s nodes = %d, want PARTIAL with the device set", obs.Coverage, len(obs.Nodes))
		}
		if !hasSourceErr(obs, SourceMountinfo) {
			t.Fatalf("no mountinfo source error: %v", obs.SourceErrs)
		}
	})
	t.Run("lsblk gap keeps the mounts as PARTIAL", func(t *testing.T) {
		seamSwap(t, okMounts, absentSysfs, absentReadLink)
		r := &Real{Runner: &recordingRunner{err: errors.New("lsblk exploded")}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		if obs.Coverage != CoveragePartial || len(obs.Mounts) == 0 {
			t.Fatalf("coverage = %s mounts = %d, want PARTIAL with the mount subset", obs.Coverage, len(obs.Mounts))
		}
		if !hasSourceErr(obs, SourceLSBLK) {
			t.Fatalf("no lsblk source error: %v", obs.SourceErrs)
		}
	})
	t.Run("both primary sources failed is FAILED", func(t *testing.T) {
		seamSwap(t, brokenMounts, absentSysfs, absentReadLink)
		r := &Real{Runner: &recordingRunner{err: errors.New("lsblk exploded")}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		if obs.Coverage != CoverageFailed {
			t.Fatalf("coverage = %s, want FAILED (nothing judgeable)", obs.Coverage)
		}
		if len(obs.Mounts) != 0 || len(obs.Nodes) != 0 {
			t.Fatalf("a FAILED scan fabricates no facts: mounts=%d nodes=%d", len(obs.Mounts), len(obs.Nodes))
		}
	})
	t.Run("statfs failure degrades to PARTIAL and keeps Space nil", func(t *testing.T) {
		seamSwap(t, okMounts, absentSysfs, absentReadLink)
		oldStatfs := statfsFn
		statfsFn = func(string, *syscall.Statfs_t) error { return errors.New("stale file handle") }
		t.Cleanup(func() { statfsFn = oldStatfs })
		r := &Real{Runner: &recordingRunner{stdout: []byte(deviceTreeFixture)}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		if obs.Coverage != CoveragePartial {
			t.Fatalf("coverage = %s, want PARTIAL (an auxiliary source failed)", obs.Coverage)
		}
		if !hasSourceErr(obs, SourceStatfs+":") {
			t.Fatalf("no per-mount statfs source error: %v", obs.SourceErrs)
		}
		if obs.Mounts[0].Space != nil {
			t.Fatalf("space = %+v, want nil (Unknown — never zero, never healthy)", obs.Mounts[0].Space)
		}
	})
	t.Run("garbage lsblk output degrades like a failed run", func(t *testing.T) {
		seamSwap(t, okMounts, absentSysfs, absentReadLink)
		r := &Real{Runner: &recordingRunner{stdout: []byte("not json")}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		if obs.Coverage != CoveragePartial {
			t.Fatalf("coverage = %s, want PARTIAL", obs.Coverage)
		}
		if !hasSourceErr(obs, SourceLSBLK) {
			t.Fatalf("no lsblk source error: %v", obs.SourceErrs)
		}
	})
}

// TestParseDeviceTree 钉死树摊平：每个带 maj:min 的节点成为 DeviceNode 且
// 父链解析为 major:minor（lsblk 报告父 NAME），签名逐节点携带，md 阵列的
// 嵌套结构存活。
func TestParseDeviceTree(t *testing.T) {
	topo, err := parseLSBLK([]byte(deviceTreeFixture))
	if err != nil {
		t.Fatalf("parseLSBLK: %v", err)
	}
	byMM := make(map[string]DeviceNode, len(topo.Nodes))
	for _, n := range topo.Nodes {
		byMM[n.MajorMinor] = n
	}
	if len(topo.Nodes) != 8 {
		t.Fatalf("nodes = %d, want 8 (sda sda1 sda2 sdb md0 sdb1 sdc zram0)", len(topo.Nodes))
	}
	if got := byMM["8:1"].ParentMajorMinor; got != "8:0" {
		t.Fatalf("sda1 parent = %q, want 8:0", got)
	}
	if got := byMM["8:17"].ParentMajorMinor; got != "9:0" {
		t.Fatalf("sdb1 parent = %q, want 9:0 (the md array holds the partition)", got)
	}
	if got := byMM["8:16"].ParentMajorMinor; got != "" {
		t.Fatalf("sdb parent = %q, want empty (top-level)", got)
	}
	if got := byMM["8:1"].UUID; got != "uuid-root" {
		t.Fatalf("sda1 uuid = %q, want uuid-root", got)
	}
	if got := byMM["8:32"].Fstype; got != "" {
		t.Fatalf("sdc fstype = %q, want empty (blank disk)", got)
	}
	if got := byMM["252:0"].Type; got != "disk" {
		t.Fatalf("zram0 type = %q, want disk (it poses as one — the domain judges it)", got)
	}
}

// TestObserveDegradationSignals 钉死 OBSERVE_ONLY 腿的读取规则：sda 的
// 计数可解析（十六进制渲染）、sdb 计数缺席（ENOENT = 缺席，nil）、zram0
// 计数读失败（记录，Unknown）——Coverage 保持 FULL，缺席不产生退化错误。
func TestObserveDegradationSignals(t *testing.T) {
	sysfs := func(path string) ([]byte, error) {
		switch path {
		case "/sys/class/block/sda/device/ioerr_cnt":
			return []byte("0x2a\n"), nil
		case "/sys/class/block/sdb/device/ioerr_cnt":
			return nil, fs.ErrNotExist
		case "/sys/class/block/sdc/device/ioerr_cnt":
			return []byte("0x0\n"), nil
		case "/sys/class/block/zram0/device/ioerr_cnt":
			return nil, errors.New("read: permission denied")
		default:
			return nil, fs.ErrNotExist
		}
	}
	seamSwap(t, okMounts, sysfs, absentReadLink)
	r := &Real{Runner: &recordingRunner{stdout: []byte(deviceTreeFixture)}}
	obs, err := r.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	byName := make(map[string]DeviceNode, len(obs.Nodes))
	for _, n := range obs.Nodes {
		byName[n.Name] = n
	}
	if byName["sda"].IOErrCount == nil || *byName["sda"].IOErrCount != 42 {
		t.Fatalf("sda ioErrCount = %+v, want 42 (the hex counter parses)", byName["sda"].IOErrCount)
	}
	if byName["sdb"].IOErrCount != nil {
		t.Fatalf("sdb ioErrCount = %+v, want nil (ENOENT is absence, never zero)", byName["sdb"].IOErrCount)
	}
	if byName["sdc"].IOErrCount == nil || *byName["sdc"].IOErrCount != 0 {
		t.Fatalf("sdc ioErrCount = %+v, want 0 (a read zero IS a fact)", byName["sdc"].IOErrCount)
	}
	if byName["zram0"].IOErrCount != nil {
		t.Fatalf("zram0 ioErrCount = %+v, want nil (the failed probe stays Unknown)", byName["zram0"].IOErrCount)
	}
	if len(obs.DegradationErrs) != 1 || !strings.Contains(obs.DegradationErrs[0], "zram0") {
		t.Fatalf("degradation errs = %v, want exactly the failed zram0 probe", obs.DegradationErrs)
	}
	if obs.Coverage != CoverageFull {
		t.Fatalf("coverage = %s — the degradation axis must not degrade graph coverage", obs.Coverage)
	}
}

// TestProbeDegradationSignalsUnparsableCounter 钉死不可解析值规则：读到了
// 但解不了的计数保持 nil 并记录——绝不猜、绝不填零。分区不探测（共享
// 父盘计数）。
func TestProbeDegradationSignalsUnparsableCounter(t *testing.T) {
	seamSwap(t, okMounts, func(path string) ([]byte, error) {
		if strings.HasSuffix(path, "/device/ioerr_cnt") {
			return []byte("not-a-counter"), nil
		}
		return nil, fs.ErrNotExist
	}, absentReadLink)
	obs := &Observation{}
	nodes := []DeviceNode{
		{Name: "sdz", MajorMinor: "8:144", Type: "disk"},
		{Name: "sdz1", MajorMinor: "8:145", Type: "part"},
	}
	probeDegradationSignals(obs, nodes)
	if nodes[0].IOErrCount != nil {
		t.Fatalf("unparsable counter = %+v, want nil", nodes[0].IOErrCount)
	}
	if len(obs.DegradationErrs) != 1 || !strings.Contains(obs.DegradationErrs[0], "unparsable") {
		t.Fatalf("degradation errs = %v, want the unparsable record", obs.DegradationErrs)
	}
	if !strings.Contains(obs.DegradationErrs[0], ioerrCntPath("sdz")) {
		t.Fatalf("the record must name the probe path: %q", obs.DegradationErrs[0])
	}
	if nodes[1].IOErrCount != nil {
		t.Fatalf("partition node probed: %+v", nodes[1])
	}
}

// TestIOErrorsExt4 钉死 ext4 错误计数源：ext4 挂载经 /sys/dev/block 链接
// 解析设备名再读 errors_count；非 ext4 文件系统不适用（无错误、无事实、
// 无源错误条目）；ext4 计数缺席（ENOENT）按预期源失败处理——逐源记录并
// 降级（该源的既有姿态：对 ext4 挂载它是预期存在的证据）。
func TestIOErrorsExt4(t *testing.T) {
	t.Run("ext4 counter read", func(t *testing.T) {
		seamSwap(t, ext4Mounts, func(path string) ([]byte, error) {
			if path == "/sys/fs/ext4/sda1/errors_count" {
				return []byte("7\n"), nil
			}
			return nil, fs.ErrNotExist
		}, func(link string) (string, error) {
			if link == "/sys/dev/block/8:1" {
				return "../devices/pci0000:00/.../sda1", nil
			}
			return "", fmt.Errorf("unexpected link %q", link)
		})
		r := &Real{Runner: &recordingRunner{stdout: []byte(deviceTreeFixture)}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		if obs.Mounts[0].IOErrors == nil || *obs.Mounts[0].IOErrors != 7 {
			t.Fatalf("ioErrors = %+v, want 7", obs.Mounts[0].IOErrors)
		}
		if obs.Coverage != CoverageFull {
			t.Fatalf("coverage = %s, want FULL", obs.Coverage)
		}
	})
	t.Run("non-ext4 is not applicable", func(t *testing.T) {
		mounts := []Mount{{Device: "8:1", MountPoint: "/", Fstype: "btrfs"}}
		seamSwap(t, func() ([]Mount, error) { return mounts, nil }, absentSysfs, absentReadLink)
		r := &Real{Runner: &recordingRunner{stdout: []byte(deviceTreeFixture)}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		if obs.Mounts[0].IOErrors != nil {
			t.Fatalf("ioErrors = %+v, want nil (source not applicable)", obs.Mounts[0].IOErrors)
		}
		if len(obs.SourceErrs) != 0 {
			t.Fatalf("source errs = %v, want none (not-applicable is not an error)", obs.SourceErrs)
		}
	})
	t.Run("ext4 counter unreadable degrades coverage", func(t *testing.T) {
		seamSwap(t, ext4Mounts, func(string) ([]byte, error) {
			return nil, errors.New("permission denied")
		}, func(string) (string, error) { return "../devices/.../sda1", nil })
		r := &Real{Runner: &recordingRunner{stdout: []byte(deviceTreeFixture)}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		if obs.Coverage != CoveragePartial {
			t.Fatalf("coverage = %s, want PARTIAL (an expected source failed)", obs.Coverage)
		}
		if !hasSourceErr(obs, SourceIOErrors+":") {
			t.Fatalf("no ioerrors source error: %v", obs.SourceErrs)
		}
	})
}

// pseudoMounts 复现 getty 凭据挂载的真实世界形态(naslo-94jk):ramfs、
// 0700 root-only,nasd(非 root)的 statfs 恒 EACCES;同表还有一个正常
// 存储挂载。VM 实证:tests/vm disk-init-vertical run11/12 的扫描投影
// coverage=PARTIAL,fresh=false,sourceErrs=[statfs:/run/credentials/
// getty@tty1.service: permission denied,...]——破坏性动词全灭。
func pseudoMounts() ([]Mount, error) {
	return []Mount{
		{Device: "8:1", MountPoint: "/", Fstype: "btrfs"},
		{Device: "0:5", MountPoint: "/run/credentials/getty@tty1.service", Fstype: "ramfs"},
		{Device: "0:6", MountPoint: "/run/credentials/serial-getty@ttyS0.service", Fstype: "ramfs"},
	}, nil
}

// TestPseudoFSMountsDoNotDegradeCoverage 钉死 ramfs 豁免(naslo-94jk):
// 闭集只收 ramfs(getty 凭据挂载,非 root 恒 EACCES 的唯一实机证据成员),
// 其 statfs 不是观察缺口——不尝试、不记 SourceErrs、不降 Coverage;闭集
// 外 fstype(tmpfs 与其余伪 fs、真实 fs)照常 statfs,失败仍按 PARTIAL
// 失败可见(下一子腿),未知 fstype 走 PARTIAL 是安全方向(fail-closed,
// 静默扩集才是危险方向)。
func TestPseudoFSMountsDoNotDegradeCoverage(t *testing.T) {
	t.Run("ramfs credential mounts are skipped, storage mount stays observable", func(t *testing.T) {
		seamSwap(t, pseudoMounts, absentSysfs, absentReadLink)
		oldStatfs := statfsFn
		var attempted []string
		statfsFn = func(p string, st *syscall.Statfs_t) error {
			attempted = append(attempted, p)
			if strings.HasPrefix(p, "/run/credentials/") {
				return syscall.EACCES // 真实世界:nasd 永不可 statfs 0700 root-only ramfs
			}
			st.Bsize = 4096
			return nil
		}
		t.Cleanup(func() { statfsFn = oldStatfs })
		r := &Real{Runner: &recordingRunner{stdout: []byte(deviceTreeFixture)}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		if obs.Coverage != CoverageFull {
			t.Fatalf("coverage = %s, want FULL (a skipped pseudo fs is not an observation gap): %v", obs.Coverage, obs.SourceErrs)
		}
		if hasSourceErr(obs, SourceStatfs+":") {
			t.Fatalf("pseudo-fs statfs must not be recorded as a source error: %v", obs.SourceErrs)
		}
		if len(attempted) != 1 || attempted[0] != "/" {
			t.Fatalf("statfs attempted %v, want only the storage mount /", attempted)
		}
		for _, m := range obs.Mounts {
			if m.Fstype == "ramfs" && m.Space != nil {
				t.Fatalf("pseudo mount carries space facts: %+v", m.Space)
			}
		}
	})
	t.Run("a real filesystem statfs failure still degrades to PARTIAL", func(t *testing.T) {
		seamSwap(t, func() ([]Mount, error) {
			return []Mount{
				{Device: "8:1", MountPoint: "/", Fstype: "btrfs"},
				{Device: "8:33", MountPoint: "/srv/spaces/x", Fstype: "ext4"},
			}, nil
		}, absentSysfs, absentReadLink)
		oldStatfs := statfsFn
		statfsFn = func(p string, _ *syscall.Statfs_t) error {
			if p == "/srv/spaces/x" {
				return errors.New("stale file handle")
			}
			return nil
		}
		t.Cleanup(func() { statfsFn = oldStatfs })
		r := &Real{Runner: &recordingRunner{stdout: []byte(deviceTreeFixture)}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		if obs.Coverage != CoveragePartial {
			t.Fatalf("coverage = %s, want PARTIAL (an unknown-fstype or real-fs statfs failure stays visible)", obs.Coverage)
		}
		if !hasSourceErr(obs, SourceStatfs+":/srv/spaces/x") {
			t.Fatalf("missing per-mount statfs source error: %v", obs.SourceErrs)
		}
	})
}

// credentialMountsTmpfs 复现现行 Debian 13(systemd 257)上 systemd 服务
// 凭据挂载的真实世界形态(naslo-wijl):tmpfs、mode=700,且 systemd 在服务
// 挂载名空里把 /run/credentials 本体盖成 mode 000 不可达 tmpfs——凭据
// 挂载在 mountinfo 可见而对 statfs 恒 EACCES。同表还有一个普通 tmpfs
// (/tmp,容量事实被可用性折叠消费——收窄不变量)与一个存储挂载。
func credentialMountsTmpfs() ([]Mount, error) {
	return []Mount{
		{Device: "8:1", MountPoint: "/", Fstype: "btrfs"},
		{Device: "0:33", MountPoint: "/tmp", Fstype: "tmpfs"},
		{Device: "0:57", MountPoint: "/run/credentials/getty@tty1.service", Fstype: "tmpfs"},
		{Device: "0:59", MountPoint: "/run/credentials/serial-getty@ttyS0.service", Fstype: "tmpfs"},
	}, nil
}

// TestSystemdCredentialMountsDoNotDegradeCoverage 钉死凭据挂载的路径类
// 豁免(naslo-wijl):fstype 随内核/systemd 代际漂移(ramfs→tmpfs),路径类
// 才是稳定分类器。/run/credentials/ 前缀的挂载 statfs 不可尝试(服务名空
// 里结构性 EACCES)、不记 SourceErrs、不降 Coverage;普通 tmpfs(/tmp)照常
// statfs——容量事实不丢(收窄不变量);存储挂载的 statfs 失败仍 PARTIAL
// 失败可见。
func TestSystemdCredentialMountsDoNotDegradeCoverage(t *testing.T) {
	seamSwap(t, credentialMountsTmpfs, absentSysfs, absentReadLink)
	oldStatfs := statfsFn
	var attempted []string
	statfsFn = func(p string, st *syscall.Statfs_t) error {
		attempted = append(attempted, p)
		if strings.HasPrefix(p, "/run/credentials/") {
			return syscall.EACCES // 真实世界:systemd 把 /run/credentials 盖成 mode 000 不可达 tmpfs
		}
		st.Bsize = 4096
		return nil
	}
	t.Cleanup(func() { statfsFn = oldStatfs })
	r := &Real{Runner: &recordingRunner{stdout: []byte(deviceTreeFixture)}}
	obs, err := r.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if obs.Coverage != CoverageFull {
		t.Fatalf("coverage = %s, want FULL (an unreachable-by-design credential mount is not an observation gap): %v", obs.Coverage, obs.SourceErrs)
	}
	if hasSourceErr(obs, SourceStatfs+":") {
		t.Fatalf("credential-mount statfs must not be recorded as a source error: %v", obs.SourceErrs)
	}
	want := []string{"/", "/tmp"}
	if len(attempted) != len(want) {
		t.Fatalf("statfs attempted %v, want %v (credential mounts skipped by path class, plain tmpfs still walked)", attempted, want)
	}
	for i, p := range want {
		if attempted[i] != p {
			t.Fatalf("statfs attempted %v, want %v", attempted, want)
		}
	}
	for _, m := range obs.Mounts {
		if systemdCredentialMount(&m) && m.Space != nil {
			t.Fatalf("credential mount carries space facts: %+v", m.Space)
		}
		if m.MountPoint == "/tmp" && m.Space == nil {
			t.Fatal("plain tmpfs mount lost its capacity facts (the narrowing invariant)")
		}
	}
}
