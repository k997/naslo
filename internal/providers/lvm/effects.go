package lvm

// 效应面:LVM 线性聚合写动词的编排与三态结算(创建/导入激活/扩容/
// 拆卸)。实现域侧 RedundantCreateEffect 端口(create_redundant.go;
// 本构建 LVM 只交付 LVM_LINEAR——mirror/RAID 镜像语义未实机钉死,
// doc.go 不凭 man 页出方案,纪律 9)。命令类在 commands_effect.go
// (argv 白名单),读回复用观察面三报告(commands.go + report.go)。
//
// 纪律与实机证据:
//   - 写后必观察(效应侧半):exit 0 不是证据——创建链完成后强制三
//     报告重读,VG/LV 身份与成员覆盖认账才结算;证明不了 = typed
//     OPERATION_UNCERTAIN(结果不明,绝不冒充已创建,绝不盲重试,
//     纪律 1/4/6);
//   - 词形与输出形态逐字证据:本包 testdata/lvm-effect-*.txt(2026-10-07
//     特权容器 root LVM 2.03 + 回环盘实建;lvcreate 的容器 -Zn quirk
//     两形都在案,产品词表不带 -Zn);
//   - VG 命名:产品确定性词形 naslo-<hex8>(成员集 sha256 前八位)。
//     同一成员集恒同名——重复创建被效应前预检/命名冲突 typed 拒绝
//     (空白盘闸已保证成员不携带旧签名;同名 = 世界已变,如实拒绝);
//     不同成员集不同名,无碰撞路径。名字不是身份:收据身份是
//     vg_uuid:lv_uuid(create_redundant.go 收据注释同文)。
//
// LVM 布局词表:LVM_LINEAR = 容量优先线性聚合;保护目标不出布局
// (doc.go)。词表外布局在效应面 typed 拒绝(与域 ValidateRedundantLayout
// 同表,双闸)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"strings"
	"syscall"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// cmdRunner 是效应执行缝(生产 = executil.Run;测试注入替身)。
type cmdRunner func(ctx context.Context, class string, args []string) (executil.Result, error)

func execRun(ctx context.Context, class string, args []string) (executil.Result, error) {
	return executil.Run(ctx, class, args, nil)
}

// memberResolver 把稳定设备引用解析为内核身份 major:minor(生产 =
// stat 跟随符号链接取 st_rdev;测试注入)。解析失败 = 证据读不到,
// fail closed。
type memberResolver func(ref string) (string, error)

// Effects 是 LVM 的效应动词面。全部依赖构造期注入,零全局状态。
type Effects struct {
	run      cmdRunner
	reporter Reporter
	// resolveMember 是成员引用 → major:minor 的解析缝(PV 覆盖核算)。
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
		reporter:      ExecRunner{},
		resolveMember: statMemberResolver(),
	}
}

// NewEffectsVia 装配经受控通道的效应面(naslo-tr4p):三步创建效应与三报
// 告世界核/读回都经通道执行。pvs/vgs/lvs 非 root 可运行但打 WARNING 且
// 部分宿主形态降级(doc.go 实测)——创建链的前后世界核与读回认账统一走
// 特权通道,创建链的观察不依赖运行身份的宽容度。
func NewEffectsVia(channel EffectChannel) *Effects {
	return &Effects{
		run:           channel.RunClass,
		reporter:      channelReporter{ch: channel},
		resolveMember: statMemberResolver(),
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

// channelReporter 是经效应执行通道的 Reporter(创建链的三报告腿;折叠与
// ExecRunner 逐字同形:非零退出 = OBSERVATION_STALE stderr 首行)。
type channelReporter struct {
	ch EffectChannel
}

// PVReport 实现 Reporter。
func (r channelReporter) PVReport(ctx context.Context) (string, error) {
	return r.report(ctx, ClassPVReport)
}

// VGReport 实现 Reporter。
func (r channelReporter) VGReport(ctx context.Context) (string, error) {
	return r.report(ctx, ClassVGReport)
}

// LVReport 实现 Reporter。
func (r channelReporter) LVReport(ctx context.Context) (string, error) {
	return r.report(ctx, ClassLVReport)
}

func (r channelReporter) report(ctx context.Context, class string) (string, error) {
	res, err := r.ch.RunClass(ctx, class, reportArgs(reportFieldsOf(class)))
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("lvm: report command %s exited %d: %s", class, res.ExitCode,
				firstLine(string(res.Stderr))))
	}
	return string(res.Stdout), nil
}

