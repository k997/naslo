package helper

// 编译期 typed action registry（privilege.md §1/§2）：动作 = 封闭动作名 +
// 绝对二进制路径 + typed payload → argv 渲染，全部在进程内代码登记——
// 注册表只有代码作者能改，没有运行时注册入口。Types() 的枚举就是安全
// 边界的机器可查陈述：未注册的动作名得到 typed unknown-action 拒绝，且
// 不存在 Exec/Shell/任意路径写这样的通用执行面（internal/archtest 钉住
// internal/helper 不 import os/exec——spawn 由 cmd/nas-helper 注入）。

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// spawnEffect 描述一次子进程动作：绝对路径工具 + 精确 argv（不含
// argv[0]）+ 声明的超时。环境由 SpawnPolicy 决定，调用方不可携带。
type spawnEffect struct {
	Tool    string
	Args    []string
	Timeout time.Duration
	Stdin   []byte
	// Read 声明本 spawn 是只读取数动作（journal.read 族，naslo-uty.11）：
	// stdout 按声明捕获，成功终态后由 Parse 把读到的行渲染成动作结果。
	// 读动作没有副作用：非零退出是观察到的失败终态（INVOCATION_FAILED，
	// 不是 probe 语义的 UNCERTAIN——读不存在「效应已发生而证据不明」的
	// 中间态）；stdout 解不出承诺的形状同理。UNCERTAIN 只保留给「状态
	// 不可收割」。与写后必观察 probe 互斥；置位即隐含 CaptureStdout。
	Read *readParse
	// Deliver 声明本 spawn 是结局交付型动作（storage.agg 族，naslo-tr4p）：
	// 观察到的退出码与有界双捕获按结果交付，折叠归调用方；死亡类结局的
	// 三态折叠见 deliverOutcome。与 Read/probe 互斥；置位即隐含
	// CaptureStdout。
	Deliver *deliverOutcome
	// Cleanup，若非 nil，在 spawn（及其 probe 腿）结束后由 execute 无条件
	// defer 调用——SMB passdb 族的配置快照用后清理（naslo-4yt0）：快照必须
	// 活到子进程 open 之后，又不得长留临时目录；启动失败/非零退出/超时
	// 击杀/UNCERTAIN 各终态同样清走。清理失败不上抛、不影响动作结果
	// （0600 属主私有的非机密配置副本，残留上限 = 进程崩溃窗内一个文件）。
	Cleanup func()
}

// readParse 是只读 spawn 的事实渲染缝：Parse 消费捕获的 stdout（可能带
// runner 的截断前缀 StdoutTruncatedMark），返回动作结果；返回错误 =
// 读到的不是承诺的形状（typed 失败，不化妆、不猜）。
type readParse struct {
	Parse func(stdout string) (any, error)
	// ParseExit 是带退出码的渲染变体（naslo-9qzj smart 族），与 Parse
	// 互斥：退出码本身携带观察事实的只读词形（smartctl EXIT STATUS 位
	// 掩码——健康 FAILING 的盘以非零位掩码退出），事实渲染需要把退出码
	// 与 stdout 一起交付。journal 等退出码无事实语义的既有只读族零漂移。
	ParseExit func(stdout string, exitCode int) (any, error)
	// AcceptExits 声明「退出码本身携带状态事实」的只读词形（naslo-50r
	// svc 族）：这些退出码不算通道失败，stdout 照常交 Parse 渲染。实机
	// 依据：OpenRC rc-service <svc> status 对 started/stopped/crashed 分
	// 别以 0/3/32 退出（2026-10-08 Alpine 3.22.6 逐字钉）——stopped 是
	// 状态事实不是读失败。nil = 既有语义（非零即 INVOCATION_FAILED），
	// journal 等既有只读族零漂移。
	AcceptExits []int
}

// acceptsExit 报告该退出码是否在声明的事实退出码表内（nil 接收者 =
// 无事实表，一律 false——journal 等既有只读族零漂移）。
func (r *readParse) acceptsExit(exitCode int) bool {
	if r == nil {
		return false
	}
	for _, c := range r.AcceptExits {
		if c == exitCode {
			return true
		}
	}
	return false
}

