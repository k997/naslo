package helper

// disk.wipe 动作（naslo-eh4）：销毁效应的物理擦除族。与 disk.format.<fs>
// 族（naslo-1pq）同构形态——绝对路径 wipefs(8) 工具 + typed payload →
// argv 渲染——并复用同两格式化专属纪律，另立第三条写前纪律：
//
//   - 目标盘二次核验（pre-spawn 门）：与 format 族同一道门
//     （gateBlockTarget）。payload 携带调用方（领域安全闸）核验过的受控
//     盘证据（major:minor + serial + sizeBytes），helper 作为独立 root
//     进程在执行前按本机只读事实独立复核；目标及其闭包（分区/父盘）
//     当前在 mountinfo 或 /proc/swaps 上一律 TARGET_IN_USE——挂载中的盘
//     永不擦除（产品销毁链须先解除占用；本族绝不替调用方强制破坏）。
//   - 设备身份三腿单源（naslo-ff01）：payload Device（生产词形
//     /dev/block/<major:minor>，符号链接，调用方可控字符串）只作定位
//     输入——gate 跟随解析到真节点核 rdev；preflight blkid、wipefs、
//     写后 blkid 的 argv 一律由 canonicalDevice 按 gate 锚定的同一
//     major:minor 从 sysfs uevent 派生内核规范名渲染，绝不二次 VFS 解
//     析调用方词形——窗口内换靶 symlink 改变不了 wipefs 落点。内核命
//     名读不出 = STATE_UNREADABLE typed 拒绝，零 spawn（fail-closed）。
//   - 写前 FSUUID 匹配（naslo-n1wb 裁决 A 与 naslo-lqcj 架构 §5.1 同门，
//     合并终态两条入口共用本门）：物理设备/占用门通过后、wipefs 启动前，
//     新鲜 blkid 观察目标 FSUUID 并与 payload 携带的预检身份精确比对——
//     同一 rdev/容量/serial 之上的签名漂移（预检后被重新格式化/复写；同
//     容量盘热插换位/宿主侧并发 mkfs）是身份变化，typed 拒绝且 wipefs
//     永不启动。期望 UUID 缺席、当前签名缺席或不匹配、输出有歧义全部
//     WIPE_FSUUID_MISMATCH；探针失败/超时/其他非零退是读取失败腿
//     STATE_UNREADABLE（判不了 ≠ 可以擦，也 ≠ 身份漂移）。绝不回退为仅
//     物理身份继续——设备身份核验不能替代这道检查（architecture.md 存储
//     规则）。零破坏性效应指零擦除；调用方前置的 detach/unmount 可能已
//     先发生。
//   - 写后必观察：擦除与格式化方向相反——期望事实是"缺席"。blkid -p
//     对无签名设备的如实终态是 exit 2 + 空输出（probeAbsentExitCode）；
//     探针以 exit 0 应答 = 盘上仍有可观察签名 = 擦除未获读回确认，
//     一律 INVOCATION_UNCERTAIN（POST_WIPE_UNPROVEN），绝不认 exit 0
//     的账。
//
// argv 红线：wipefs 只带目标引用与 -a（擦除全部可识别签名）两个词形。
// -f（强制：对占用/嵌套结构的强制擦除）永不渲染——占用已由 pre-spawn
// 门拒绝，嵌套结构（分区表上的残留成员签名）擦不动就让动作以观察到的
// 失败终态如实报错，破坏性动词的每一次执行都由前门全额担保。
//
// secure erase 裁决（naslo-1pq 收尾 → naslo-eh4 复核维持）：全盘覆写类
// 擦除（ATA Secure Erase/Sanitize、blkdiscard、逐道覆写）不入族。签名
// 擦除（wipefs）秒级、与产品"销毁=使盘回到无主态"的已确认需求对齐；
// 全盘覆写是小时级动作且其产品需求（退役盘出库策略）未立——耗时量级
// 与需求都缺席时新增动作只会扩大破坏半径（纪律 10）。需求成立时按同构
// 形态另立动作（如 disk.sanitize），不复用本动作名。
//
// 幂等语义（诚实钉死）：本族零重试。wipefs 对已空白盘再跑是 no-op，但
// "结果不明"（探针起不来等）时世界已被改变，自动重试没有调用方可观察
// 的锚点——结果不明归调用方的领域台账管（privilege.md §4）；调用方
// 收到 UNCERTAIN/失败必须先观察（重扫描读回缺席即证明），绝不隐式重试。
// 身份锚是"签名缺席"这一缺席证明本身，可由任何只读观察面复验。

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ActionWipe 是擦除动作名（wire-stable）：一个动作,一个绝对路径 wipefs
// 二进制（registry 的"动作=工具"形态）。
const ActionWipe = "disk.wipe"

