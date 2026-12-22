package smart

// smart.go — smartctl 薄适配:冻结向量 + Runner seam + 实测退出码分类
// (naslo-uty.8,§10;形状证据见 doc.go)。

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"unicode"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 自检类型词汇(§10「短/长自检」;DDL 之外的调用方词汇单点)。
const (
	SelftestShort = "short"
	SelftestLong  = "long"
)

// validSelftest 钉类型词汇(只允许实测过的两类;其他构造期拒绝,
// 不把未验证向量发给真实二进制)。
func validSelftest(kind string) bool {
	return kind == SelftestShort || kind == SelftestLong
}

// Outcome 是一次 smartctl 调用的退出码分类(实测形状,见 doc.go)。
type Outcome int

const (
	// OutcomeOK = 退出码 0:命令成功。
	OutcomeOK Outcome = iota
	// OutcomeCLIFailure = 退出码 1:设备参数在 CLI 层被拒。
	OutcomeCLIFailure
	// OutcomeOpenDenied = 退出码 2:设备存在但 open 被拒(非 root /
	// 设备权限)。生产运行需要 root,非特权下这是常态事实。
	OutcomeOpenDenied
	// OutcomeUnknown = 未实测的退出码:如实携带原始码,不发明语义。
	OutcomeUnknown
)

// Result 是一次调用的原始观察:分类 + 合并输出 + 原始退出码。
type Result struct {
	// Outcome 是退出码分类;Unknown 时看 ExitCode 原始值。
	Outcome Outcome
	// ExitCode 是进程原始退出码。
	ExitCode int
	// Output 是 stdout+stderr 合并文本(smartctl 的诊断文本在 stdout,
	// 合并输出在失败分类时是"渠道不可用显示原因"的证据链)。
	Output string
}

// CommandRunner 执行一条冻结参数向量,返回合并输出与进程退出码。
// 与 hw.CommandRunner 形状不同的原因:smartctl 的退出码是分类信号,
// seam 必须把码带回来(hw 的 lsblk 成功路径没有这个需求)。
type CommandRunner interface {
	Run(ctx context.Context, argv []string) (output []byte, exitCode int, err error)
}

// ExecRunner 是经 executil 注册类(commands.go,naslo-mbi7)的生产实现;
// 测试注入 fake。argv[0](bin 词)只是冻结向量的形状头:spawn 的二进制
// 由注册表钉死为 init() 解析的绝对路径,PATH 解析与父环境全量继承面已
// 关闭。向量尾经 classFor 路由到六条冻结词形之一,词表外 typed
// EXEC_ARGV_REJECTED 拒绝、零 spawn。结局折回本 seam 的既定词汇:
//   - 观察到的退出(任何码):(合并输出, code, nil)——退出码分类照旧;
//   - EXEC_CLASS_UNREGISTERED(smartctl 缺席的诚实缺席):(nil, -1, 折
//     exec.ErrNotFound)——域 classifyStartError 的能力缺席分支照常;
//   - EXEC_UNCERTAIN(非 cancel-safe 触发类被杀,效应范围不可证明):
//     (合并输出, -1, nil)——与旧通道的信号死亡形状逐字同构,-1 经退出
//     码分类交给域 OPERATION_UNCERTAIN(纪律 4);
//   - 其余(EXEC_START_FAILED/EXEC_CANCELLED/EXEC_TIMEOUT/EXEC_KILLED,
//     无结局可观察):(-1, typed 原样上抛)——helper 通道同姿势,域按
//     宿主命令失败/typed 语义消费。
type ExecRunner struct{}

// Run 实现 CommandRunner。
func (ExecRunner) Run(ctx context.Context, argv []string) ([]byte, int, error) {
	if len(argv) == 0 {
		return nil, 0, fmt.Errorf("smart: empty argv")
	}
	cls := classFor(argv[1:])
	if cls == "" {
		return nil, -1, errs.E(executil.CodeArgvRejected,
			fmt.Sprintf("smart: argv %q is outside the frozen smartctl vocabulary", argv))
	}
	res, err := executil.Run(ctx, cls, argv[1:], nil)
	if err != nil {
		var e *errs.Error
		if errors.As(err, &e) {
			switch e.Code {
			case executil.CodeClassUnregistered:
				// 注册缺席 = 二进制缺席(类的注册门只有 init 的 LookPath):
				// 折回 seam 既定的 ErrNotFound 词汇——刻意不把 typed 错误链入
				// %w(域的 typed 透传分支会拿到 EXEC_CLASS_UNREGISTERED,绕开
				// classifyStartError 的能力缺席分支,UNSUPPORTED 契约断);
				// 注册表原话保留在消息文本。
				return nil, -1, fmt.Errorf("smart: smartctl is not available on this host (%v): %w", err, exec.ErrNotFound)
			case executil.CodeUncertain:
				return mergedOutput(res), -1, nil
			}
		}
		return mergedOutput(res), -1, err
	}
	return mergedOutput(res), res.ExitCode, nil
}

