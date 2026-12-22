package remotemount

// 观察面:挂载表(/proc/self/mountinfo)里的远程条目扫描 + 有界可达性
// 探针。写后必观察的对齐物(mount.go 的结算腿消费本文件;§4.3 写后
// 观察:ACK、exit 0 都不是证据,挂载表条目才是)。
//
// 证据分离纪律(§5.1「远端身份、断连和重连单独观察」):
//   - 条目存在 = "已挂载"(内核挂载表事实);
//   - 条目存在 + 探针可读 = "可达";
//   - 条目存在 + 探针失败/超时 = "已挂载但不可达"(断连观察);
//   - 服务恢复后同一探针转绿 = "重连恢复"。
// 三个事实互不推导:绝不拿条目存在冒充可达,也绝不拿一次读失败注销条目。

import (
	"context"
	"fmt"
	"strings"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 观察面 typed 拒绝词表(mount.go 与探针共用)。
const (
	// ReasonNotMounted:挂载表里没有该挂载点的条目(任何文件系统都没有)。
	ReasonNotMounted = "NOT_MOUNTED"
	// ReasonNotRemoteMount:挂载点有主,但不是远程族文件系统——本包的
	// 卸载/探针动词拒绝触碰词表外的挂载(哪怕它叫相近的名字)。
	ReasonNotRemoteMount = "NOT_REMOTE_MOUNT"
	// ReasonProbeNoAnswer:探针预算内没有应答(硬挂载挂到被杀)。
	ReasonProbeNoAnswer = "PROBE_NO_ANSWER"
	// ReasonProbeFailed:探针以错误退出(软挂载的 EIO/EHOSTDOWN 族,
	// detail 携带 stderr 首行)。
	ReasonProbeFailed = "PROBE_FAILED"
)

// RemoteMountObservation 是挂载表里一条远程挂载的只读投影(条目不存在
// 时 Mounted=false,其余字段零值——"没挂"是观察事实,不是错误)。
type RemoteMountObservation struct {
	// Mounted:挂载表里存在该挂载点的远程族条目。
	Mounted bool
	// MountPoint / FSType / Source / Options 是条目的内核拼写(源字段
	// 保留挂载时的书写形态,实测 NFS 主机名原样出现)。
	MountPoint string
	FSType     string
	Source     string
	Options    string
}

// Observer 读挂载表并投影远程条目。Reader 是注入端口(生产
// storage.DeviceMountTargetReader,测试注入 fixture 文本)。
type Observer struct {
	Reader storage.MountTableReader
	// run 是 executil.Run 注入缝(nfs/smb control 同款;nil = 生产通道)。
	// 只有可达性探针这个只读动词经它;挂载表读取不经进程。
	run func(ctx context.Context, class string, args, env []string) (executil.Result, error)
}

// NewObserver 装配观察器;Reader 缺席是部署错误,typed 拒绝。
func NewObserver(reader storage.MountTableReader) (*Observer, error) {
	if reader == nil {
		return nil, errs.E(errs.CodeInternal, "remotemount: observer requires a mount table reader")
	}
	return &Observer{Reader: reader}, nil
}

// Observe 挂载点 → 远程条目投影。挂载表读不出 = 观察基础设施故障,typed
// OBSERVATION_STALE(fail closed:读不出 ≠ 没挂,绝不把读失败当否定证据)。
// 挂载点被词表外的文件系统占用时 Mounted=false:本包的动词由
// RequireRemoteMount 给出可读的区别,不把"别人的挂载"误报成"没挂"。
func (o *Observer) Observe(ctx context.Context, mountPoint string) (RemoteMountObservation, error) {
	raw, err := o.read(ctx)
	if err != nil {
		return RemoteMountObservation{}, err
	}
	mountPoint, err = normalizeMountPoint(mountPoint)
	if err != nil {
		return RemoteMountObservation{}, err
	}
	entry, present := scanEntry(raw, mountPoint)
	if present && RemoteFSTypes[entry.FSType] {
		entry.Mounted = true
		return entry, nil
	}
	return RemoteMountObservation{MountPoint: mountPoint}, nil
}

// ObserveAll 投影挂载表里全部远程族条目(空间观察面的候选枚举;顺序 =
// mountinfo 行序,由扫描器保证)。
func (o *Observer) ObserveAll(ctx context.Context) ([]RemoteMountObservation, error) {
	raw, err := o.read(ctx)
	if err != nil {
		return nil, err
	}
	var out []RemoteMountObservation
	for _, entry := range scanEntries(raw) {
		if !RemoteFSTypes[entry.FSType] {
			continue
		}
		out = append(out, RemoteMountObservation{
			MountPoint: entry.MountPoint,
			FSType:     entry.FSType,
			Source:     entry.Source,
			Options:    entry.Options,
			Mounted:    true,
		})
	}
	return out, nil
}

// RequireRemoteMount 取一个"已挂载且确属远程族"的条目;两种否定各自
// typed(REMOTE_MOUNT_UNRESOLVED + reason),供卸载/探针动词共用:
//   - 挂载点无任何条目 → NOT_MOUNTED;
//   - 挂载点被非远程族文件系统占用 → NOT_REMOTE_MOUNT(绝不触碰词表外
//     的挂载——本包动词的效果边界)。
func (o *Observer) RequireRemoteMount(ctx context.Context, mountPoint string) (RemoteMountObservation, error) {
	raw, err := o.read(ctx)
	if err != nil {
		return RemoteMountObservation{}, err
	}
	mountPoint, err = normalizeMountPoint(mountPoint)
	if err != nil {
		return RemoteMountObservation{}, err
	}
	entry, present := scanEntry(raw, mountPoint)
	switch {
	case !present:
		return RemoteMountObservation{}, mountRefusal(ReasonNotMounted,
			"mount point %s has no entry in the mount table", mountPoint)
	case !RemoteFSTypes[entry.FSType]:
		return RemoteMountObservation{}, mountRefusal(ReasonNotRemoteMount,
			"mount point %s is mounted as %s, which is outside the remote-mount family",
			mountPoint, entry.FSType)
	}
	entry.Mounted = true
	return entry, nil
}

// read 经端口读挂载表全文。
func (o *Observer) read(ctx context.Context) (string, error) {
	raw, err := o.Reader.ReadMountTable(ctx)
	if err != nil {
		return "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("remotemount: mount table unreadable: %v", err))
	}
	return raw, nil
}

// mountEntry 是扫描器的一条原始投影(全部文件系统,未过远程词表;
// Mounted 是结论字段,只在观察投影 RemoteMountObservation 上)。
type mountEntry struct {
	MountPoint string
	FSType     string
	Source     string
	Options    string
}

// scanEntries 扫描 mountinfo 全文,按行序返回条目(全部文件系统;远程
// 过滤由消费方按 RemoteFSTypes 做)。同一挂载点叠挂时保留首条(叠挂是
// mount --bind 域,不是本包语义)。
//
// 行格式(内核 proc_pid_mountinfo,字段以空格分隔):
//
//	36 35 98:0 /mnt1 /mnt2 rw,noatime master:1 - ext3 /dev/root rw,errors=continue
//	└可选共享字段…┘            └挂载点(八进制转义)┘            └ "-" 分隔 ┘ fstype 源 super 选项
//
// 分隔符 "-" 之后第一字段是 fstype,第二是源;super 块选项可有可无(内核
// 对部分文件系统不输出,如 proc)。畸形行是观察噪声,跳过(缺证据 =
// NOT_MOUNTED,fail closed 在上层)。
func scanEntries(raw string) []mountEntry {
	var out []mountEntry
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		sep := -1
		for i := 4; i < len(fields); i++ {
			if fields[i] == "-" {
				sep = i
				break
			}
		}
		if sep < 0 || sep+2 >= len(fields) {
			continue // 畸形行:噪声
		}
		mountPoint := unescapeMountField(fields[4])
		if seen[mountPoint] {
			continue // 叠挂保留首条
		}
		seen[mountPoint] = true
		entry := mountEntry{
			MountPoint: mountPoint,
			FSType:     fields[sep+1],
			Source:     unescapeMountField(fields[sep+2]),
		}
		if sep+3 < len(fields) {
			entry.Options = fields[sep+3]
		}
		out = append(out, entry)
	}
	return out
}

