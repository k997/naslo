package mdadm

// 效应面:mdadm 聚合写动词的编排与三态结算(创建/组装导入/成员维护/
// 拆卸)。实现域侧 RedundantCreateEffect 端口(create_redundant.go);
// 命令类在 commands.go(argv 白名单),纪律与两处实机钉死记录:
//
//   - 写后必观察(效应侧半):exit 0 不是证据——创建/组装/回补后强制
//     mdadm --detail 读回,ARRAY UUID 与成员表认账才算结算;读回证明
//     不了 = typed OPERATION_UNCERTAIN(结果不明,绝不冒充已创建,
//     绝不盲重试第二效应,纪律 1/4/6);
//   - 特权与真实二进制:类按 PATH 解析注册,调用以运行身份执行——非
//     root 身份会观察到 mdadm 的确定性拒绝(exit 4,"must be super-
//     user",doc.go 实测),typed DEPENDENCY_BLOCKED 逐字上抛(诚实
//     拒绝,fail closed,纪律 5);
//   - argv 词形与输出形态逐字证据:本包 testdata/mdadm-effect-*.txt
//     (2026-10-07 特权容器 root + 回环盘实建,纪律 9)。
//
// 节点选择(/dev/md<N>):创建需要显式内核节点。选点读两个世界事实——
// /proc/mdstat 的活动阵列与 /dev 的既有 md 节点——取两者都缺席的最小
// 下标(0..255 有界)。选点世界事实是效应局部规划,不是台账;并发竞争
// 由 mdadm 自身的核验拒绝兜底(节点已被占用 = 观察到的确定性失败,
// typed DEPENDENCY_BLOCKED,不重试)。

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 布局词 → RAID 级别(域词表 create_redundancy.go 冻结;词表外布局在
// 效应面 typed 拒绝——双闸与域 ValidateRedundantLayout 同表)。
var layoutLevels = map[string]string{
	storage.LayoutMDADMRAID0:  "0",
	storage.LayoutMDADMRAID1:  "1",
	storage.LayoutMDADMRAID5:  "5",
	storage.LayoutMDADMRAID6:  "6",
	storage.LayoutMDADMRAID10: "10",
}

// cmdRunner 是效应执行缝(生产 = executil.Run;测试注入替身)。
type cmdRunner func(ctx context.Context, class string, args []string) (executil.Result, error)

func execRun(ctx context.Context, class string, args []string) (executil.Result, error) {
	return executil.Run(ctx, class, args, nil)
}

// memberResolver 把稳定设备引用解析为 boot 期内核身份 major:minor
// (生产 = stat 跟随符号链接取 st_rdev;测试注入)。解析失败 = 证据
// 读不到,fail closed(收据成员覆盖核算不了 = 结果不明)。
type memberResolver func(ref string) (string, error)

// Effects 是 mdadm 的效应动词面。全部依赖构造期注入,零全局状态。
type Effects struct {
	run cmdRunner
	// mdstat 是节点选点的活动阵列事实源(/proc/mdstat;观察面既有端口)。
	mdstat Reader
	// devNodes 是 /dev 设备节点枚举缝(节点选点的第二事实源)。
	devNodes func() ([]os.DirEntry, error)
	// resolveMember 是成员引用 → major:minor 的解析缝(收据成员覆盖核算)。
	resolveMember memberResolver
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
		mdstat:        ReaderFunc(readProcMDStat),
		devNodes:      func() ([]os.DirEntry, error) { return os.ReadDir("/dev") },
		resolveMember: statMemberResolver(),
	}
}

// NewEffectsVia 装配经受控通道的效应面(naslo-tr4p):创建效应与 --detail
// 收据读回都经通道执行。mdadm 对非 root 身份连只读检视都确定性拒绝
// ("must be super-user",doc.go 实测)——生产身份下读回腿直跑 = 收据必
// OBSERVATION_STALE,两条腿同经特权通道是收据可结算的前提。节点选点
// (/proc/mdstat + /dev)零特权,保留进程内直读。
func NewEffectsVia(channel EffectChannel) *Effects {
	return &Effects{
		run:           channel.RunClass,
		mdstat:        ReaderFunc(readProcMDStat),
		devNodes:      func() ([]os.DirEntry, error) { return os.ReadDir("/dev") },
		resolveMember: statMemberResolver(),
	}
}