// deviceNumberOfStat 把设备节点的内核身份解码为 "major:minor"(huge
// dev_t 编码;helper/mdadm 侧独立实现同规则,跨 Provider 不互 import)。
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

// CreateRedundant 实现域 RedundantCreateEffect:布局闸 → 效应前世界核
// (成员未入 PV、VG 名缺席;报告 UNVERIFIABLE = 观察证明不了,拒绝)→
// pvcreate → vgcreate → lvcreate(线性,吃满全部空闲区间)→ 三报告
// 读回认账(VG/LV 身份 + 成员覆盖)→ 收据。
func (e *Effects) CreateRedundant(ctx context.Context, req storage.RedundantEffectRequest) (storage.RedundantCreateReceipt, error) {
	if req.Layout != storage.LayoutLVMLinear {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("lvm: layout %q does not belong to this backend or is not delivered by this build", req.Layout),
			"field", "layout", "layout", req.Layout)
	}
	if len(req.Members) < 2 {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"lvm: linear aggregation requires at least 2 member disks", "field", "members")
	}
	vg := vgNameFor(req.Members)
	// 效应前世界核:观察不完整 = 证据读不到,fail closed;成员已带 PV
	// 签名或 VG 名已存在 = 请求被世界拒绝(零效应,typed 拒)。
	pre, err := Observe(ctx, e.reporter)
	if err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	if pre.UnverifiableReason != "" {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeObservationStale,
			"lvm: the pre-create report is unverifiable; refusing to create on an observation that proves nothing",
			"reason", pre.UnverifiableReason)
	}
	if _, found := vgByName(pre, vg); found {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeAlreadyExists,
			fmt.Sprintf("lvm: volume group %q already exists; creation refused", vg),
			"vg", vg)
	}
	for _, m := range req.Members {
		if _, err := e.resolveMember(m); err != nil {
			return storage.RedundantCreateReceipt{}, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("lvm: member %s is not resolvable on this host; refusing a blind pvcreate", m),
				"member", m, "cause", err.Error())
		}
	}
	if pv := pvByMembers(pre, req.Members, e.resolveMember); pv != "" {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeAlreadyExists,
			fmt.Sprintf("lvm: member %s already carries a PV signature; creation refused (the blank-disk gate missed a changed world)", pv),
			"member", pv)
	}

	// 效应链:三步各自 typed 结算;任何一步非零退出 = LVM 的确定性拒绝
	// (DEPENDENCY_BLOCKED,stderr 首行逐字在案,不重试,纪律 6)。
	if err := e.effectDevice(ctx, ClassPVCreate, req.Members); err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	if err := e.effectVg(ctx, ClassVGCreate, vg, req.Members); err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	if err := e.effectVg(ctx, ClassLVCreate, vg, nil); err != nil {
		return storage.RedundantCreateReceipt{}, err
	}

	// 写后必观察:三报告重读,身份与成员覆盖认账。
	post, err := Observe(ctx, e.reporter)
	if err != nil {
		return storage.RedundantCreateReceipt{}, e.unproven("create", vg, err)
	}
	if post.UnverifiableReason != "" {
		return storage.RedundantCreateReceipt{}, e.unproven("create", vg, fmt.Errorf("%s", post.UnverifiableReason))
	}
	group, found := vgByName(post, vg)
	if !found {
		return storage.RedundantCreateReceipt{}, e.unproven("create", vg, fmt.Errorf("vg %q absent from the post-create report", vg))
	}
	if group.PVCount != len(req.Members) {
		return storage.RedundantCreateReceipt{}, e.unproven("create", vg,
			fmt.Errorf("vg reports %d PVs, want %d", group.PVCount, len(req.Members)))
	}
	lv, found := lvByName(post, vg, lvmLVName)
	if !found {
		return storage.RedundantCreateReceipt{}, e.unproven("create", vg, fmt.Errorf("lv %q absent from the post-create report", lvmLVName))
	}
	if lv.Segtype != "linear" && lv.Layout != "linear" {
		return storage.RedundantCreateReceipt{}, e.unproven("create", vg,
			fmt.Errorf("lv reports segtype/layout %q/%q, want linear", lv.Segtype, lv.Layout))
	}
	if lv.UUID == "" || group.UUID == "" || lv.SizeBytes <= 0 {
		return storage.RedundantCreateReceipt{}, e.unproven("create", vg,
			fmt.Errorf("post-create report carries incomplete identity (vg_uuid=%q lv_uuid=%q size=%d)",
				group.UUID, lv.UUID, lv.SizeBytes))
	}
	// 成员覆盖核算:请求成员逐一以 major:minor 出现在 PV 表(pv_name 是
	// 内核解析后的节点词,按 st_rdev 对齐);表内多出的 PV 同样拒绝。
	if err := auditPVs(post, req.Members, e.resolveMember); err != nil {
		return storage.RedundantCreateReceipt{}, e.unproven("create", vg, err)
	}
	return storage.RedundantCreateReceipt{
		Backend:         storage.BackendLVM,
		Layout:          req.Layout,
		BackendIdentity: group.UUID + ":" + lv.UUID,
		DeviceRef:       lv.Path,
		Members:         append([]string(nil), req.Members...),
	}, nil
}

