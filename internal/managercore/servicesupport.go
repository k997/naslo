package managercore

// servicesupport.go — Manager 侧 support bundle 面(naslo-uhpp,naslo-milm
// 裁决 c 的落地):api.BundleService 的既有路由零改写挂载,bundle 文档 =
// Manager 本域来源(version/health)+ Core 域来源经 support 协调通道按请
// 求档收集(coreclient_support.go;对端 contentcore/servicesupport.go),
// 出口合并在 support.Builder.Build(唯一合成点)。
//
// 档位通道裁决:level 走 SourceFunc/DomainSource 契约进收集;条目 content
// 在 Core 侧收集点已按档渲染(RedactedField 定格为 Form(level)),本体不
// 跨进程——通道上只有文档可能携带的最终形态;failed/withheld 文本在对端
// 出线前已过 mask 线,本域 Build 的合并点再过一遍同一条幂等线——「Build
// 是唯一合成点」与 RedactedField 脱敏 choke 点均不变。Core 不可达 = 域收
// 集 typed SERVER_BUSY,Build 诚实拒绝整包——绝不降级成单域包伪装完整
// (三态纪律;缺席词形钉测在 face_support_test.go)。
//
// 授权与 §12 同源:「导出与下载需要授权」——admin 门(managerPrincipal-
// Admin,角色事实 = Core 核验后注入的身份头);grant store 落自持数据目
// 录 support/ 子目录(与 nasd SupportStateDirName 同词,跨部署文件系统
// 约定),落文件不落库——Manager 自持库零 support 表、零身份写(无双写
// 钉测在 identity_support_absent_test.go 延续)。
//
// 本域来源(version/health)是装配胶水的「过渡复制」(cmd/nasd(已退役,naslo-mht4)/
// surfaces.go 同源裁剪,contentcore 同款;nasd 已随 naslo-mht4 退役收敛)。
// 来源集合随各自域扩展,通道与合并不感知具体来源。

import (
	"context"
	"path/filepath"
	"runtime"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/system"
	"naslo/internal/jsonx"
	"naslo/internal/observe"
	"naslo/internal/support"
)

// supportStateDirName 是 support bundle 下载 grant store 所在子目录名
// (数据目录之下,0700;文件名 support.GrantFileName 由域定;与 nasd 的
// SupportStateDirName 同词)。
const supportStateDirName = "support"

// assembleSupportBundleFace 接线 support bundle 面:本域 builder(version/
// health + Core 域收集通道)+ grant store + 会话适配 + admin 门。
func assembleSupportBundleFace(resolver *actorSessionResolver, core *CoreClient, dataDir, version string, health *observe.Cache[system.HealthSnapshot]) (*api.BundleService, error) {
	builder := support.NewBuilder()
	builder.Register("version", supportVersionSource(version))
	builder.Register("health", supportHealthSource(health))
	builder.RegisterDomain("core", coreSupportClient{core: core}.collect)
	exporter, err := support.NewExporter(filepath.Join(dataDir, supportStateDirName), nil)
	if err != nil {
		return nil, err
	}
	return api.NewBundleService(api.BundleDeps{
		Builder:  builder,
		Exporter: exporter,
		Sessions: bundleSessionsAdapter{inner: resolver},
		Authorize: func(p api.BundlePrincipal) error {
			return managerPrincipalAdmin("support")(api.SessionPrincipal{UID: p.UID, Name: p.Name})
		},
	})
}

// bundleSessionsAdapter 适配信包面的 BundleSessions 到 Manager 的合成
// cookie 解析器(SessionPrincipal 与 BundlePrincipal 字段同形,直接投影;
// typed 拒绝逐字透传)。
type bundleSessionsAdapter struct{ inner *actorSessionResolver }

func (b bundleSessionsAdapter) ResolveSession(raw string, now time.Time) (api.BundlePrincipal, error) {
	p, err := b.inner.ResolveSession(raw, now)
	return api.BundlePrincipal{UID: p.UID, Name: p.Name}, err
}

// ---- 本域来源(装配胶水的过渡复制,cmd/nasd(已退役,naslo-mht4)/surfaces.go 同源)-------

// supportVersionSource 是版本事实来源:Manager 二进制版本与 Go 运行时标
// 识(支持包的最小定位事实;全部是展示用字符串)。档位参数忽略:本地来
// 源不按档分支,按档渲染在收集线里发生(naslo-uhpp 的 SourceFunc 契约)。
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
