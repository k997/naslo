package zfs

// 命令面:zpool/zfs 的只读报告类与受控变更类(executil 编译期命令类,
// argv 白名单钉死;注册姿势与 lvm/btrfs 同规,跨 Provider 不互 import)。
//
// 只读类全部 CancelSafe=true(杀进程无副作用);变更类 CancelSafe=false
// (kill = EXEC_UNCERTAIN——效应范围不可证,先观察,绝不盲重试,纪律 4/6)。
// argv 白名单是第二道拓扑白名单闸:词表外拓扑(裸多盘条带/raidz/raidz3/
// draid/spare/log/cache)与禁用旗标(-a、-F 及一切回卷/强制/递归形态)
// 在 spawn 之前 typed 拒绝——白名单即安全边界陈述,不存在「参数通道」。
//
// argv 向量是行为证据搬运:旧仓 Nexora actions_zfs.go 的实机验证模板
// (import -N 无 -a 无回卷、destroy 单对象、status -j --json-int;
// 证据出处见 doc.go),由 tests/vm/scenarios/zfs-vertical.sh 在本仓
// golden 上逐字复核;漂移以实机捕获为准红测先行(纪律 9)。

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"naslo/internal/executil"
)

// 命令类名(注册表键)。
const (
	ClassPoolStatus      = "zpool.status.read"
	ClassPoolGet         = "zpool.get.read"
	ClassPoolList        = "zpool.list.read"
	ClassDatasetGet      = "zfs.get.read"
	ClassDatasetList     = "zfs.list.read"
	ClassSnapshotList    = "zfs.snapshot.list"
	ClassPoolCreate      = "zpool.create.pool"
	ClassPoolImport      = "zpool.import.pool"
	ClassPoolExport      = "zpool.export.pool"
	ClassPoolDestroy     = "zpool.destroy.pool"
	ClassScrubStart      = "zpool.scrub.start"
	ClassScrubStop       = "zpool.scrub.stop"
	ClassDatasetCreate   = "zfs.create.dataset"
	ClassDatasetMount    = "zfs.mount.dataset"
	ClassDatasetUnmount  = "zfs.unmount.dataset"
	ClassSnapshotCreate  = "zfs.snapshot.create"
	ClassSnapshotDestroy = "zfs.snapshot.destroy"
	ClassQuotaSet        = "zfs.quota.set"
)

// Tools 是命令类绑定的绝对路径集(装配期注入;空 = 工具缺席,类不注册)。
type Tools struct {
	Zpool string
	Zfs   string
}

// DefaultTools 解析 zpool/zfs 到绝对路径(sbin 族;先 PATH 再标准安装点,
// smb/nfs 同款先例,跨 Provider 不互 import)。
func DefaultTools() Tools {
	return Tools{Zpool: lookSbin("zpool"), Zfs: lookSbin("zfs")}
}

func lookSbin(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, dir := range []string{"/usr/sbin", "/sbin"} {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// 只读类超时:本地报告读出,宽裕即可。变更类预算:数据集级动作 30s;
// scrub 控制 60s(内核即时受理,进度走观察面);建池/导入/销毁是整池
// 效应,10 分钟(大池标签写入/元数据遍历)。
const (
	readTimeout      = 15 * time.Second
	datasetTimeout   = 30 * time.Second
	scrubTimeout     = time.Minute
	poolEffectBudget = 10 * time.Minute
)

// zpoolGetProps / zfsGetProps 是 get 读的属性封闭词表(-o value 单值面;
// 词表外 = 请求词形拒绝,不冒充空值)。
var zpoolGetProps = map[string]bool{
	"guid": true, "health": true, "size": true, "allocated": true, "free": true,
}

var zfsGetProps = map[string]bool{
	"guid": true, "available": true, "used": true, "mounted": true,
	"canmount": true, "mountpoint": true, "quota": true, "refquota": true,
	"creation": true,
}

// validZFSName 是保守的 zfs 名字准入:≤128 字节,「/」分段,每段非空、
// 非「.」「..」、不以「-」开头(argv 选项形拒),字符集 [A-Za-z0-9_.:-]。
// (旧仓 validZFSName 行为证据裁剪:空格不入词——产品名字不携带空格。)
func validZFSName(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	for _, comp := range strings.Split(name, "/") {
		if comp == "" || comp == "." || comp == ".." || strings.HasPrefix(comp, "-") {
			return false
		}
		for _, r := range comp {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			case r == '_' || r == '-' || r == '.' || r == ':':
			default:
				return false
			}
		}
	}
	return true
}

// validSnapshotTarget 钉快照目标词形:恰一个「@」,两半都是合法名字段
// (@ 由两个字段拼装,永不接受调用方自带第二 @ 的串)。
func validSnapshotTarget(target string) bool {
	ds, snap, ok := strings.Cut(target, "@")
	if !ok || !validZFSName(ds) || snap == "" || strings.ContainsAny(snap, "/@") {
		return false
	}
	for _, r := range snap {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_' || r == '-' || r == '.' || r == ':':
		default:
			return false
		}
	}
	return true
}

