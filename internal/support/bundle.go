package support

// bundle.go — 注册来源制收集器与文档模型(identity-security.md §5
// 第 1、2 条;旧仓 platform/supportbundle/supportbundle.go 的骨架蓝本)。
//
// 注册来源制:只收装配期显式注册的来源(closure/reader),无文件漫游
// ——「包里能有什么」的答案是「注册了才有」(architecture.md §12:
// support bundle 只收登记的诊断来源)。逐来源诚实三态独立列出:
// ok(content)/ failed(masked error)/ withheld(reason);一个来源
// 挂了,包仍有价值。来源 panic 不塌包:按 failed 记录(panic 文本过
// 同一条 mask 线)。
//
// Build 是唯一的合成点:全部错误文本在此过 MaskErrorText(choke 点),
// 最终序列化字节在此过 Lint(结构性兜底)——lint 命中 = 整包拒绝,
// typed INTERNAL,绝不带违规内容出包。
//
// 跨域合并(naslo-uhpp,naslo-milm 裁决 c):split 形态下 Manager 域与
// Core 域分属两进程,出口合并仍在 Manager 的 Build。档位经收集契约跨
// 通道:SourceFunc 携带 level,收集侧(Content.render)把 RedactedField
// 定格为请求档位的展示形态后才上通道——RedactedField 不跨进程,通道上
// 只有最终形态;对端面经 Builder.Collect 复用同一条收集/渲染/三态线,
// 零业务复制。域外条目在 Build 的合并点再过一遍 mask 线(幂等预掩之上
// 的 choke 点保真),域收集失败=整包 typed 拒绝(不降级成单域包伪装
// 完整)。三条近路仍然全禁:固定档位碎片/整包文档字符串嵌入/档位盲
// 合并——它们在来源引入 RedactedField 时 fail-open 或造第二个合成点。

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// 包文档的格式词汇(wire-stable)。
const (
	bundleFormat        = "naslo-support-bundle"
	bundleFormatVersion = 1
)

// 来源条目的诚实三态(closed vocabulary,lint 之外不猜第四态)。
const (
	SourceOK       = "ok"
	SourceFailed   = "failed"
	SourceWithheld = "withheld"
)

// SourceFunc 收集一个诊断来源。level 是本次收集的档位:来源在与收集
// 同进程渲染(RedactedField 定格为 Form(level))时需要它——跨域通道
// 的对端面按请求档收集;本地来源可忽略该参数(渲染仍在 Build)。
// 返回 (content, nil) 记 ok;返回经 Withheld 包裹的错误记 withheld;
// 其余错误记 failed——错误文本由合成点统一 mask,来源自己不做脱敏
// (单一 choke 点)。
type SourceFunc func(ctx context.Context, level Level) (Content, error)

// Content 是一个来源贡献的脱敏内容树。合法值类型:nil、bool、string、
// int、int64、float64、RedactedField、Content(嵌套)、[]any、[]string。
// 其他类型在渲染时 typed 拒绝——绝不 fmt.Sprint 兜底,那会变成原文
// 泄漏通道。
type Content map[string]any

// CollectedEntry 是一个来源收集后的条目:文档来源列表的内存形态,也是
// 跨域通道上一条来源的 wire 形态(JSON 投影,导出字段即契约)。status
// 是 ok/failed/withheld 封闭词表;ok 带 content(已按档渲染——收集侧把
// RedactedField 定格为 Form(level),RedactedField 本体不跨进程);failed
// 带 errText、withheld 带 reason。两条文本在进入文档的合成点过 mask 线;
// 跨域通道的对端面出线前已过同一条幂等线(diagnose 预掩同款),合并点
// 再过一遍保 choke。
type CollectedEntry struct {
	Name    string  `json:"name"`
	Status  string  `json:"status"`
	Content Content `json:"content,omitempty"`
	ErrText string  `json:"error,omitempty"`
	Reason  string  `json:"reason,omitempty"`
}

type registeredSource struct {
	name string
	fn   SourceFunc
}

// DomainSource 收集一个跨域来源集(如 Core 域经服务协调通道)。返回的
// 条目逐条并入文档来源列表(条目名加 <domain>/ 前缀,域归属在包里可
// 回查);返回错误 = 整包失败——跨域是包完整性的组成部分,缺席必须
// 诚实拒绝,绝不静默降级成单域包伪装完整(SERVER_BUSY 族由通道客户端
// 产出,逐字透传)。
type DomainSource func(ctx context.Context, level Level) ([]CollectedEntry, error)

type registeredDomain struct {
	name string
	fn   DomainSource
}

// Builder 收集注册来源并合成支持包文档。
type Builder struct {
	mu      sync.Mutex
	sources []registeredSource
	domains []registeredDomain
	now     func() time.Time
}

// NewBuilder 建一个空收集器。来源在装配期注册(cmd/nasd),不注册
// 就是空包——注册来源制的诚实起点。
func NewBuilder() *Builder {
	return &Builder{now: time.Now}
}

