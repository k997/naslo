package api

// capabilities.go — 模块能力清单面(naslo-ujzr,split/content-core Phase 1)。
// GET /api/v1/capabilities:登录会话门,返回本部署的内容面模块清单,每项
// {id, installed, enabled, available, permitted}。词汇(四轴判据,naslo-ujzr
// 裁决;装配注入事实,本面不猜):
//
//   - installed=装配在场:该模块的代码路径在本进程装配里(路由挂载);
//   - enabled=部署配置启用:模块的部署级开关(如备份仓库配置);
//   - available=运行时真正可用(如 backup 引擎已配、media/photos 上游已
//     登记);
//   - permitted=当前主体有权(admin-only 面对 admin=true)。
//
// Phase 1 模块集与诚实边界:
//   - manager(存储/共享/网络/应用生命周期等管理面)恒
//     installed/enabled/available=false——Core-only 部署没有管理面,
//     Phase 2 接 Manager 探测后再如实呈现;
//   - 各内容面模块 installed=true(Core 装配在场);enabled/available 按
//     装配注入的依赖事实(如 BackupWired);
//   - 本面是纯读投影:不做探测、不发子进程、不读宿主——事实来源是
//     构造器注入的 Facts(「构造器注入依赖事实,不猜」的裁决落地)。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// CapabilityModule 是清单里的一项(四轴布尔;id 是模块词,稳定 wire 词
// 汇,客户端按 id 分支)。
type CapabilityModule struct {
	ID        string `json:"id"`
	Installed bool   `json:"installed"`
	Enabled   bool   `json:"enabled"`
	Available bool   `json:"available"`
	Permitted bool   `json:"permitted"`
}

// CapabilityView 是 GET /api/v1/capabilities 的应答体。
type CapabilityView struct {
	Modules []CapabilityModule `json:"modules"`
}

// CapabilityReaderFact 是一个模块的装配事实(不含主体轴):装配注入,
// 不猜。Available 可携带逐请求探针(如 media/photos 的「上游实例已登
// 记」是运行时账本事实,不是装配事实);探针缺席时用装配期布尔。
type CapabilityReaderFact struct {
	// Installed 报告模块装配在场。
	Installed bool
	// Enabled 报告部署配置启用。
	Enabled bool
	// Available 报告运行时真正可用(装配期事实;ProbeAvailable 在场时
	// 被逐请求求值覆盖)。
	Available bool
	// ProbeAvailable 是 available 轴的逐请求探针(读失败 typed 上抛,
	// fail-closed——证据通道失效不答「不可用」冒充事实)。nil = 用装配
	// 期布尔。
	ProbeAvailable func(ctx context.Context) (bool, error)
	// AdminOnly 报告该模块的写面是否只对 admin 开(permitted 轴按主体
	// 角色求值)。
	AdminOnly bool
}

// CapabilitiesFacts 是全部模块的装配事实集(id → 事实)。缺失的 id 不
// 出现在清单上(装配没提到的模块不是「installed=false」,是不存在——
// installed=false 形态保留给 manager 这类已知但缺席的模块,由装配显式
// 注入)。
type CapabilitiesFacts map[string]CapabilityReaderFact

// CapabilitiesDeps 是装配注入面。Sessions 必填(构造期 fail-closed);
// Facts 必填(空集合法:装配明确陈述「无模块」,不是忘注入——忘注入的
// 面不装)。
type CapabilitiesDeps struct {
	Sessions SessionResolver
	Facts    CapabilitiesFacts
	// Admin 判定当前主体是否 admin(permitted 轴的求值器;nil = 恒 false
	// ——fail-closed,不给没有角色事实源的面假许可)。
	Admin func(ctx context.Context, uid string) (bool, error)
	Now   func() time.Time // nil → time.Now
}

// CapabilitiesService serves GET /api/v1/capabilities.
type CapabilitiesService struct {
	sessions SessionResolver
	facts    CapabilitiesFacts
	admin    func(ctx context.Context, uid string) (bool, error)
	now      func() time.Time
}

// NewCapabilitiesService 接线能力清单面。
func NewCapabilitiesService(deps CapabilitiesDeps) (*CapabilitiesService, error) {
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: capabilities requires a session resolver")
	}
	if deps.Facts == nil {
		return nil, errs.E(errs.CodeInternal, "api: capabilities requires an assembly facts set")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &CapabilitiesService{
		sessions: deps.Sessions,
		facts:    deps.Facts,
		admin:    deps.Admin,
		now:      now,
	}, nil
}

// Handler builds the routing. GET only; wrong methods answer 405.
func (s *CapabilitiesService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "capabilities").withFallbackFace("setup")
	mux.Handle("GET /api/v1/capabilities", g.session(s.serveCapabilities))
	return mux
}

func (s *CapabilitiesService) serveCapabilities(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	admin := false
	if s.admin != nil {
		ok, err := s.admin(r.Context(), p.UID)
		if err != nil {
			// 角色证据通道失效 fail-closed:清单不答「无权」也不答「全权」
			// (nasd 管理门同裁决)。
			writeError(w, "setup", err)
			return
		}
		admin = ok
	}
	modules := make([]CapabilityModule, 0, len(s.facts))
	for id, fact := range s.facts {
		available := fact.Available
		if fact.ProbeAvailable != nil {
			ok, err := fact.ProbeAvailable(r.Context())
			if err != nil {
				// 探针读失败 fail-closed:整份清单不答(单模块缺席事实不
				// 冒充全清单)。
				writeError(w, "capabilities", err)
				return
			}
			available = ok
		}
		// permitted 求值:不在场的模块没有可许可的面(installed=false ⇒
		// permitted=false——「有权使用一个不存在的东西」是假陈述,manager
		// 的诚实缺席对 admin 也如实呈现);在场模块按 AdminOnly 求角色。
		permitted := fact.Installed
		if fact.Installed && fact.AdminOnly {
			permitted = admin
		}
		modules = append(modules, CapabilityModule{
			ID:        id,
			Installed: fact.Installed,
			Enabled:   fact.Enabled,
			Available: available,
			Permitted: permitted,
		})
	}
	// 确定序:id 字典序,同输入同输出(清单可 diff、可钉测)。
	sortCapabilityModules(modules)
	writeJSON(w, http.StatusOK, CapabilityView{Modules: modules})
}

// sortCapabilityModules 按 id 字典序原位排序。
func sortCapabilityModules(modules []CapabilityModule) {
	for i := 1; i < len(modules); i++ {
		for j := i; j > 0 && modules[j].ID < modules[j-1].ID; j-- {
			modules[j], modules[j-1] = modules[j-1], modules[j]
		}
	}
}