// StdoutTruncatedMark 是只读捕获的截断契约：runner 实现（生产见
// cmd/nas-helper 的 tailBuffer）在 stdout 超出捕获预算丢弃头部时，必须
// 把捕获串渲染成此前缀开头。Parse 侧据此把页如实标成 partial——截断
// 是要声明的预算事实，不是可以静默吞掉的实现细节。
const StdoutTruncatedMark = "…(truncated)…"

// deliverOutcome 声明本 spawn 是「结局交付型」动作（storage.agg 族，
// naslo-tr4p）：与 Read（只读取数、非零即读失败）和 probe（写后读回）
// 互斥的第三种执行语义——任一观察到的退出码都是动作结果（exit 0 与
// 非 0 同为观察事实，三态折叠归调用方的 provider 效应面既有纪律），
// stdout/stderr 有界双捕获随结果交付。死亡类结局仍由本包折叠：死于
// 信号/超时击杀时，UncertainOnSignal=true（效应类，非 cancel-safe）折
// INVOCATION_UNCERTAIN——副作用范围不可证，先观察，绝不盲重试；false
// （只读类，cancel-safe）折 INVOCATION_FAILED——死亡即观察到的失败终
// 态。收割失败恒 INVOCATION_UNCERTAIN。
type deliverOutcome struct {
	UncertainOnSignal bool
}

// probeEffect 描述主效应成功落地后的写后必观察读回腿（naslo-1pq）：
// 一次独立的只读 spawn（如 blkid），其 stdout 由 Runner 按声明捕获，
// Parse 把读回事实渲染成动作结果。探针任何不认账（起不来/非零退/
// 解析不出期望身份）都由 execute 折成 INVOCATION_UNCERTAIN——效应已
// 发生而证据拿不到，结果不明不是失败，更不是成功。
type probeEffect struct {
	Tool string
	Args []string
	// Timeout 是探针自身的子进程预算。
	Timeout time.Duration
	// UncertainReason 是探针不认账时拒绝体 details["reason"] 的稳定
	// token（封闭词表）。
	UncertainReason string
	// AbsentIsSuccess 声明本探针的期望事实可以是"缺席"（naslo-eh4 擦除
	// 族）：探针工具以缺席终态（probeAbsentExitCode，blkid -p 对无签名
	// 设备的 exit 2 + 空输出）收尾时按观察成功处理，交给 Parse 对空输出
	// 认账（凡出现任何签名行一律不认账）。置位后 exit 0 反而不是认账
	// 终态——blkid 以 exit 0 报告"发现了签名"，对擦除读回即"签名仍在"，
	// 结果不明。默认 false：非零退出一律结果不明（format 族语义）。
	AbsentIsSuccess bool
	// Parse 消费捕获的 stdout；返回错误 = 读回不认账（UNCERTAIN）。
	Parse func(stdout string) (any, error)
}

// probeAbsentExitCode 是"探针工具如实报告目标缺席"的约定终态（blkid(8)
// EXIT STATUS：2 = 未找到）。只有观察到这一终态时缺席才构成证据；其他
// 任何结局（含 exit 0 的"发现了什么"）都不认账。
const probeAbsentExitCode = 2

// observeEffect 描述主效应成功落地后的进程内写后必观察读回腿（naslo-yp2s
// mount.add 的 mountinfo 核对）：与 probeEffect 同为写后读回（效应已发生，
// 读回不认账折 INVOCATION_UNCERTAIN，不是失败、更不是成功），但事实源不
// 经子进程——观察直接读 helper 自身的内核接口（/proc/self/mountinfo 经
// mountTable seam）。Observe 返回 nil = 读回认账；非 nil = 效应已发生而
// 世界不显示它，结果不明，调用方先观察、绝不盲重试（三态纪律）。与
// probe 互斥：一个动作的读回腿要么 spawn 工具解析 stdout，要么进程内
// 观察，同时声明两个是登记错误（execute 折 INTERNAL）。
type observeEffect struct {
	// UncertainReason 是读回不认账时拒绝体 details["reason"] 的稳定
	// token（封闭词表）。
	UncertainReason string
	// Observe 在主 spawn 观察到成功终态（exit 0）后执行；返回非 nil
	// error 即读回不认账（效应可能已落地，结果不明）。
	Observe func() error
}

