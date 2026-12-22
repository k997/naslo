package notify

// 通知规则(订阅/过滤)与逐条校验清单。校验是纯函数,一次收集全部
// 违规理由;拒绝是 typed SCHEMA_INVALID,不静默丢弃(验收:规则校验
// 清单逐条)。

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Selector 选择规则订阅哪些通知。每个非空轴都必须命中;空轴 = 通配,
// 但规则至少携带一个条件(订阅全量 firehose 不是合法意图,沿用旧仓
// telemetry 的裁决)。
type Selector struct {
	// Severities 限定的严重级别集合(词汇表内,不重复)。
	Severities []string
	// Kinds 限定的通知类别集合(ALERT/RECOVERY)。
	Kinds []string
	// SubjectPrefix 是对象引用前缀(如 "st-" 只看存储空间相关)。
	SubjectPrefix string
}

// Rule 是一条订阅规则。Channel 是渠道名(Notifier 注册表的键),
// Recipient 是站内接收方(产品主体 UID)。规则持久在 notify_rules 表
// (v022,rules_store.go):channel 绑定与过滤条件是产品配置事实,跨
// 重启存活。
type Rule struct {
	// UID 由 AddRule 铸造(ids.NewUID("nr-"),25 字符 GLOB 形状);
	// 提交注册时必须为空。
	UID       string
	Name      string
	Recipient string
	Selector  Selector
	Channel   string
	// CreatedAt/UpdatedAt 由 AddRule 落库时铸造(注入时钟);提交注册
	// 时忽略——调用方携带的值不进库。
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Matches 判定一条消息是否命中规则:每个非空轴都必须命中(纯函数)。
func (r Rule) Matches(msg Message) bool {
	if len(r.Selector.Severities) > 0 && !containsString(r.Selector.Severities, string(msg.Severity)) {
		return false
	}
	if len(r.Selector.Kinds) > 0 && !containsString(r.Selector.Kinds, string(msg.Kind)) {
		return false
	}
	if r.Selector.SubjectPrefix != "" && !strings.HasPrefix(msg.SubjectRef, r.Selector.SubjectPrefix) {
		return false
	}
	return true
}

// ValidateRule 是规则的逐条校验清单(纯函数,返回全部违规理由,
// 空切片 = 合法):
//
//   - name:必填、≤128 字节、单行;
//   - recipient:必填、≤128 字节、单行(站内接收方身份);
//   - channel:本地连接引用——非空、≤256、字符集 [A-Za-z0-9._:/-]、
//     不含 "//" 权威形式、带 scheme 的 URL 形状一律拒绝(渠道端点由
//     组装层配置,订阅面从不直连任意远端);
//   - selector:至少一个条件;severities/kinds 必须在词汇表内且不重复;
//     subjectPrefix 非空时 ≤128、单行;
//   - uid:必须由 AddRule 铸造,提交体不得自带;
//   - createdAt/updatedAt:服务端铸造,提交体忽略。
func ValidateRule(r Rule) []string {
	var problems []string
	if strings.TrimSpace(r.Name) == "" {
		problems = append(problems, "name is required")
	}
	if len(r.Name) > 128 {
		problems = append(problems, fmt.Sprintf("name is %d bytes, max 128", len(r.Name)))
	}
	if containsControl(r.Name, false) {
		problems = append(problems, "name contains control characters: rule names are single-line")
	}
	if strings.TrimSpace(r.Recipient) == "" {
		problems = append(problems, "recipient is required")
	}
	if len(r.Recipient) > 128 {
		problems = append(problems, fmt.Sprintf("recipient is %d bytes, max 128", len(r.Recipient)))
	}
	if containsControl(r.Recipient, false) {
		problems = append(problems, "recipient contains control characters")
	}
	if !validChannelRef(r.Channel) {
		problems = append(problems, fmt.Sprintf(
			"channel %q is not a local connection reference: 1..256 bytes of [A-Za-z0-9._:/-], no scheme, no \"//\" authority form", r.Channel))
	}
	if len(r.Selector.Severities) == 0 && len(r.Selector.Kinds) == 0 && r.Selector.SubjectPrefix == "" {
		problems = append(problems, "selector must carry at least one criterion (severities, kinds or subjectPrefix): subscribing to the entire firehose is not a valid intent")
	}
	seen := make(map[string]bool, len(r.Selector.Severities)+len(r.Selector.Kinds))
	for _, sv := range r.Selector.Severities {
		if !severityVocabulary[Severity(sv)] {
			problems = append(problems, fmt.Sprintf("severity %q is not in the vocabulary {INFO,WARNING,ERROR,CRITICAL}", sv))
		}
		if seen["sev:"+sv] {
			problems = append(problems, fmt.Sprintf("duplicate severity %q", sv))
		}
		seen["sev:"+sv] = true
	}
	for _, k := range r.Selector.Kinds {
		if !kindVocabulary[Kind(k)] {
			problems = append(problems, fmt.Sprintf("kind %q is not in the vocabulary {ALERT,RECOVERY}", k))
		}
		if seen["kind:"+k] {
			problems = append(problems, fmt.Sprintf("duplicate kind %q", k))
		}
		seen["kind:"+k] = true
	}
	if r.Selector.SubjectPrefix != "" {
		if len(r.Selector.SubjectPrefix) > 128 {
			problems = append(problems, fmt.Sprintf("subjectPrefix is %d bytes, max 128", len(r.Selector.SubjectPrefix)))
		}
		if containsControl(r.Selector.SubjectPrefix, false) {
			problems = append(problems, "subjectPrefix contains control characters")
		}
	}
	if r.UID != "" {
		problems = append(problems, "uid is minted by AddRule: a rule submitted for registration carries no uid")
	}
	return problems
}

// ValidateMessage 是发布面的逐条校验清单(纯函数)。幂等键必填是
// at-least-once 的地基:没有键的"同一事实"无法在重放时识别,发布方
// 必须自带键(缺失用 CodeIdempotencyKeyRequired 单独立项)。
func ValidateMessage(idempotencyKey string, msg Message) []string {
	var problems []string
	if strings.TrimSpace(idempotencyKey) == "" {
		return []string{"idempotency key is required: publishers must supply a stable key for the fact they publish"}
	}
	if len(idempotencyKey) > 256 {
		problems = append(problems, fmt.Sprintf("idempotency key is %d bytes, max 256", len(idempotencyKey)))
	}
	if containsControl(idempotencyKey, false) {
		problems = append(problems, "idempotency key contains control characters")
	}
	if strings.TrimSpace(msg.Title) == "" {
		problems = append(problems, "title is required")
	}
	if len(msg.Title) > 200 {
		problems = append(problems, fmt.Sprintf("title is %d bytes, max 200", len(msg.Title)))
	}
	if containsControl(msg.Title, false) {
		problems = append(problems, "title must be single-line (no control characters)")
	}
	if len(msg.Body) > 4096 {
		problems = append(problems, fmt.Sprintf("body is %d bytes, max 4096", len(msg.Body)))
	}
	if containsControl(msg.Body, true) {
		problems = append(problems, "body contains illegal control characters (newlines are allowed)")
	}
	if !severityVocabulary[msg.Severity] {
		problems = append(problems, fmt.Sprintf("severity %q is not in the vocabulary {INFO,WARNING,ERROR,CRITICAL}", msg.Severity))
	}
	if !kindVocabulary[msg.Kind] {
		problems = append(problems, fmt.Sprintf("kind %q is not in the vocabulary {ALERT,RECOVERY}", msg.Kind))
	}
	if len(msg.SubjectRef) > 256 {
		problems = append(problems, fmt.Sprintf("subjectRef is %d bytes, max 256", len(msg.SubjectRef)))
	}
	if containsControl(msg.SubjectRef, false) {
		problems = append(problems, "subjectRef contains control characters")
	}
	if len(msg.IncidentKey) > 256 {
		problems = append(problems, fmt.Sprintf("incidentKey is %d bytes, max 256", len(msg.IncidentKey)))
	}
	if containsControl(msg.IncidentKey, false) {
		problems = append(problems, "incidentKey contains control characters")
	}
	return problems
}

// validChannelRef accepts only opaque local connection references. Any
// value that parses as a URL with a scheme (http://, file://, whatever://)
// or carries a "//" authority form is refused: 订阅记录只存引用,真实
// 端点由组装层在渠道注册表里配置(旧仓 telemetry 的 channelRef 裁决)。
func validChannelRef(ref string) bool {
	if ref == "" || len(ref) > 256 {
		return false
	}
	if strings.Contains(ref, "//") {
		return false
	}
	if u, err := url.Parse(ref); err == nil && u.Scheme != "" {
		return false
	}
	for _, r := range ref {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == '_' || r == ':' || r == '/':
		default:
			return false
		}
	}
	return true
}

// containsControl reports whether s carries a control character
// (C0 除换行当 allowNewline,加 DEL)。单行字段拒一切控制字符:
// 通知是 UI/推送文本,不得走私换行与转义(lessons/failures.md F-04 同族)。
func containsControl(s string, allowNewline bool) bool {
	for _, r := range s {
		if r == '\n' && allowNewline {
			continue
		}
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
