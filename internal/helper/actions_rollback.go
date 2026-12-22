package helper

// network.rollback.schedule / network.rollback.cancel /
// network.rollback.query 动作族（naslo-dz8.2）：远程网络修改的限时回退
// 登记腿（architecture.md §10 逐字「预览 → 保存恢复依据并安排限时回退 →
// 应用 → 用户从新地址确认」；「回退必须在变更前安排并确认可执行，复用
// 宿主支持的 NAS 关联定时动作或 helper，独立于 Web 连接和 nasd 的存活；
// 不能把进程内定时器作为唯一恢复保障」）。
//
// 宿主定时机制选型（nas-a 实机钉测 2026-10-07，Debian trixie / systemd
// 257.13，tests/vm/scenarios/network-rollback-vertical.sh 归档逐字）：
//   - at(1)：golden 缺席（无二进制、无 /var/spool/cron/atjobs）——不选。
//   - systemd-run transient timer：在场且语义钉死——登记 `systemd-run
//     --unit=<name> --on-active=<N>s /bin/sh <script>`；到期前查询
//     `systemctl show <name>.timer -p LoadState/ActiveState/SubState`
//     （pending = loaded/active/waiting；已触发/已停的 transient 单元被
//     GC，LoadState=not-found，show 仍 exit 0）；撤销 `systemctl stop
//     <name>.timer`（停后不再触发，单元名立即可复用）；同名重复登记被
//     systemd 拒绝（exit 1「already loaded」——同 digest 的第二个登记
//     不可能静默并存）。全部动作在 env -i（helper spawn 的空环境）下
//     实测可用：systemd-run/systemctl 直连 /run/systemd/private，无
//     D-Bus 环境依赖。定时单元属 PID 1，独立于 nasd 与 nas-helper 存活。
//
// 信任形状(§10「Adapter/helper 只执行受约束的动作」;naslo-ktgq 后):
// payload 只携带 digest、延时与脚本内容;脚本路径与单元名都从 digest
// 派生(64 位小写 hex 词形门),零任意路径/任意单元名表面。脚本字节由
// schedule 动作自带(领域不再经 file.write 落盘——回退根已移出 file.write
// 白名单,nasd 对回退产物零写通道,登记后的脚本到触发前不可被调用方改
// 写);内容先过逐 token 词表门(ValidateRollbackScript:与领域渲染器
// 的发射词形一致),再由 helper 以受控写落进回退根(fd 锚定、符号链接
// 拒绝、写后读回)——「安排并确认可执行」在登记时点由 helper 自己证明。
//
// 幂等语义（诚实钉死）：零重试。systemd-run/systemctl 的非零退出是观察
// 到的失败终态（INVOCATION_FAILED；对已触发/已停单元 stop 的 exit 5
// 「not loaded」是「定时器不在pending」这一事实的观察，调用方以 query
// 重观察结算，不读 stderr 文本）；超时/收割失败是 UNCERTAIN。本族
// exit 0 明确不是「已登记/已撤销」的结算证据——写后必观察归调用方
// （domain/network 的 HelperRollbackScheduler 在每次 schedule/cancel
// 后 query 复核）。
//
// argv 红线：三个动作的 argv 只由词形校验过的 digest 与延时渲染
// （RollbackScheduleArgs/RollbackCancelArgs/RollbackQueryArgs 是唯一拼
// 写来源）。永不渲染 --now/--force 或其他 systemctl 动词——词表外的
// 后门不存在。

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// 动作名（wire-stable）。
const (
	ActionRollbackSchedule = "network.rollback.schedule"
	ActionRollbackCancel   = "network.rollback.cancel"
	ActionRollbackQuery    = "network.rollback.query"
)