// statMemberResolver 是成员引用 → boot 期内核身份的生产解析腿(os.Stat
// 跟随符号链接取 st_rdev;stat 无需写权,进程内可做)。
func statMemberResolver() memberResolver {
	return func(ref string) (string, error) {
		fi, err := os.Stat(ref)
		if err != nil {
			return "", err
		}
		return deviceNumberOfRdev(fi), nil
	}
}

// readProcMDStat 是 /proc/mdstat 的生产读腿。
func readProcMDStat(_ context.Context) (string, error) {
	raw, err := os.ReadFile("/proc/mdstat")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// CreateRedundant 实现域 RedundantCreateEffect:布局闸 → 节点选点 →
// 创建效应(恰好一次)→ --detail 读回认账(UUID + 成员全覆盖)→ 收据。
func (e *Effects) CreateRedundant(ctx context.Context, req storage.RedundantEffectRequest) (storage.RedundantCreateReceipt, error) {
	level, ok := layoutLevels[req.Layout]
	if !ok {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mdadm: layout %q does not belong to this backend", req.Layout),
			"field", "layout", "layout", req.Layout)
	}
	node, err := e.pickArrayNode(ctx)
	if err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	args, err := createArrayArgs(node, level, req.Members)
	if err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	if err := e.effect(ctx, ClassCreate, args); err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	detail, err := e.readDetail(ctx, node)
	if err != nil {
		return storage.RedundantCreateReceipt{}, e.unproven("create", node, err)
	}
	if err := auditDetail(detail, level, req.Members, e.resolveMember); err != nil {
		return storage.RedundantCreateReceipt{}, e.unproven("create", node, err)
	}
	return storage.RedundantCreateReceipt{
		Backend:         storage.BackendMDADM,
		Layout:          req.Layout,
		BackendIdentity: detail.UUID,
		DeviceRef:       node,
		Members:         append([]string(nil), req.Members...),
	}, nil
}

// Assemble 是导入/纳管动词:超块在场的既有成员按词表聚合(mdadm
// --assemble --run)。与创建同一读回纪律:UUID + 成员覆盖认账才结算。
// 已组装/外来占用的确定性拒绝由 mdadm 逐字上抛(DEPENDENCY_BLOCKED)。
// 暂存记账(naslo-3pkb):需求票 naslo-d3z.3(阶段②命令类);无生产接线。
func (e *Effects) Assemble(ctx context.Context, members []string) (storage.RedundantCreateReceipt, error) {
	node, err := e.pickArrayNode(ctx)
	if err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	args, err := assembleArrayArgs(node, members)
	if err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	if err := e.effect(ctx, ClassAssemble, args); err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	detail, err := e.readDetail(ctx, node)
	if err != nil {
		return storage.RedundantCreateReceipt{}, e.unproven("assemble", node, err)
	}
	if err := auditDetail(detail, strings.TrimPrefix(detail.Level, "raid"), members, e.resolveMember); err != nil {
		return storage.RedundantCreateReceipt{}, e.unproven("assemble", node, err)
	}
	return storage.RedundantCreateReceipt{
		Backend:         storage.BackendMDADM,
		Layout:          "",
		BackendIdentity: detail.UUID,
		DeviceRef:       node,
		Members:         append([]string(nil), members...),
	}, nil
}

// AddMember 是回补动词(<node> --add <member>;重建由内核异步进行)。
// 读回认账 = 成员表出现该成员的 major:minor;进度等待归观察面(mdstat
// 的 resync/recovery 进度行),本动词不等待收敛——受理与完成分离。
// 暂存记账(naslo-3pkb):需求票 naslo-d3z.3(阶段②命令类;替盘产品面
// epic naslo-d3z.8,身份前置 naslo-kn5w);无生产接线。
func (e *Effects) AddMember(ctx context.Context, node, member string) error {
	mm, err := e.resolveMember(member)
	if err != nil {
		// 前置解析失败(效应未发出、命令零 spawn)是确定性的身份证据
		// 缺失,不是结果不明(naslo-kn5w):映射 OBSERVATION_STALE(与
		// AddSpare 写前身份读不到同词形);unproven 严格保留给效应
		// 发出之后的读回不认账。
		return errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mdadm: member %s identity cannot be read before --add: %v", member, err),
			"target", member)
	}
	return e.memberVerb(ctx, ClassMemberAdd, "add", node, member, func(d DetailReport) error {
		for _, m := range d.Members {
			if m.MajorMinor == mm {
				return nil
			}
		}
		return fmt.Errorf("member %s (%s) did not appear in the member table of %s after --add", member, mm, node)
	})
}