// preflightEffect 描述破坏性 spawn 之前的一次只读观察腿(naslo-n1wb 裁决
// A 落地、naslo-lqcj 架构 §5.1 同门,合并终态两条路径共用本机械):一次独立
// 的只读 spawn(如 blkid),观察到的退出码与 stdout 必须先由 Decide 认账,
// 破坏性 spawn 才允许启动。腿是只读的:任何不认账(Decide 拒绝、探针起不
// 来、超时击杀、终态不可收割)都是确定性 typed 拒绝(HELPER_GATE_REFUSED,
// 零破坏性效应),绝不折成 UNCERTAIN——那是"效应可能已落地"的词形,而这
// 里破坏性效应从未开始。只随 spawn 出现,先于它执行;与 probe(写后读回)
// 方向相反。Decide 拿到退出码:缺席终态与读取失败腿可以按各自词形分别
// 裁决(动作族自持 reason token 判什么、以什么词拒绝)。
type preflightEffect struct {
	Tool string
	Args []string
	// Timeout 是观察腿自身的子进程预算。
	Timeout time.Duration
	// Decide 消费观察到的退出码与捕获的 stdout;返回 nil = 写前核对
	// 认账放行;非 nil 的错误原样上抛(动作族自持 typed 形状与 reason
	// token——判什么、以什么词拒绝是动作的决策,不是执行机械的)。
	Decide func(exitCode int, stdout string) error
}

// prespawnCheck 描述主 spawn 之前的进程内重验腿（naslo-yp2s mount.add
// 的目标身份重验）：与 preflightEffect 同相位同判——先于主 spawn 执行，
// 拒绝时主 spawn 不发生（确定性 typed 拒绝，零效应——效应从未开始）；
// 事实源不经子进程（进程内 fd 锚定观察，与 observeEffect 同源姿态但方
// 向相反）。Verify 返回非 nil error 原样上抛（动作族自持 typed 形状与
// reason token）。放在 preflight 之后、Runner 之前执行：离 spawn 最近的
// 进程内观察，把「门→效应」竞窗收口到「重验→fork/exec」。
type prespawnCheck struct {
	// Verify 在主 spawn 启动前执行；返回非 nil error 即确定性拒绝
	// （零效应）。
	Verify func() error
}

// effect 是动作通过全部门之后允许做的事：spawn（mount/umount/format
// 族，可携带一个写前 preflight/prespawn 核对腿、一个写后观察 probe）、
// 或进程内直做（受控文件写）。spawn 与 direct 互斥；probe/preflight/
// prespawn/observe 只随 spawn 出现，preflight 与 prespawn 先于主 spawn
// 执行（preflight 是只读 spawn 腿、prespawn 是进程内核对腿；两者拒绝时
// 主 spawn 都不发生——naslo-n1wb 裁决 A 与 naslo-lqcj 架构 §5.1 的写前
// FSUUID 匹配门用 preflight，naslo-yp2s 的目标身份重验用 prespawn）；
// probe 与 observe 是主 spawn 成功后的两种读回腿（spawn 工具 vs 进程内
// 观察），互斥。
type effect struct {
	preflight *preflightEffect
	spawn     *spawnEffect
	probe     *probeEffect
	// prespawn 是主 spawn 之前的进程内重验腿（naslo-yp2s）：拒绝时主
	// spawn 不发生。
	prespawn *prespawnCheck
	// observe 是进程内的写后必观察读回腿（与 probe 互斥：事实源不经
	// 子进程），主 spawn 成功终态后由 execute 调用。
	observe *observeEffect
	direct  func(ctx context.Context) (any, error)
	// sequenceEffect is reserved for native configfs mutations whose durable
	// snapshot is produced by a pinned tool after the kernel change. A plain
	// successful save exit is never accepted as proof: Verify must read the
	// kernel state and the saved file back before the action returns success.
	sequence *sequenceEffect
	// subject 是破坏性动作的主体渲染料（naslo-33pu）：设备 major:minor
	// 或目标路径，由各破坏性族在 Plan 里填；仅用于审计行尾段
	// （subject=…，有界截断 + %q 转义在渲染侧），不进结果、不进拒绝
	// 体。空 = 非破坏动作或不曾产出 effect 的拒绝——审计行保持既有
	// 词形。主体不是 payload：payload 物料不入行的纪律不变。
	subject string
}