// mergedOutput 把 executil 的分离捕获折回 seam 的合并输出语义(旧通道
// CombinedOutput):smartctl 的诊断文本在 stdout,stderr 极少携带内容,
// 串接顺序 stdout→stderr;进程内的交错次序不可复原,失败分类消费的是
// 首个非空行,两侧捕获的串接保留它。
func mergedOutput(res executil.Result) []byte {
	out := make([]byte, 0, len(res.Stdout)+len(res.Stderr))
	out = append(out, res.Stdout...)
	out = append(out, res.Stderr...)
	return out
}

// Client 是配置好的 smartctl 适配。值语义,可并发复用。
type Client struct {
	bin    string
	runner CommandRunner
}

// New 构造 Client。bin 与 runner 必填(构造期 fail-closed:没有向量头词
// 或命令通道的 SMART 适配是接线错误)。bin 是冻结向量的形状头(argv[0]
// 词;spawn 的二进制由 executil 注册类钉死,见 commands.go——naslo-mbi7)。
func New(bin string, runner CommandRunner) (*Client, error) {
	if strings.TrimSpace(bin) == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "smart: binary path is required")
	}
	if runner == nil {
		return nil, errs.E(errs.CodeInternal, "smart: command runner is required")
	}
	return &Client{bin: bin, runner: runner}, nil
}

// Version 跑 `smartctl --version`(实测退出 0)并返回首行。
func (c *Client) Version(ctx context.Context) (string, error) {
	res, err := c.run(ctx, "--version")
	if err != nil {
		return "", err
	}
	if res.Outcome != OutcomeOK {
		return "", fmt.Errorf("smart: --version exited %d: %s", res.ExitCode, firstLine(res.Output))
	}
	return firstLine(res.Output), nil
}

// ScanDevice 是 `smartctl --scan` 一行观察到的设备条目。
type ScanDevice struct {
	// Path 是设备路径("/dev/sda")。
	Path string
	// Type 是 smartctl 推断的设备类型("-d" 参值,"scsi")。
	Type string
	// Description 是 "# " 后的说明文本(呈现用)。
	Description string
}

// Scan 跑 `smartctl --scan`(实测退出 0)并逐行解析观察形状:
//
//	/dev/sda -d scsi # /dev/sda, SCSI device
//
// 行形外的输入(本机实测形态之外的任何拼写)typed 失败上抛:解析器
// 拒绝猜测(smartctl 版本漂移是真实事件,发现即报错,绝不静默跳过
// 一行设备——漏一台盘的自检面不是小 bug)。
func (c *Client) Scan(ctx context.Context) ([]ScanDevice, error) {
	res, err := c.run(ctx, "--scan")
	if err != nil {
		return nil, err
	}
	if res.Outcome != OutcomeOK {
		return nil, fmt.Errorf("smart: --scan exited %d: %s", res.ExitCode, firstLine(res.Output))
	}
	return parseScan(res.Output)
}

// parseScan 是 Scan 的纯函数解析(测试直喂逐字样本)。
func parseScan(output string) ([]ScanDevice, error) {
	var out []ScanDevice
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// 观察形:"PATH -d TYPE # DESC"(DESC 可缺)。
		dev, rest, ok := strings.Cut(line, " -d ")
		if !ok {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"smart: --scan line outside observed shape", "line", line)
		}
		desc := ""
		if hash := strings.Index(rest, " # "); hash >= 0 {
			desc = strings.TrimSpace(rest[hash+len(" # "):])
			rest = rest[:hash]
		}
		typ := strings.TrimSpace(rest)
		if dev == "" || typ == "" {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"smart: --scan line outside observed shape", "line", line)
		}
		out = append(out, ScanDevice{Path: dev, Type: typ, Description: desc})
	}
	return out, nil
}

