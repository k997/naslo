package support

// lint.go — 支持包序列化文档的 lint 结构性兜底(identity-security.md
// §5 第 3 条;NX-0508③:masking 一次重构就可能丢,lint 拒绝绕不过)。
//
// 立场:lint 是 denylist 机器,命中即整包不出——它扫的是**将要离开
// 系统的那串字节**(Build/Export 的最终序列化产物),不是内存结构,
// 所以任何绕过 choke 点的通道都会在字节上现形。三条规则:
//
//  1. 字段名 denylist(任意深度、大小写不敏感、忽略 -/_ 分隔):
//     password/secret/token/credential/privatekey/recoverykey/cookie/
//     authorization/apikey/accesskey——带这种名字的字段出现在脱敏文档
//     里,本身就是脱敏线被绕过的事实(拒绝的是键的存在,不是值)。
//  2. 值内 PEM 私钥标记:任何字符串值携带 "PRIVATE KEY-----" 即拒。
//  3. error 字段值仍带 raw 路径/IP 形态即拒(与 mask 共用同一组编译
//     正则;raw 形态检查只对 error 字段做——内容字符串里合法地存在
//     "Asia/Shanghai" 这类含斜杠值,全值扫描会错杀)。
//
// 违规消息只带规则名与 JSON 路径,绝不带命中值本身——lint 的报错
// 通道也是字符串离开系统的通道。空字符串放过(拒绝内容,不拒绝形状)。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// lintMaxDepth 是 lint 遍历的嵌套预算:Build 的产物深度有界,超深即
// 视为不可信任的输入形状。
const lintMaxDepth = 64

// lintMaxViolations 封顶单次 lint 报告条数:违规清单本身也不该变成
// 无界输出(报告截断在容量处,拒绝决定不受影响)。
const lintMaxViolations = 32

// lintFieldDenylist 是被禁字段名的词干表(匹配前把键名归一化:小写 +
// 仅字母数字,故 private_key、userPassword、api-token 都会命中词干)。
var lintFieldDenylist = []string{
	"password",
	"secret",
	"token",
	"credential",
	"privatekey",
	"recoverykey",
	"cookie",
	"authorization",
	"apikey",
	"accesskey",
}

// LintError 是 lint 的拒绝类型:Violations 只含「JSON 路径 — 规则名」,
// 不含命中值。
type LintError struct {
	Violations []string
}

func (e *LintError) Error() string {
	return fmt.Sprintf("support: lint refused the document: %d violation(s): %s",
		len(e.Violations), strings.Join(e.Violations, "; "))
}

// Lint 扫描一份序列化的支持包文档。返回 nil 表示文档可以离开系统;
// 非 nil(恒为 *LintError 或不可解析拒绝)表示整包拒绝。
func Lint(raw []byte) error {
	l := &linter{}
	if err := l.walk(raw); err != nil {
		return err
	}
	if len(l.violations) > 0 {
		return &LintError{Violations: l.violations}
	}
	return nil
}

// lintFrame 是容器栈的一帧:对象帧在键与值之间交替;数组帧只递增下标。
type lintFrame struct {
	isObject     bool
	expectingKey bool // 对象帧:下一个 string token 是键
	key          string
	index        int // 数组帧:下一个元素下标
}

type linter struct {
	violations []string
	path       []string // 当前值位置的 JSON 路径段
}

// walk 用 token 流扫整份文档。键在键位上做 denylist 检查;每个值在
// 「父路径+自身段」构成的 JSON 路径上做值规则检查(PEM、error 字段
// raw 形态)。
func (l *linter) walk(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	frames := []lintFrame{{}} // 根帧:无路径段
	complete := false         // 根容器(或根标量)是否闭合
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			// Token() 在截断的容器内也回答裸 EOF:只有根值已闭合才算
			// 完整文档,否则按不可解析拒绝(半份文档绝不放行)。
			if !complete {
				return fmt.Errorf("support: lint: document is truncated")
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("support: lint: document is not parsable: %w", err)
		}
		top := &frames[len(frames)-1]
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{', '[':
				isObj := t == '{'
				if len(frames) > 1 {
					l.pushSegment(top)
				}
				if len(l.path) >= lintMaxDepth {
					return fmt.Errorf("support: lint: document nesting exceeds %d", lintMaxDepth)
				}
				frames = append(frames, lintFrame{isObject: isObj, expectingKey: isObj})
			case '}', ']':
				if len(frames) <= 1 {
					return fmt.Errorf("support: lint: document is not parsable: unbalanced %v", t)
				}
				frames = frames[:len(frames)-1]
				if len(frames) > 1 {
					l.path = l.path[:len(l.path)-1]
					l.advance(&frames[len(frames)-1])
				} else {
					complete = true
				}
			}
		case string:
			if top.isObject && top.expectingKey {
				// 键位:denylist 检查(路径即父路径+键名)。
				l.pushSegment(top)
				if rule := denylistedKey(t); rule != "" {
					l.addViolation(rule)
				}
				l.path = l.path[:len(l.path)-1]
				top.key = t
				top.expectingKey = false
				continue
			}
			// 字符串值。
			l.pushSegment(top)
			if strings.Contains(t, "PRIVATE KEY-----") {
				l.addViolation("pem-private-key")
			}
			if normKey(top.key) == "error" && t != "" {
				if rule := rawErrorFact(t); rule != "" {
					l.addViolation("raw-" + rule + "-in-error")
				}
			}
			l.path = l.path[:len(l.path)-1]
			l.advance(top)
		default:
			// 数字/布尔/null 值:占路径,不携带可泄漏文本。
			l.pushSegment(top)
			l.path = l.path[:len(l.path)-1]
			l.advance(top)
			// 根级标量文档:一个值即完整。
			if len(frames) == 1 {
				complete = true
			}
		}
	}
}

// pushSegment 为帧 f 中即将读取的值追加其路径段(对象帧用当前键,
// 数组帧用下标)。
func (l *linter) pushSegment(f *lintFrame) {
	if f.isObject {
		l.path = append(l.path, f.key)
		return
	}
	l.path = append(l.path, "["+strconv.Itoa(f.index)+"]")
}

// advance 在帧 f 的一个值结束后推进帧状态。
func (l *linter) advance(f *lintFrame) {
	if f.isObject {
		f.expectingKey = true
		return
	}
	f.index++
}

func (l *linter) addViolation(rule string) {
	if len(l.violations) >= lintMaxViolations {
		return // 报告截断在容量处;拒绝决定不受影响
	}
	l.violations = append(l.violations, strings.Join(l.path, ".")+" — "+rule)
}

// normKey 归一化键名:小写、仅保留字母数字——denylist 词干按此形态
// 匹配,private_key / userPassword / api-token 一律现形。
func normKey(key string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(key) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func denylistedKey(key string) string {
	n := normKey(key)
	for _, stem := range lintFieldDenylist {
		if strings.Contains(n, stem) {
			return "denylisted-field:" + stem
		}
	}
	return ""
}