// ReasonPostWipeUnproven：wipefs 已执行而 blkid 读回不认账（签名仍在/
// 探针起不来/非零退）——结果不明（INVOCATION_UNCERTAIN）,绝不折成
// 失败、绝不报成功。
const ReasonPostWipeUnproven = "POST_WIPE_UNPROVEN"

// ReasonWipeFSUUIDMismatch：写前 FSUUID 匹配腿不认账（观察到的文件系统
// 身份与预检证据不一致/缺席、输出歧义）——wipefs 从未启动的确定性
// 门拒绝（naslo-n1wb 裁决 A、naslo-lqcj 架构 §5.1 同门）；物理身份
// （rdev/容量/serial）核验不能替代这道检查。
const ReasonWipeFSUUIDMismatch = "WIPE_FSUUID_MISMATCH"

// 本族声明的子进程预算:wipefs 只清签名魔串,秒级;预算对慢速 USB/SMR
// 停顿保守声明（声明即契约,超时由 runner 杀整组并按三事实上报）;
// blkid 是毫秒级只读探针。
const (
	wipeFamilyTimeout = 10 * time.Minute
	wipeProbeTimeout  = time.Minute
)

// WipePayload 是 disk.wipe 的 typed payload。字段与 FormatPayload 的证据
// 段同构（facts 传递:helper 不 import 领域,二次核验锚定在同一组事实上）。
// Device 是目标的稳定设备引用;销毁链的引用词形由装配从闸核验的同一
// boot 期证据渲染（/dev/block/<major:minor>,udev 标准词形,指向真实节点
// 的 symlink）——销毁永远在同一 boot 会话内"预检→确认→执行",产品面
// 从不持久化引用词形,rdev+容量才是身份锚。Device 仅作定位输入:gate
// 跟随解析核 rdev;preflight/wipefs/写回 blkid 的 argv 由 canonicalDevice
// 从同一 (major:minor) 派生的内核规范名渲染(naslo-ff01),调用方词形永不
// 进 exec argv。
type WipePayload struct {
	// MajorMinor 是 boot 期内核身份("8:0")——helper 按 st_rdev 独立复核。
	MajorMinor string `json:"majorMinor"`
	// Serial 是观察身份字段(可空;两侧都记录时才参与比对)。
	Serial string `json:"serial,omitempty"`
	// SizeBytes 是观察容量(字节;sysfs size 512B 扇区数×512 独立复核)。
	SizeBytes int64 `json:"sizeBytes"`
	// FSUUID 是预检(领域安全闸)观察到的文件系统身份——写前匹配腿的
	// 期望值:helper 在启动 wipefs 前以新鲜 blkid 观察精确比对,仅一致
	// 放行(naslo-n1wb 裁决 A;facts 传递,与证据段同组)。设备身份核验
	// (rdev/容量/serial)不能替代这一内容身份核验(naslo-lqcj,架构
	// §5.1);生产销毁链的成员集按绑定 fs uuid 聚合永远携带,空值 =
	// 无内容身份的盲擦除,注册期校验即拒。
	FSUUID string `json:"fsUuid"`
	// Device 是目标引用(绝对路径,符号链接跟随解析到真实节点)。
	Device string `json:"device"`
}