// sequenceEffect couples one direct, allowlisted host mutation to a pinned
// persistence command and a direct read-back. It exists for nvmet because
// configfs state is volatile across reboot while nvmetcli owns the persistent
// snapshot format. The caller supplies exact argv; this is not a general
// command pipeline.
//
// Landed-effect semantics (naslo-y1ndq): Apply may fail AFTER the kernel
// change already happened — the closing legs (port reclaim, orphan host
// cleanup, post-enable identity check) run after the authoritative configfs
// mutation. Such an Apply returns sequenceOutcome{Landed:true} together with
// the error to declare "the change landed, the closing evidence is unproven".
// execute must then still run Persist so the durable snapshot reflects the
// landed kernel state (otherwise a reboot restores revoked ACLs / destroyed
// targets from the stale snapshot), and fold the closing error into
// INVOCATION_UNCERTAIN. Landed=false + error is a zero-effect refusal
// (nothing changed) and must never rewrite the snapshot.
type sequenceEffect struct {
	Lock    *sync.Mutex
	Apply   func(ctx context.Context) (any, error)
	Persist *spawnEffect
	Verify  func(ctx context.Context, applied any) (any, error)
	// Topic is the configfs subject named in the uncertain-outcome messages
	// ("LIO configfs", "nvmet configfs"); empty keeps the historic nvmet
	// wording so existing families read unchanged.
	Topic string
}

// sequenceOutcome is one sequence Apply's report (naslo-y1ndq): the
// pre-mutation snapshot anchor plus the two landed-effect flags. Mutation
// functions return it in place of a bare digest string so "the kernel change
// landed even though a closing leg failed" is an explicit fact, never an
// inference from an error code.
type sequenceOutcome struct {
	// Digest is the pre-mutation snapshot digest ("" = no snapshot existed).
	Digest string
	// Landed declares "the kernel change landed but a closing leg could not
	// prove its outcome": execute must still rewrite the durable snapshot (a
	// reboot otherwise restores revoked ACLs / destroyed targets from the
	// stale snapshot), then fold the Apply error into UNCERTAIN. false keeps
	// the strict historic reading "the failed Apply changed nothing"
	// (zero-effect refusal never rewrites the snapshot).
	Landed bool
	// Converged declares "the kernel already satisfied the requested state
	// before this Apply" (convergence: a revoke of an already-absent ACL).
	// The snapshot rewrite may then be byte-identical — there was nothing
	// new to record — so Verify accepts an unchanged digest. Normal
	// mutations keep the proof that the snapshot moved.
	Converged bool
}

// actionEntry 是 registry 的一条登记项：把 wire payload 严格解码为 typed
// 结构、跑封闭词表校验与 pre-spawn 门，产出 effect。任何失败都发生在
// spawn 之前（pre-spawn 全门）。
type actionEntry struct {
	name    string
	prepare func(raw json.RawMessage) (effect, error)
}

// Registry 是编译期动作注册表。构造后只读；重复登记同名动作视为程序
// 错误，panic 在第一次测试运行即暴露。
type Registry struct {
	actions map[string]actionEntry
	// writeRoots / fstabRoots 记录两族登记时的受限根(naslo-d1a 项6):
	// 注册期互相核查交叠——file.write 根若是 fstab 根的祖先(或相等),
	// 通用写面就能触到 fstab 本体与备份、绕过 fstab 族的摘要 CAS+备份
	// 先行纪律,这类交叠是启动配置错误,typed 拒绝(与注册顺序无关)。
	writeRoots []string
	fstabRoots []string
	// rollbackRoots 记录 rollback 族登记的回退产物根(naslo-ahx4):
	// 写根若是回退根的祖先(或相等),通用写面就能覆写
	// <root>/<digest>.sh——定时单元到期以 root 执行,重开 naslo-ktgq
	// 收闭的「词表门外落脚本字节」威胁;同 refuseRootOverlap 方向,
	// 与注册顺序无关。
	rollbackRoots []string
	// smbRoots 记录 SMB 实例族登记的配置根(naslo-pd0yf):写根若是
	// SMB 配置根的祖先(或相等),通用写面就能直接落任意 smb.conf 字节
	// (含 root preexec),重开 naslo-lx95 关闭的内容白名单面——与回退根
	// 场景同构(词表门外落配置字节,root smbd 到期消费);同
	// refuseRootOverlap 方向,与注册顺序无关。
	smbRoots []string
}