// Activate 是导入/激活动词(vgchange -ay <vg>):已存在 VG 的逻辑卷在
// 内核侧激活(检测→导入闭环的写腿)。读回认账 = LV 的 lv_attr 携带
// 活动位 a(位 4;实测线性 LV "-wi-a-----")。
// 暂存记账(naslo-3pkb):需求票 naslo-d3z.3(阶段②命令类);无生产接线。
func (e *Effects) Activate(ctx context.Context, vg string) error {
	if !validLVMName(vg) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("lvm: vg name %q is not a legal lvm name", vg))
	}
	if err := e.effectVg(ctx, ClassVGChange, vg, nil); err != nil {
		return err
	}
	post, err := Observe(ctx, e.reporter)
	if err != nil {
		return e.unproven("activate", vg, err)
	}
	if post.UnverifiableReason != "" {
		return e.unproven("activate", vg, fmt.Errorf("%s", post.UnverifiableReason))
	}
	lv, found := lvByName(post, vg, lvmLVName)
	if !found || len(lv.Attr) < 5 || lv.Attr[4] != 'a' {
		return e.unproven("activate", vg, fmt.Errorf("lv %s/%s does not report the active attr bit", vg, lvmLVName))
	}
	return nil
}

// Grow 是扩容修改动词:vgextend(新成员入组)→ lvextend -l +100%FREE
// (吃满新增空闲区间)。读回认账 = LV 尺寸严格增长(证据:前后 lvs
// 报告;尺寸不变 = 扩容未证明,UNCERTAIN)。前后腿都与 CreateRedundant
// 同款检查 report.UnverifiableReason:UNVERIFIABLE 的空 report 不是
// 「没有 LV」的事实,前置 OBSERVATION_STALE / 后置 UNCERTAIN。
//
// 部分失败可续作(naslo-a7de):vgextend 成功而 lvextend 失败的世界里,
// 成员已以 PV 身份入组——重试的 vgextend 对已入组成员确定性报错,盲目
// 重试把可恢复的半成品钉死。pre 观察发现成员已属本 VG 时跳过 vgextend,
// 只跑 lvextend 收尾(幂等续作:已做过的步骤不重做,没做完的步骤做完);
// 成员不在组(首次 Grow)时序列原样。vgextend 的既有效应不回滚——它本
// 身就是续作要保住的进度。
// 暂存记账(naslo-3pkb):需求票 naslo-d3z.3(阶段②命令类;扩容产品面
// epic naslo-d3z.8,修复 naslo-a7de);无生产接线。
func (e *Effects) Grow(ctx context.Context, vg, member string) (int64, error) {
	if !validLVMName(vg) {
		return 0, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("lvm: vg name %q is not a legal lvm name", vg))
	}
	pre, err := Observe(ctx, e.reporter)
	if err != nil {
		return 0, err
	}
	if pre.UnverifiableReason != "" {
		return 0, errs.E(errs.CodeObservationStale,
			"lvm: the pre-grow report is unverifiable; refusing to grow on an observation that proves nothing",
			"reason", pre.UnverifiableReason)
	}
	before, found := lvByName(pre, vg, lvmLVName)
	if !found {
		return 0, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("lvm: vg %q carries no %q LV to grow", vg, lvmLVName), "vg", vg)
	}
	if !pvMemberInGroup(pre, vg, member, e.resolveMember) {
		if err := e.effectVg(ctx, ClassVGExtend, vg, []string{member}); err != nil {
			return 0, err
		}
	}
	if err := e.effectVg(ctx, ClassLVExtend, vg, nil); err != nil {
		return 0, err
	}
	post, err := Observe(ctx, e.reporter)
	if err != nil {
		return 0, e.unproven("grow", vg, err)
	}
	if post.UnverifiableReason != "" {
		return 0, e.unproven("grow", vg, fmt.Errorf("%s", post.UnverifiableReason))
	}
	after, found := lvByName(post, vg, lvmLVName)
	if !found || after.SizeBytes <= before.SizeBytes {
		return 0, e.unproven("grow", vg, fmt.Errorf("lv size did not grow (%d -> %d)",
			before.SizeBytes, safeSize(after)))
	}
	return after.SizeBytes, nil
}