// Register 登记一个来源。空名、重名、nil 函数都是装配 bug:panic 在
// 第一次测试运行炸掉,不静默漂移(errs.Declare 同规)。
func (b *Builder) Register(name string, fn SourceFunc) {
	if name == "" {
		panic("support: source name must not be empty")
	}
	if fn == nil {
		panic("support: source " + name + " registered with nil function")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range b.sources {
		if s.name == name {
			panic("support: duplicate source registration: " + name)
		}
	}
	b.sources = append(b.sources, registeredSource{name: name, fn: fn})
}

// RegisterDomain 登记一个跨域来源集。空名、重名、nil 函数都是装配 bug:
// panic 在第一次测试运行炸掉,不静默漂移(Register 同规)。
func (b *Builder) RegisterDomain(name string, fn DomainSource) {
	if name == "" {
		panic("support: domain name must not be empty")
	}
	if fn == nil {
		panic("support: domain " + name + " registered with nil function")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, d := range b.domains {
		if d.name == name {
			panic("support: duplicate domain registration: " + name)
		}
	}
	b.domains = append(b.domains, registeredDomain{name: name, fn: fn})
}

// Collect 收集全部本域注册来源,返回条目列表。收集语义与 Build 完全同
// 一条线:panic→failed、withheld/failed 三态、错误文本过 mask 线、
// content 已按档渲染(RedactedField 在此定格,不跨进程)。跨域通道的
// 对端面用它按请求档收集本域来源(零业务复制);Build 用它收本域后再
// 并域外条目。
func (b *Builder) Collect(ctx context.Context, level Level) ([]CollectedEntry, error) {
	if !level.Valid() {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("support: level must be %q or %q", LevelBasic, LevelAdmin),
			"field", "level")
	}
	b.mu.Lock()
	sources := append([]registeredSource(nil), b.sources...)
	b.mu.Unlock()
	entries := make([]CollectedEntry, 0, len(sources))
	for _, s := range sources {
		entries = append(entries, b.collectOne(ctx, level, s))
	}
	return entries, nil
}

// Build 收集全部注册来源(本域 + 注册的跨域来源集)并返回**最终序列化
// 字节**:已按 level 渲染 RedactedField、经 canonical JSON 定形、通过
// lint 整包门。域收集失败是 typed 拒绝(调用方透传);lint 拒绝是
// typed INTERNAL(违规内容不进消息)。
func (b *Builder) Build(ctx context.Context, level Level) ([]byte, error) {
	entries, err := b.Collect(ctx, level)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	domains := append([]registeredDomain(nil), b.domains...)
	b.mu.Unlock()
	for _, d := range domains {
		incoming, err := d.fn(ctx, level)
		if err != nil {
			// 域收集失败 = 包不完整:typed 诚实拒绝整包,绝不降级成
			// 单域包伪装完整(三态纪律;错误由通道客户端产出,逐字
			// 透传到调用方)。
			return nil, err
		}
		merged, err := mergeDomainEntries(d.name, incoming)
		if err != nil {
			return nil, err
		}
		entries = append(entries, merged...)
	}

	doc := map[string]any{
		"format":        bundleFormat,
		"formatVersion": bundleFormatVersion,
		"generatedAt":   jsonx.FormatTime(b.now()),
		"level":         string(level),
		"sources":       renderEntries(entries, level),
	}
	data, err := jsonx.CanonicalJSON(doc)
	if err != nil {
		return nil, errs.E(errs.CodeInternal, fmt.Sprintf("support: encode bundle: %v", err))
	}
	if err := Lint(data); err != nil {
		// 结构性兜底开火:整包拒绝。LintError 的消息只含路径与规则名,
		// 可以安全携带;违规值本身绝不入包、不入消息。
		return nil, errs.E(errs.CodeInternal, err.Error())
	}
	return data, nil
}

// mergeDomainEntries 把一个跨域来源集的条目并入文档条目列表:条目名加
// 域前缀(<domain>/<name>);状态按封闭词表逐条收口——词表外诚实落
// failed(固定短语,与 renderEntries 同词,不猜第四态),每个状态只
// 携带自己的字段;failed/withheld 文本在本合成点过 mask 线(域外文本
// 进文档的唯一通道仍经过 choke 点)。空名条目是两侧同源契约的形状破坏
// (只能由代码漂移触发,不由数据触发):typed INTERNAL 拒绝整包,
// 与 grant store 拒载同款 fail-closed。
func mergeDomainEntries(domain string, incoming []CollectedEntry) ([]CollectedEntry, error) {
	out := make([]CollectedEntry, 0, len(incoming))
	for _, e := range incoming {
		if e.Name == "" {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("support: domain source %q produced an entry without a name", domain))
		}
		name := domain + "/" + e.Name
		switch e.Status {
		case SourceOK:
			content := e.Content
			if content == nil {
				content = Content{}
			}
			out = append(out, CollectedEntry{Name: name, Status: SourceOK, Content: content})
		case SourceFailed:
			out = append(out, CollectedEntry{Name: name, Status: SourceFailed,
				ErrText: MaskErrorText(e.ErrText)})
		case SourceWithheld:
			out = append(out, CollectedEntry{Name: name, Status: SourceWithheld,
				Reason: MaskErrorText(e.Reason)})
		default:
			out = append(out, CollectedEntry{Name: name, Status: SourceFailed,
				ErrText: "internal: source status outside the vocabulary"})
		}
	}
	return out, nil
}