// AddSpare 将一块空闲成员盘作为独立 spare 加入完整健康的阵列。写前读取
// --detail 并拒绝 degraded/resync/recovery/reshape 等状态；写后要求同一
// ARRAY UUID、活动/阵列计数不变、spare/working/total 计数各增一，并且新
// 成员行明确是 RaidDevice=-1、State=spare。若竞争导致该盘变成重建成员，
// 效应已经发出但不能证明是 spare，返回 OPERATION_UNCERTAIN，必须先观察。
func (e *Effects) AddSpare(ctx context.Context, node, member string) error {
	args, err := memberVerbArgs(node, "add", member)
	if err != nil {
		return errs.E(errs.CodeSchemaInvalid, err.Error())
	}
	if e.resolveMember == nil {
		return errs.E(errs.CodeInternal, "mdadm: spare effect requires a member identity resolver")
	}
	mm, err := e.resolveMember(member)
	if err != nil {
		return errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mdadm: spare target %s identity cannot be read before --add: %v", member, err),
			"target", member)
	}
	before, err := e.readDetail(ctx, node)
	if err != nil {
		return err
	}
	if err := validateSparePrecondition(before, node, mm); err != nil {
		return err
	}
	if err := e.effect(ctx, ClassMemberAdd, args); err != nil {
		return err
	}
	after, err := e.readDetail(ctx, node)
	if err != nil {
		return e.unproven("add-spare", node, err)
	}
	if err := confirmSpareReadback(before, after, node, mm); err != nil {
		return e.unproven("add-spare", node, err)
	}
	return nil
}

func validateSparePrecondition(d DetailReport, node, memberMM string) error {
	if d.Device != node || d.UUID == "" || d.Level == "" ||
		!d.deviceCountsComplete || len(d.State) == 0 {
		return errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mdadm: --detail of %s lacks its device identity, ARRAY UUID, or complete device counts", node))
	}
	if d.TotalDevices != d.WorkingDevices+d.FailedDevices ||
		d.WorkingDevices != d.ActiveDevices+d.SpareDevices {
		return errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mdadm: --detail of %s has inconsistent device counters", node))
	}
	switch d.Level {
	case "raid1", "raid5", "raid6", "raid10":
	default:
		return errs.E(errs.CodeUnsupported,
			fmt.Sprintf("mdadm: level %q does not support this provider's spare action", d.Level),
			"target", node, "level", d.Level)
	}
	if d.RaidDevices <= 0 || d.ActiveDevices != d.RaidDevices || d.FailedDevices != 0 ||
		d.WorkingDevices != d.ActiveDevices+d.SpareDevices || !detailStateIsClean(d.State) {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("mdadm: refusing to add a spare to %s unless the array is complete, clean, and idle", node),
			"target", node)
	}
	for _, m := range d.Members {
		if m.MajorMinor == memberMM {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("mdadm: spare target %s is already present in array %s", memberMM, node),
				"target", node)
		}
	}
	return nil
}

func confirmSpareReadback(before, after DetailReport, node, memberMM string) error {
	if after.Device != node || !after.deviceCountsComplete || after.UUID == "" || after.UUID != before.UUID {
		return fmt.Errorf("--detail did not preserve device identity, ARRAY UUID, and complete counters")
	}
	if after.Level != before.Level || after.RaidDevices != before.RaidDevices ||
		after.ActiveDevices != before.ActiveDevices || after.FailedDevices != 0 ||
		after.SpareDevices != before.SpareDevices+1 ||
		after.WorkingDevices != before.WorkingDevices+1 ||
		after.TotalDevices != before.TotalDevices+1 || !detailStateIsClean(after.State) {
		return fmt.Errorf("--detail does not prove exactly one idle spare was added to the unchanged healthy array")
	}
	var found int
	for _, m := range after.Members {
		if m.MajorMinor != memberMM {
			continue
		}
		found++
		if m.RaidDevice != -1 || m.State != "spare" {
			return fmt.Errorf("member %s read back as raid-device %d state %q, want an idle spare", memberMM, m.RaidDevice, m.State)
		}
	}
	if found != 1 {
		return fmt.Errorf("member %s appears %d times in the post-add member table, want once", memberMM, found)
	}
	return nil
}