// scanEntry 是单挂载点的扫描(全文件系统;present = 有条目,无论词表)。
func scanEntry(raw, mountPoint string) (RemoteMountObservation, bool) {
	for _, entry := range scanEntries(raw) {
		if entry.MountPoint == mountPoint {
			return RemoteMountObservation{
				MountPoint: entry.MountPoint,
				FSType:     entry.FSType,
				Source:     entry.Source,
				Options:    entry.Options,
			}, true
		}
	}
	return RemoteMountObservation{MountPoint: mountPoint}, false
}

// Occupation 是挂载点的占用观察(任何文件系统族,不投影"没挂"以外的
// 结论——占用归因由消费方做)。
type Occupation struct {
	// Present:挂载表里存在该挂载点的条目(无论文件系统)。
	Present bool
	// FSType / Source 是占用者的内核拼写(Present=false 时零值)。
	FSType string
	Source string
}

// Occupied 是写前观察的占用腿:挂载点是否已被任何文件系统占用。Mount 的
// 叠挂拒绝以此为判据——Observe 只投影远程族,把本地盘占用者漏成"没挂"
// 正是要防的洞(绝不叠挂,不论对方是谁)。
func (o *Observer) Occupied(ctx context.Context, mountPoint string) (Occupation, error) {
	raw, err := o.read(ctx)
	if err != nil {
		return Occupation{}, err
	}
	mountPoint, err = normalizeMountPoint(mountPoint)
	if err != nil {
		return Occupation{}, err
	}
	if entry, present := scanEntry(raw, mountPoint); present {
		return Occupation{Present: true, FSType: entry.FSType, Source: entry.Source}, nil
	}
	return Occupation{}, nil
}

