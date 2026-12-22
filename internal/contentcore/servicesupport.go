package contentcore

// servicesupport.go — support 收集协调子树(/api/v1/service/support,
// naslo-uhpp;门在 serviceface.go,组合点在 wiring.go 的服务面一行):
// Core 域诊断来源经服务令牌通道按档供给 Manager 的 support bundle 出口
// 合并(对端 managercore 的 coreclient_support.go + servicesupport.go)。
//
// 档位通道(naslo-milm 裁决 c 的落地形状):level 走 SourceFunc 契约进
// 收集——本面对 GET /entries/{level} 以请求档调用 support.Builder.Collect
// (与 Build 同一条收集/三态/渲染线,零业务复制),条目的 content 在
// 收集侧已按档渲染(RedactedField 定格为 Form(level)),RedactedField
// 本体不跨进程——通道上只有文档可能携带的最终形态;failed/withheld 文
// 本出线前已过 mask 线(Collect 的既定语义),Manager 侧 Build 的合并点
// 再过一遍同一条幂等线,「Build 是唯一合成点」与 RedactedField 脱敏
// choke 点均不变。三条近路(固定档位碎片/整包文档字符串嵌入/档位盲
// 合并)仍全禁。
//
// 授权语义与 identity/storage 子树同款(serviceface.go 文件头):认证在
// 服务令牌门;调用方是持有部署秘密的对端进程,终端用户的管理角色由
// Manager 侧门逐请求核验(bundle 面的 admin 门)后才驱动本通道。
//
// 本域来源(wiring.go 组合点注入):version(contentd 构建事实)+ health
// (Core 自持健康缓存投影)——装配胶水按「过渡复制」纪律从 cmd/nasd(已退役,naslo-mht4)/
// surfaces.go 裁剪到本包(managercore 同款),nasd 已随 naslo-mht4 退役
// 收敛。来源集合随各自域扩展,本面不感知具体来源。

import (
	"context"
	"net/http"
	"runtime"

	"naslo/internal/domain/system"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/observe"
	"naslo/internal/support"
)

// newServiceSupportCoordinationFace 是服务协调命名空间的 support 前缀分
// 派(naslo-uhpp 组合点形态):/api/v1/service/support* 落本域 support 收
// 集面,其余前缀逐字落既有协调面(storage/identity 子树,行为零变化)。
// 挂载与缺席语义同 storage/identity 前缀:两面各自的 mux 按 method+path
// 精确分派,父 mux 只按前缀路由;部署未接线(无共享令牌)时整个命名空
// 间不挂载,typed 404。builder 是本域收集器(生产 = newCoreSupportBuilder
// 于组合点构造;测试注入含 RedactedField 来源的 builder 钉档位通道)。
func newServiceSupportCoordinationFace(builder *support.Builder, next http.Handler) http.Handler {
	supportFace := newServiceSupportFace(builder)
	mux := http.NewServeMux()
	mux.Handle("/api/v1/service/support", supportFace)
	mux.Handle("/api/v1/service/support/", supportFace)
	mux.Handle("/", next)
	return mux
}

// newCoreSupportBuilder 注册 Core 域诊断来源(本域收集器的装配事实)。
// version/health 由组合点注入(contentcore Build 的在场事实)。
func newCoreSupportBuilder(version string, health *observe.Cache[system.HealthSnapshot]) *support.Builder {
	b := support.NewBuilder()
	b.Register("version", supportVersionSource(version))
	b.Register("health", supportHealthSource(health))
	return b
}

// newServiceSupportFace 构造 support 收集子树。builder 是本域收集器
// (注入缝:测试给含 RedactedField 来源的 builder 钉按档渲染;生产 =
// newCoreSupportBuilder)。路由 method+path 精确分派,未注册方法 405。
func newServiceSupportFace(builder *support.Builder) http.Handler {
	h := &serviceSupportFace{builder: builder}
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/service/support/entries/{level}", http.HandlerFunc(h.collectEntries))
	return mux
}

// serviceSupportFace 实现 support 收集协调子树(wire 形态 = support.
// CollectedEntry 的 JSON 投影——收集条目的导出字段即两侧契约)。
type serviceSupportFace struct {
	builder *support.Builder
}

// collectEntries serves GET /api/v1/service/support/entries/{level}:按
// 请求档收集本域来源。档位在冻结词表外 = typed 422(不猜);Collect 的
// typed 拒绝逐字透传。错误/理由文本已按 Collect 语义过 mask 线;条目
// content 已按档定格。
func (h *serviceSupportFace) collectEntries(w http.ResponseWriter, r *http.Request) {
	level := support.Level(r.PathValue("level"))
	if !level.Valid() {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"support: level must be \"basic\" or \"admin\"", "field", "level"))
		return
	}
	entries, err := h.builder.Collect(r.Context(), level)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"level":   string(level),
	})
}

// ---- Core 域来源(装配胶水的过渡复制,cmd/nasd(已退役,naslo-mht4)/surfaces.go 同源)-------

// supportVersionSource 是版本事实来源:二进制版本与 Go 运行时标识(支持
// 包的最小定位事实;全部是展示用字符串)。档位参数忽略:本地来源不按
// 档分支,按档渲染在收集线里发生(naslo-uhpp 的 SourceFunc 契约)。
func supportVersionSource(version string) support.SourceFunc {
	return func(context.Context, support.Level) (support.Content, error) {
		return support.Content{
			"version":   version,
			"goVersion": runtime.Version(),
			"goos":      runtime.GOOS,
			"goarch":    runtime.GOARCH,
		}, nil
	}
}

// supportHealthSource 是健康事实来源:缓存最近一次新鲜快照的缺席词汇
// 原样投影(nil 轴省略,不造零值读数);尚无新鲜观察时如实携带
// known=false(不是空壳健康)。Content 只携带脱敏白名单类型(数值轴
// 只报占用与内存账;读数细节走既有 /api/v1/status 会话面)。
func supportHealthSource(cache *observe.Cache[system.HealthSnapshot]) support.SourceFunc {
	return func(context.Context, support.Level) (support.Content, error) {
		snap := cache.Peek()
		if !snap.Known {
			return support.Content{"known": false}, nil
		}
		c := support.Content{
			"known":       true,
			"collectedAt": jsonx.FormatTime(snap.CollectedAt),
		}
		if snap.Value.Sample.CPUPercent != nil {
			c["cpuPercent"] = *snap.Value.Sample.CPUPercent
		}
		if m := snap.Value.Sample.Mem; m != nil {
			c["mem"] = support.Content{
				"totalBytes":     int64(m.TotalBytes),
				"availableBytes": int64(m.AvailableBytes),
			}
		}
		if n := len(snap.Value.Sample.Temps); n > 0 {
			c["thermalZones"] = n
		}
		if snap.Value.UPS != nil {
			c["ups"] = support.Content{
				"condition": string(snap.Value.UPS.Condition),
				"upsName":   snap.Value.UPS.UpsName,
			}
		}
		return c, nil
	}
}