// detailStateIsClean fails closed on any state token outside the observed idle
// set. In particular, resync/recovery/reshape/check tokens must block AddSpare.
func detailStateIsClean(states []string) bool {
	clean := false
	for _, state := range states {
		switch strings.TrimSpace(state) {
		case "active":
		case "clean":
			clean = true
		default:
			return false
		}
	}
	return clean
}

// FailMember 是故障注入/摘除前置动词(<node> --fail <member>)。读回认账
// = 该成员行 State 携带 faulty。暂存记账(naslo-3pkb):需求票
// naslo-d3z.3(阶段②命令类;替盘产品面 epic naslo-d3z.8,身份前置
// naslo-kn5w);无生产接线。
func (e *Effects) FailMember(ctx context.Context, node, member string) error {
	mm, err := e.resolveMember(member)
	if err != nil {
		// 同 AddMember(naslo-kn5w):效应前的身份读不到 = 确定性
		// OBSERVATION_STALE,不占 OPERATION_UNCERTAIN 语义。
		return errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mdadm: member %s identity cannot be read before --fail: %v", member, err),
			"target", member)
	}
	return e.memberVerb(ctx, ClassMemberFail, "fail", node, member, func(d DetailReport) error {
		for _, m := range d.Members {
			if m.MajorMinor == mm && strings.Contains(m.State, "faulty") {
				return nil
			}
		}
		return fmt.Errorf("member %s shows no faulty row in the detail of %s after --fail", member, node)
	})
}

// RemoveMember 是成员摘除动词(<node> --remove <member>)。读回认账 =
// 成员表不再有该成员的 major:minor(removed 行的 MajorMinor 同样核算)。
// 暂存记账(naslo-3pkb):需求票 naslo-d3z.3(阶段②命令类;替盘产品面
// epic naslo-d3z.8,身份前置 naslo-kn5w);无生产接线。
func (e *Effects) RemoveMember(ctx context.Context, node, member string) error {
	mm, err := e.resolveMember(member)
	if err != nil {
		// 同 AddMember(naslo-kn5w):效应前的身份读不到 = 确定性
		// OBSERVATION_STALE,不占 OPERATION_UNCERTAIN 语义。
		return errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mdadm: member %s identity cannot be read before --remove: %v", member, err),
			"target", member)
	}
	return e.memberVerb(ctx, ClassMemberRemove, "remove", node, member, func(d DetailReport) error {
		for _, m := range d.Members {
			if m.MajorMinor == mm {
				return fmt.Errorf("member %s still appears in the member table of %s after --remove", member, node)
			}
		}
		return nil
	})
}

// detailGoneForms 是 --detail 非零退出中被实机钉死为「阵列已不在」的
// stderr/stdout 词形(tests/vm 腿逐字钉死后才可加入,预计
// "does not appear to be active" 一族,待实机核实)。exit 1 是 mdadm
// 通用错误码:非 root 的 "must be super-user"(doc.go 实测)与真缺席
// 同码,不可按退出码区分。表空 = 一切非零退出都证明不了 gone,保守
// OPERATION_UNCERTAIN(naslo-f66x;对照 SuperblockGone 的
// "No md superblock" 与 zfs SnapshotDestroy 的 "does not exist"——
// 只有逐字钉死的词形才结算缺席)。
var detailGoneForms []string

