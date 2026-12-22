package nfs

// NFS 服务控制(naslo-0t4.4;docs/architecture.md §5.2;管线形状照 smb
// control.go 裁剪:config-mutation.md §1/§4/§6)。
//
// 形态裁决(§5.2 逐字「NFS 使用宿主 NFS 实现」;票面「exports 局部修改
// + showmount 观察」):管理对象是 NAS 独占的 exports 片段文件与内核导出
// 表。binding 启停 = 该导出在片段文件中的进出(Applied 管线承载,不经
// 单独动词);内核 nfsd / rpcbind / rpc.mountd 的服务生命周期是宿主服务
// 管理域,本包不接管——「无法安全管理的部分不发明管理面」,服务在否的
// 证据由 L2 showmount 轴如实呈现(Served/NotServed/Unknown)。
//
// 实例参数化 Spec:FragmentPath(NAS 独占片段文件,实例身份)+ Address
// (showmount 证据面)。内核 nfsd 无 per-config 实例,Spec 因此没有
// LogBase/端口钉(smb 的宿主进程钉在这里没有对应物,如实缺省)。
//
// 三态裁决词汇(§4 服务控制):serving / provably-dead / unknown。
// 与 smb 同款纪律:reload/exportfs ACK 不是证据(HOST-006);观察不重放
// (SH-19);工具缺席 = spawn 之前的 typed EXEC_CLASS_UNREGISTERED 预检,
// 零副作用拒绝。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// Spec 是 NFS 管理面的控制面(装配注入;宿主内核 nfsd 形态)。
type Spec struct {
	// FragmentPath 是本实例的 NAS 独占 exports 片段文件绝对路径(装配
	// 默认 /etc/exports.d/naslo.exports;nfs-utils 逐文件包含该目录的
	// *.exports)。渲染器写它,exportfs 读它——实例身份即片段身份。
	FragmentPath string
	// Address 是 L2 showmount 探测目标(IP 字面量或主机名)。
	Address string
}

// Validate pins the input shapes (fail-closed before any spawn/IO).
func (s Spec) Validate() error {
	if err := fragmentPathArg(s.FragmentPath); err != nil {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("nfs spec: %v", err), "path", s.FragmentPath)
	}
	if err := ValidateProbeAddress(s.Address); err != nil {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("nfs spec: %v", err), "address", s.Address)
	}
	return nil
}

// --- 回执形状(照 smb control.go 三值合同裁剪) --------------------------

// ReloadAck 是 exportfs -ra 装载腿的回执(control 面)。观察链永不调用
// 本动词(L1 只读走 exportfs -v;§4.2 观察是只读刷新)。
type ReloadAck struct {
	Acked  bool
	Detail string
}

// ReloadExports 经 nfs.exportfs.reload 命令类装载一次导出表(解析全部
// exports 文件并装进内核;效果发出型,CancelSafe=false)。ACK 只是必要
// 非充分条件——实际效果由 Apply 管线的重新观察证明。直接入口供竖切/
// 诊断使用;Apply 管线内部走注入的 run 缝。
func ReloadExports(ctx context.Context) (ReloadAck, error) {
	res, err := executil.Run(ctx, ClassExportfsReload, ExportfsReloadArgs(), nil)
	if err != nil {
		return ReloadAck{Detail: fmt.Sprintf("reload channel failed: %v", err)}, err
	}
	if res.ExitCode != 0 {
		return ReloadAck{Detail: fmt.Sprintf("exportfs exited %d: %s", res.ExitCode, firstLine(res.Stderr))}, nil
	}
	return ReloadAck{Acked: true, Detail: "exportfs -ra reloaded the export table (ACK is necessary, not sufficient)"}, nil
}

// ControlState 是控制动词回执的三态裁决(§4 服务控制词汇)。
type ControlState string

const (
	// StateServing:变更证据链全正(装载 ACK + showmount 枚举含本片段
	// 导出 + 片段 digest 全等)。语义上限见文件头:内核导出表已被本片段
	// 的内容装载且协议面在服务。
	StateServing ControlState = "serving"
	// StateProvablyDead:变更确证未生效(exportfs 确证失败/枚举确证缺
	// 失/片段确证漂移)。
	StateProvablyDead ControlState = "provably-dead"
	// StateUnknown:结局不可观察。known=false;调用方只重观察,永不重放
	// 动词(SH-19)。
	StateUnknown ControlState = "unknown"
)

