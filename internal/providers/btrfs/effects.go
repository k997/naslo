package btrfs

// 效应面:Btrfs 原生多盘写动词的编排与三态结算(创建/导入纳管/扩缩
// 修改)。实现域侧 RedundantCreateEffect 端口(create_redundant.go);
// 命令类在 commands_effect.go,读回复用观察面 filesystem show(observe.go)。
//
// 纪律与实机证据:
//   - 写后必观察(效应侧半):exit 0 不是证据——mkfs 后强制
//     filesystem show --raw 重读,FS UUID 认账且请求成员逐一以设备行
//     在场(udev 宿主实测形态:多设备 btrfs 每个成员携带同一 FS uuid,
//     doc.go;MISSING 行不冒充在场)才结算;证明不了 = typed
//     OPERATION_UNCERTAIN(结果不明,绝不冒充已创建,绝不盲重试,
//     纪律 1/4/6);
//   - 收据:BackendIdentity = FS UUID(show 逐字形态);DeviceRef =
//     /dev/disk/by-uuid/<fsuuid>(任一成员可挂,内核按 FS UUID 装配
//     全部成员——create_redundant.go 收据注释同文);
//   - mkfs stdout 的 UUID 行解析与实机形态:本包 testdata/
//     btrfs-effect-*.txt(2026-10-07 特权容器 root + 回环盘实建);
//   - 词表:BTRFS_RAID1→raid1 / BTRFS_SINGLE→single(数据与元数据
//     profile 恒一致);RAID10/RAID56 不出(域 create_redundancy.go
//     词表同源,argv 层同拒)。