// Stop 是拆卸动词(--stop <node>)。效应腿(--stop exit 0)仍是主要
// 证据;gone 复核腿按词形分诊(naslo-f66x):--detail 仍 exit 0 = 阵列
// 仍应答,停止未证明,UNCERTAIN;非零退出仅当逐字携带实机钉死的缺席
// 词形(detailGoneForms)才结算 gone——其余一切非零退出(含非 root
// 拒绝、cannot-open 形态)保守 UNCERTAIN:「读不到」绝不冒充「已停」。
// 暂存记账(naslo-3pkb):需求票 naslo-d3z.3(阶段②命令类);无生产接线。
func (e *Effects) Stop(ctx context.Context, node string) error {
	args, err := createStopArgs(node)
	if err != nil {
		return err
	}
	if err := e.effect(ctx, ClassStop, args); err != nil {
		return err
	}
	res, runErr := e.run(ctx, ClassDetailRead, []string{"--detail", node})
	if runErr != nil {
		return e.unproven("stop", node, runErr)
	}
	if res.ExitCode == 0 {
		return e.unproven("stop", node, fmt.Errorf("array %s still answers --detail after --stop", node))
	}
	out := string(res.Stdout) + string(res.Stderr)
	for _, form := range detailGoneForms {
		if strings.Contains(out, form) {
			return nil
		}
	}
	return e.unproven("stop", node,
		fmt.Errorf("detail of %s exited %d without a machine-proven absence word form: %s",
			node, res.ExitCode, firstLine(res.Stderr, res.Stdout)))
}

// SuperblockGone 复核成员超块缺席(--zero-superblock 的读回腿):-E 以
// 观察到的非零退出且逐字携带 "No md superblock" 形态 = 超块已清(实机
// 词形 testdata/mdadm-effect-examine-clean.txt);其余任何回答 = 结果
// 不明,绝不折成成功。
func (e *Effects) SuperblockGone(ctx context.Context, member string) error {
	if !validMemberRef(member) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mdadm: member %q is not a stable by-id/by-path identity", member))
	}
	res, err := e.run(ctx, ClassExamineRead, []string{"-E", member})
	if err != nil {
		return e.unproven("zero-superblock", member, err)
	}
	if res.ExitCode != 0 && strings.Contains(string(res.Stdout)+string(res.Stderr), "No md superblock") {
		return nil
	}
	return e.unproven("zero-superblock", member,
		fmt.Errorf("examine of %s exited %d without the superblock-absence form", member, res.ExitCode))
}

// memberVerb 是成员维护动词的公共编排:效应 → --detail 读回认账。
func (e *Effects) memberVerb(ctx context.Context, class, verb, node, member string, confirm func(DetailReport) error) error {
	args, err := memberVerbArgs(node, verb, member)
	if err != nil {
		return err
	}
	if err := e.effect(ctx, class, args); err != nil {
		return err
	}
	detail, err := e.readDetail(ctx, node)
	if err != nil {
		return e.unproven(verb, node, err)
	}
	if err := confirm(detail); err != nil {
		return e.unproven(verb, node, err)
	}
	return nil
}

// effect 折叠一次命令结局:观察到的非零退出 = mdadm 的确定性拒绝
// (typed DEPENDENCY_BLOCKED,stderr 首行逐字在案,不重试,纪律 6);
// executil typed 错误(kill/未注册/起进程失败)原样上抛——kill 于
// CancelSafe=false 类已是 EXEC_UNCERTAIN。
func (e *Effects) effect(ctx context.Context, class string, args []string) error {
	res, err := e.run(ctx, class, args)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("mdadm: %s exited %d: %s", class, res.ExitCode, firstLine(res.Stderr, res.Stdout)),
			"class", class)
	}
	return nil
}

// readDetail 跑 --detail 读回腿并解析(exit 0 而 parse 拒 = 输出形态
// 漂移,typed OBSERVATION_STALE——解析面吃不下真实输出是观察面故障,
// 绝不静默降级)。
func (e *Effects) readDetail(ctx context.Context, node string) (DetailReport, error) {
	res, err := e.run(ctx, ClassDetailRead, []string{"--detail", node})
	if err != nil {
		return DetailReport{}, err
	}
	if res.ExitCode != 0 {
		return DetailReport{}, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mdadm: detail read-back of %s exited %d: %s", node, res.ExitCode,
				firstLine(res.Stderr, res.Stdout)))
	}
	return ParseMDStatDetail(string(res.Stdout))
}

