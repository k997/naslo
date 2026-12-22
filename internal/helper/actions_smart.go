package helper

// smart.health / smart.selftest.log / smart.selftest.start 动作族
// （naslo-9qzj，architecture.md §12「特权动作必须走 helper 受控动作族」）：
// SMART 观测与自检的特权腿。nasd 以非 root 运行，smartctl 打开
// /dev/sdX 需要特权（open denied，smartctl exit 2，naslo-9qzj 票面）——
// 健康/属性读、自检日志读、自检触发三动作经本族由 root 的 nas-helper
// 执行。与 journal/network 族同构形态：绝对路径二进制 + typed payload
// 严格解码 → 精确 argv 渲染；spawn 由 cmd/nas-helper 注入。
//
// argv 词表冻结（票面钉死，Smart*Args 是唯一拼写来源）：
//
//	smart.health           --json -H -A <dev>
//	smart.selftest.log     --json -l selftest <dev>
//	smart.selftest.start   --json -t short|long <dev>
//
// 设备参数词形门（票面「限定 /dev/ 下块设备词形白名单，拒绝任意字符
// 串」）：锚定 regex 的整盘块设备词形（sd*/hd*/vd*/nvme[控制器或命名空
// 间]/mmcblk*），分区（sda1、nvme0n1p2）与 by-id/by-path 词形一律拒——
// SMART 语义只对整盘成立，选项走私/路径穿越在词形门就位。
//
// 只读语义（registry spawnEffect.Read + ParseExit 变体）：smartctl 的退
// 出码是 EXIT STATUS 位掩码（smartctl(8)），位 0（值 1）= 命令行解析失
// 败——argv 由代码冻结，解析失败是通道漂移，不接受（INVOCATION_FAILED）；
// 位 1..7（2/4/…/128）是本次调用观察到的设备/命令事实（open 被拒、
// SMART 命令失败、健康 FAILING、预故障、老化、错误日志有记录、自检日志
// 有错误），任意子组合都以退出码如实携带。健康观测的目的就是「读出故
// 障盘」——故障位的退出必须连同 --json 信封一起返回（AcceptExits 认账 +
// ParseExit 把退出码随结果交付），折成通道失败会丢掉故障盘的健康事实。
// selftest.start 是效应动作（盘上自检被触发）：不走读轴，普通 spawn，
// 退出 0 = 命令被设备接受，非零退出是观察到的失败终态（INVOCATION_
// FAILED，exitCode/stderrTail 进 details——调用方分类归还）。

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// 动作名（wire-stable）。
const (
	ActionSmartHealth        = "smart.health"
	ActionSmartSelftestLog   = "smart.selftest.log"
	ActionSmartSelftestStart = "smart.selftest.start"
)

// 本族拒绝的 reason token（Details["reason"]，封闭词表）。
const (
	// ReasonSmartDeviceInvalid：device 不是 /dev/ 整盘块设备词形白名单
	// 内的词（任意字符串/分区/by-id 词形/选项走私一律拒）。
	ReasonSmartDeviceInvalid = "SMART_DEVICE_INVALID"
	// ReasonSmartKindInvalid：自检类型不在 {short,long} 词表。
	ReasonSmartKindInvalid = "SMART_SELFTEST_KIND_INVALID"
)

// 自检类型封闭词表（与 platform/smart 的 SelftestShort/SelftestLong 同
// 词形——helper 不 import platform，两侧常量与钉测对齐，mountvocab 先例）。
const (
	smartSelftestShort = "short"
	smartSelftestLong  = "long"
)

// smartFamilyTimeout 是本族声明的子进程预算：--json -H/-l/-t 都是秒级
// 调用（-t 立即返回，自检在盘上异步跑）；60s 对慢速冷盘已宽裕。
const smartFamilyTimeout = 60 * time.Second

