package managercore

// face_identity.go — Manager host-users 管理面的装配(naslo-milm 读腿;
// naslo-xhaq 起 import 写腿同面挂载):api.IdentityUsersService 的既有路由
// 零改写挂载,事实经 identity 协调通道(coreclient_identity.go;对端
// contentcore/serviceidentity.go)读写。§1.1:Linux 用户管理归 Manager(用
// 户 reaching 本面),身份事实归 Core 库——观察/建议经通道取投影,import
// 的步升证据(一次性票 token)经通道转发,验票、落地(principals 落 Core
// 库)与一次性结算全在对端;本进程零 principals 行、零身份写(无双写钉测
// 在 identity_support_absent_test.go 延续)。
//
// 本竖切挂载的动词(api.IdentityUsersService 的既有路由,零改写):
//	GET  /api/v1/identity/host-users                  观察(通道全量 +
//	                                                    本面 includeSystem
//	                                                    过滤,nasd 同词)
//	GET  /api/v1/identity/host-users/import-suggestions 建议
//	POST /api/v1/identity/host-users/import           导入(naslo-xhaq:
//	                                                    步升证据体位携带
//	                                                    票 token,协调腿
//	                                                    转发,对端验票)
//
// import 的步升证据通道(naslo-xhaq,取代 milm 的缺席裁决):nasd 形态票
// 凭 X-Naslo-Reauth 头呈现,而 Core→Manager 代理的头卫生剥净一切
// X-Naslo-*/Cookie(身份契约只携带 UID+Role)。split 形态的证据位是请求
// 体(api.CoordinatedReauthEvidence):票 token 只单向携带,operation/
// target/intent 不携带——对端在写入点钉操作常量、从动词字段投影意图,
// 客户端声称值不是可验输入;验票把协调请求的 actor 绑到票属主与票会话
// 属主,消费语义与 nasd 同款(裁决全文见 contentcore/serviceidentity.go
// 文件头)。Coordination 在场时本面的 ReauthProtector 位保持缺席守卫:
// 协调腿不消费本地预订,该位可达即装配 bug,fail-closed 拒绝(纵深防御)。

import (
	"context"
	"net/http"

	"naslo/internal/api"
	"naslo/internal/errs"
)

// assembleIdentityUsersFace 接线 host-users 面。resolver 与授权缝沿用身
// 份契约(identity.go):读腿 session 门(与 nasd 同权威),三动词同过
// admin 门(宿主账户枚举是管理事实,nasd 同裁决;角色事实 = Core 注入并
// 核验的身份头)。Coordination(naslo-xhaq)把 import 动词切到协调腿。
func assembleIdentityUsersFace(resolver *actorSessionResolver, core *CoreClient) (*api.IdentityUsersService, error) {
	client := identityUsersClient{core: core}
	return api.NewIdentityUsersService(api.IdentityUsersDeps{
		Surface: coreIdentityUsers{client: client},
		// IdentityUsersDeps.Authorize 是 (ctx, uid) 形;managerContextAdmin
		// 的返回形状直接满足(logs/audit 族同款)。
		Authorize:    managerContextAdmin("identity"),
		Reauth:       absentStepUpGuard{},
		Coordination: coreIdentityUsers{client: client},
		Sessions:     resolver,
	})
}

// coreIdentityUsers 实现 api.ExternalIdentitySurface 与
// api.IdentityCoordinationImport:观察/建议事实的唯一来源、import 的唯一
// 落地路径都是 Core 协调通道(本进程零身份读、零直写)。typed 拒绝由通
// 道逐字透传——API 面的应答词形与 nasd 同源。
type coreIdentityUsers struct {
	client identityUsersClient
}

func (s coreIdentityUsers) ObserveHostUsers(ctx context.Context) ([]api.HostUserView, error) {
	return s.client.observe(ctx)
}

func (s coreIdentityUsers) ExternalUserImportSuggestions(ctx context.Context) ([]api.ImportSuggestionView, error) {
	return s.client.suggestions(ctx)
}

// ImportExternalUserCoordinated 实现 api.IdentityCoordinationImport
// (naslo-xhaq):步升证据(票 token)经协调请求体单向转发,验票、落地与
// 结算全在对端 Core;actor 取门核验后的主体事实,不从用户请求转述。
func (s coreIdentityUsers) ImportExternalUserCoordinated(ctx context.Context, actor api.SessionPrincipal, name, role, ticket string) (api.ImportedPrincipalView, error) {
	return s.client.importWithReauth(ctx, actor.UID, name, role, ticket)
}

// ImportExternalUser 恒 typed 拒绝:import 的落地路径是协调腿
// (ImportExternalUserCoordinated),本地 surface 不是导入路径。协调挂载
// 下本方法不可达;可达即装配 bug(api 面在 Coordination 在场时误走 nasd
// 分支),拒绝必须同样 fail-closed。
func (s coreIdentityUsers) ImportExternalUser(context.Context, string, string) (api.ImportedPrincipalView, error) {
	return api.ImportedPrincipalView{}, errs.E(errs.CodeInternal,
		"identity: host-user import executes through the coordination channel; the local surface is not an import path (mounting bug)")
}

// absentStepUpGuard 实现 api.ReauthProtector 的缺席形态:协调挂载下本地
// 预订不存在(验票与结算都在对端 Core),本守卫不可达;可达即装配 bug
// (工程纪律 7:能拒绝的能力位不允许静默放行——构造期在场的守卫缺位不
// 是 nil)。
type absentStepUpGuard struct{}

var _ api.ReauthProtector = absentStepUpGuard{}

// absentStepUpRefusal 是本地步升位缺席的统一词形:点名事实与原因,不带
// 内部拓扑细节(消息经 api 面直达浏览器)。
func absentStepUpRefusal() error {
	return errs.E(errs.CodeUnsupported,
		"identity: the local step-up guard is absent; host-user import is verified at the core's coordination endpoint (mounting bug if reached)")
}

func (absentStepUpGuard) ReserveReauth(*http.Request, api.SessionPrincipal, string, string, []byte) (api.ReauthReservation, error) {
	return api.ReauthReservation{}, absentStepUpRefusal()
}

// 结算两腿不可达(_reserve 先拒,预订不存在);可达即装配 bug,typed
// INTERNAL,绝不伪装成功。
func (absentStepUpGuard) CompleteReauth(context.Context, api.ReauthReservation) error {
	return errs.E(errs.CodeInternal, "reauth: no reservation can exist under the absent step-up guard (mounting bug)")
}

func (absentStepUpGuard) MarkReauthUncertain(context.Context, api.ReauthReservation) error {
	return errs.E(errs.CodeInternal, "reauth: no reservation can exist under the absent step-up guard (mounting bug)")
}
