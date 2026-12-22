package mdadm

// 命令面:mdadm 的只读检视类与聚合效应类(executil 编译期命令类,argv
// 白名单钉死;注册姿势与 zfs/lvm 同规,跨 Provider 不互 import)。
//
// 特权事实(doc.go,2026-10-06 实测):mdadm --detail/-E/--scan 非 root
// 一律拒绝("must be super-user")——生产观察面只落 /proc/mdstat(零特权,
// observe 面)。本文件注册的是效应链自己要用的检视类(收据读回:ARRAY
// UUID/成员表)与写效应类(创建/组装/成员维护/拆卸);它们只能以有特权
// 的运行身份可用,无特权身份调用会观察到 mdadm 的确定性拒绝(typed
// DEPENDENCY_BLOCKED,stderr 首行逐字上抛)——诚实拒绝,不冒充可用。
//
// 只读类 CancelSafe=true(杀进程无副作用);效应类 CancelSafe=false
// (kill = EXEC_UNCERTAIN——超块写入的范围不可证,先观察,绝不盲重试,
// 纪律 4/6)。argv 白名单即安全边界陈述:任何强制/回卷形态没有渲染
// 路径——创建/组装的目标核验拒绝是 mdadm 的诚实回答,永不覆盖。
//
// argv 词形逐字出处(naslo-d3z.3,2026-10-07 实机钉死腿,特权容器
// root + 回环盘;逐字输出存本包 testdata/mdadm-effect-*.txt):
//   create:   mdadm --create /dev/md0 --run --metadata 1.2 --level <L>
//             --raid-devices <N> [--chunk 512] <members...>
//             (RAID1 不带 chunk——镜像不条带;RAID0/5/6/10 携带产品常量
//              chunk 512;metadata 1.2 与 --run 非交互旗标逐字钉死)
//   assemble: mdadm --assemble /dev/md0 --run <members...>(导入/纳管词形)
//   stop:     mdadm --stop /dev/md0
//   fail/remove/add: mdadm /dev/md0 --fail|--remove|--add <member>
//
// --grow 不在写命令词表中:本机 v4.6 输出 testdata/mdadm-grow-help.txt
// (mdadm --grow --help) 明示 RAID4/5/6 增加
// raid-devices 需要位于其他设备上的 backup-file,其他 reshape 参数变更
// 也要求整个 reshape 期间保有该文件。当前 provider 没有容量/拓扑规划、
// 备份文件分配与回读结算契约,因此不注册任何 grow/reshape 写命令。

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
	ClassDetailRead   = "mdadm.detail.read"
	ClassExamineRead  = "mdadm.examine.read"
	ClassCreate       = "mdadm.create.array"
	ClassAssemble     = "mdadm.assemble.array"
	ClassStop         = "mdadm.stop.array"
	ClassMemberFail   = "mdadm.member.fail"
	ClassMemberRemove = "mdadm.member.remove"
	ClassMemberAdd    = "mdadm.member.add"
)

// mdadmMetadata 是创建/组装的元数据格式产品常量(1.2 = 默认与最大兼容
// 形态;实机钉死的全部样本均 1.2)。
const mdadmMetadata = "1.2"

// mdadmChunkKiB 是条带/奇偶校验布局的 chunk 产品常量(512KiB;实机
// 样本 --detail 报 "Chunk Size : 512K")。RAID1 无 chunk(镜像不条带)。
const mdadmChunkKiB = 512

// Tools 是命令类绑定的绝对路径集(装配期注入;空 = 工具缺席,类不注册)。
type Tools struct {
	MDadm string
}

