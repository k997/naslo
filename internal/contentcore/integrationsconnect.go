package contentcore

// integrationsconnect.go — 官方集成外部实例连接面的 Core 侧装配
// (naslo-l52m,README §4.1 路径 a):api.OfficialConnectSurface 的实现,
// 把连接请求投影到两个集成包的 ConnectExternalInstance 域动词,实例
// 行登记事实逐字段投回 api 视图。
//
// 【归属裁决(与 serviceintegrations.go 的安装登记窄面并列,不重合)】
// 连接路径不经 Manager:§4.1 逐字「连接不要求 Docker、Manager 或重建现
// 有数据」,被连实例没有 apps 行(apps 台账归 Manager 库),实例行是唯一
// 事实源(两库不互写,architecture.md:22)。因此本面是浏览器会话门 +
// admin 角色门的普通内容面路由,不是服务令牌窄面——serviceface.go 的
// 服务令牌门只属于 Manager 进程间协调命名空间。
//
// 面内纪律:
//   - typed 拒绝逐字透传(两个域动词的九态词汇原样上浮,api 信封
//     {"error":{code,message,details}} 不变);
//   - 集成服务未装配的组装形态 typed 拒绝(能力不完整就拒绝,原则 7),
//     不静默降级;
//   - 凭据不进视图:password 只进域动词的上游请求体,api 视图只有实例
//     行登记事实(§8.1 客户端看不到任何上游 token 或管理 key)。

import (
	"context"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	immichint "naslo/internal/integrations/immich"
	jellyfinint "naslo/internal/integrations/jellyfin"
	onlyofficeint "naslo/internal/integrations/onlyoffice"
	"naslo/internal/sqlite"
)

// officialConnectSurface 实现 api.OfficialConnectSurface:两个集成服务
// 的 ConnectExternalInstance 域动词(消费者侧小接口;nil = 该集成未装配,
// 按能力不完整拒绝)。
type officialConnectSurface struct {
	jellyfin   *jellyfinint.Service
	immich     *immichint.Service
	onlyoffice *onlyofficeint.Service
}

func (s officialConnectSurface) ConnectJellyfin(ctx context.Context, req api.OfficialConnectRequest) (api.OfficialConnectView, error) {
	if s.jellyfin == nil {
		return api.OfficialConnectView{}, errs.E(errs.CodeDependencyBlocked,
			"contentd: the jellyfin integration service is not wired in this assembly; the connect verb cannot be served")
	}
	st, err := s.jellyfin.ConnectExternalInstance(ctx, jellyfinint.ExternalConnectSpec{
		BaseURL:  req.BaseURL,
		Username: req.Username,
		Password: req.Password,
	})
	if err != nil {
		return api.OfficialConnectView{}, err
	}
	return projectConnectInstance(st.AppInstanceUID, st.BaseURL, st.BackendVersion, st.SupportedContract), nil
}

func (s officialConnectSurface) ConnectImmich(ctx context.Context, req api.OfficialConnectRequest) (api.OfficialConnectView, error) {
	if s.immich == nil {
		return api.OfficialConnectView{}, errs.E(errs.CodeDependencyBlocked,
			"contentd: the immich integration service is not wired in this assembly; the connect verb cannot be served")
	}
	// 上游词汇投影:wire 的 username 对两个集成同形,Immich 的登录标识是
	// email(§6.5)——翻译发生在装配投影层,不在 wire 上发明第二套字段。
	st, err := s.immich.ConnectExternalInstance(ctx, immichint.ExternalConnectSpec{
		BaseURL:  req.BaseURL,
		Email:    req.Username,
		Password: req.Password,
	})
	if err != nil {
		return api.OfficialConnectView{}, err
	}
	return projectConnectInstance(st.AppInstanceUID, st.BaseURL, st.BackendVersion, st.SupportedContract), nil
}

// projectConnectInstance 把实例行登记事实投进 api 视图(逐字段;密封引用
// 与凭据不出包)。
func projectConnectInstance(appInstanceUID, baseURL, backendVersion, supportedContract string) api.OfficialConnectView {
	return api.OfficialConnectView{
		AppInstanceUID:    appInstanceUID,
		BaseURL:           baseURL,
		BackendVersion:    backendVersion,
		SupportedContract: supportedContract,
	}
}

// newOfficialConnectService 接线外部实例连接面:两个集成服务 + 会话门
// (sessionResolverAdapter,与 roots/folders 面同款)+ admin 角色门(装配
// identity 权利事实:角色逐次读 principal_roles,不缓存;词与 roots/
// folders 的 admin 门同宽——连接外部实例是管理写面,登录会话本身不够)。
func newOfficialConnectService(jf *jellyfinint.Service, im *immichint.Service,
	oo *onlyofficeint.Service, sessions api.SessionResolver, db *sqlite.DB) (*api.OfficialConnectService, error) {
	svc, err := api.NewOfficialConnectService(api.OfficialConnectDeps{
		Surface:  officialConnectSurface{jellyfin: jf, immich: im, onlyoffice: oo},
		Sessions: sessions,
		Authorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"integrations: connecting an external official app instance requires the admin role",
					"principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	return svc, nil
}

// 编译期钉:officialConnectSurface 结构性满足 api.OfficialConnectSurface。
var _ api.OfficialConnectSurface = officialConnectSurface{}