// ApplyReceipt 是 Apply 的三值回执:State=unknown ⇔ 结局不可结算(写入/
// 读回/恢复裁决不可定案,或装载腿结局不明)。Err 非 nil ⇔ 存在已观察的
// 确定性失败腿;观察驱动的 provably-dead 不设 Err——逐轴成因在
// Observation 里,比任何单码更富。
type ApplyReceipt struct {
	State ControlState `json:"state"`
	// LoadKnown: 装载腿产出了可观察结局(ACK 或确证失败)。ACK 只是
	// serving 判定的必要非充分条件(HOST-006 同族)。
	LoadKnown   bool        `json:"loadKnown"`
	Observation Observation `json:"observation"`
	Err         error       `json:"-"`
	Detail      string      `json:"detail,omitempty"`
}

// --- 注入缝(测试脚本化;生产默认真实现;姿势照 smb) --------------------

// Control 是配置变更动词的载体。
type Control struct {
	// run 是 executil.Run 注入缝。
	run func(ctx context.Context, class string, args, env []string) (executil.Result, error)
	// observe 是三链观察注入缝(生产 = observeFragment:读回片段文件字节
	// → Observe 三链)。
	observe func(ctx context.Context, spec Spec, in RenderInput) (Observation, error)
	// classRegistered 是工具缺席预检注入缝(生产 = executil.Lookup)。
	classRegistered func(class string) bool
	// readFile 是读取理解/读回复核/恢复裁决注入缝(生产 = os.ReadFile)。
	readFile func(path string) ([]byte, error)
	// writeFile 是原子发布注入缝(生产 = writeFileAtomic)。
	writeFile func(path string, data []byte) error
}

// NewControl builds the production control face.
func NewControl() *Control {
	return &Control{
		run: func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			return executil.Run(ctx, class, args, env)
		},
		observe:         observeFragment,
		classRegistered: func(class string) bool { _, ok := executil.Lookup(class); return ok },
		readFile:        os.ReadFile,
		writeFile:       writeFileAtomic,
	}
}

// ExecFunc 是效果通道的注入形状(run seam;与 executil.Run 同形,smb 同款)。
type ExecFunc func(ctx context.Context, class string, args, env []string) (executil.Result, error)

// WriteFunc 是受控片段写通道的注入形状(writeFile seam;smb 同款)。
type WriteFunc func(path string, data []byte) error

// NewControlWithEffects 构造 Manager 形态的控制面(naslo-6om78):/etc/
// exports.d 是 root 属主目录、exportfs -ra 需要 root,非特权 Manager 直做
// 必然 EACCES(§5.2 生产两进程形态)。片段写与 exportfs 装载经注入通道
// (nas-helper 受控动作)交付;观察通道(exportfs -v / showmount / 渲染
// 复核)保持本进程——它是只读询问,不触碰 root 属主写面。run/writeFile
// 的路由与拒绝词形由装配层定义——本构造只换缝,不定义策略(smb 同款)。
func NewControlWithEffects(run ExecFunc, writeFile WriteFunc) *Control {
	c := NewControl()
	if run != nil {
		c.run = run
	}
	if writeFile != nil {
		c.writeFile = writeFile
	}
	return c
}