// Remove 是拆卸动词:lvremove → vgremove(--yes 非交互;占用中的 LV 由
// 内核确定性拒绝)。gone 读回 = vgs 报告观察到该 VG 缺席(报告不可判
// 定 = 证明不了缺席,UNCERTAIN)。PV 签名刻意保留(设备候选复核
// devicecandidate「曾入组」的依据),不渲染 pvremove。
// 暂存记账(naslo-3pkb):需求票 naslo-d3z.3(阶段②命令类);无生产接线。
func (e *Effects) Remove(ctx context.Context, vg string) error {
	if !validLVMName(vg) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("lvm: vg name %q is not a legal lvm name", vg))
	}
	if err := e.effectVg(ctx, ClassLVRemove, vg, nil); err != nil {
		return err
	}
	if err := e.effectVg(ctx, ClassVGRemove, vg, nil); err != nil {
		return err
	}
	post, err := Observe(ctx, e.reporter)
	if err != nil {
		return e.unproven("remove", vg, err)
	}
	if post.UnverifiableReason != "" {
		return e.unproven("remove", vg, fmt.Errorf("%s", post.UnverifiableReason))
	}
	if _, found := vgByName(post, vg); found {
		return e.unproven("remove", vg, fmt.Errorf("vg %q still answers after lvremove+vgremove", vg))
	}
	return nil
}

// effectDevice 折叠成员设备类效应结局(exit 0 而读回认账由调用方强制;
// 观察到的非零退出 = LVM 的确定性拒绝,DEPENDENCY_BLOCKED,纪律 6)。
func (e *Effects) effectDevice(ctx context.Context, class string, members []string) error {
	return e.effectVg(ctx, class, "", members)
}

// effectVg 折叠 VG 名类效应结局(词形渲染与白名单镜像同源,effectArgvOf)。
func (e *Effects) effectVg(ctx context.Context, class, vg string, members []string) error {
	args, err := effectArgvOf(class, vg, members)
	if err != nil {
		return err
	}
	return e.runFold(ctx, class, args)
}

func (e *Effects) runFold(ctx context.Context, class string, args []string) error {
	res, err := e.run(ctx, class, args)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		// 拒绝诊断首行:stderr 优先,空则回落 stdout(LVM 的部分失败
		// 诊断走 stdout;实机逐字在案,2026-10-07)。
		msg := firstLine(string(res.Stderr))
		if msg == "" {
			msg = firstLine(string(res.Stdout))
		}
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("lvm: %s exited %d: %s", class, res.ExitCode, msg),
			"class", class)
	}
	return nil
}

