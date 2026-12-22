package helper

// journal.read 动作族（naslo-uty.11，qna/03 §B4「System Logs → NAS 自身
// + 已纳管 Provider/Managed App 关键日志」）：宿主 systemd journal 的
// 只读取数腿。journal 访问要特权，经 nas-helper 受控动作族执行
// journalctl（与 network/svc 族同构形态：绝对路径二进制 + typed payload
// 严格解码 → 精确 argv 渲染；spawn 由 cmd/nas-helper 注入，超时杀进程
// 组按三事实上报）。
//
// 只读语义（registry spawnEffect.Read）：journalctl 是本族唯一的效应，
// stdout 就是结果——没有写后读回、没有 probe。三态在只读轴上的投影：
//   - exit 0 + 可解析 stdout = 读到的页（不是「成功」承诺，是事实本身）；
//   - 非零退出（journalctl 无法读 journal / unit 不存在等）= 观察到的
//     读失败终态（INVOCATION_FAILED）——读无副作用，不存在「效应已发生
//     而证据不明」，不折 UNCERTAIN；
//   - 超时/不可收割 = UNCERTAIN（照旧）。
//
// 实机钉死（纪律 9，本机 journalctl/systemd 262 实测 2026-10-07）：
//   - --output=json 每条记录一行 JSON 对象，无装饰行；__REALTIME_
//     TIMESTAMP 是 epoch 微秒十进制字符串；MESSAGE 通常是字符串（非
//     UTF-8 时是字节数组，Parse 折成 base64: 前缀的显式编码，不猜字面）；
//   - --until/--since 接受 `YYYY-MM-DDTHH:MM:SS.ffffff+00:00`（本机实
//     测含边界：--until 等于某条时间戳时该条被返回）；
//   - --priority 单值 = 上限语义（err → err 及更严重）；
//   - 空结果 = 空 stdout + exit 0（不是错误）；
//   - 缺省只显示当前 boot（与 /proc/sys/kernel/random/boot_id 一致）；
//     跨 boot 的时间窗不是本族词表。
//
// argv 红线：argv 只由词形校验过的 payload 字段渲染（JournalReadArgs 是
// 唯一拼写来源）；永不渲染 --boot/--grep/--unit 裸值之外的任何自由文本
// 旗标。unit 词形门直接复用 svc 族的 ValidateUnitName（同包单一定义源）：
// 本族读的是 service 型 unit 的 journal，词形与管理面完全一致。
//
// 预算：行数（MaxJournalLines，含调用方 +1 页哨兵的余量）由门钉住；
// stdout 捕获由 runner 的有界尾巴封顶（超限丢头部，Parse 据截断前缀
// StdoutTruncatedMark 把页如实标 partial——截断要声明，不静默）。

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 动作名（wire-stable）。
const ActionJournalRead = "journal.read"

// 本族拒绝的 reason token（Details["reason"]，封闭词表）。
const (
	// ReasonJournalTimeInvalid：since/until 不是承诺的定形 UTC 时间
	// （regex + time.Parse 双重门；argv 拼写面不接受任何其他形状）。
	ReasonJournalTimeInvalid = "JOURNAL_TIME_INVALID"
	// ReasonJournalPriorityInvalid：priority 不在封闭词表。
	ReasonJournalPriorityInvalid = "JOURNAL_PRIORITY_INVALID"
	// ReasonJournalLinesOutOfRange：行数预算越界。
	ReasonJournalLinesOutOfRange = "JOURNAL_LINES_OUT_OF_RANGE"
	// ReasonJournalUnitInvalid：unit 不是 service 词形（svc 族同门）。
	ReasonJournalUnitInvalid = "JOURNAL_UNIT_INVALID"
	// ReasonJournalUnitsOutOfRange：units 数量越界（naslo-bs4k——每 unit
	// 渲染一面 --unit= 旗标，无上界的畸形输入可撑爆 argv）。
	ReasonJournalUnitsOutOfRange = "JOURNAL_UNITS_OUT_OF_RANGE"
)