// maxSmartDeviceLen 是设备词长度上限（词形白名单之外的冗余防线；/dev/
// 加最长现实词形远小于此）。
const maxSmartDeviceLen = 32

// smartDeviceShape 是设备参数的封闭词形白名单：/dev/ 下整盘块设备词
// （sd/hd/vd 系列、nvme 控制器或命名空间、mmcblk），锚定全串。分区词形
// （sda1、nvme0n1p2、mmcblk0p1）、by-id/by-path、任意字符串都不匹配。
var smartDeviceShape = regexp.MustCompile(
	`^/dev/(sd[a-z]+|hd[a-z]+|vd[a-z]+|nvme[0-9]+(n[0-9]+)?|mmcblk[0-9]+)$`)

// smartFactExits 是 smartctl(8) EXIT STATUS 位掩码的「事实位」退出码集
// 合：位 0（值 1）= 命令行解析失败——冻结向量由代码拥有，解析失败是通
// 道漂移，不接受；位 1..7（2..128）是设备/命令观察事实，任意子组合都
// 以退出码如实携带。枚举 = 2..254 的全部偶数（不含位 0 的全组合闭包；
// smartctl 退出码不超 255，死于信号经 Signaled 上报不进此表）。
var smartFactExits = func() []int {
	codes := make([]int, 0, 127)
	for c := 2; c <= 254; c += 2 {
		codes = append(codes, c)
	}
	return codes
}()

// SmartDevicePayload 是 smart.health / smart.selftest.log 的 typed
// payload：目标整盘设备（词形白名单门）。
type SmartDevicePayload struct {
	Device string `json:"device"`
}

// SmartSelftestStartPayload 是 smart.selftest.start 的 typed payload：
// 目标整盘 + 自检类型（short|long）。
type SmartSelftestStartPayload struct {
	Device string `json:"device"`
	Kind   string `json:"kind"`
}

// SmartReadResult 是只读动作（health / selftest log）的结果：退出码 +
// smartctl --json 信封原文。Output 原样透传不解析——信封里哪些键是产
// 品事实归领域侧解析（internal/platform/smart 的 Outcome 分类消费
// ExitCode）。
type SmartReadResult struct {
	ExitCode int    `json:"exitCode"`
	Output   string `json:"output"`
}

// SmartHealthArgs 渲染 `smartctl --json -H -A <dev>` 参数（不含
// argv[0]）。导出：钉测与适配层消费同一拼写来源（词表冻结的机器陈述）。
func SmartHealthArgs(dev string) []string {
	return []string{"--json", "-H", "-A", dev}
}

// SmartSelftestLogArgs 渲染 `smartctl --json -l selftest <dev>` 参数
// （不含 argv[0]）。
func SmartSelftestLogArgs(dev string) []string {
	return []string{"--json", "-l", "selftest", dev}
}

// SmartSelftestStartArgs 渲染 `smartctl --json -t <short|long> <dev>`
// 参数（不含 argv[0]）。
func SmartSelftestStartArgs(dev, kind string) []string {
	return []string{"--json", "-t", kind, dev}
}

// validateSmartDevice 钉设备参数词形：白名单 regex 锚定全串 + 长度上
// 限。任何词形外的拼写（含空串）都是同一拒绝 token。
func validateSmartDevice(device string) error {
	if len(device) > maxSmartDeviceLen || !smartDeviceShape.MatchString(device) {
		return gateRefuse(ReasonSmartDeviceInvalid,
			"device %q is not a whitelisted /dev/ whole-disk word (sd*|hd*|vd*|nvme*|mmcblk*)", device)
	}
	return nil
}