// DefaultRollbackRoot 是回退产物目录的部署缺省（cmd/nas-helper 的
// -rollback-root 旗标缺省与 cmd/nasd 装配共用本常量——单一来源，两侧
// 拼写漂移由同值编译期引用排除）。目录由部署创建（install.sh 安装时建为
// root:naslo 0750，nasd 以组 naslo 读结局标记）；部署缺席时由 schedule
// 受控写的父目录创建（0755，naslo-t55k 同款兜底形状）；目录链保护在
// schedule 的落盘写门（writeFileAtomicSecure）。该根不在 file.write
// 白名单内（naslo-ktgq）：脚本内容只能经本动作的词表门进来。
//
// 布局裁决（naslo-2lq3）：根必须位于 root 属主祖先链下（/var/lib 为
// root:root 0755），不得放进服务状态目录 /var/lib/naslo（systemd
// StateDirectory=naslo 建的 naslo:naslo 0700 目录）——schedule 写门的
// 祖先属主纪律（naslo-gd7h）要求链上级属主 ∈ {root, helper euid}，状态
// 目录属主恒 ROOT_UNPROTECTED（naslo-ynh2 实机归因：每次 Schedule 必拒，
// network-paired L3 恒红）；豁免祖先属主被安全裁决排除（nasd 持状态
// 目录属主可 rename 回退根换入同 digest 攻击脚本，timer 以 root 执行 =
// root 提权面），只接受布局迁移。旧布局部署的迁移归 install.sh（搬迁
// 产物并摘除旧根）；「不得位于状态目录内」由部署静态钉
// （deploy_write_root_test.go）钉在本常量上。
const DefaultRollbackRoot = "/var/lib/naslo-net-rollback"

// 本族拒绝的 reason token（Details["reason"]，封闭词表）。
const (
	// ReasonRollbackDigestInvalid：digest 不是 64 位小写 hex（计划决策
	// 锚的 canonical sha256 词形）——路径与单元名都由它派生，词形是
	// 唯一的输入面。
	ReasonRollbackDigestInvalid = "NETWORK_ROLLBACK_DIGEST_INVALID"
	// ReasonRollbackDelayOutOfRange：延时越出确认窗边界。
	ReasonRollbackDelayOutOfRange = "NETWORK_ROLLBACK_DELAY_OUT_OF_RANGE"
	// ReasonRollbackScriptContentInvalid：脚本内容与领域渲染器的发射词形
	// 不一致（naslo-ktgq）——词表外 token 一律 typed 拒绝,零 spawn。
	ReasonRollbackScriptContentInvalid = "NETWORK_ROLLBACK_SCRIPT_CONTENT_INVALID"
	// ReasonRollbackRootInvalid：-rollback-root 不是绝对路径（boot 配置
	// 形状错误）。
	ReasonRollbackRootInvalid = "NETWORK_ROLLBACK_ROOT_INVALID"
	// ReasonRollbackScriptConflict：同 digest 的脚本已登记且字节与本次
	// payload 不全等（naslo-riqx）——登记后到触发前不可被调用方改写，
	// 非幂等重发的同 digest 登记零写盘拒绝。
	ReasonRollbackScriptConflict = "NETWORK_ROLLBACK_SCRIPT_CONFLICT"
)

// 回退定时单元的命名（wire-stable，systemd 单元名词法内的封闭形状）：
// timer = naslo-net-rollback-<digest>.timer，service = 同名 .service。
// 完整 64 位 digest 入名：单元名与脚本文件、登记记录、confirm 请求
// 一名对齐，同名互斥由 systemd 保证（实机钉定）。
const rollbackUnitPrefix = "naslo-net-rollback-"

// rollbackShell 是定时单元的执行解释器（POSIX sh 绝对路径；脚本由
// file.write 落盘且不带执行位，经 sh 显式执行——不依赖 shebang 与
// exec 位）。回退脚本的命令行都是绝对路径 ip，不依赖本解释器的 PATH。
const rollbackShell = "/bin/sh"