// validMemberPath 钉成员盘词形:稳定 by-id/by-path 引用(一切盘引用用
// by-id——跨重启 sdX 位移是旧仓执行教训),非空、无 NUL、无空白。
func validMemberPath(p string) bool {
	if p == "" || len(p) > 4096 {
		return false
	}
	if !strings.HasPrefix(p, "/dev/disk/by-id/") && !strings.HasPrefix(p, "/dev/disk/by-path/") {
		return false
	}
	return !strings.ContainsAny(p, " \t\r\n\x00")
}

// importMemberNode 是导入白名单的成员节点语义:整盘成员解析到其承载
// zfs 标签的固定 -part1 分区节点(zpool import -d 对整盘节点发现不了
// 标签——旧仓 §34.3-3 实机证据);已带 -part<N> 的成员按原样渲染。
func importMemberNode(member string) string {
	if strings.HasPrefix(filepath.Base(member), "-part") ||
		regexpPartSuffix(member) {
		return member
	}
	return member + "-part1"
}

// regexpPartSuffix 报告成员是否已带 -part<N> 后缀。
func regexpPartSuffix(member string) bool {
	base := filepath.Base(member)
	i := strings.LastIndex(base, "-part")
	if i < 0 {
		return false
	}
	digits := base[i+len("-part"):]
	if digits == "" {
		return false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// validCachefile 钉受控 cachefile 词形:绝对路径、有界、无控制字符。
func validCachefile(p string) bool {
	if p == "" || len(p) > 4096 || !filepath.IsAbs(p) {
		return false
	}
	return !strings.ContainsAny(p, "\r\n\x00")
}

// validQuotaValue 钉配额值词形:正整数字节(无后缀——产品传精确字节,
// 可 -p 读回逐字核验)或显式移除词 "none"。
func validQuotaValue(v string) bool {
	if v == "none" {
		return true
	}
	if v == "" || len(v) > 19 {
		return false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return err == nil && n > 0
}

// poolCreateArgs 渲染建池 argv:四个 automation 旋钮钉死、受控 cachefile、
// 池根 canmount=off/mountpoint=none,拓扑词表内 vdev 形态,无 -f。
// ZFS_SINGLE 渲染裸单盘;MIRROR/RAIDZ2 渲染组词 + 成员。
func poolCreateArgs(name, cachefile string, members []string) ([]string, error) {
	if !validZFSName(name) {
		return nil, fmt.Errorf("pool name %q is not a legal zfs name", name)
	}
	if !validCachefile(cachefile) {
		return nil, errors.New("pool create requires the controlled cachefile (the host's global import cache must never see a managed pool)")
	}
	if len(members) == 0 {
		return nil, errors.New("pool create requires members")
	}
	args := []string{
		"create",
		"-o", "autoexpand=off",
		"-o", "autoreplace=off",
		"-o", "autotrim=off",
		"-o", "cachefile=" + cachefile,
		"-O", "canmount=off",
		"-O", "mountpoint=none",
		name,
	}
	switch {
	case len(members) == 1:
		// ZFS_SINGLE:裸单盘(白名单内唯一的无组词形态)。
		if !validMemberPath(members[0]) {
			return nil, fmt.Errorf("member %q is not a stable by-id/by-path identity", members[0])
		}
		return append(args, members[0]), nil
	default:
		// ZFS_MIRROR/ZFS_RAIDZ2:组词 + 成员(词表拓扑由布局词决定;
		// 其他组词形态不存在渲染路径)。组词由调用方经 Layout 决定,
		// 本函数按成员数对齐域词表:min 2 mirror / min 4 raidz2。
		return nil, errors.New("multi-member create requires the layout-specific builder (mirror/raidz2)")
	}
}

// poolCreateLayoutArgs 是 mirror/raidz2 的建池 argv(布局词进 argv 组词,
// 拓扑白名单与域侧同表:成员数下界由域 ValidateRedundantLayout 把守,
// argv 层按组词最小成员数二次把守)。
func poolCreateLayoutArgs(name, cachefile, group string, members []string) ([]string, error) {
	if group != "mirror" && group != "raidz2" {
		return nil, fmt.Errorf("topology group %q is outside the admitted whitelist (mirror/raidz2)", group)
	}
	min := 2
	if group == "raidz2" {
		min = 4
	}
	if len(members) < min {
		return nil, fmt.Errorf("topology %q requires at least %d members, got %d", group, min, len(members))
	}
	if !validZFSName(name) {
		return nil, fmt.Errorf("pool name %q is not a legal zfs name", name)
	}
	if !validCachefile(cachefile) {
		return nil, errors.New("pool create requires the controlled cachefile")
	}
	args := []string{
		"create",
		"-o", "autoexpand=off",
		"-o", "autoreplace=off",
		"-o", "autotrim=off",
		"-o", "cachefile=" + cachefile,
		"-O", "canmount=off",
		"-O", "mountpoint=none",
		name,
		group,
	}
	for i, m := range members {
		if !validMemberPath(m) {
			return nil, fmt.Errorf("member %d %q is not a stable by-id/by-path identity", i, m)
		}
		args = append(args, m)
	}
	return args, nil
}

// poolImportArgs 渲染导入 argv:-N(零自动挂载,导入 fence 的效应侧)+
// 受控 cachefile + -d 成员白名单(整盘 by-id → -part1 标签节点)+
// 池名。-a、-f、-F 及一切回卷/强制旗标不存在渲染路径。
func poolImportArgs(name, cachefile string, members []string) ([]string, error) {
	if !validZFSName(name) {
		return nil, fmt.Errorf("pool name %q is not a legal zfs name", name)
	}
	if !validCachefile(cachefile) {
		return nil, errors.New("pool import requires the controlled cachefile")
	}
	if len(members) == 0 {
		return nil, errors.New("pool import requires the device allowlist (never -a)")
	}
	args := []string{"import", "-N", "-o", "cachefile=" + cachefile}
	seen := map[string]bool{}
	for i, m := range members {
		if !validMemberPath(m) {
			return nil, fmt.Errorf("member %d %q is not a stable by-id/by-path identity", i, m)
		}
		node := importMemberNode(m)
		if seen[node] {
			return nil, fmt.Errorf("allowlist entries resolve to the same member node %q", node)
		}
		seen[node] = true
		args = append(args, "-d", node)
	}
	return append(args, name), nil
}

// classBudgets 是命令类 → 执行预算的产品常量表:reg() 在登记时同步钉入
// (预算单源——RegisterClasses 与 ClassBudget 消费同一份记录),工具缺席
// 只跳过 executil 注册,不注销预算:预算是装配常量,不是本机工具事实。
var classBudgets = map[string]time.Duration{}

// ClassBudget 返回本 Provider 命令类的执行预算(naslo-rtam 跨进程装配的
// 通道侧按它给投递呼叫定预算;类不在本 Provider 词表 = ok=false)。与
// executil 注册表解耦:通道侧进程不必装 zfs 工具也能拿到同一份预算常量。
func ClassBudget(class string) (time.Duration, bool) {
	budget, ok := classBudgets[class]
	return budget, ok
}

// RegisterClasses 登记本 Provider 的全部命令类(按类名幂等;工具缺席跳过)。
func RegisterClasses(t Tools) []string {
	var registered []string
	reg := func(name, bin string, timeout time.Duration, cancelSafe bool, args executil.ArgvPolicy) {
		classBudgets[name] = timeout
		if bin == "" {
			return
		}
		if _, ok := executil.Lookup(name); ok {
			return
		}
		executil.Register(executil.Class{
			Name:       name,
			Bin:        bin,
			Args:       args,
			Timeout:    timeout,
			CancelSafe: cancelSafe,
		})
		registered = append(registered, name)
	}

	// --- 只读类(CancelSafe=true;argv 恒定形态) ---
	reg(ClassPoolStatus, t.Zpool, readTimeout, true, exactAfter(
		[]string{"status", "-j", "--json-int"}, 1, validZFSName))
	reg(ClassPoolGet, t.Zpool, readTimeout, true, func(args []string) error {
		if len(args) != 7 {
			return fmt.Errorf("argv must be get -H -p -o value <prop> <pool>, got %q", args)
		}
		if strings.Join(args[0:5], " ") != "get -H -p -o value" {
			return fmt.Errorf("argv prefix must be [get -H -p -o value], got %q", args[0:5])
		}
		if !zpoolGetProps[args[5]] {
			return fmt.Errorf("pool property %q is outside the read vocabulary", args[5])
		}
		if !validZFSName(args[6]) {
			return fmt.Errorf("pool name %q is not a legal zfs name", args[6])
		}
		return nil
	})
	reg(ClassPoolList, t.Zpool, readTimeout, true, exactAfter(nil, 0, nil))
	reg(ClassDatasetGet, t.Zfs, readTimeout, true, func(args []string) error {
		if len(args) != 7 {
			return fmt.Errorf("argv must be get -H -p -o value <prop> <target>, got %q", args)
		}
		if strings.Join(args[0:5], " ") != "get -H -p -o value" {
			return fmt.Errorf("argv prefix must be [get -H -p -o value], got %q", args[0:5])
		}
		if !zfsGetProps[args[5]] {
			return fmt.Errorf("dataset property %q is outside the read vocabulary", args[5])
		}
		// 目标可以是数据集或 ds@snap(快照的 guid/creation 读面)。
		if !validZFSName(args[6]) && !validSnapshotTarget(args[6]) {
			return fmt.Errorf("target %q is not a legal zfs name", args[6])
		}
		return nil
	})
	reg(ClassDatasetList, t.Zfs, readTimeout, true, func(args []string) error {
		want := []string{"list", "-H", "-p", "-r", "-o", "name,mounted,canmount,mountpoint"}
		if len(args) != len(want)+1 || strings.Join(args[0:len(want)], " ") != strings.Join(want, " ") {
			return fmt.Errorf("argv must be %q + <pool>, got %q", want, args)
		}
		if !validZFSName(args[len(want)]) {
			return fmt.Errorf("pool name %q is not a legal zfs name", args[len(want)])
		}
		return nil
	})
	reg(ClassSnapshotList, t.Zfs, readTimeout, true, func(args []string) error {
		want := []string{"list", "-H", "-p", "-t", "snapshot", "-o", "name,guid,creation"}
		if len(args) != len(want)+1 || strings.Join(args[0:len(want)], " ") != strings.Join(want, " ") {
			return fmt.Errorf("argv must be %q + <target>, got %q", want, args)
		}
		target := args[len(want)]
		if !validZFSName(target) && !validSnapshotTarget(target) {
			return fmt.Errorf("target %q is not a legal zfs name", target)
		}
		return nil
	})

	// --- 变更类(CancelSafe=false;kill = EXEC_UNCERTAIN) ---
	reg(ClassPoolCreate, t.Zpool, poolEffectBudget, false, poolCreateArgvPolicy)
	reg(ClassPoolImport, t.Zpool, poolEffectBudget, false, func(args []string) error {
		if len(args) < 2 || args[0] != "import" || args[1] != "-N" {
			return fmt.Errorf("import must open with [import -N], got %q", args)
		}
		// 禁用旗标逐字面:白名单外的任何 - 旗标都是渲染路径外的形态。
		want := []string{"-o", "cachefile="}
		rest := args[2:]
		if len(rest) < 2 || rest[0] != want[0] || !strings.HasPrefix(rest[1], want[1]) {
			return errors.New("import must pin -o cachefile=<controlled path>")
		}
		if !validCachefile(strings.TrimPrefix(rest[1], "cachefile=")) {
			return errors.New("cachefile must be an absolute bounded path")
		}
		rest = rest[2:]
		nodes := 0
		for len(rest) >= 2 && rest[0] == "-d" {
			if !strings.HasPrefix(rest[1], "/dev/disk/by-") {
				return fmt.Errorf("import -d node %q is not a stable by-id/by-path identity", rest[1])
			}
			nodes++
			rest = rest[2:]
		}
		if nodes == 0 {
			return errors.New("import requires the -d device allowlist (never -a, never the first-pool-by-name guess)")
		}
		if len(rest) != 1 || !validZFSName(rest[0]) {
			return fmt.Errorf("import must end with exactly one pool name, got %q", rest)
		}
		return nil
	})
	reg(ClassPoolExport, t.Zpool, datasetTimeout, false, exactAfter(
		[]string{"export"}, 1, validZFSName))
	reg(ClassPoolDestroy, t.Zpool, poolEffectBudget, false, exactAfter(
		[]string{"destroy"}, 1, validZFSName))
	reg(ClassScrubStart, t.Zpool, scrubTimeout, false, exactAfter(
		[]string{"scrub"}, 1, validZFSName))
	reg(ClassScrubStop, t.Zpool, scrubTimeout, false, exactAfter(
		[]string{"scrub", "-s"}, 1, validZFSName))
	reg(ClassDatasetCreate, t.Zfs, datasetTimeout, false, func(args []string) error {
		// 固定未发布数据集模板:canmount=noauto + 受控挂载点 + 共享/
		// 设备/setuid 关闭 + POSIX ACL 形态(行为证据模板,doc.go)。
		fixed := []string{"create", "-o", "canmount=noauto"}
		if len(args) < 10 || strings.Join(args[0:len(fixed)], " ") != strings.Join(fixed, " ") {
			return fmt.Errorf("dataset create must open with %q, got %q", fixed, args)
		}
		rest := args[len(fixed):]
		if len(rest) < 2 || rest[0] != "-o" || !strings.HasPrefix(rest[1], "mountpoint=") {
			return errors.New("dataset create must pin -o mountpoint=<controlled path>")
		}
		mp := strings.TrimPrefix(rest[1], "mountpoint=")
		if mp != "none" && !validCachefile(mp) { // 绝对路径词形同 cachefile 门
			return errors.New("dataset mountpoint must be an absolute path or none")
		}
		rest = rest[2:]
		for _, kv := range []string{"-o", "sharenfs=off", "-o", "sharesmb=off",
			"-o", "devices=off", "-o", "setuid=off", "-o", "acltype=posix", "-o", "xattr=sa"} {
			if len(rest) < 1 || rest[0] != kv {
				return fmt.Errorf("dataset create must pin %q in order, got %q", kv, rest)
			}
			rest = rest[1:]
		}
		if len(rest) != 1 || !validZFSName(rest[0]) {
			return fmt.Errorf("dataset create must end with exactly one dataset name, got %q", rest)
		}
		return nil
	})
	reg(ClassDatasetMount, t.Zfs, datasetTimeout, false, exactAfter(
		[]string{"mount"}, 1, validZFSName))
	reg(ClassDatasetUnmount, t.Zfs, datasetTimeout, false, exactAfter(
		[]string{"unmount"}, 1, validZFSName))
	reg(ClassSnapshotCreate, t.Zfs, datasetTimeout, false, exactAfter(
		[]string{"snapshot"}, 1, validSnapshotTarget))
	reg(ClassSnapshotDestroy, t.Zfs, datasetTimeout, false, func(args []string) error {
		// 单对象销毁:无 -r/-R(静默扩大对象集)、无 -d(删除不可撤回)、
		// 无 -f。argv 恰 ["destroy", <ds@snap>]。
		if len(args) != 2 || args[0] != "destroy" {
			return fmt.Errorf("snapshot destroy argv must be [destroy <ds@snap>], got %q", args)
		}
		if !validSnapshotTarget(args[1]) {
			return fmt.Errorf("target %q is not a legal ds@snap form", args[1])
		}
		return nil
	})
	reg(ClassQuotaSet, t.Zfs, datasetTimeout, false, func(args []string) error {
		// 专用配额动词:zfs set quota=<v> <ds>(词表恰 quota 一轴;值词形
		// 正数字节或 none)。refquota 不入本面词表(SPACE 层上界=数据集
		// quota,含后代与快照;更细的 refquota 语义归后续需求)。
		if len(args) != 3 || args[0] != "set" || !strings.HasPrefix(args[1], "quota=") {
			return fmt.Errorf("quota argv must be [set quota=<v> <ds>], got %q", args)
		}
		if !validQuotaValue(strings.TrimPrefix(args[1], "quota=")) {
			return fmt.Errorf("quota value %q must be a positive byte count or none", strings.TrimPrefix(args[1], "quota="))
		}
		if !validZFSName(args[2]) {
			return fmt.Errorf("dataset name %q is not a legal zfs name", args[2])
		}
		return nil
	})
	return registered
}

// poolCreateArgvPolicy 是 ClassPoolCreate 的 argv 策略(结构核验:固定
// 旋钮前缀 + 受控 cachefile + 池根 fence + 合法池名 + 白名单内 vdev
// 形态)。独立成命名函数供纯策略钉测直呼——工具缺席的环境不注册类,
// 策略本身照测(naslo-ppcm)。
func poolCreateArgvPolicy(args []string) error {
	fixed := []string{"create", "-o", "autoexpand=off", "-o", "autoreplace=off",
		"-o", "autotrim=off"}
	// 长度前置(naslo-ppcm):短于固定前缀的 argv 在循环里直接越界
	// panic——白名单闸的职责就是拒绝畸形 argv,它自己先崩是闸的健壮
	// 性缺陷(对照 ClassDatasetCreate 的 len 前置)。
	if len(args) < len(fixed) {
		return fmt.Errorf("create argv must pin %q, got %q", fixed, args)
	}
	for i, w := range fixed {
		if args[i] != w {
			return fmt.Errorf("create argv prefix must pin %q, got %q", fixed, args[0:len(fixed)])
		}
	}
	rest := args[len(fixed):]
	// [-o cachefile=<p>] 必须在位(受控 cachefile 必需)。
	if len(rest) < 2 || rest[0] != "-o" || !strings.HasPrefix(rest[1], "cachefile=") {
		return errors.New("create must pin -o cachefile=<controlled path>")
	}
	if !validCachefile(strings.TrimPrefix(rest[1], "cachefile=")) {
		return errors.New("cachefile must be an absolute bounded path")
	}
	rest = rest[2:]
	// [-O canmount=off -O mountpoint=none] 必须在位(池根 fence)。
	if len(rest) < 4 || rest[0] != "-O" || rest[1] != "canmount=off" ||
		rest[2] != "-O" || rest[3] != "mountpoint=none" {
		return errors.New("create must pin -O canmount=off -O mountpoint=none on the pool root")
	}
	rest = rest[4:]
	if len(rest) < 2 {
		return errors.New("create requires <pool> and the vdev spec")
	}
	if !validZFSName(rest[0]) {
		return fmt.Errorf("pool name %q is not a legal zfs name", rest[0])
	}
	return validateVdevSpec(rest[1:])
}

// validateVdevSpec 是建池 argv 层的拓扑白名单闸:只放行 裸单盘、
// mirror + N≥2、raidz2 + N≥4;其余组词(裸多盘条带/raidz/raidz3/draid/
// spare/log/cache)typed 拒绝——白名单与域侧同表,不存在第二份清单。
func validateVdevSpec(spec []string) error {
	switch spec[0] {
	case "mirror":
		if len(spec) < 3 {
			return fmt.Errorf("mirror vdev requires at least 2 members, got %d", len(spec)-1)
		}
	case "raidz2":
		if len(spec) < 5 {
			return fmt.Errorf("raidz2 vdev requires at least 4 members, got %d", len(spec)-1)
		}
	default:
		if len(spec) == 1 {
			// 裸单盘:ZFS_SINGLE(白名单内)。
			if !validMemberPath(spec[0]) {
				return fmt.Errorf("member %q is not a stable by-id/by-path identity", spec[0])
			}
			return nil
		}
		// 裸多盘 = 内核默认条带(非白名单拓扑);其余任何组词形态同拒。
		return fmt.Errorf("vdev spec %q is outside the admitted topology whitelist (single/mirror/raidz2)", spec)
	}
	for i, m := range spec[1:] {
		if !validMemberPath(m) {
			return fmt.Errorf("member %d %q is not a stable by-id/by-path identity", i, m)
		}
	}
	return nil
}

// exactAfter 是「固定前缀 + 恰一个经校验的尾参」的 argv 策略工厂。
func exactAfter(prefix []string, tail int, validate func(string) bool) executil.ArgvPolicy {
	return func(args []string) error {
		if len(args) != len(prefix)+tail {
			return fmt.Errorf("argv must be %q + %d arg(s), got %q", prefix, tail, args)
		}
		for i, want := range prefix {
			if args[i] != want {
				return fmt.Errorf("argv prefix must be %q, got %q", prefix, args)
			}
		}
		if validate != nil {
			for _, a := range args[len(prefix):] {
				if !validate(a) {
					return fmt.Errorf("argument %q failed the class shape validation", a)
				}
			}
		}
		return nil
	}
}

// init 在导入期按 PATH 解析注册命令类(编译期注册表姿势);解析不到的类
// 不注册,调用得到 typed EXEC_CLASS_UNREGISTERED。
func init() {
	RegisterClasses(DefaultTools())
}