// observeFragment 读回当前片段文件字节并跑三链(Observe)。读回失败 =
// 读回复核失败(config-mutation §6:每次从外部读回信任根都要对照锚),
// typed 上抛,不构造证据。
func observeFragment(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
	fragment, err := os.ReadFile(spec.FragmentPath)
	if err != nil {
		return Observation{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nfs observe: read-back of %q failed: %v", spec.FragmentPath, err), "path", spec.FragmentPath)
	}
	return Observe(ctx, spec.Address, fragment, in)
}

// unobservableLeg reports the executil kill outcomes — the child died before
// any exit status could be observed. On these the verb NEVER advances by
// itself。(smb 同款集合。)
func unobservableLeg(err error) bool {
	for _, code := range []errs.Code{
		executil.CodeTimeout,
		executil.CodeCancelled,
		executil.CodeKilled,
		executil.CodeUncertain,
	} {
		if errs.Is(err, code) {
			return true
		}
	}
	return false
}

// legDefiniteFailure folds one leg's observed outcome into a typed definite
// failure.
func legDefiniteFailure(class string, res executil.Result, err error) error {
	if err != nil {
		return err
	}
	stderr := firstLine(res.Stderr)
	if stderr == "" {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("nfs: class %q exited %d (no stderr)", class, res.ExitCode), "class", class)
	}
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("nfs: class %q exited %d: %s", class, res.ExitCode, stderr), "class", class)
}

// classAbsent builds the typed precheck refusal (工具缺席 = 类型化拒绝,
// config-mutation §4;既有 EXEC_CLASS_UNREGISTERED 机制,不造新码)。
func classAbsent(class string) error {
	return errs.E(executil.CodeClassUnregistered,
		fmt.Sprintf("nfs: command class %q is not registered on this host (tooling absent) — the verb is refused before any effect", class),
		"class", class)
}

// --- Apply --------------------------------------------------------------