// 确认窗边界（秒）：下界给操作员从新地址确认的真实时间（10s 只够机器
// loop，不是产品语义）；上界 = 一天（远程修改的确认窗是分钟级语义，
// 过长窗口让「未确认」的语义漂移成「永久的临时配置」）。
const (
	MinRollbackDelaySeconds = 10
	MaxRollbackDelaySeconds = 86400
)

// rollbackFamilyTimeout 是本族声明的子进程预算：systemd-run/systemctl
// 走 /run/systemd/private 的本地往返，毫秒级；30s 对 systemd 忙碌已
// 宽裕（svc 族同款）。
const rollbackFamilyTimeout = 30 * time.Second

// rollbackDigestShape 是 digest 的词形门（regex 先行，机器可查）。
var rollbackDigestShape = regexp.MustCompile(`^[0-9a-f]{64}$`)

// RollbackSchedulePayload 是 network.rollback.schedule 的 typed payload：
// 登记一个到期执行的定时回退。Digest 是脚本与单元名的唯一派生轴；
// DelaySeconds 是确认窗（到期未确认由宿主执行脚本）；Content 是回退脚本
// 字节——必须过 ValidateRollbackScript 词表门,由 helper 自己落盘（调用
// 方对回退根零写通道,naslo-ktgq）。
type RollbackSchedulePayload struct {
	Digest       string `json:"digest"`
	DelaySeconds int    `json:"delaySeconds"`
	Content      []byte `json:"content"`
}

// RollbackDigestPayload 是 cancel/query 的 typed payload。
type RollbackDigestPayload struct {
	Digest string `json:"digest"`
}

// RollbackTimerState 是 query 的结果投影：Pending=false 的语义是「该
// digest 的定时单元不在 pending」（已触发并被 GC、已撤销、或从未登记
// ——三者对查询面同形，结局归 outcome 标记与领域台账分辨）。
type RollbackTimerState struct {
	Pending   bool   `json:"pending"`
	LoadState string `json:"loadState"`
	SubState  string `json:"subState,omitempty"`
}

// RollbackTools 携带本族的工具绝对路径（参数化常量，部署可覆盖）与
// 回退产物根（schedule 的脚本寻址轴；空根 = 整族不注册，诚实缺席）。
type RollbackTools struct {
	SystemctlTool  string
	SystemdRunTool string
	Root           string
}

// RollbackTimerUnit 由 digest 派生 timer 单元名（含 .timer 后缀）。
func RollbackTimerUnit(digest string) string {
	return rollbackUnitPrefix + digest + ".timer"
}

// RollbackScriptPath 由根与 digest 派生脚本落盘路径（调用方 file.write
// 与 schedule 门消费同一条派生——单一来源）。
func RollbackScriptPath(root, digest string) string {
	return root + "/" + digest + ".sh"
}

// RollbackOutcomePath 由根与 digest 派生结局标记路径（脚本写、nasd 读；
// 与脚本同目录的单一派生）。
func RollbackOutcomePath(root, digest string) string {
	return root + "/" + digest + ".outcome"
}

// RollbackScheduleArgs 渲染 `systemd-run` 参数（不含 argv[0]）：
// --unit=<timer 名去掉 .timer 后缀> --on-active=<N>s /bin/sh <脚本>。
// 导出：领域侧钉测消费同一拼写来源。
func RollbackScheduleArgs(digest string, delaySeconds int, scriptPath string) []string {
	return []string{
		"--unit=" + rollbackUnitPrefix + digest,
		"--on-active=" + fmt.Sprintf("%ds", delaySeconds),
		rollbackShell,
		scriptPath,
	}
}

// RollbackCancelArgs 渲染 `systemctl stop` 参数（不含 argv[0]）：只停
// timer 单元。service 单元不在词表：到期的回退一旦开跑，半路掐断是
// 未定义的半状态——撤销语义只对「尚未到期」成立，已触发的结局由脚本
// 的 outcome 标记如实呈现。
func RollbackCancelArgs(digest string) []string {
	return []string{"stop", RollbackTimerUnit(digest)}
}