import (
	"context"
	"fmt"
	"os"
	"path"
	"strings"
	"syscall"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 布局词 → mkfs profile(域词表冻结;词表外布局在效应面 typed 拒绝)。
var layoutProfiles = map[string]string{
	storage.LayoutBtrfsRAID1:  "raid1",
	storage.LayoutBtrfsSingle: "single",
}

// cmdRunner 是效应执行缝(生产 = executil.Run;测试注入替身)。
type cmdRunner func(ctx context.Context, class string, args []string) (executil.Result, error)

func execRun(ctx context.Context, class string, args []string) (executil.Result, error) {
	return executil.Run(ctx, class, args, nil)
}

// memberResolver 把稳定设备引用解析为内核身份 major:minor(生产 =
// stat 跟随符号链接取 st_rdev;测试注入)。解析失败 = 证据读不到,
// fail closed。
type memberResolver func(ref string) (string, error)

// observer 是读回腿的事实源(filesystem show;生产 = ExecObserver,
// 测试注入 golden)。
type observer func(ctx context.Context) (string, error)

// Effects 是 Btrfs 的效应动词面。全部依赖构造期注入,零全局状态。
type Effects struct {
	run           cmdRunner
	observe       observer
	resolveMember memberResolver
	// mounts 是挂载表读取端(naslo-w7fdr):device add/delete 的目标
	// FS 由 mountpoint 位参决定,身份锚却是 targetMember 所属 FS 的
	// UUID——效应前必须用挂载表证明两者是同一个 FS,否则成员盘会被
	// 加进/删自另一个文件系统。nil = 证据缝缺席,device 动词 fail-closed
	// 拒绝(零效应)。
	mounts storage.MountTableReader
}

// EffectChannel 是效应执行通道的消费缝(naslo-tr4p:生产装配注入 nas-helper
// 的 storage.agg.<class> 受控通道;见 cmd/nasd 的适配)。
type EffectChannel interface {
	RunClass(ctx context.Context, class string, args []string) (executil.Result, error)
}

// NewEffects 装配生产效应面。
func NewEffects() *Effects {
	return &Effects{
		run:           execRun,
		observe:       ExecObserver{}.FSShow,
		resolveMember: statMemberResolver(),
		mounts:        storage.DeviceMountTargetReader{},
	}
}

// NewEffectsVia 装配经受控通道的效应面(naslo-tr4p):创建链的全部命令类
// ——mkfs 效应与 filesystem show 收据读回——都经通道执行。生产身份
// (nasd 非 root,无 disk 组)对成员设备 open 即 EACCES:效应腿直跑必拒
// (naslo-n1fi 实机钉死),读回腿直跑会观察到非 root 降级形态(show 设备
// 行退化 MISSING,doc.go 实测)而收据必 UNCERTAIN——两条腿同经特权通道
// 不是口味,是收据可结算的前提。
func NewEffectsVia(channel EffectChannel) *Effects {
	return &Effects{
		run: channel.RunClass,
		observe: func(ctx context.Context) (string, error) {
			res, err := channel.RunClass(ctx, ClassFSShow, []string{"filesystem", "show", "--raw"})
			if err != nil {
				return "", err
			}
			return checkedStdout(ClassFSShow, res)
		},
		resolveMember: statMemberResolver(),
		// 挂载表是本机内核事实(nasd 可读 /proc/self/mountinfo),不经
		// 特权通道(naslo-w7fdr:通道只承载命令类执行;挂载表直读)。
		mounts: storage.DeviceMountTargetReader{},
	}
}

// statMemberResolver 是成员引用 → major:minor 的生产解析腿(os.Stat 跟随
// 符号链接取 st_rdev)。
func statMemberResolver() memberResolver {
	return func(ref string) (string, error) {
		fi, err := os.Stat(ref)
		if err != nil {
			return "", err
		}
		return deviceNumberOfStat(fi), nil
	}
}

// deviceNumberOfStat 把设备节点的内核身份解码为 "major:minor"(huge
// dev_t 编码;helper 侧独立实现同规则,跨 Provider 不互 import)。
func deviceNumberOfStat(fi os.FileInfo) string {
	sys, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	rdev := uint64(sys.Rdev)
	major := (rdev >> 8) & 0xfff
	major |= (rdev >> 32) & ^uint64(0xfff)
	minor := rdev & 0xff
	minor |= (rdev >> 12) & ^uint64(0xff)
	return fmt.Sprintf("%d:%d", major, minor)
}

// CreateRedundant 实现域 RedundantCreateEffect:布局闸 → mkfs.btrfs
// (创建即格式化,Btrfs 无第二效应)→ stdout UUID 提取 → filesystem
// show 读回认账(FS UUID + 成员全覆盖、无 MISSING)→ 收据。
func (e *Effects) CreateRedundant(ctx context.Context, req storage.RedundantEffectRequest) (storage.RedundantCreateReceipt, error) {
	profile, ok := layoutProfiles[req.Layout]
	if !ok {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("btrfs: layout %q does not belong to this backend or is not delivered by this build", req.Layout),
			"field", "layout", "layout", req.Layout)
	}
	if len(req.Members) < 2 {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"btrfs: multi-device creation requires at least 2 member disks", "field", "members")
	}
	args, err := mkfsArgs(profile, req.Members)
	if err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	res, err := e.run(ctx, ClassFSMkfs, args)
	if err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	if res.ExitCode != 0 {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("btrfs: %s exited %d: %s", ClassFSMkfs, res.ExitCode, firstLine(res.Stderr, res.Stdout)),
			"class", ClassFSMkfs)
	}
	fsuuid := mkfsUUIDFromStdout(string(res.Stdout))
	if fsuuid == "" {
		return storage.RedundantCreateReceipt{}, e.unproven("mkfs", profile,
			fmt.Errorf("mkfs stdout carries no parseable UUID line (form drift? see testdata)"))
	}
	// 写后必观察:show 重读,按 FS UUID 认账(成员覆盖 + 无 MISSING)。
	if err := e.auditShow(ctx, fsuuid, req.Members); err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	return storage.RedundantCreateReceipt{
		Backend:         storage.BackendBtrfs,
		Layout:          req.Layout,
		BackendIdentity: fsuuid,
		DeviceRef:       "/dev/disk/by-uuid/" + fsuuid,
		Members:         append([]string(nil), req.Members...),
	}, nil
}