// Apply 是片段变更的完整管线(config-mutation §1 修改管线,smb Apply 同
// 款钉法):
//
//	渲染(纯函数,输入形状 bug 在触宿主前 typed 422)
//	→ 基线重验(§4.3「重验版本」:expectedDigest 空 = 首落盘——片段必须
//	  不在场;否则当前字节 digest 必须等于调用方最后确认的基线;不符 =
//	  typed RESOURCE_VERSION_CONFLICT 携带当前观察 digest,零触碰)
//	→ 备份(<path>.bak,同目录 temp+fsync+rename)
//	→ 备份后再核对:重读当前片段,基线必须仍然成立(首落盘也必须仍然
//	  不在场;不符 = 备份期间外部写入已确认,typed 拒绝零覆盖——
//	  s3gateway 手法 naslo-1toy,naslo-mpfl 对齐)
//	→ 原子写渲染产物(0600,§2 全套)
//	→ 读回复核:digest 必须等于渲染 digest,否则拒绝装载(未核实的
//	  片段不许送进 exportfs)
//	→ exportfs -ra(装载 ACK 不是证据,HOST-006 同族)
//	→ Observe 三链 → 三态回执
//
// 失败恢复(§4.3):确证失败的腿(写入失败/读回不过关/装载确证失败)
// 之后,仅当确认片段未被外部继续修改(当前字节仍等于本次写入)时自动
// 恢复本次备份,恢复后读回必须逐字复现旧配置;窗口内外部落笔已确认或
// 不可判读时绝不自动覆盖,保留实际状态,写入/观察两份 digest 在回执
// Detail 可见。装载结局不明(unknown)不恢复——三态纪律:先观察,绝不
// 盲恢复;观察驱动的 provably-dead(ACK 后效果轴为负)也不恢复——那是
// 后端效果事实,不是配置写入失败。
//
// 装载确证失败的内核表语义(naslo-onth,非零 exit 不是零效果的证据):
// 二进制运行过且非零退出 → exportfs 逐条应用、坏条目报错继续,部分应用
// 是常态,内核表状态不可证——恢复字节落地后执行恰好一次补偿性 exportfs
// -ra 和解内核表,补偿失败/结局不明则内核表降格 unproven 并要求重观察,
// 绝不二次补偿;pre-spawn typed 拒绝(二进制从未执行)→ 内核表未被触碰
// 可证,文件恢复即完全和解。恢复裁决只陈述文件事实,内核语句由调用方按
// 可证事实补齐,永不做未验证的内核声明。
//
// 观察不重放(SH-19):装载结局不明时只观察,绝不重发;观察全正也不得
// 声称 serving(装载不可证 → 内核表是否更新不可证)。
//
// 输入形状错误与基线拒绝以 (zero, typedErr) 返回;其余结局一律
// (receipt, nil)。备份是 NAS 管理痕迹:单份滚动,ownership 清理属卸载
// 流程(本票不含)。
func (c *Control) Apply(ctx context.Context, spec Spec, in RenderInput, expectedDigest string) (ApplyReceipt, error) {
	if err := spec.Validate(); err != nil {
		return ApplyReceipt{}, err
	}
	if !c.classRegistered(ClassExportfsReload) {
		return ApplyReceipt{}, classAbsent(ClassExportfsReload)
	}
	// 准备:纯渲染。渲染失败 = 输入形状 bug(422),宿主零触碰。
	art, err := Render(in)
	if err != nil {
		return ApplyReceipt{}, err
	}
	// 基线重验 + 读取理解 + 备份:当前字节原样保存为 <path>.bak;首落盘
	// (文件不存在)仅当调用方申报空基线;基线不符 = 外部漂移,typed 拒
	// 绝,零写入(§4.3:拒绝旧提交,返回当前状态;不静默覆盖)。其它读
	// 失败 = 理解不了现状 → 不写(config-mutation §1:无法保证不破坏时
	// 拒绝写入)。
	var backup []byte
	current, rerr := c.readFile(spec.FragmentPath)
	switch {
	case rerr == nil:
		if observed := digestOf(string(current)); observed != expectedDigest {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("nfs apply: the managed fragment at %q changed outside this submission (expected baseline %q, observed %q); the stale submission is refused — re-observe and resubmit on the current generation", spec.FragmentPath, baselineOf(expectedDigest), observed),
				"path", spec.FragmentPath, "observedDigest", observed)
		}
		backup = current
		if berr := c.writeFile(spec.FragmentPath+".bak", current); berr != nil {
			return ApplyReceipt{State: StateUnknown,
				Detail: "backup failed before the write; the managed fragment was not modified",
			}, errs.E(errs.CodeInternal, fmt.Sprintf("nfs apply: backup of %q failed: %v", spec.FragmentPath, berr))
		}
	case errors.Is(rerr, fs.ErrNotExist):
		if expectedDigest != "" {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("nfs apply: the managed fragment at %q is gone since the caller's baseline %q; the stale submission is refused — re-observe and resubmit", spec.FragmentPath, expectedDigest),
				"path", spec.FragmentPath, "observedDigest", "")
		}
		// 首落盘。
	default:
		return ApplyReceipt{State: StateUnknown,
			Detail: "the current fragment could not be read; nothing was written (fail closed)",
		}, errs.E(errs.CodeInternal, fmt.Sprintf("nfs apply: %q is unreadable: %v", spec.FragmentPath, rerr))
	}
	// 备份落定后重读当前片段再核对一次基线(s3gateway 手法 naslo-1toy,
	// naslo-mpfl 对齐):防把基线检查与备份期间发生的外部写入覆盖掉。首
	// 落盘也必须仍然不在场。不符 = 外部漂移已确认,typed 拒绝——本管线对
	// 管理片段零写入(仅落了 .bak 管理痕迹),与基线重验拒绝同一形状:
	// 重观察后基于新版重提交,绝不静默覆盖。
	latest, lerr := c.readFile(spec.FragmentPath)
	switch {
	case lerr == nil:
		observed := digestOf(string(latest))
		if backup == nil || observed != expectedDigest {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("nfs apply: the managed fragment at %q changed while its backup was being prepared (expected baseline %q, observed %q); the write is refused", spec.FragmentPath, baselineOf(expectedDigest), observed),
				"path", spec.FragmentPath, "observedDigest", observed)
		}
	case errors.Is(lerr, fs.ErrNotExist):
		if backup != nil || expectedDigest != "" {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("nfs apply: the managed fragment at %q disappeared while its backup was being prepared; the write is refused", spec.FragmentPath),
				"path", spec.FragmentPath, "observedDigest", "")
		}
	default:
		return ApplyReceipt{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nfs apply: the managed fragment at %q became unreadable while its backup was being prepared; the write is refused (fail closed): %v", spec.FragmentPath, lerr))
	}
	// 执行:原子写渲染产物。确证失败 → §4.3 恢复裁决。
	if werr := c.writeFile(spec.FragmentPath, []byte(art.Body)); werr != nil {
		return c.writeFailureReceipt(spec.FragmentPath, art, backup, werr)
	}
	// 读回复核(§6):写完的文件必须 digest 复现渲染产物,否则拒绝
	// 装载——一个未核实的片段绝不送进 exportfs。不过关 → §4.3 恢复裁决。
	written, verr := c.readFile(spec.FragmentPath)
	if verr != nil || digestOf(string(written)) != art.Digest {
		return c.readbackFailureReceipt(spec.FragmentPath, art, backup, verr)
	}

	receipt := ApplyReceipt{}
	res, lerr := c.run(ctx, ClassExportfsReload, ExportfsReloadArgs(), nil)
	switch {
	case lerr == nil && res.ExitCode == 0:
		// ACK——必要非充分(HOST-006 同族)。
		receipt.LoadKnown = true
	case unobservableLeg(lerr):
		// 结局不明:不重放(SH-19),也不恢复(§4.3:恢复只属于确证失败;
		// 未证结局先观察)。观察仍做(诊断),但 serving 判定需要
		// LoadKnown=true。
		receipt.Detail = fmt.Sprintf("reload outcome unobservable (%s); re-observe, never replay the reload; no restore is attempted on an unproven outcome", causeCode(lerr))
	default:
		// 确证失败的两副面孔(naslo-onth),内核表声明只按可证事实下:
		//   - pre-spawn typed 拒绝(lerr != nil)→ 二进制从未执行,装载
		//     确定未发生,内核导出表未被本尝试触碰是可证事实;
		//   - 观察到的非零退出(lerr == nil)→ 二进制运行过——exportfs
		//     -ra 逐条应用、坏条目报错继续、最终非零退出,部分应用是
		//     常态,非零 exit 不是零效果的证据,内核表状态不可证。
		// 两种结局变更都确证未生效(片段已回恢复裁决),观察全正也不得
		// serving;恢复与内核和解见 reconcileAfterReloadFailure。
		receipt.LoadKnown = true
		receipt.Err = legDefiniteFailure(ClassExportfsReload, res, lerr)
		receipt.Detail = joinDetail(receipt.Detail,
			c.reconcileAfterReloadFailure(ctx, spec.FragmentPath, art, backup, lerr == nil))
	}
	// 重新观察(尽力而为)。
	obs, oerr := c.observe(ctx, spec, in)
	if oerr != nil {
		receipt.State = StateUnknown
		receipt.Detail = joinDetail(receipt.Detail, "post-reload observation failed; the reload outcome stays unproven")
		if receipt.Err == nil {
			receipt.Err = oerr
		}
		return receipt, nil
	}
	receipt.Observation = obs
	if receipt.Err != nil {
		receipt.State = StateProvablyDead
		return receipt, nil
	}
	if !receipt.LoadKnown {
		receipt.State = StateUnknown
		return receipt, nil
	}
	switch obs.Availability {
	case storage.AvailabilityAvailable:
		receipt.State = StateServing
		receipt.Detail = "reload delivered (ACK) and the three evidence axes are positive; the kernel export table carries this fragment's entries"
	case storage.AvailabilityUnavailable:
		receipt.State = StateProvablyDead
	default:
		receipt.State = StateUnknown
	}
	return receipt, nil
}