// Reachability 是一次可达性探针的结论(§5.1 断连观察的产品词汇)。
type Reachability struct {
	// Reachable:探针在预算内拿到了挂载点的 statfs 应答。
	Reachable bool
	// Reason 区分两种不可达:PROBE_NO_ANSWER(预算内未应答——硬挂载挂
	// 到被杀)/ PROBE_FAILED(快速错误——软挂载的 EIO/EHOSTDOWN 族)。
	Reason string
	// Detail 是 stderr 首行的有界摘录(内核错误文本;不含凭据)。
	Detail string
}

// Probe 对一个已挂载的远程挂载点做一次有界可达性探针。前置:挂载点必须
// 已挂载且属远程族(词表外挂载点拒绝触碰);探针类缺席(宿主无 stat)
// = typed START 失败(EXEC_START_FAILED)——可达性观察是本包承诺的观察
// 面,缺工具在构造上就不该发生(装配层声明),运行时暴露按基础设施故障
// 上抛,不静默降级为"假装可达"。
//
// 结论语义:exit 0 = Reachable;exit 1 = PROBE_FAILED(快速错误);
// 类超时(EXEC_TIMEOUT,探针 CancelSafe=true)= PROBE_NO_ANSWER。其余
// EXEC_* 结局(取消/外部杀)按观察基础设施故障上抛,调用方落 Unknown。
func (o *Observer) Probe(ctx context.Context, mountPoint string) (Reachability, error) {
	entry, err := o.RequireRemoteMount(ctx, mountPoint)
	if err != nil {
		return Reachability{}, err
	}
	argv, err := ProbeArgs(entry.MountPoint)
	if err != nil {
		return Reachability{}, err
	}
	run := o.run
	if run == nil {
		run = executil.Run
	}
	res, err := run(ctx, ClassReachProbe, argv, nil)
	if err != nil {
		if errs.Is(err, executil.CodeTimeout) {
			return Reachability{Reachable: false, Reason: ReasonProbeNoAnswer,
				Detail: "no statfs answer within the probe budget (hard mount on a dead remote)"}, nil
		}
		// 取消/外部杀/类缺席:不是远端的错,是观察腿自己的结局。
		return Reachability{}, err
	}
	if res.ExitCode == 0 {
		return Reachability{Reachable: true}, nil
	}
	return Reachability{Reachable: false, Reason: ReasonProbeFailed,
		Detail: firstLine(string(res.Stderr))}, nil
}

// firstLine 取 stderr 首行并有界(内核错误文本进 detail;有界防刷屏)。
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	const max = 256
	if len(s) > max {
		s = s[:max]
	}
	return s
}

// unescapeMountField 解码 mountinfo 路径字段的八进制转义(\040 空格、
// \011 制表、\012 换行、\134 反斜杠;内核编码,与 domain/storage 同一
// 形态,独立实现避免对域内部函数的耦合)。
func unescapeMountField(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && isOctalDigits(s[i+1:i+4]) {
			v := 0
			for j := i + 1; j < i+4; j++ {
				v = v*8 + int(s[j]-'0')
			}
			b.WriteByte(byte(v))
			i += 3
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// isOctalDigits 判定三位八进制数字串(内核转义恒为三位)。
func isOctalDigits(s string) bool {
	if len(s) != 3 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '7' {
			return false
		}
	}
	return true
}

// mountRefusal 构造观察面的 typed 拒绝(409 Blocked,reason 进 details)。
func mountRefusal(reason, format string, args ...any) error {
	return errs.E(CodeRemoteMountUnresolved, fmt.Sprintf(format, args...), "reason", reason)
}
