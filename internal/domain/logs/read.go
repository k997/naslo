package logs

// read.go — journal 在线查看读面（naslo-uty.11）。纯查询：无缓存、无
// 游标状态、零写路径。分页沿时间轴向过去推进（until 边界含端自减 1µs
// 变独占），词汇/形状违规在查询下发前 typed 拒绝；helper 的 wire 决策
// （词形门/unknown-action/UNCERTAIN）逐字透传——journal 族未注册 =
// 本宿主没有日志查看能力，诚实缺席，不折成功不折空页。

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
)

// 分页默认与上限（uty.7 audit 读面同款数值；有界化纪律：无上限的日志
// 读是 invented policy。数值有意与 audit.List 一致——两个读面一个页预算
// 心智；单点仍在各自包，钉测对齐）。
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// Scope 词表（§B4 分层；doc.go 口径注释）。
const (
	// ScopeNAS 是 NAS 自身：部署自持 unit（nasd.service 等）的合并流。
	ScopeNAS = "nas"
	// ScopeManaged 是已纳管服务：在册托管 unit，逐次对端口核会员。
	ScopeManaged = "managed"
)

// Caller 是 helper journal.read 通道的消费方窄接口（*helper.Client 满足；
// 装配注入，测试注入替身——network.ActionCaller/storage 同型）。
type Caller interface {
	Call(ctx context.Context, action string, payload any) (json.RawMessage, error)
}

// ManagedUnits 是已纳管服务 unit 集的端口（生产装配由
// providers/native.ListRecords 投影；nil = 本部署没有托管日志查看能力，
// scope=managed typed DEPENDENCY_BLOCKED——诚实缺席）。逐次调用不缓存：
// 登记面变化即时生效，读面不持有第二份真相。
type ManagedUnits func(ctx context.Context) ([]string, error)

// ReaderDeps 是读面的装配注入面。
type ReaderDeps struct {
	// Caller 是 helper journal.read 通道（必填；缺通道的读面会凭空调
	// 装出假空页——fail-open，构造即拒绝）。
	Caller Caller
	// Units 是 scope=nas 的部署自持 unit 集（必填非空，如
	// nasd.service+nas-helper.service；空集 = 「NAS 自身」无从谈起，
	// 构造拒绝）。
	Units []string
	// Managed 是已纳管 unit 端口（可 nil：托管范围诚实缺席）。
	Managed ManagedUnits
}

// Reader 是 journal 读面。零值不可用；经 NewReader 铸造。
type Reader struct {
	caller  Caller
	units   []string
	managed ManagedUnits
}

// NewReader 铸读面；缺端口的装配是部署事故，构造期拒绝。
func NewReader(deps ReaderDeps) (*Reader, error) {
	if deps.Caller == nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "logs: reader requires the helper journal caller", "field", "Caller")
	}
	if len(deps.Units) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"logs: reader requires at least one own-unit (scope nas would otherwise be an empty vocabulary)", "field", "Units")
	}
	seen := make(map[string]bool, len(deps.Units))
	for _, u := range deps.Units {
		if err := helper.ValidateUnitName(u); err != nil {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("logs: own unit %q is not a service unit name: %v", u, err), "field", "Units")
		}
		if seen[u] {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("logs: own unit %q is listed twice", u), "field", "Units")
		}
		seen[u] = true
	}
	return &Reader{caller: deps.Caller, units: append([]string(nil), deps.Units...), managed: deps.Managed}, nil
}

// Query 是一次日志列表请求。Scope 必填（封闭词表）；Unit 是 unit 过滤
// （scope=nas 可选——缺省合并全部自持 unit；scope=managed 必填且必须
// 在册）；Level 可选（journal 优先级词表，上限语义：err → err 及更
// 严重）；From/Until 是定宽 canonical UTC 时间窗（from 含、until 为
// 游标独占边界）；Limit 0 = DefaultLimit，负值或 > MaxLimit typed 拒绝。
type Query struct {
	Scope string
	Unit  string
	Level string
	From  string
	Until string
	Limit int
}

// Entry 是一条日志事实的读侧投影：At 是定宽 canonical UTC（由 journal
// 的 epoch 微秒折算，微秒分辨率）；Message 是 journal MESSAGE 的投影
// （字符串原样；非 UTF-8 字节带 "base64:" 前缀显式声明——helper 投影
// 纪律，绝不猜字面）。
type Entry struct {
	At      string
	Message string
}

// Page 是一页日志：Entries 最新在前；HasMore=true 表示游标之前（更旧）
// 还有记录，NextUntil 是喂下一拍的游标（末行即页内最旧一行的 At）；
// Partial 声明本页在 helper 的 stdout 捕获预算处被截断（页不完整——
// 此时 HasMore 可能低估：被截掉的最旧行是否还有更旧记录不可证明，
// 诚实声明而不是化妆）。
type Page struct {
	Scope     string
	Unit      string
	Entries   []Entry
	HasMore   bool
	NextUntil string
	Partial   bool
}