// NewRegistry 返回空注册表。
func NewRegistry() *Registry {
	return &Registry{actions: map[string]actionEntry{}}
}

// TypedSpec 描述一个动作：封闭动作名、绝对路径工具、声明超时、typed
// payload 的词表校验（Validate）、pre-spawn 门（Gates，按序执行）与
// argv/effect 渲染（Plan）。
type TypedSpec[P any] struct {
	Name     string
	Tool     string
	Timeout  time.Duration
	Validate func(p *P) error
	Gates    []func(p *P) error
	Plan     func(p *P) (effect, error)
}

// register 登记一个 typed 动作；payload 经 jsonx.DecodeStrict 解码（未知
// 字段/重复 key/深度/尾随全拒），随后 Validate → Gates → Plan。
func register[P any](r *Registry, spec TypedSpec[P]) {
	if spec.Name == "" {
		panic("helper: action spec needs a name")
	}
	if _, dup := r.actions[spec.Name]; dup {
		panic(fmt.Sprintf("helper: duplicate action registration %q", spec.Name))
	}
	r.actions[spec.Name] = actionEntry{
		name: spec.Name,
		prepare: func(raw json.RawMessage) (effect, error) {
			var p P
			if err := jsonx.DecodeStrict(raw, &p); err != nil {
				return effect{}, err // SCHEMA_INVALID：payload 形状拒绝
			}
			if spec.Validate != nil {
				if err := spec.Validate(&p); err != nil {
					return effect{}, err
				}
			}
			for _, gate := range spec.Gates {
				if err := gate(&p); err != nil {
					return effect{}, err
				}
			}
			return spec.Plan(&p)
		},
	}
}

// refuseRootOverlap 是 naslo-d1a 项6 的注册期交叠裁决:新增的 newRoots
// 中任一根若是已登记的 otherRoots 中某根的祖先(或相等)——即 other 族
// 的受控目标会落在 new 族的通用写面内——返回 HELPER_CONFIG_INVALID。
// 只查这个方向:file.write 能触到的是"严格位于写根内"的路径;写根严格
// 位于 fstab 根内部时,fstab 本体与其 .naslo-*.bak 备份(都落在 fstab 根
// 直下)不在写面内,不构成绕过,不拒。
func refuseRootOverlap(newRoots, otherRoots []string, newWhat, otherWhat string) error {
	for _, n := range newRoots {
		for _, o := range otherRoots {
			rel, err := filepath.Rel(n, o)
			if err != nil {
				continue // 不可比路径(不同卷面等)不构成包含
			}
			if rel == "." || !strings.HasPrefix(rel, "..") {
				return errsConfig(fmt.Sprintf("%s root %q covers the %s root %q: the generic write face would bypass the %s family's dedicated write gate (digest-CAS and backup, rollback word-vocabulary, or the SMB content whitelist)",
					newWhat, n, otherWhat, o, otherWhat))
			}
		}
	}
	return nil
}

// Types 返回全部已注册动作名（排序），即安全边界的机器可查陈述。
func (r *Registry) Types() []string {
	names := make([]string, 0, len(r.actions))
	for name := range r.actions {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// lookup 查一个动作；未注册返回 false（调用方给出 typed 未知动作拒绝）。
func (r *Registry) lookup(name string) (actionEntry, bool) {
	entry, ok := r.actions[name]
	return entry, ok
}

// resolveTool 启动期解析工具绝对路径：路径必须是绝对路径（相对即配置
// 错误，boot 拒绝——绝不走 PATH）；文件不存在或不可执行时返回 ""（该
// 动作不注册，调用得到 typed unknown-action 拒绝）。
func resolveTool(path string) (string, error) {
	if path == "" {
		return "", errs.E(CodeHelperConfigInvalid, "tool path is empty")
	}
	if !filepath.IsAbs(path) {
		return "", errs.E(CodeHelperConfigInvalid, fmt.Sprintf("tool path %q must be absolute (PATH is never consulted)", path))
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", nil // 缺工具：动作不注册（fail-closed 边界陈述）
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 {
		return "", nil // 不可执行的"工具"不是工具：不注册
	}
	return path, nil
}