// WipeResult 是擦除的成功回执:blkid 读回认账的签名缺席确认(写后必
// 观察的效应侧半)。Cleared=true 只在探针观察到缺席终态且输出零签名时
// 返回;到不了调用方的应答一律没有 Cleared(缺席证明不自证)。
type WipeResult struct {
	Device     string `json:"device"`
	MajorMinor string `json:"majorMinor"`
	Cleared    bool   `json:"cleared"`
}

// WipeTools 携带本族的工具绝对路径(参数化常量,部署可覆盖)。ProbeTool
// 是写后必观察探针(blkid);它缺席时动作不注册——没有读回腿的擦除不是
// 本族开放的能力(纪律 7:能力不完整就拒绝,不静默降级)。
type WipeTools struct {
	ProbeTool string
	WipeTool  string
}

// WipeActionName 是擦除动作名的 wire-stable 拼写唯一来源。
func WipeActionName() string { return ActionWipe }

// RegisterWipeFamily 登记 disk.wipe。工具启动期解析:wipefs 或 blkid 缺
// 文件都让动作不注册(调用得到 typed unknown-action 拒绝);相对路径是
// 配置形状错误,boot 拒绝(绝不走 PATH)。返回实际注册的动作名(boot 日
// 志素材)。
func (r *Registry) RegisterWipeFamily(tools WipeTools) ([]string, error) {
	if tools.WipeTool == "" {
		return nil, nil // 未点名:动作不注册(边界陈述保持诚实)
	}
	wipeBin, err := resolveTool(tools.WipeTool)
	if err != nil {
		return nil, err
	}
	if wipeBin == "" {
		return nil, nil // 缺 wipefs:动作不注册(边界陈述保持诚实)
	}
	if tools.ProbeTool == "" {
		return nil, nil // 无 blkid:没有读回腿,动作不开(诚实缺席)
	}
	probeBin, err := resolveTool(tools.ProbeTool)
	if err != nil {
		return nil, err
	}
	if probeBin == "" {
		return nil, nil // 缺 blkid:没有读回腿,动作不开(诚实缺席)
	}
	register(r, TypedSpec[WipePayload]{
		Name: ActionWipe,
		Tool: wipeBin,
		Validate: func(p *WipePayload) error {
			return p.validate()
		},
		Gates: []func(*WipePayload) error{
			func(p *WipePayload) error {
				return gateBlockTarget(p.Device, p.MajorMinor, p.Serial, p.SizeBytes)
			},
		},
		Plan: func(p *WipePayload) (effect, error) {
			// 设备身份三腿单源(naslo-ff01):gate 已按调用方词形解析到真
			// 节点并核对 rdev == 证据 major:minor;此后三腿 argv 不再二次
			// VFS 解析调用方可控字符串,一律由 sysfs uevent 派生的内核规
			// 范名渲染。内核命名读不出 = STATE_UNREADABLE typed 拒绝,
			// 零 spawn(fail-closed)。
			device, err := canonicalDevice(p.MajorMinor)
			if err != nil {
				return effect{}, err
			}
			// argv 渲染:目标引用 + -a,永不携带 -f(强制)。预期收据在此
			// 冻结,probe.Parse 对着它读回(收据 Device 回显调用方定位词
			// 形;DEVNAME 核对对着实际探测的规范名)。写前匹配腿先于
			// wipefs 启动(物理门已在 Gates 段通过;preflight 只读,拒绝
			// 零破坏效应)。
			expected := WipeResult{Device: p.Device, MajorMinor: p.MajorMinor, Cleared: true}
			return effect{
				// 主体入审计行（naslo-33pu）：擦了哪块盘，取证面从
				// major:minor 回答。
				subject: p.MajorMinor,
				// 写前 FSUUID 匹配腿(naslo-n1wb 裁决 A、naslo-lqcj 架构
				// §5.1 同门):先于 wipefs,零效应期的确定性门。缺席终态
				// (exit 2)与输出歧义折 WIPE_FSUUID_MISMATCH,读取失败腿
				// (起不来/超时/其他非零退)由 runPreflight/Decide 折
				// STATE_UNREADABLE。
				preflight: &preflightEffect{
					Tool:    probeBin,
					Args:    []string{"-p", "-o", "export", device},
					Timeout: wipeProbeTimeout,
					Decide: func(exitCode int, stdout string) error {
						return verifyWipePreflightUUID(exitCode, stdout, p.FSUUID, device)
					},
				},
				spawn: &spawnEffect{
					Tool:    wipeBin,
					Args:    wipefsArgv(device),
					Timeout: wipeFamilyTimeout,
				},
				probe: &probeEffect{
					Tool:            probeBin,
					Args:            []string{"-p", "-o", "export", device},
					Timeout:         wipeProbeTimeout,
					UncertainReason: ReasonPostWipeUnproven,
					AbsentIsSuccess: true,
					Parse: func(stdout string) (any, error) {
						return parseBlkidEmptyExport(stdout, device, expected)
					},
				},
			}, nil
		},
	})
	return []string{ActionWipe}, nil
}