// ScanDevices 是导入/纳管动词(device scan <members...>):内核注册
// 成员上的 btrfs 超块。读回认账 = 每个成员都出现在某个 FS 的设备表
// (show --raw <member> 发现即事实;导入建立事实,不授予修改权)。
// 暂存记账(naslo-3pkb):需求票 naslo-d3z.3(阶段②命令类);无生产接线。
func (e *Effects) ScanDevices(ctx context.Context, members []string) error {
	if err := validMembers(members); err != nil {
		return errs.E(errs.CodeSchemaInvalid, err.Error())
	}
	args := append([]string{"device", "scan"}, members...)
	res, err := e.run(ctx, ClassDeviceScan, args)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("btrfs: %s exited %d: %s", ClassDeviceScan, res.ExitCode, firstLine(res.Stderr, res.Stdout)),
			"class", ClassDeviceScan)
	}
	for _, m := range members {
		raw, err := e.observe(ctx)
		if err != nil {
			return e.unproven("device scan", m, err)
		}
		if !memberListed(ParseFilesystemShow(raw), m, e.resolveMember) {
			return e.unproven("device scan", m, fmt.Errorf("member is absent from every filesystem device table after scan"))
		}
	}
	return nil
}

// AddDevice 是扩容修改动词(device add <new> <mountpoint>):target 是
// 标识目标 FS 的既有成员。读回认账 = new 成员以同一 FS UUID 出现在
// 设备表(扩容未证明 = UNCERTAIN)。
// 暂存记账(naslo-3pkb):需求票 naslo-d3z.3(阶段②命令类;扩容产品面
// epic naslo-d3z.8);无生产接线。
func (e *Effects) AddDevice(ctx context.Context, targetMember, newMember, mountPoint string) error {
	return e.deviceVerb(ctx, ClassDeviceAdd, "add", targetMember, newMember, mountPoint, true)
}

// DeleteDevice 是缩容修改动词(device delete <victim> <mountpoint>)。
// 读回认账 = victim 成员从目标 FS 的设备表消失(占用中删除由内核确定
// 性拒绝,DEPENDENCY_BLOCKED 逐字上抛,永不强制)。victim == target
// Member 的自指删除在效应前 typed 拒绝:读回定位锚(以成员解析目标 FS
// 身份)随被删成员消失,结论虽对但错误分类必绕道 UNCERTAIN——请求侧
// 词形错误直拒,零效应。
// 暂存记账(naslo-3pkb):需求票 naslo-d3z.3(阶段②命令类;修复
// naslo-e05u);无生产接线。
func (e *Effects) DeleteDevice(ctx context.Context, targetMember, victimMember, mountPoint string) error {
	if victimMember == targetMember {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("btrfs: device delete refuses a self-referential victim (%s); deleting the member that anchors the target fs identity loses the read-back anchor", victimMember),
			"field", "victimMember", "member", victimMember)
	}
	return e.deviceVerb(ctx, ClassDeviceDelete, "delete", targetMember, victimMember, mountPoint, false)
}