// auditDetail 核算读回:UUID 在场(收据身份)、Raid Level 一致、请求
// 成员逐一以 major:minor 出现在成员表(成员盘身份钉扎的效应侧半)。
func auditDetail(d DetailReport, level string, requested []string, resolve memberResolver) error {
	if d.UUID == "" {
		return fmt.Errorf("detail carries no ARRAY UUID")
	}
	if d.Level != "raid"+level {
		return fmt.Errorf("detail reports level %q, want raid%s", d.Level, level)
	}
	present := make(map[string]bool, len(d.Members))
	for _, m := range d.Members {
		present[m.MajorMinor] = true
	}
	for _, ref := range requested {
		mm, err := resolve(ref)
		if err != nil {
			return fmt.Errorf("member %s unreadable after the effect: %v", ref, err)
		}
		if !present[mm] {
			return fmt.Errorf("member %s (%s) is absent from the detail member table", ref, mm)
		}
	}
	return nil
}

// pickArrayNode 选点:mdstat 活动阵列 ∪ /dev 既有 md 节点都缺席的最小
// 下标(0..255)。两源都读不出 = 选点证明不了,typed 拒绝(不盲选)。
func (e *Effects) pickArrayNode(ctx context.Context) (string, error) {
	if e.mdstat == nil || e.devNodes == nil {
		return "", errs.E(errs.CodeInternal, "mdadm: effects require the mdstat reader and dev node listing")
	}
	used := map[int]bool{}
	raw, err := e.mdstat.ReadMDStat(ctx)
	if err != nil {
		return "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mdadm: /proc/mdstat unreadable; array node selection cannot be proven: %v", err))
	}
	parsed := ParseMDStat(raw)
	// 词形漂移(mdstat 含解不出的阵列行)= 阵列清单不完整:按不完整清单
	// 选点可能撞上没解出来的在役阵列,选点证明不了,typed 拒绝(naslo-mcg9;
	// 与本函数「两源都读不出 = 拒绝」同一纪律)。
	if parsed.FormatDrift {
		return "", errs.E(errs.CodeObservationStale,
			"mdadm: /proc/mdstat carries an array line that does not parse; array node selection cannot be proven from a drifted view")
	}
	for _, arr := range parsed.Arrays {
		if idx, ok := mdIndexOf(arr.Device); ok {
			used[idx] = true
		}
	}
	nodes, err := e.devNodes()
	if err != nil {
		return "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mdadm: /dev unreadable; array node selection cannot be proven: %v", err))
	}
	for _, n := range nodes {
		if idx, ok := mdIndexOf(n.Name()); ok {
			used[idx] = true
		}
	}
	for i := 0; i <= 255; i++ {
		if !used[i] {
			return "/dev/md" + strconv.Itoa(i), nil
		}
	}
	return "", errs.E(errs.CodeDependencyBlocked,
		"mdadm: no free /dev/md<N> node index in 0..255; refusing to guess a node",
		"reason", "MD_NODE_EXHAUSTED")
}

// mdIndexOf 从节点词("md0"/"/dev/md0")取下标。
func mdIndexOf(node string) (int, bool) {
	s := strings.TrimPrefix(node, "/dev/")
	s = strings.TrimPrefix(s, "md")
	if s == "" || len(s) > 4 {
		return 0, false
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

func createStopArgs(node string) ([]string, error) {
	if !validArrayNode(node) {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mdadm: array node %q is not a /dev/md<N> kernel node", node))
	}
	return []string{"--stop", node}, nil
}

// unproven 是「效应已发出而读回证明不了」的统一 typed 形态:结果不明,
// 绝不冒充成功,绝不自动重试(纪律 4)。
func (e *Effects) unproven(verb, target string, cause error) error {
	return errs.E(errs.CodeOperationUncertain,
		fmt.Sprintf("mdadm: %s of %s exited but the read-back does not confirm the outcome; re-observe before any retry", verb, target),
		"target", target, "cause", cause.Error())
}

// firstLine 取 stderr 首行(stderr 空时回落 stdout——mdadm 的部分诊断走
// stdout),有界。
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

// deviceNumberOfRdev 把设备节点的内核身份解码为 "major:minor"(huge
// dev_t 编码;helper 侧独立实现同规则,此处不 import 装配层符号)。
func deviceNumberOfRdev(fi os.FileInfo) string {
	sys, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	rdev := uint64(sys.Rdev)
	major := (rdev >> 8) & 0xfff
	major |= (rdev >> 32) & ^uint64(0xfff)
	minor := rdev & 0xff
	minor |= (rdev >> 12) & ^uint64(0xff)
	return strconv.FormatUint(major, 10) + ":" + strconv.FormatUint(minor, 10)
}