// RollbackQueryArgs 渲染 `systemctl show` 参数（不含 argv[0]）。三个
// 属性定序钉死（LoadState 在前——Parse 的第一行判定轴）。
func RollbackQueryArgs(digest string) []string {
	return []string{
		"show", RollbackTimerUnit(digest),
		"-p", "LoadState",
		"-p", "ActiveState",
		"-p", "SubState",
	}
}

// ParseRollbackTimerState 把 `systemctl show` 的三属性 stdout 渲染成
// 查询结果。钉死的输出形状（env -i 实测）：三行 KEY=VALUE；pending =
// LoadState=loaded（ActiveState=active/SubState=waiting）；不在 pending
// = LoadState=not-found（ActiveState=inactive/SubState=dead 随行，仅作
// 诊断投影）。任何其他形状（属性缺失/顺序漂移/截断前缀）都是读到的
// 不是承诺的形状——typed 失败，不猜。
func ParseRollbackTimerState(stdout string) (any, error) {
	if stdout == "" {
		return nil, errsFailed(ReasonReadDecodeInvalid, "systemctl show produced no output")
	}
	props := map[string]string{}
	for _, line := range splitLines(stdout) {
		k, v, found := cutEq(line)
		if !found {
			return nil, errsFailed(ReasonReadDecodeInvalid,
				fmt.Sprintf("systemctl show line %q is not KEY=VALUE", line))
		}
		props[k] = v
	}
	load, ok := props["LoadState"]
	if !ok {
		return nil, errsFailed(ReasonReadDecodeInvalid,
			"systemctl show output carries no LoadState property")
	}
	switch load {
	case "loaded":
		sub := props["SubState"]
		if props["ActiveState"] != "active" {
			// loaded 但非 active：登记后随即失效的异常世界（依赖失败等）
			// ——如实投影 SubState/ActiveState，Pending 按事实回答：非
			// active 的 timer 不会到期触发，与「不在 pending」同判。
			return RollbackTimerState{Pending: false, LoadState: load, SubState: sub}, nil
		}
		return RollbackTimerState{Pending: true, LoadState: load, SubState: sub}, nil
	case "not-found":
		return RollbackTimerState{Pending: false, LoadState: load,
			SubState: props["SubState"]}, nil
	default:
		return nil, errsFailed(ReasonReadDecodeInvalid,
			fmt.Sprintf("systemctl show LoadState %q is outside the pinned vocabulary", load))
	}
}