// StartSelftest 向设备发出短/长自检触发(`smartctl -t short|long
// DEV`,冻结向量)。返回原始 Result:退出 0 = 命令被设备接受(真实
// 语义在 VM 竖切用真盘输出钉,非特权环境恒 OpenDenied);非零按实测
// 分类。调用方(域)负责把"已触发"与后续读回连成自检记录。
func (c *Client) StartSelftest(ctx context.Context, device, kind string) (Result, error) {
	if err := validateDevice(device); err != nil {
		return Result{}, err
	}
	if !validSelftest(kind) {
		return Result{}, errs.E(errs.CodeSchemaInvalid,
			"smart: selftest kind must be short or long", "kind", kind)
	}
	return c.run(ctx, "-t", kind, device)
}

// SelftestResults 读回设备的自检日志(`smartctl -l selftest DEV`,
// 冻结向量)。返回原始 Result;解析面在 parse.go(ParseSelftestLog):
// 只认实捕词形(naslo-13e0:QEMU 盘的 capability-absent 面),词形之外
// typed 拒绝,真实盘表词形待真盘捕获(后置裁决,见 testdata/README.md)。
func (c *Client) SelftestResults(ctx context.Context, device string) (Result, error) {
	if err := validateDevice(device); err != nil {
		return Result{}, err
	}
	return c.run(ctx, "-l", "selftest", device)
}

// Info 跑 `smartctl -i DEV`(冻结向量)并返回原始 Result(能力探测
// 用:退出分类 + 输出;字段解析在 parse.go 的 ParseDeviceInfo,实捕
// 词形见 testdata/)。
func (c *Client) Info(ctx context.Context, device string) (Result, error) {
	if err := validateDevice(device); err != nil {
		return Result{}, err
	}
	return c.run(ctx, "-i", device)
}

// HealthJSON 读回设备的健康/温度观察(`smartctl --json -H -A DEV`,
// 冻结向量;词形 2026-10-08 实机钉样:smartctl 7.4 @ Debian 13 root
// (exit 0,smart_status/temperature 键在场)与 7.5 @ 开发宿主非 root
// (exit 2,messages+exit_status 信封),逐字样本存 internal/domain/
// system/testdata/smartctl_*.json)。本包只拥有命令形状与退出分类:
// JSON 载荷里哪些键是产品事实、缺席意味着什么,归域侧解析
// (internal/domain/system diskobs)。
func (c *Client) HealthJSON(ctx context.Context, device string) (Result, error) {
	if err := validateDevice(device); err != nil {
		return Result{}, err
	}
	return c.run(ctx, "--json", "-H", "-A", device)
}

// validateDevice 钉设备参数的调用方形状:非空、不以 '-' 开头(选项
// 走私拒绝)、无控制字符、≤256。设备路径的真实合法性属内核;CLI 层
// 拒绝由退出分类(OutcomeCLIFailure)如实表达。
func validateDevice(device string) error {
	if device == "" {
		return errs.E(errs.CodeSchemaInvalid, "smart: device is required")
	}
	if len(device) > 256 {
		return errs.E(errs.CodeSchemaInvalid, "smart: device exceeds 256 characters")
	}
	if strings.HasPrefix(device, "-") {
		return errs.E(errs.CodeSchemaInvalid,
			"smart: device must not start with '-'", "device", device)
	}
	if strings.ContainsFunc(device, unicode.IsControl) {
		return errs.E(errs.CodeSchemaInvalid, "smart: device contains control characters")
	}
	return nil
}

// run 组装冻结向量并分类退出码。
func (c *Client) run(ctx context.Context, args ...string) (Result, error) {
	argv := make([]string, 0, len(args)+1)
	argv = append(argv, c.bin)
	argv = append(argv, args...)
	output, code, err := c.runner.Run(ctx, argv)
	if err != nil {
		return Result{}, fmt.Errorf("smart: %w", err)
	}
	res := Result{ExitCode: code, Output: string(output)}
	switch code {
	case 0:
		res.Outcome = OutcomeOK
	case 1:
		res.Outcome = OutcomeCLIFailure
	case 2:
		res.Outcome = OutcomeOpenDenied
	default:
		res.Outcome = OutcomeUnknown
	}
	return res, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