// wipefsArgv 渲染 wipefs 参数(不含 argv[0]):-a(擦除全部可识别签名)+
// 目标引用。纯函数,钉测防止任何"-f 强制"回归——强制旗标是本动作族的
// 红线。
func wipefsArgv(device string) []string {
	return []string{"-a", device}
}

// validate 是 payload 的词形/证据形状校验(注册期机器校验的声明即契约)。
func (p *WipePayload) validate() error {
	if err := validateMountPath(p.Device, "device"); err != nil {
		return err
	}
	for i := 0; i < len(p.Device); i++ {
		if p.Device[i] == '@' {
			return gateRefuse(ReasonPathForbiddenChars,
				"device %q contains '@' (device references never carry it; privilege.md §2 name discipline)", p.Device)
		}
	}
	if !majorMinorPattern.MatchString(p.MajorMinor) {
		return gateRefuse(ReasonTargetIdentityMismatch,
			"majorMinor %q is not a major:minor kernel identity", p.MajorMinor)
	}
	if p.SizeBytes <= 0 {
		return gateRefuse(ReasonTargetIdentityMismatch,
			"sizeBytes %d is not a positive observation; an evidence-free wipe is a blind wipe", p.SizeBytes)
	}
	// 写前匹配的期望锚必须在场(naslo-n1wb 裁决 A、naslo-lqcj 架构 §5.1
	// 同门):没有 FSUUID 内容身份,写前匹配无从核对——无内容身份的擦除
	// 是盲擦除,注册期即拒(fail-closed;生产销毁链的成员集按绑定 fs
	// uuid 聚合,永远携带;空白词形与空值同罪)。
	if strings.TrimSpace(p.FSUUID) == "" {
		return gateRefuse(ReasonTargetIdentityMismatch,
			"fsUuid is empty: the precheck-observed filesystem identity is required evidence (write-before-match); an evidence-free wipe is a blind wipe")
	}
	return nil
}