// splitLines / cutEq 是 Parse 的私有词法（strings.Split/Cut 的收口，
// 尾随空行容忍——systemctl 输出以换行收尾）。
func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			if i > start {
				out = append(out, s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func cutEq(s string) (string, string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == '=' {
			return s[:i], s[i+1:], true
		}
	}
	return "", "", false
}

// validateRollbackDigest 是 digest 词形门（三动作共用）：64 位小写 hex
// ——路径与单元名的唯一输入面，regex 全词匹配。
func validateRollbackDigest(d string) error {
	if !rollbackDigestShape.MatchString(d) {
		return gateRefuse(ReasonRollbackDigestInvalid,
			"digest %q is not a 64-char lowercase hex plan digest", d)
	}
	return nil
}

// RegisterRollbackFamily 登记定时回退三动作。工具与根启动期解析：
// systemctl/systemd-run 缺文件、未点名或根为空 → 整族不注册（调用得到
// typed unknown-action 拒绝，边界陈述保持诚实——无 systemd 的宿主上
// 限时回退能力如实缺席，远程风险变更在领域侧被拒绝）；相对路径是配置
// 形状错误，boot 拒绝（绝不走 PATH）。返回实际注册的动作名。
func (r *Registry) RegisterRollbackFamily(tools RollbackTools) ([]string, error) {
	if tools.Root == "" {
		return nil, nil // 未点名根：整族不注册（边界陈述保持诚实）
	}
	if !filepath.IsAbs(tools.Root) {
		return nil, errsConfig(fmt.Sprintf("rollback root %q must be an absolute path", tools.Root))
	}
	systemctlBin, err := resolveTool(tools.SystemctlTool)
	if err != nil {
		return nil, err
	}
	systemdRunBin, err := resolveTool(tools.SystemdRunTool)
	if err != nil {
		return nil, err
	}
	if systemctlBin == "" || systemdRunBin == "" {
		return nil, nil // 缺任一工具：整族不注册（边界陈述保持诚实）
	}
	root := filepath.Clean(tools.Root)
	if rollbackRootShellUnsafe(root) {
		return nil, errsConfig(fmt.Sprintf(
			"rollback root %q carries shell-significant bytes (quotes/expansion/space); the derived script paths must be inert inside the pinned script vocabulary", root))
	}
	// 写根交叠守卫(naslo-ahx4):已登记的 file.write 根覆盖回退根(祖先
	// 或相等)即启动配置错误——通用写面能覆写 <root>/<digest>.sh,重开
	// naslo-ktgq 收闭的词表门外落脚本字节威胁。与 write 侧注册期检查
	// 同向同果,两族谁先注册都拒(对照 fstab 交叠裁决)。
	if err := refuseRootOverlap(r.writeRoots, []string{root}, "write", "rollback"); err != nil {
		return nil, err
	}
	r.rollbackRoots = append(r.rollbackRoots, root)
	register(r, TypedSpec[RollbackSchedulePayload]{
		Name:    ActionRollbackSchedule,
		Tool:    systemdRunBin,
		Timeout: rollbackFamilyTimeout,
		Validate: func(p *RollbackSchedulePayload) error {
			if err := validateRollbackDigest(p.Digest); err != nil {
				return err
			}
			if p.DelaySeconds < MinRollbackDelaySeconds || p.DelaySeconds > MaxRollbackDelaySeconds {
				return gateRefuse(ReasonRollbackDelayOutOfRange,
					"delaySeconds %d is outside %d..%d",
					p.DelaySeconds, MinRollbackDelaySeconds, MaxRollbackDelaySeconds)
			}
			return nil
		},
		Gates: []func(*RollbackSchedulePayload) error{
			// pre-spawn 门(naslo-ktgq):内容先过词表门(逐 token 与渲染器
			// 一致),再由 helper 受控写落盘——脚本与登记原子地同源,调用方
			// 对回退根零写通道。
			func(p *RollbackSchedulePayload) error {
				return gateRollbackScriptInstall(root, p)
			},
		},
		Plan: func(p *RollbackSchedulePayload) (effect, error) {
			return effect{
				// 主体入审计行（naslo-33pu）：登记了哪个回退脚本，取证面
				// 从脚本路径回答（digest 是路径的派生轴）。cancel/query
				// 非破坏动词，不携带 subject。
				subject: RollbackScriptPath(root, p.Digest),
				spawn: &spawnEffect{
					Tool:    systemdRunBin,
					Args:    RollbackScheduleArgs(p.Digest, p.DelaySeconds, RollbackScriptPath(root, p.Digest)),
					Timeout: rollbackFamilyTimeout,
				}}, nil
		},
	})
	register(r, TypedSpec[RollbackDigestPayload]{
		Name:    ActionRollbackCancel,
		Tool:    systemctlBin,
		Timeout: rollbackFamilyTimeout,
		Validate: func(p *RollbackDigestPayload) error {
			return validateRollbackDigest(p.Digest)
		},
		Plan: func(p *RollbackDigestPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    systemctlBin,
				Args:    RollbackCancelArgs(p.Digest),
				Timeout: rollbackFamilyTimeout,
			}}, nil
		},
	})
	register(r, TypedSpec[RollbackDigestPayload]{
		Name:    ActionRollbackQuery,
		Tool:    systemctlBin,
		Timeout: rollbackFamilyTimeout,
		Validate: func(p *RollbackDigestPayload) error {
			return validateRollbackDigest(p.Digest)
		},
		Plan: func(p *RollbackDigestPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    systemctlBin,
				Args:    RollbackQueryArgs(p.Digest),
				Timeout: rollbackFamilyTimeout,
				Read:    &readParse{Parse: ParseRollbackTimerState},
			}}, nil
		},
	})
	return []string{ActionRollbackSchedule, ActionRollbackCancel, ActionRollbackQuery}, nil
}