// DefaultTools 解析 mdadm 到绝对路径(sbin 族;先 PATH 再标准安装点,
// smb/nfs 同款先例,跨 Provider 不互 import)。
func DefaultTools() Tools {
	return Tools{MDadm: lookSbin("mdadm")}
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

// validArrayNode 钉阵列节点词形:/dev/md<N>(十进制小节点;创建时显式
// 指定内核节点,收据按同一词形回报)。/dev/md/ 通报名与分区形态不在
// 本面词表。
func validArrayNode(s string) bool {
	const prefix = "/dev/md"
	if !strings.HasPrefix(s, prefix) || len(s) <= len(prefix) || len(s) > len(prefix)+4 {
		return false
	}
	for i := len(prefix); i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// validMemberRef 钉成员盘词形:稳定 by-id/by-path 引用(跨重启 sdX 位移
// 是旧仓执行教训;容器腿的 /dev/loopN 不入产品词表),非空、有界、无空白。
func validMemberRef(p string) bool {
	if p == "" || len(p) > 4096 {
		return false
	}
	if !strings.HasPrefix(p, "/dev/disk/by-id/") && !strings.HasPrefix(p, "/dev/disk/by-path/") {
		return false
	}
	return !strings.ContainsAny(p, " \t\r\n\x00")
}

// mdadmLevels 是创建/组装词表内允许的 RAID 级别(与域布局词表一一对应,
// storage.LayoutMDADM*;词表外任何级别在 argv 层拒绝——白名单即拓扑闸)。
var mdadmLevels = map[string]bool{"0": true, "1": true, "5": true, "6": true, "10": true}

// levelTakesChunk 报告级别是否携带产品常量 chunk(镜像不条带;实机钉死
// 形态:raid0/5/6/10 样本带 --chunk 512,raid1 样本不带)。
func levelTakesChunk(level string) bool {
	return level == "0" || level == "5" || level == "6" || level == "10"
}

// validMembers 校验成员引用词表(词形 + 无重复),返回校验过的切片。
func validMembers(members []string) ([]string, error) {
	if len(members) < 2 {
		return nil, errors.New("mdadm: array effect requires at least 2 member disks")
	}
	seen := make(map[string]bool, len(members))
	for i, m := range members {
		if !validMemberRef(m) {
			return nil, fmt.Errorf("mdadm: member %d %q is not a stable by-id/by-path identity", i, m)
		}
		if seen[m] {
			return nil, fmt.Errorf("mdadm: member %d %q repeats in the member list", i, m)
		}
		seen[m] = true
	}
	return members, nil
}

// createArrayArgs 渲染创建 argv(不含 argv[0]):
//
//	--create <node> --run --metadata 1.2 --level <L> --raid-devices <N>
//	[--chunk 512] <members...>
//
// 纯函数;validateCreateArgs 是它的 argv 层镜像(注册表策略),两者由
// 钉测锁死同形——渲染与校验漂移 = 测试红。
func createArrayArgs(node, level string, members []string) ([]string, error) {
	if !validArrayNode(node) {
		return nil, fmt.Errorf("mdadm: array node %q is not a /dev/md<N> kernel node", node)
	}
	if !mdadmLevels[level] {
		return nil, fmt.Errorf("mdadm: raid level %q is outside the product layout vocabulary", level)
	}
	if _, err := validMembers(members); err != nil {
		return nil, err
	}
	args := []string{
		"--create", node, "--run", "--metadata", mdadmMetadata,
		"--level", level, "--raid-devices", strconv.Itoa(len(members)),
	}
	if levelTakesChunk(level) {
		args = append(args, "--chunk", strconv.Itoa(mdadmChunkKiB))
	}
	return append(args, members...), nil
}

// validateCreateArgs 是创建类的 argv 白名单策略(渲染函数的镜像校验;
// 词形出处见文件头)。
func validateCreateArgs(args []string) error {
	if len(args) < 10 {
		return fmt.Errorf("create argv too short: %q", args)
	}
	if args[0] != "--create" || args[2] != "--run" || args[3] != "--metadata" ||
		args[4] != mdadmMetadata || args[5] != "--level" || args[7] != "--raid-devices" {
		return fmt.Errorf("create argv prefix must be [--create <node> --run --metadata %s --level <L> --raid-devices <N>], got %q", mdadmMetadata, args)
	}
	if !validArrayNode(args[1]) {
		return fmt.Errorf("create node %q is not a /dev/md<N> kernel node", args[1])
	}
	level := args[6]
	if !mdadmLevels[level] {
		return fmt.Errorf("create level %q is outside the product layout vocabulary", level)
	}
	count, err := strconv.Atoi(args[8])
	if err != nil || count <= 0 {
		return fmt.Errorf("create --raid-devices %q is not a positive decimal", args[8])
	}
	rest := args[9:]
	if levelTakesChunk(level) {
		if len(rest) < 2 || rest[0] != "--chunk" {
			return fmt.Errorf("raid level %s must carry the pinned --chunk <KiB>, got %q", level, rest)
		}
		chunk, chunkErr := strconv.Atoi(rest[1])
		if chunkErr != nil || chunk <= 0 {
			return fmt.Errorf("create --chunk %q is not a positive decimal", rest[1])
		}
		rest = rest[2:]
	} else if len(rest) >= 2 && rest[0] == "--chunk" {
		return errors.New("raid1 mirrors carry no chunk (the mirrored layout does not stripe)")
	}
	if len(rest) != count {
		return fmt.Errorf("--raid-devices %d does not match %d member arguments", count, len(rest))
	}
	_, err = validMembers(rest)
	return err
}

// assembleArrayArgs 渲染导入/纳管 argv(超块在场的成员按原样聚合):
// --assemble <node> --run <members...>。词形逐字出处:
// testdata/mdadm-effect-assemble.txt(2026-10-07 实机钉死)。
func assembleArrayArgs(node string, members []string) ([]string, error) {
	if !validArrayNode(node) {
		return nil, fmt.Errorf("mdadm: array node %q is not a /dev/md<N> kernel node", node)
	}
	if _, err := validMembers(members); err != nil {
		return nil, err
	}
	return append([]string{"--assemble", node, "--run"}, members...), nil
}

// validateAssembleArgs 是组装类的 argv 白名单策略(渲染函数的镜像校验)。
func validateAssembleArgs(args []string) error {
	if len(args) < 5 || args[0] != "--assemble" || args[2] != "--run" {
		return fmt.Errorf("argv must be [--assemble <node> --run <members...>], got %q", args)
	}
	if !validArrayNode(args[1]) {
		return fmt.Errorf("assemble node %q is not a /dev/md<N> kernel node", args[1])
	}
	_, err := validMembers(args[3:])
	return err
}

// memberVerbArgs 渲染成员维护 argv:<node> --<verb> <member>(实机词形;
// 选项在阵列节点之后——mdadm getopt 逐字形态)。
func memberVerbArgs(node, verb, member string) ([]string, error) {
	if !validArrayNode(node) {
		return nil, fmt.Errorf("mdadm: array node %q is not a /dev/md<N> kernel node", node)
	}
	if !validMemberRef(member) {
		return nil, fmt.Errorf("mdadm: member %q is not a stable by-id/by-path identity", member)
	}
	return []string{node, "--" + verb, member}, nil
}

// validateMemberVerbArgs 是成员维护类的 argv 白名单策略。
func validateMemberVerbArgs(verb string) executil.ArgvPolicy {
	return func(args []string) error {
		want, err := memberVerbArgs(at(args, 0), verb, at(args, 2))
		if err != nil || len(args) != 3 || strings.Join(args, " ") != strings.Join(want, " ") {
			return fmt.Errorf("argv must be [<node> --%s <member>], got %q", verb, args)
		}
		return nil
	}
}

// classBudgets 是命令类 → 执行预算的产品常量表:reg() 在登记时同步钉入
// (预算单源——RegisterClasses 与 ClassBudget 消费同一份记录;naslo-0o2m
// 跨进程装配的通道侧按它给投递呼叫定预算),工具缺席只跳过 executil
// 注册,不注销预算:预算是装配常量,不是本机工具事实(zfs classBudgets
// 同款形状,五 Provider 通道预算词表同法)。
var classBudgets = map[string]time.Duration{}

// ClassBudget 返回本 Provider 命令类的执行预算(naslo-0o2m 两进程装配:
// Core 侧聚合通道按它给投递呼叫定预算;类不在本 Provider 词表 = ok=false)。
// 与 executil 注册表解耦:通道侧进程不必装 mdadm 也能拿到同一份预算常量
// (zfs ClassBudget 同款形状)。
func ClassBudget(class string) (time.Duration, bool) {
	budget, ok := classBudgets[class]
	return budget, ok
}

// RegisterClasses 登记本 Provider 的全部命令类(按类名幂等;工具缺席跳过)。
func RegisterClasses(t Tools) []string {
	var registered []string
	reg := func(name string, timeout time.Duration, cancelSafe bool, args executil.ArgvPolicy) {
		classBudgets[name] = timeout
		if t.MDadm == "" {
			return
		}
		if _, ok := executil.Lookup(name); ok {
			return
		}
		executil.Register(executil.Class{
			Name:       name,
			Bin:        t.MDadm,
			Args:       args,
			Timeout:    timeout,
			CancelSafe: cancelSafe,
		})
		registered = append(registered, name)
	}

	// --- 只读检视类(CancelSafe=true;特权身份可用,非 root 确定性拒绝) ---
	reg(ClassDetailRead, 30*time.Second, true, func(args []string) error {
		if len(args) != 2 || args[0] != "--detail" {
			return fmt.Errorf("argv must be [--detail <node>], got %q", args)
		}
		if !validArrayNode(args[1]) {
			return fmt.Errorf("detail node %q is not a /dev/md<N> kernel node", args[1])
		}
		return nil
	})
	reg(ClassExamineRead, 30*time.Second, true, func(args []string) error {
		if len(args) != 2 || args[0] != "-E" {
			return fmt.Errorf("argv must be [-E <member>], got %q", args)
		}
		if !validMemberRef(args[1]) {
			return fmt.Errorf("examine target %q is not a stable by-id/by-path identity", args[1])
		}
		return nil
	})

	// --- 聚合效应类(CancelSafe=false;kill = EXEC_UNCERTAIN) ---
	// 预算:超块写入是秒级动作,大盘偶发慢 + 初始 resync 异步——创建/
	// 组装/回补 10 分钟(与 zfs 池效应同预算);拆卸与成员摘除分钟级。
	// 零强制旗标渲染路径。
	reg(ClassCreate, 10*time.Minute, false, validateCreateArgs)
	reg(ClassAssemble, 10*time.Minute, false, validateAssembleArgs)
	reg(ClassStop, 5*time.Minute, false, func(args []string) error {
		if len(args) != 2 || args[0] != "--stop" || !validArrayNode(args[1]) {
			return fmt.Errorf("argv must be [--stop <node>], got %q", args)
		}
		return nil
	})
	reg(ClassMemberFail, time.Minute, false, validateMemberVerbArgs("fail"))
	reg(ClassMemberRemove, time.Minute, false, validateMemberVerbArgs("remove"))
	reg(ClassMemberAdd, 10*time.Minute, false, validateMemberVerbArgs("add"))
	return registered
}

// at 越界安全的下标访问(argv 策略在畸形输入上的纯函数形态;永不 panic)。
func at(args []string, i int) string {
	if i < 0 || i >= len(args) {
		return ""
	}
	return args[i]
}

// init 在导入期按 PATH 解析注册命令类(编译期注册表姿势);解析不到的类
// 不注册,调用得到 typed EXEC_CLASS_UNREGISTERED。
func init() {
	RegisterClasses(DefaultTools())
}