func (e *Effects) deviceVerb(ctx context.Context, class, verb, targetMember, member, mountPoint string, wantPresent bool) error {
	if !validMemberRef(targetMember) || !validMemberRef(member) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("btrfs: device %q/%q is not a stable by-id/by-path identity", targetMember, member))
	}
	// 挂载点词形先拒(效应前零 argv):相对路径按守护进程 cwd 解析,而
	// mountpoint 位参决定效应落在哪个 FS——请求侧词形错误不进入观测面。
	if !validPathArg(mountPoint) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("btrfs: mountpoint %q must be an absolute bounded path; a relative path resolves against the daemon cwd and the effect target would be unbound from the request", mountPoint),
			"field", "mountPoint", "mountPoint", mountPoint)
	}
	// 目标 FS 身份先读(效应前):按既有成员解析 FS UUID——身份锚是 FS
	// UUID,不是挂载点词形。
	raw, err := e.observe(ctx)
	if err != nil {
		return err
	}
	fss := ParseFilesystemShow(raw)
	uuid, err := fsUUIDOfMemberIn(fss, targetMember, e.resolveMember)
	if err != nil {
		return err
	}
	// 身份锚与效应目标绑定核验(naslo-w7fdr):argv 的 mountpoint 决定
	// 内核在哪个 FS 上落 device add/delete,与 uuid 之间没有天然绑定——
	// 错配的 mountpoint 会把成员盘加进另一个文件系统。效应前用挂载表
	// 证明 mountpoint 所在的 FS 就是 uuid 所指 FS;证明不了 = typed 拒绝,
	// 零 argv。
	if err := e.proveMountPointTargetsFS(ctx, mountPoint, uuid, fss); err != nil {
		return err
	}
	args := []string{"device", verb, member, mountPoint}
	res, err := e.run(ctx, class, args)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("btrfs: %s exited %d: %s", class, res.ExitCode, firstLine(res.Stderr, res.Stdout)),
			"class", class)
	}
	raw, err = e.observe(ctx)
	if err != nil {
		return e.unproven("device "+verb, member, err)
	}
	present := fsContainsMember(ParseFilesystemShow(raw), uuid, member, e.resolveMember)
	if present != wantPresent {
		return e.unproven("device "+verb, member, fmt.Errorf(
			"member presence under fs %s is %v, want %v", uuid, present, wantPresent))
	}
	return nil
}

// proveMountPointTargetsFS 证明挂载点所在的文件系统就是身份锚所指的 FS
// (naslo-w7fdr):挂载表定位覆盖 mountpoint 的最长挂载项(内核解析路径
// 到 FS 的同一规则),项必须是 btrfs 且其 source 解析出的设备是该 FS 的
// 成员行。任何一步证明不了都 typed DEPENDENCY_BLOCKED(零效应):
//   - 挂载表读取端缺席/读不出 = 证据缝不可观察;
//   - 没有任何挂载项覆盖 mountpoint = 挂载关系证明不了;
//   - fstype 非 btrfs = 目标根本不是 btrfs 文件系统;
//   - source 不是 uuid 所指 FS 的成员 = 两个不同 FS,效应会落到另一个
//     文件系统上。
func (e *Effects) proveMountPointTargetsFS(ctx context.Context, mountPoint, fsuuid string, fss []Filesystem) error {
	refuse := func(msg string, kv ...string) error {
		details := append([]string{"mountpoint", mountPoint, "fsUUID", fsuuid}, kv...)
		return errs.E(errs.CodeDependencyBlocked, msg, details...)
	}
	if e.mounts == nil {
		return refuse(fmt.Sprintf("btrfs: no mount table reader is wired; the filesystem behind mountpoint %q cannot be proven to be fs %s", mountPoint, fsuuid))
	}
	raw, err := e.mounts.ReadMountTable(ctx)
	if err != nil {
		return refuse(fmt.Sprintf("btrfs: mount table unreadable; the filesystem behind mountpoint %q cannot be proven to be fs %s", mountPoint, fsuuid),
			"cause", err.Error())
	}
	entry, ok := mountEntryCovering(raw, mountPoint)
	if !ok {
		return refuse(fmt.Sprintf("btrfs: mountpoint %q has no covering mount table entry; the filesystem the kernel would target cannot be proven to be fs %s", mountPoint, fsuuid))
	}
	if entry.FSType != "btrfs" {
		return refuse(fmt.Sprintf("btrfs: mountpoint %q is a %s mount, not btrfs; the effect target is not fs %s", mountPoint, entry.FSType, fsuuid),
			"fstype", entry.FSType)
	}
	if entry.Source == "" || !fsContainsMember(fss, fsuuid, entry.Source, e.resolveMember) {
		return refuse(fmt.Sprintf("btrfs: mountpoint %q is mounted from %q, which is not a member of the identity-anchored filesystem %s; device %q would be added to or deleted from a different filesystem", mountPoint, entry.Source, fsuuid, mountPoint),
			"mountSource", entry.Source)
	}
	return nil
}