// verifyWipePreflightUUID 是写前 FSUUID 匹配腿的核对（naslo-n1wb 裁决
// A）：仅当新鲜观察到的 FSUUID 与预检证据精确一致时放行。缺席终态
// （exit 2,无签名可观察）、零/多/空 UUID、不匹配都是身份腿拒绝
// （WIPE_FSUUID_MISMATCH）;其余退出码是读取失败腿（STATE_UNREADABLE）。
// 两个 token 都零破坏性效应——本腿任何拒绝时 wipefs 从未启动。
func verifyWipePreflightUUID(exitCode int, stdout, expected, device string) error {
	if exitCode == probeAbsentExitCode {
		return gateRefuse(ReasonWipeFSUUIDMismatch,
			"blkid observes no signature on %s: the evidenced filesystem uuid %q is not on the disk (physical identity alone is not a destroyable identity)",
			device, expected)
	}
	if exitCode != 0 {
		return gateRefuse(ReasonStateUnreadable,
			"blkid preflight of %s exited %d: the filesystem identity cannot be observed; refusing to start wipefs",
			device, exitCode)
	}
	observed, err := parseBlkidUUIDExport(stdout, device)
	if err != nil {
		return gateRefuse(ReasonWipeFSUUIDMismatch,
			"blkid preflight of %s carries an ambiguous observation: %v (never matching on partial evidence)",
			device, err)
	}
	if observed != expected {
		return gateRefuse(ReasonWipeFSUUIDMismatch,
			"blkid observes fs uuid %q on %s, not the evidenced %q: the filesystem changed since the precheck (rdev/size/serial alone are not a destroyable identity)",
			observed, device, expected)
	}
	return nil
}

// parseBlkidUUIDExport 提取写前匹配腿观察到的文件系统身份（blkid -p
// -o export 的 UUID 行）。唯一非空 UUID 行是唯一认账形状:零/多 UUID、
// 无 KEY=VALUE 形状的行、空值行都是歧义证据——绝不从部分证据推断身份。
// DEVNAME(在时)必须指目标(自我指认行):blkid -p 回显被探测的路径
// (probe 形态对给定的参数逐字回显,含 symlink 别名;与 format 族
// parseBlkidExport 同一解析形态、同一证据纪律,naslo-lqcj)——自我指认
// 指向别的设备时,这份输出证不出是"本目标"的事实,不认账。
func parseBlkidUUIDExport(stdout, device string) (string, error) {
	var devname string
	var uuids []string
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return "", fmt.Errorf("malformed export line %q", line)
		}
		switch key {
		case "DEVNAME":
			devname = value
		case "UUID":
			if value == "" {
				return "", fmt.Errorf("uuid line %q carries no observable identity", line)
			}
			uuids = append(uuids, value)
		}
	}
	if devname != "" && devname != device {
		return "", fmt.Errorf("blkid answered for %s, want %s", devname, device)
	}
	switch len(uuids) {
	case 1:
		return uuids[0], nil
	case 0:
		return "", errors.New("export carries no filesystem UUID")
	default:
		return "", fmt.Errorf("export carries %d UUID lines", len(uuids))
	}
}

// parseBlkidEmptyExport 对擦除的预期收据认账:期望事实是"零签名"。
// stdout 携带任何 KEY=VALUE 行都是读回不认账(签名仍在或输出不可解释,
// execute 折成 UNCERTAIN,不是失败)。空输出 = 缺席证明成立,回执交差。
// DEVNAME 自我指认行的核对对象是实际探测的设备(probed——探针 argv 的
// 内核规范名);收据的 Device 字段回显调用方定位词形(expected.Device)。
// PART_ENTRY_* 前缀键豁免(naslo-5nhu 第二面):分区节点上内核恒暴露
// 分区表簿记(scheme/type/number/offset/size/disk)——disk-init 分区锚
// 定销毁链的擦除成员是分区,父分区表按设计保留,簿记不是目标上仍有
// 文件系统的证据;文件系统/内容键(UUID/TYPE/LABEL/PTTYPE...)仍拒认。
func parseBlkidEmptyExport(stdout, probed string, expected WipeResult) (WipeResult, error) {
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return WipeResult{}, fmt.Errorf("malformed export line %q", line)
		}
		if key == "DEVNAME" && value == probed {
			continue // 自我指认行不构成签名;任何 TYPE/UUID/PTTYPE 行都构
		}
		if strings.HasPrefix(key, "PART_ENTRY_") {
			continue // 分区表簿记,非使用签名(见上)
		}
		return WipeResult{}, fmt.Errorf("blkid still observes %s=%q on %s: the wipe is not confirmed", key, value, probed)
	}
	return expected, nil
}