// --- §4.3 失败恢复(确证失败腿的恢复裁决)--------------------------------

// adjudicate 是失败恢复裁决的核心(§4.3「变更失败后仅在确认未被外部继
// 续修改时自动恢复本次备份;否则保留实际状态和差异供用户处理」):变更
// 确证失败后读片段当前字节并与两份已知字节比对——
//
//   - 仍等于本次写入的字节 → 确认窗口内外部零落笔 → 自动恢复备份,恢复
//     后读回必须逐字复现旧配置(写后必观察同样适用于恢复本身);恢复写
//     失败或读回不逐字 = 恢复未成立,保留实际状态并如实记录;
//   - 等于备份字节(旧配置)→ 本次变更确证未落盘,实际状态已是旧配置,
//     无需恢复;
//   - 首落盘(无备份)且片段仍是本次写入 → 没有可恢复的前身,保留现场
//     供检查(诚实:不发明"删掉了就算恢复");
//   - 两者皆非 → 窗口内外部落笔已确认 → 绝不自动覆盖,保留实际状态,
//     本次写入与实际观察两份 digest 入 Detail(差异可见);
//   - 现状读失败 → 无法确认 → 同上保留(unknown)。
//
// 返回 (verdict, detail);verdict ∈ restored / unchanged-old /
// kept-no-backup / kept-drift / kept-unreadable / restore-failed。裁决只
// 陈述文件事实(naslo-onth):内核导出表是否被触碰取决于调用方管线是否
// 真的跑过 exportfs,由调用方(reconcileAfterReloadFailure 或写入/读回
// 失败回执)按各自的可证事实补内核语句,本函数不做未验证的内核声明。
func (c *Control) adjudicate(path string, art Artifact, backup []byte) (string, string) {
	current, rerr := c.readFile(path)
	if rerr != nil {
		return "kept-unreadable", fmt.Sprintf(
			"the current fragment could not be read for the restore adjudication (%v); the actual state is kept — re-observe, never blind-restore", rerr)
	}
	observed := digestOf(string(current))
	switch {
	case observed == art.Digest:
		if backup == nil {
			return "kept-no-backup", fmt.Sprintf(
				"the fragment holds this attempt's bytes (observed %q) and there is no pre-change backup (first landing); the failed generation stays on disk for inspection", observed)
		}
		if werr := c.writeFile(path, backup); werr != nil {
			return "restore-failed", fmt.Sprintf(
				"the restore of the previous config failed (%v); the fragment keeps this attempt's bytes (observed %q) — re-observe, never blind-retry", werr, observed)
		}
		if back, berr := c.readFile(path); berr != nil || !bytesEqual(back, backup) {
			return "restore-failed", fmt.Sprintf(
				"the restored fragment does not read back as the previous bytes (read error: %v); the fragment state is unproven — re-observe", berr)
		}
		return "restored", fmt.Sprintf(
			"the previous config was restored (read-back verified byte-for-byte, digest %q)", digestOf(string(backup)))
	case backup != nil && bytesEqual(current, backup):
		return "unchanged-old", fmt.Sprintf(
			"the fragment still holds the previous bytes (observed %q); the change provably never landed", observed)
	default:
		return "kept-drift", fmt.Sprintf(
			"the fragment changed outside this attempt (this submission %q, observed %q); the actual state is kept with the difference visible — no automatic overwrite", art.Digest, observed)
	}
}