// mountEntry 是挂载表里的一项(本面只消费定位目标 FS 的三元组)。
type mountEntry struct {
	MountPoint string
	FSType     string
	Source     string
}

// mountEntryCovering 返回覆盖 target 的最长挂载项(mountinfo 行形:
// id parent major:minor root mountpoint options [optional...] - fstype
// source superopts;可选字段决定分隔符位置,从第 7 个字段起找 "-")。
// 覆盖 = 挂载点是 target 本身或 target 的路径前缀(内核解析路径到所在
// FS 的同一规则);多个命中取最长前缀。挂载点字段按内核八进制转义解码。
// 畸形行是观察噪声,跳过(覆盖证明不了 = 调用方 fail-closed 拒绝)。
func mountEntryCovering(raw, target string) (mountEntry, bool) {
	target = path.Clean(target)
	var best mountEntry
	found := false
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 7 {
			continue
		}
		sep := -1
		for i := 6; i < len(fields); i++ {
			if fields[i] == "-" {
				sep = i
				break
			}
		}
		if sep < 0 || sep+2 >= len(fields) {
			continue
		}
		mp := path.Clean(unescapeMountField(fields[4]))
		if !pathCoveredBy(target, mp) {
			continue
		}
		if found && len(mp) <= len(best.MountPoint) {
			continue
		}
		best = mountEntry{MountPoint: mp, FSType: fields[sep+1], Source: unescapeMountField(fields[sep+2])}
		found = true
	}
	return best, found
}

// pathCoveredBy 报告绝对路径 target 是否落在挂载点 mountPoint 覆盖范围
// 内(相等或路径前缀,斜杠边界;根挂载点覆盖一切绝对路径)。
func pathCoveredBy(target, mountPoint string) bool {
	if mountPoint == "/" {
		return strings.HasPrefix(target, "/")
	}
	return target == mountPoint || strings.HasPrefix(target, mountPoint+"/")
}