// unproven 是「效应已发出而读回证明不了」的统一 typed 形态。
func (e *Effects) unproven(verb, vg string, cause error) error {
	return errs.E(errs.CodeOperationUncertain,
		fmt.Sprintf("lvm: %s of %s exited but the read-back does not confirm the outcome; re-observe before any retry", verb, vg),
		"vg", vg, "cause", cause.Error())
}

// vgNameFor 渲染产品 VG 名:成员集(排序后 sha256 前 8 hex)确定性派生。
func vgNameFor(members []string) string {
	sorted := append([]string(nil), members...)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, "\n")))
	return "naslo-" + hex.EncodeToString(sum[:])[:8]
}

// vgByName 在观察里找 VG(名字同≠身份同;身份是 UUID,调用方收据只用
// 读回的 UUID)。
func vgByName(o Observation, name string) (VolumeGroup, bool) {
	for _, g := range o.VGs {
		if g.Name == name {
			return g, true
		}
	}
	return VolumeGroup{}, false
}

// lvByName 在观察里找 VG 下的 LV。
func lvByName(o Observation, vg, lv string) (LogicalVolume, bool) {
	for _, l := range o.LVs {
		if l.VGName == vg && l.Name == lv {
			return l, true
		}
	}
	return LogicalVolume{}, false
}

// pvByMembers 报告成员集中第一个已带 PV 的成员(pv_name 按内核解析词
// 形回报,经 major:minor 对齐;"" = 全部成员无 PV)。
func pvByMembers(o Observation, members []string, resolve memberResolver) string {
	for _, pv := range o.PVs {
		pvKey, err := resolve(pv.Name)
		if err != nil {
			continue // PV 表里的外来成员解析不了:不参与本判定
		}
		for _, m := range members {
			if mm, err := resolve(m); err == nil && mm == pvKey {
				return m
			}
		}
	}
	return ""
}

// pvMemberInGroup 报告成员已以 PV 身份属于指定 VG(naslo-a7de 的幂等续
// 作判定):按 major:minor 对齐(pv_name 是内核解析词形,请求侧是稳定引
// 用,两词形不直接比较)。成员解析不了 = 判不了已入组,返回 false——
// vgextend 照常渲染,已入组的事实由 LVM 自己的确定性拒绝兜底(typed
// DEPENDENCY_BLOCKED,不重试,纪律 6),绝不把「判不了」读成「未入组以
// 外的任何东西」。
func pvMemberInGroup(o Observation, vg, member string, resolve memberResolver) bool {
	mm, err := resolve(member)
	if err != nil {
		return false
	}
	for _, pv := range o.PVs {
		if pv.VGName != vg {
			continue
		}
		if key, err := resolve(pv.Name); err == nil && key == mm {
			return true
		}
	}
	return false
}

// auditPVs 核算 PV 覆盖:请求成员逐一在场,表内无多余 PV。
func auditPVs(o Observation, members []string, resolve memberResolver) error {
	requested := map[string]bool{}
	for _, m := range members {
		mm, err := resolve(m)
		if err != nil {
			return fmt.Errorf("member %s unreadable after the effect: %v", m, err)
		}
		requested[mm] = true
	}
	for _, pv := range o.PVs {
		pvKey, err := resolve(pv.Name)
		if err != nil {
			return fmt.Errorf("pv %s unreadable after the effect: %v", pv.Name, err)
		}
		if !requested[pvKey] {
			return fmt.Errorf("pv %s (%s) is outside the requested member set", pv.Name, pvKey)
		}
		delete(requested, pvKey)
	}
	if len(requested) > 0 {
		for mm := range requested {
			return fmt.Errorf("member %s is absent from the post-create PV table", mm)
		}
	}
	return nil
}

func safeSize(lv LogicalVolume) int64 {
	if lv.SizeBytes < 0 {
		return 0
	}
	return lv.SizeBytes
}