// reconcileAfterReloadFailure 为装载确证失败腿结算 §4.3 恢复裁决 + 内核
// 表和解(naslo-onth)。reloadRan 区分两副面孔:
//
//   - reloadRan=false(pre-spawn typed 拒绝):二进制从未执行,内核导出
//     表未被本尝试触碰是可证事实——文件恢复即完全和解,无需补偿装载;
//   - reloadRan=true(观察到的非零退出):exportfs -ra 逐条应用、坏条目
//     报错继续、最终非零退出——部分应用是常态(实机钉死归 VM 腿
//     nfsv4-vertical.sh 腿6),非零 exit 不是零效果的证据。恢复裁决为
//     restored(恢复字节落地、读回逐字复现)时,对恢复字节执行恰好一次
//     补偿性 exportfs -ra 把内核表和解回文件代际(不是对未证结局的重
//     放——原失败是观察到的确证退出);补偿装载结局如实折叠。其余裁决
//     (kept-no-backup/unchanged-old/kept-drift/kept-unreadable/
//     restore-failed)不跑补偿装载——没有可证的恢复字节可和解,或盘上
//     状态是外部的——内核表状态一律降格 unproven、要求重观察。
func (c *Control) reconcileAfterReloadFailure(ctx context.Context, path string, art Artifact, backup []byte, reloadRan bool) string {
	verdict, detail := c.adjudicate(path, art, backup)
	switch {
	case !reloadRan:
		return "restore adjudication (" + verdict + "; the reload binary never ran — the kernel export table was provably not touched by this attempt): " + detail
	case verdict == "restored":
		detail = joinDetail(detail, c.compensatingReload(ctx))
	default:
		detail = joinDetail(detail,
			"the kernel export table state is unproven (a non-zero exportfs exit does not prove zero effect — entries may be partially applied); re-observe")
	}
	return "restore adjudication (" + verdict + "; the reload ran and exited non-zero — partial application is the norm): " + detail
}