// ReasonReadDecodeInvalid 是 registry 只读轴的拒绝 token：读到的 stdout
// 解不出承诺的形状（单一定义源在 registry.go）。
const ReasonReadDecodeInvalid = "READ_DECODE_INVALID"

// MaxJournalLines 是单次读取的行数上界（页预算在领域侧；helper 门钉的
// 是通道上限——领域侧分页请求 lines=limit+1，limit ≤ 200，256 留余量
// 不让通道成为第二个页策略点）。
const MaxJournalLines = 256

// MaxJournalUnits 是单次读取的 unit 数量上界（naslo-bs4k）：每 unit 渲染
// 一面 --unit= 旗标，无上界的畸形输入可在 1MiB 帧内塞数万合法 unit 名全
// 进 argv（超 ARG_MAX 时 spawn 折确定失败）——与 MaxJournalLines 同一
// 通道上限纪律。域消费面（cmd/nasd wiring）scope=nas 当前合并 2 个自持
// unit、scope=managed 恒 1 个；8 留余量，不是第二个读策略点。
const MaxJournalUnits = 8

// journalFamilyTimeout 是本族声明的子进程预算：--lines 有界的 journalctl
// 是毫秒级读取；30s 对冷 page cache 已宽裕。
const journalFamilyTimeout = 30 * time.Second

// journalTimeLayout 是 payload 时间轴的唯一形状：定形 UTC 微秒。
// 领域侧把 canonical jsonx UTC（纳秒）截到微秒后渲染成本形（journal
// 本身微秒精度，实测 --until 接受）。导出：领域渲染与 helper 门消费
// 同一拼写，单一定义源在本包。
const journalTimeLayout = "2006-01-02T15:04:05.000000-07:00"

// JournalTimeLayout 是 payload 时间轴的导出拼写（journalTimeLayout 的
// 别名陈述；领域侧渲染 since/until 用它，不许另写一份布局字符串）。
const JournalTimeLayout = journalTimeLayout