// collectOne 收集单个来源并落诚实三态。panic 与错误文本都在这里过
// mask——这是合成点把「来源产生的字符串」收进条目的唯一位置。
func (b *Builder) collectOne(ctx context.Context, level Level, s registeredSource) (entry CollectedEntry) {
	entry.Name = s.name
	defer func() {
		if r := recover(); r != nil {
			// panic 文本也是离开系统的字符串:同一条 mask 线。
			entry = CollectedEntry{Name: s.name, Status: SourceFailed,
				ErrText: MaskErrorText(fmt.Sprint(r))}
		}
	}()
	content, err := s.fn(ctx, level)
	switch {
	case err == nil:
		if content == nil {
			content = Content{}
		}
		rendered, rerr := content.render(level)
		if rerr != nil {
			// 内容形状被改破(非法值类型):该来源诚实落 failed,理由
			// 用固定短语(不携带值内容——那会变成泄漏通道)。渲染在
			// 收集点定格:条目里从此只有纯值(RedactedField 不出收集
			// 线),renderEntries 对条目的再渲染是恒等。
			entry.Status = SourceFailed
			entry.ErrText = "internal: source content is not renderable"
			break
		}
		entry.Status = SourceOK
		entry.Content = rendered
	case IsWithheld(err):
		entry.Status = SourceWithheld
		entry.Reason = MaskErrorText(WithheldReason(err))
	default:
		entry.Status = SourceFailed
		entry.ErrText = MaskErrorText(err.Error())
	}
	return entry
}

// renderEntries 把来源条目按档位展开为纯 JSON 值树:ok 带 content,
// failed 带 error,withheld 带 reason——三态字段互不混穿,RedactedField
// 在此定格为 Form(level)(本地来源;域外条目已在收集侧定格,渲染对
// 纯值是恒等)。顺序 = 注册序,域条目随后(数组保序)。
func renderEntries(entries []CollectedEntry, level Level) []any {
	out := make([]any, 0, len(entries))
	for _, e := range entries {
		m := map[string]any{"name": e.Name, "status": e.Status}
		switch e.Status {
		case SourceOK:
			rendered, err := e.Content.render(level)
			if err != nil {
				// 内容形状被改破(非法值类型):该来源诚实落 failed,
				// 理由用固定短语(不携带值内容——那会变成泄漏通道);
				// 其余来源不受影响,lint 仍扫最终字节。
				m["status"] = SourceFailed
				m["error"] = "internal: source content is not renderable"
				break
			}
			m["content"] = rendered
		case SourceFailed:
			m["error"] = e.ErrText
		case SourceWithheld:
			m["reason"] = e.Reason
		default:
			// 三态在 collectOne/mergeDomainEntries 封闭产出;走到这里
			// 说明状态机被改破,该来源诚实落 failed(不猜第四态)。
			m["status"] = SourceFailed
			m["error"] = "internal: source status outside the vocabulary"
		}
		out = append(out, m)
	}
	return out
}

// Content.render 把内容树按档位展开为纯 JSON 值树(RedactedField 变
// Form(level) 字符串;非合法值类型 typed 拒绝)。
func (c Content) render(level Level) (map[string]any, error) {
	out := make(map[string]any, len(c))
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v, err := renderValue(level, c[k])
		if err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, nil
}

func renderValue(level Level, v any) (any, error) {
	switch t := v.(type) {
	case nil:
		return nil, nil
	case bool, int, int64, float64:
		return v, nil
	case string:
		return t, nil
	case RedactedField:
		return t.Form(level), nil
	case Content:
		return t.render(level)
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out, nil
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			rv, err := renderValue(level, e)
			if err != nil {
				return nil, err
			}
			out[i] = rv
		}
		return out, nil
	default:
		// 绝不 fmt.Sprint 兜底:未知类型的字符串化就是原文泄漏通道。
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("support: content value of type %T is not renderable; use a legal Content value type", v))
	}
}

// Withheld 声明一个来源「有理由不贡献」:能力缺席、按组合关闭、调用
// 方未授权该事实等(工程纪律 7:诚实降级,拒绝 fail-open——不贡献也
// 要说出不贡献的理由)。reason 是来源作者写下的短语,同样过 mask 线。
func Withheld(reason string) error { return &withheldError{reason: reason} }

type withheldError struct{ reason string }

func (e *withheldError) Error() string { return "support: source withheld: " + e.reason }

// IsWithheld 报告 err 是否为 withheld 声明(沿 wrap 链)。
func IsWithheld(err error) bool {
	for err != nil {
		if _, ok := err.(*withheldError); ok {
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// WithheldReason 提取 withheld 理由;非 withheld 错误返回空串。
func WithheldReason(err error) string {
	for err != nil {
		if w, ok := err.(*withheldError); ok {
			return w.reason
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return ""
		}
		err = u.Unwrap()
	}
	return ""
}