// unescapeMountField 解码 mountinfo 路径字段的内核八进制转义(\040 空格、
// \011 tab、\012 换行、\134 反斜杠;通用三位八进制形态)——挂载点/源
// 字段以转义形态回报,含空白路径必须先反转义再比对。独立实现,跨
// Provider 不互 import(domain/storage/mountprobe.go 同款语义)。
func unescapeMountField(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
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

// fsUUIDOfMember 读回一个成员所属 FS 的 UUID(show --raw 全表;成员
// 不属于任何 FS = 观察事实,typed 拒绝——目标 FS 证明不了就动不了)。
func (e *Effects) fsUUIDOfMember(ctx context.Context, member string) (string, error) {
	raw, err := e.observe(ctx)
	if err != nil {
		return "", err
	}
	return fsUUIDOfMemberIn(ParseFilesystemShow(raw), member, e.resolveMember)
}

// fsUUIDOfMemberIn 在已解析的 show 表里定位成员所属 FS 的 UUID。
func fsUUIDOfMemberIn(fss []Filesystem, member string, resolve memberResolver) (string, error) {
	for _, fs := range fss {
		if fsContainsMember([]Filesystem{fs}, fs.UUID, member, resolve) {
			return fs.UUID, nil
		}
	}
	return "", errs.E(errs.CodeDependencyBlocked,
		fmt.Sprintf("btrfs: member %s does not belong to any observable filesystem; refusing to act without a target identity", member),
		"member", member)
}

// auditShow 是创建链的读回核算:FS UUID 在场、每个请求成员出现在该 FS
// 设备表、无 MISSING 行(不完整观察不冒充完整)。
func (e *Effects) auditShow(ctx context.Context, fsuuid string, members []string) error {
	raw, err := e.observe(ctx)
	if err != nil {
		return e.unproven("mkfs", fsuuid, err)
	}
	fss := ParseFilesystemShow(raw)
	var found *Filesystem
	for i := range fss {
		if fss[i].UUID == fsuuid {
			found = &fss[i]
			break
		}
	}
	if found == nil {
		return e.unproven("mkfs", fsuuid, fmt.Errorf("fs %s absent from the post-create show", fsuuid))
	}
	if found.Incomplete() {
		return e.unproven("mkfs", fsuuid, fmt.Errorf("fs %s carries MISSING device rows", fsuuid))
	}
	if len(found.Devices) != len(members) {
		return e.unproven("mkfs", fsuuid, fmt.Errorf("fs %s lists %d devices, want %d",
			fsuuid, len(found.Devices), len(members)))
	}
	for _, m := range members {
		if !fsContainsMember(fss, fsuuid, m, e.resolveMember) {
			return e.unproven("mkfs", fsuuid, fmt.Errorf("member %s is absent from fs %s device table", m, fsuuid))
		}
	}
	return nil
}

// fsContainsMember 报告一个成员是否以设备行出现在指定 FS 的设备表
// (show 的 path 是内核解析词形,按 major:minor 对齐)。
func fsContainsMember(fss []Filesystem, fsuuid, member string, resolve memberResolver) bool {
	mm, err := resolve(member)
	if err != nil {
		return false
	}
	for _, fs := range fss {
		if fs.UUID != fsuuid {
			continue
		}
		for _, d := range fs.Devices {
			if d.Missing {
				continue
			}
			if key, err := resolve(d.Path); err == nil && key == mm {
				return true
			}
		}
	}
	return false
}

// memberListed 报告一个成员出现在任意 FS 的设备表(导入发现判定)。
func memberListed(fss []Filesystem, member string, resolve memberResolver) bool {
	for _, fs := range fss {
		if fsContainsMember([]Filesystem{fs}, fs.UUID, member, resolve) {
			return true
		}
	}
	return false
}

// mkfsUUIDFromStdout 从 mkfs.btrfs stdout 提取新 FS UUID(实机形态
// 「UUID:               <uuid>」行——大写 UUID 键,冒号后多空白对齐,
// testdata/btrfs-effect-mkfs-raid1.txt 逐字在案;filesystem show 的
// 「uuid:」小写键是另一张表的形态,两形都吃)。解析不到 = 空串(调用
// 方按结果不明处理)。
func mkfsUUIDFromStdout(stdout string) string {
	for _, line := range strings.Split(stdout, "\n") {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) < len("uuid:") {
			continue
		}
		key, rest, ok := strings.Cut(trimmed, ":")
		if !ok || !strings.EqualFold(key, "UUID") {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) >= 1 {
			return fields[0]
		}
	}
	return ""
}

// unproven 是「效应已发出而读回证明不了」的统一 typed 形态。
func (e *Effects) unproven(verb, target string, cause error) error {
	return errs.E(errs.CodeOperationUncertain,
		fmt.Sprintf("btrfs: %s of %s exited but the read-back does not confirm the outcome; re-observe before any retry", verb, target),
		"target", target, "cause", cause.Error())
}

// firstLine 取 stderr 首行(stderr 空时回落 stdout),有界。
func firstLine(stderr, stdout []byte) string {
	msg := strings.TrimSpace(string(stderr))
	if msg == "" {
		msg = strings.TrimSpace(string(stdout))
	}
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if len(msg) > 256 {
		msg = msg[:256]
	}
	return msg
}