// ParseSmartRead 是 smart 只读动作的事实渲染缝（registry readParse.
// ParseExit）：stdout 必须是 smartctl --json 的完整 JSON 信封——截断
// 前缀在托管预算内不该发生（信封是小载荷），出现即形状破坏；解不出
// JSON 对象同理。两者都 typed 读失败，不化妆不猜；退出码按观察事实原
// 样随行（platform 侧据码分类 Outcome）。
func ParseSmartRead(stdout string, exitCode int) (any, error) {
	if strings.HasPrefix(stdout, StdoutTruncatedMark) {
		return nil, fmt.Errorf("smartctl --json envelope exceeded the stdout capture budget (truncation mark present)")
	}
	var probe map[string]any
	if err := json.Unmarshal([]byte(stdout), &probe); err != nil {
		return nil, fmt.Errorf("smartctl stdout is not a JSON envelope: %w", err)
	}
	return SmartReadResult{ExitCode: exitCode, Output: stdout}, nil
}

// SmartTools 携带本族的工具绝对路径（参数化常量，部署可覆盖）。
type SmartTools struct {
	SmartctlTool string
}

// RegisterSmartFamily 登记 smart 三动作。工具启动期解析：未点名或文件
// 缺席 → 整族不注册（调用得到 typed unknown-action 拒绝——无 smartctl
// 的宿主上 SMART 观测能力如实缺席）；相对路径是配置形状错误，boot 拒
// 绝（绝不走 PATH）。返回实际注册的动作名。
func (r *Registry) RegisterSmartFamily(tools SmartTools) ([]string, error) {
	if tools.SmartctlTool == "" {
		return nil, nil // 未点名：整族不注册（边界陈述保持诚实）
	}
	bin, err := resolveTool(tools.SmartctlTool)
	if err != nil {
		return nil, err
	}
	if bin == "" {
		return nil, nil // 缺 smartctl：整族不注册（边界陈述保持诚实）
	}
	register(r, TypedSpec[SmartDevicePayload]{
		Name:    ActionSmartHealth,
		Tool:    bin,
		Timeout: smartFamilyTimeout,
		Validate: func(p *SmartDevicePayload) error {
			return validateSmartDevice(p.Device)
		},
		Plan: func(p *SmartDevicePayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    bin,
				Args:    SmartHealthArgs(p.Device),
				Timeout: smartFamilyTimeout,
				Read: &readParse{
					ParseExit:   ParseSmartRead,
					AcceptExits: smartFactExits,
				},
			}}, nil
		},
	})
	register(r, TypedSpec[SmartDevicePayload]{
		Name:    ActionSmartSelftestLog,
		Tool:    bin,
		Timeout: smartFamilyTimeout,
		Validate: func(p *SmartDevicePayload) error {
			return validateSmartDevice(p.Device)
		},
		Plan: func(p *SmartDevicePayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    bin,
				Args:    SmartSelftestLogArgs(p.Device),
				Timeout: smartFamilyTimeout,
				Read: &readParse{
					ParseExit:   ParseSmartRead,
					AcceptExits: smartFactExits,
				},
			}}, nil
		},
	})
	register(r, TypedSpec[SmartSelftestStartPayload]{
		Name:    ActionSmartSelftestStart,
		Tool:    bin,
		Timeout: smartFamilyTimeout,
		Validate: func(p *SmartSelftestStartPayload) error {
			if err := validateSmartDevice(p.Device); err != nil {
				return err
			}
			if p.Kind != smartSelftestShort && p.Kind != smartSelftestLong {
				return gateRefuse(ReasonSmartKindInvalid,
					"selftest kind %q is outside the closed vocabulary (short, long)", p.Kind)
			}
			return nil
		},
		Plan: func(p *SmartSelftestStartPayload) (effect, error) {
			// 效应动作（盘上自检被触发）：普通 spawn，不走读轴。
			return effect{spawn: &spawnEffect{
				Tool:    bin,
				Args:    SmartSelftestStartArgs(p.Device, p.Kind),
				Timeout: smartFamilyTimeout,
			}}, nil
		},
	})
	return []string{ActionSmartHealth, ActionSmartSelftestLog, ActionSmartSelftestStart}, nil
}