// gateRollbackScriptInstall 是 schedule 的 pre-spawn 脚本门(naslo-ktgq):
// 内容词表校验(ValidateRollbackScript)通过后,由 helper 以受控写把字节
// 原子落进回退根(fd 锚定、符号链接目标/链拒绝、0644、写后读回)。拒绝
// 或写失败都发生在 systemd-run spawn 之前(零定时器登记);写失败沿
// file.write 的 typed 词表上浮(WRITE_FAILED/UNCERTAIN 族)。
//
// 幂等-拒绝式(naslo-riqx):同 digest 目标脚本已存在时,读回字节与
// p.Content 全等才放行(幂等重发——域的重排路径用新 digest,合法重发只
// 有逐字节同内容);不等 → typed 拒绝零写盘。此前无条件覆写会让
// schedule(D,B) 先把已登记的 A 换成 B、再被 systemd-run 的「already
// loaded」拒绝,而 pending timer 到期执行的是 B——击穿「登记后到触发前
// 不可被调用方改写」的承诺。存在但非常规文件(符号链接等)同样拒绝:
// 幂等腿没有受控写,不能让非 helper 落盘的形状滑进 systemd-run 的执行面。
func gateRollbackScriptInstall(root string, p *RollbackSchedulePayload) error {
	if err := ValidateRollbackScript(root, p.Digest, p.Content); err != nil {
		return err
	}
	path := RollbackScriptPath(root, p.Digest)
	if fi, err := os.Lstat(path); err == nil {
		if !fi.Mode().IsRegular() {
			if fi.Mode()&os.ModeSymlink != 0 {
				return gateRefuse(ReasonPathSymlink,
					"rollback script %q is a symlink; an already-installed script is a regular file or nothing", path)
			}
			return gateRefuse(ReasonStateUnreadable,
				"rollback script %q exists and is not a regular file", path)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			return gateRefuse(ReasonStateUnreadable,
				"rollback script %q is present but unreadable: %v (a script the helper cannot verify is a script it must not schedule)", path, err)
		}
		if !bytes.Equal(got, p.Content) {
			return gateRefuse(ReasonRollbackScriptConflict,
				"rollback script %q is already installed with different bytes; a scheduled script cannot be rewritten through its own digest (reschedule with a new plan digest)", path)
		}
		return nil // 幂等重发：已登记字节与本次内容逐字相同,零写盘放行。
	} else if !errors.Is(err, os.ErrNotExist) {
		return gateRefuse(ReasonStateUnreadable,
			"rollback script path %q state unreadable: %v", path, err)
	}
	if _, err := writeFileAtomicSecure([]string{root}, path, p.Content, 0o644); err != nil {
		return err
	}
	return nil
}

// rollbackRootShellUnsafe 钉回退根的字节形状:根会拼进脚本内的 out=
// 引号串与 argv,含引号/展开/空白字节的根是脚本注入面(部署缺省
// /var/lib/naslo-net-rollback 不受影响;词形外的根 boot 拒绝)。
func rollbackRootShellUnsafe(root string) bool {
	if root == "" || !filepath.IsAbs(root) {
		return true
	}
	for i := 0; i < len(root); i++ {
		c := root[i]
		switch {
		case c >= '0' && c <= '9', c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z':
		case c == '/' || c == '.' || c == '_' || c == '-':
		default:
			return true
		}
	}
	return false
}