// journalTimeShape 是 journalTimeLayout 的词形门：先 regex 后语义解析，
// 两者都对才放行（regex 拒绝「解析器恰好宽容」的形状漂移）。
var journalTimeShape = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{6}\+00:00$`)

// journalPriorities 是 journalctl 的封闭优先级词表（journalctl(1)）。
// 单值 = 上限语义：err → err 及更严重（实测钉死）。
var journalPriorities = map[string]bool{
	"emerg":   true,
	"alert":   true,
	"crit":    true,
	"err":     true,
	"warning": true,
	"notice":  true,
	"info":    true,
	"debug":   true,
}

// ValidateJournalPriority 钉优先级词表（领域侧复用同一规则，单一定义源
// 在本包）。
func ValidateJournalPriority(p string) error {
	if !journalPriorities[p] {
		return gateRefuse(ReasonJournalPriorityInvalid,
			"priority %q is not in the journal priority vocabulary (emerg..debug)", p)
	}
	return nil
}

// JournalPriorityVocabulary 返回排序后的合法优先级词表（机器可查陈述）。
func JournalPriorityVocabulary() []string {
	out := make([]string, 0, len(journalPriorities))
	for p := range journalPriorities {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// JournalPayload 是 journal.read 的 typed payload：一或多个 service
// unit 的 journal 尾部合并读取（journalctl 多 --unit 旗标把各 unit 的
// 记录按时间轴交错合并——「NAS 自身」= nasd+helper 两 unit 一条流）。
// Lines 必填（1..MaxJournalLines）；Since/Until 可选（定形 UTC 微秒，
// 实测 --until 含边界——领域侧游标推进时自减 1µs 保证页间不重不漏）；
// Priority 可选（上限语义）。
type JournalPayload struct {
	Units    []string `json:"units"`
	Lines    int      `json:"lines"`
	Since    string   `json:"since,omitempty"`
	Until    string   `json:"until,omitempty"`
	Priority string   `json:"priority,omitempty"`
}

// JournalTools 携带本族的工具绝对路径（参数化常量，部署可覆盖）。
type JournalTools struct {
	JournalctlTool string
}

// JournalEntry 是一条 journal 事实的投影：TS 是 epoch 微秒十进制字符串
// （wire-stable 原文，不在此折算时区/格式——呈现格式归领域）；Message
// 是 MESSAGE 字段（字符串原样；非 UTF-8 字节数组折成 "base64:"+编码，
// 显式声明编码，绝不猜字面）。
type JournalEntry struct {
	TS      string `json:"ts"`
	Message string `json:"message"`
}

// JournalReadResult 是 journal.read 的结果：Entries 按最新在前的渲染序
// （journalctl 输出是时间正序，Parse 翻转）；Partial 声明 stdout 捕获
// 预算截断（页不完整——诚实降级，不化妆成完整页）。
type JournalReadResult struct {
	Entries []JournalEntry `json:"entries"`
	Partial bool           `json:"partial"`
}

// JournalReadArgs 渲染 `journalctl` 参数（不含 argv[0]）。导出：测试与
// 领域侧钉测消费同一拼写来源。旗标定序：unit 过滤（每 unit 一面旗标，
// journalctl 按时间轴交错合并）、优先级、时间窗、行数、输出形状。
func JournalReadArgs(p JournalPayload) []string {
	args := make([]string, 0, len(p.Units)+5)
	for _, u := range p.Units {
		args = append(args, "--unit="+u)
	}
	if p.Priority != "" {
		args = append(args, "--priority="+p.Priority)
	}
	if p.Since != "" {
		args = append(args, "--since="+p.Since)
	}
	if p.Until != "" {
		args = append(args, "--until="+p.Until)
	}
	args = append(args,
		"--lines="+strconv.Itoa(p.Lines),
		"--output=json",
	)
	return args
}

// validateJournalTime 钉定形 UTC 时间（regex 词形 + time.Parse 语义，
// 月 13 日 32 在第二道门拒绝）。
func validateJournalTime(s, field string) error {
	if !journalTimeShape.MatchString(s) {
		return gateRefuse(ReasonJournalTimeInvalid,
			"%s %q must be the fixed shape YYYY-MM-DDTHH:MM:SS.ffffff+00:00 (UTC)", field, s)
	}
	if _, err := time.Parse(journalTimeLayout, s); err != nil {
		return gateRefuse(ReasonJournalTimeInvalid,
			"%s %q is not a real UTC timestamp: %v", field, s, err)
	}
	return nil
}

// ParseJournalRead 把 journalctl 的 json 行 stdout 渲染成结果。截断前缀
// （StdoutTruncatedMark）声明 partial 并丢弃头部被切断的首行；其余每行
// 必须是承诺形状的 JSON 记录——解不出即返回错误（typed 读失败，不化妆
// 不跳过）。输出按 journalctl 的时间正序进、最新在前的渲染序出。
func ParseJournalRead(stdout string) (any, error) {
	partial := false
	body := stdout
	if strings.HasPrefix(body, StdoutTruncatedMark) {
		partial = true
		body = strings.TrimPrefix(body, StdoutTruncatedMark)
		// 头部被预算切掉：首行是被截断的残行，丢弃（partial 已声明
		// 页不完整；边界行丢失不化妆成完整数据）。
		if idx := strings.IndexByte(body, '\n'); idx >= 0 {
			body = body[idx+1:]
		} else {
			body = ""
		}
	}
	body = strings.TrimSuffix(body, "\n")
	var entries []JournalEntry
	if body != "" {
		for _, line := range strings.Split(body, "\n") {
			e, err := parseJournalLine(line)
			if err != nil {
				return nil, err
			}
			entries = append(entries, e)
		}
	}
	// journalctl 输出时间正序（最旧在前）；本族渲染序 = 最新在前。
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	return JournalReadResult{Entries: entries, Partial: partial}, nil
}

// parseJournalLine 解一行 journal json：只投影 __REALTIME_TIMESTAMP 与
// MESSAGE 两个事实字段（journal 记录的其余字段是工具输出的一部分，不
// 是本族的承诺形状——容忍未知字段，两个承诺字段缺席/走样即失败）。
func parseJournalLine(line string) (JournalEntry, error) {
	var raw struct {
		TS      *string         `json:"__REALTIME_TIMESTAMP"`
		Message json.RawMessage `json:"MESSAGE"`
	}
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return JournalEntry{}, fmt.Errorf("journal line is not a JSON object: %w", err)
	}
	if raw.TS == nil {
		return JournalEntry{}, fmt.Errorf("journal line carries no __REALTIME_TIMESTAMP")
	}
	for _, c := range *raw.TS {
		if c < '0' || c > '9' {
			return JournalEntry{}, fmt.Errorf("journal __REALTIME_TIMESTAMP %q is not epoch micros digits", *raw.TS)
		}
	}
	msg, err := decodeJournalMessage(raw.Message)
	if err != nil {
		return JournalEntry{}, err
	}
	return JournalEntry{TS: *raw.TS, Message: msg}, nil
}

// decodeJournalMessage 投影 MESSAGE：JSON 字符串原样；非 UTF-8 时
// journalctl 输出字节数组——折成 "base64:"+编码显式声明（可逆，不猜
// 字面）；缺席渲染空串（缺席纪律：绝不化妆成占位文本）。
func decodeJournalMessage(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s, nil
	}
	var b []byte
	if err := json.Unmarshal(raw, &b); err == nil {
		return "base64:" + base64.StdEncoding.EncodeToString(b), nil
	}
	return "", fmt.Errorf("journal MESSAGE is neither a string nor a byte array")
}

// RegisterJournalFamily 登记 journal.read。工具启动期解析：journalctl
// 缺文件或未点名 → 整族不注册（调用得到 typed unknown-action 拒绝，
// 边界陈述保持诚实——无 systemd journal 的宿主上日志查看能力如实缺席）；
// 相对路径是配置形状错误，boot 拒绝（绝不走 PATH）。返回实际注册的
// 动作名（boot 日志素材）。
func (r *Registry) RegisterJournalFamily(tools JournalTools) ([]string, error) {
	if tools.JournalctlTool == "" {
		return nil, nil // 未点名：整族不注册（边界陈述保持诚实）
	}
	bin, err := resolveTool(tools.JournalctlTool)
	if err != nil {
		return nil, err
	}
	if bin == "" {
		return nil, nil // 缺 journalctl：整族不注册（边界陈述保持诚实）
	}
	register(r, TypedSpec[JournalPayload]{
		Name:    ActionJournalRead,
		Tool:    bin,
		Timeout: journalFamilyTimeout,
		Validate: func(p *JournalPayload) error {
			if len(p.Units) == 0 {
				return gateRefuse(ReasonJournalUnitInvalid,
					"units is empty: at least one service unit is required")
			}
			if len(p.Units) > MaxJournalUnits {
				return gateRefuse(ReasonJournalUnitsOutOfRange,
					"%d units exceed the %d unit bound (each unit renders one --unit= flag)", len(p.Units), MaxJournalUnits)
			}
			for _, u := range p.Units {
				if err := ValidateUnitName(u); err != nil {
					return gateRefuse(ReasonJournalUnitInvalid,
						"unit %q is not a service unit name: %v", u, err)
				}
			}
			if p.Lines < 1 || p.Lines > MaxJournalLines {
				return gateRefuse(ReasonJournalLinesOutOfRange,
					"lines %d is outside 1..%d", p.Lines, MaxJournalLines)
			}
			if p.Since != "" {
				if err := validateJournalTime(p.Since, "since"); err != nil {
					return err
				}
			}
			if p.Until != "" {
				if err := validateJournalTime(p.Until, "until"); err != nil {
					return err
				}
			}
			if p.Priority != "" {
				if err := ValidateJournalPriority(p.Priority); err != nil {
					return err
				}
			}
			return nil
		},
		Plan: func(p *JournalPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    bin,
				Args:    JournalReadArgs(*p),
				Timeout: journalFamilyTimeout,
				Read: &readParse{
					Parse: ParseJournalRead,
				},
			}}, nil
		},
	})
	return []string{ActionJournalRead}, nil
}