// Read 返回一页日志（最新在前）。helper 的拒绝逐字透传（拒绝是决策）；
// helper 结果解不出承诺形状 = 通道契约破坏，typed INTERNAL（坏数据不
// 化妆，audit details_json 同纪律）。
func (r *Reader) Read(ctx context.Context, q Query) (Page, error) {
	units, err := r.resolveUnits(ctx, q)
	if err != nil {
		return Page{}, err
	}
	if q.Level != "" {
		if err := helper.ValidateJournalPriority(q.Level); err != nil {
			return Page{}, err
		}
	}
	limit := q.Limit
	if limit == 0 {
		limit = DefaultLimit
	}
	if limit < 0 || limit > MaxLimit {
		return Page{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("logs: query limit %d out of bounds [1,%d]", limit, MaxLimit),
			"limit", fmt.Sprint(limit))
	}
	// 时间窗：canonical UTC 进（persistence.md §4 定宽布局），helper
	// 定形 UTC 微秒出（journal 分辨率；截断发生在渲染处，两次渲染同
	// 一拼写）。until 是「上一页末行」游标，helper --until 含端，自减
	// 1µs 变独占——页间不重。
	var sinceArg, untilArg string
	if q.From != "" {
		t, err := jsonx.ParseTime(q.From)
		if err != nil {
			return Page{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("logs: from is not a canonical UTC timestamp: %v", err), "from", q.From)
		}
		sinceArg = renderMicro(t)
	}
	if q.Until != "" {
		t, err := jsonx.ParseTime(q.Until)
		if err != nil {
			return Page{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("logs: until is not a canonical UTC timestamp: %v", err), "until", q.Until)
		}
		untilArg = renderMicro(t.Add(-time.Microsecond))
	}

	raw, err := r.caller.Call(ctx, helper.ActionJournalRead, helper.JournalPayload{
		Units:    units,
		Lines:    limit + 1, // 页哨兵：拿到 limit+1 才知道更旧处还有记录
		Since:    sinceArg,
		Until:    untilArg,
		Priority: q.Level,
	})
	if err != nil {
		return Page{}, err // wire 决策逐字透传（family 缺席 = 能力缺席）
	}
	var res helper.JournalReadResult
	if err := jsonx.DecodeStrict(raw, &res); err != nil {
		return Page{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("logs: helper journal result does not match the promised shape: %v", err))
	}

	entries := make([]Entry, 0, len(res.Entries))
	for _, e := range res.Entries {
		micros, err := strconv.ParseInt(e.TS, 10, 64)
		if err != nil {
			return Page{}, errs.E(errs.CodeInternal,
				fmt.Sprintf("logs: journal entry timestamp %q is not epoch micros", e.TS))
		}
		entries = append(entries, Entry{
			At:      jsonx.FormatTime(time.UnixMicro(micros).UTC()),
			Message: e.Message,
		})
	}
	page := Page{Scope: q.Scope, Unit: q.Unit, Entries: entries, Partial: res.Partial}
	if len(entries) > limit {
		page.Entries = entries[:limit]
		page.HasMore = true
		page.NextUntil = entries[limit-1].At
	}
	return page, nil
}

// resolveUnits 裁决查询的 unit 目标集：scope 词表、unit 会员与归属。
// 业务授权在本域——helper 只钉词形，本包决定「哪些 unit 可以读」。
func (r *Reader) resolveUnits(ctx context.Context, q Query) ([]string, error) {
	switch q.Scope {
	case ScopeNAS:
		if q.Unit == "" {
			return r.units, nil
		}
		for _, u := range r.units {
			if u == q.Unit {
				return []string{u}, nil
			}
		}
		return nil, errs.E(errs.CodeNotFound,
			fmt.Sprintf("logs: unit %q is not one of the NAS's own units", q.Unit),
			"unit", q.Unit)
	case ScopeManaged:
		if r.managed == nil {
			return nil, errs.E(errs.CodeDependencyBlocked,
				"logs: managed service logs are not available in this deployment (no managed-unit source wired)",
				"reason", "MANAGED_UNITS_ABSENT")
		}
		if q.Unit == "" {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"logs: managed scope requires an explicit unit (the managed set can only be read one unit at a time)")
		}
		if err := helper.ValidateUnitName(q.Unit); err != nil {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("logs: unit %q is not a service unit name: %v", q.Unit, err), "unit", q.Unit)
		}
		managed, err := r.managed(ctx)
		if err != nil {
			return nil, err // 登记面读失败如实上抛，不折成空集放行
		}
		for _, u := range managed {
			if u == q.Unit {
				return []string{u}, nil
			}
		}
		return nil, errs.E(errs.CodeNotFound,
			fmt.Sprintf("logs: unit %q is not a currently managed service", q.Unit),
			"unit", q.Unit)
	default:
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("logs: scope %q is not in the vocabulary (nas, managed)", q.Scope),
			"scope", q.Scope)
	}
}

// renderMicro 把 canonical UTC 渲染成 helper journal 时间形（定形 UTC
// 微秒；journal 是微秒分辨率，渲染处截断）。
func renderMicro(t time.Time) string {
	return t.UTC().Truncate(time.Microsecond).Format(helper.JournalTimeLayout)
}