// compensatingReload 对恢复字节恰好执行一次补偿性 exportfs -ra(和解内核
// 表与已验证的文件代际)并如实折叠结局:ACK 必要非充分(内核证据由其后
// 的观察链携带);补偿装载自身确证失败或结局不明 → 内核表 unproven,
// 重观察、绝不再次重试(SH-19 同族:不重放未证结局)。
func (c *Control) compensatingReload(ctx context.Context) string {
	res, lerr := c.run(ctx, ClassExportfsReload, ExportfsReloadArgs(), nil)
	switch {
	case lerr == nil && res.ExitCode == 0:
		return "a compensating exportfs -ra was issued over the restored bytes and ACKed (necessary, not sufficient); the post-failure observation carries the kernel evidence"
	case unobservableLeg(lerr):
		return fmt.Sprintf("the compensating exportfs -ra outcome is unobservable (%s); the kernel export table state is unproven — re-observe, never replay", causeCode(lerr))
	default:
		return fmt.Sprintf("the compensating exportfs -ra failed (%v); the kernel export table state is unproven — re-observe, never replay",
			legDefiniteFailure(ClassExportfsReload, res, lerr))
	}
}

// writeFailureReceipt 结算写入确证失败腿:裁决后可定案的(未落盘/已恢复)
// 折叠 provably-dead——装载腿从未尝试,变更确证未生效;不可定案的(外部
// 漂移/不可读/恢复失败)保留 unknown。两种结局都携带 typed 写失败事实。
func (c *Control) writeFailureReceipt(path string, art Artifact, backup []byte, werr error) (ApplyReceipt, error) {
	verdict, detail := c.adjudicate(path, art, backup)
	typed := errs.E(errs.CodeInternal, fmt.Sprintf("nfs apply: write of %q failed: %v", path, werr))
	switch verdict {
	case "restored", "unchanged-old", "kept-no-backup":
		return ApplyReceipt{State: StateProvablyDead, Detail: "write failed; " + detail}, typed
	default:
		return ApplyReceipt{State: StateUnknown, Detail: "write failed; " + detail}, typed
	}
}

// readbackFailureReceipt 结算读回复核不过关腿:装载从未尝试(未核实的
// 片段绝不送进 exportfs)。裁决同 writeFailureReceipt。
func (c *Control) readbackFailureReceipt(path string, art Artifact, backup []byte, verr error) (ApplyReceipt, error) {
	verdict, detail := c.adjudicate(path, art, backup)
	typed := errs.E(errs.CodeInternal,
		fmt.Sprintf("nfs apply: read-back of %q does not reproduce the rendered digest (read error: %v)", path, verr))
	switch verdict {
	case "restored", "unchanged-old", "kept-no-backup":
		return ApplyReceipt{State: StateProvablyDead,
			Detail: "the written fragment could not be verified by read-back; the reload was not attempted; " + detail,
		}, typed
	default:
		return ApplyReceipt{State: StateUnknown,
			Detail: "the written fragment could not be verified by read-back; the reload was not attempted; " + detail,
		}, typed
	}
}

// bytesEqual 是 []byte 逐字相等(恢复读回复核用;语义 = 旧配置逐字)。
func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// baselineOf 是拒绝文案里的基线呈现:空基线显示为 first-landing 词
// (smb 同款)。
func baselineOf(expected string) string {
	if expected == "" {
		return "(first landing)"
	}
	return expected
}

func causeCode(err error) string {
	var e *errs.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return "untyped"
}

func joinDetail(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

// writeFileAtomic 原子发布一个文件(config-mutation §2 全套;smb 包同款,
// 跨 Provider 不互 import,逐字裁剪):同目录 temp → 0600 → write →
// fsync → close → rename → fsync(dir)。两个 fsync 缺一不可(前者防撕裂
// 文档,后者防 rename 本身丢);失败路径清理 temp。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
