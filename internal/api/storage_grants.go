package api

// storage_grants.go — Storage 授权行 HTTP 面(naslo-oivm.1,
// architecture.md §5.1/§6.1):逐 Storage 主体的完整 RW 授权管理——授权行
// 全列表(含继承来源标注)+ 单主体设值/移除。语义全部在
// internal/domain/storage(行动词 + EffectiveStorageRW 求值);本面零复制,
// typed 拒绝逐字透传。
//
// 端点裁决(依据 §6.1「Storage、用户、授权及共享协议管理只归 NAS Admin」
// + §6.1 权限界面形状「显示主体对各 Storage 的完整 RW 或未授权状态,并
// 展示父级继承来源」;全族 admin-only):
//
//	GET /api/v1/storage/spaces/{uid}/grants
//	    {spaceUid, grants: [直接授权行], inherited: [继承来源标注]}。
//	    grants 是本空间自己的 storage_grants 行(PUT/DELETE 编辑的对象);
//	    inherited 是「哪些祖先空间上的哪些主体行覆盖了本空间」——每行携带
//	    主体串 + 来源空间 UID/名称/绑定路径(域 ListInheritedGrants,与
//	    EffectiveStorageRW 同一事实源;相等路径不算后代,无绑定不可达)。
//	    两数组空集是 [],不是 null。
//	PUT /api/v1/storage/spaces/{uid}/grants/{subject}
//	    设(或覆盖)一条直接授权行(upsert;无请求体——Storage 授权只有
//	    完整 RW 一级,没有 access 轴)。subject 是路径段上的策略主体串
//	    (裸主体 UID 或 "group:<组UID>"),逐字透传;主体形状/存在性、空间
//	    可寻址性(无绑定 DEPENDENCY_BLOCKED)与同事务审计(storage.grant)
//	    单点在域。200 应答库内实际行(覆盖也是常态结果,不是 201)。
//	DELETE /api/v1/storage/spaces/{uid}/grants/{subject}
//	    移除一条直接授权行(回到「未授权」)。行不存在 typed NOT_FOUND
//	    (调用方视图过期,不静默成功);同事务审计 storage.revoke。
//
// 路径裁决(对票面字面的一处偏差,交主会话复核):票面写作
// /api/v1/storage/{uid}/grants;该形状在装配层不可挂载——顶层平面路由
// mux 里 {uid} 在第 4 段的 pattern 族对既有 5 段通配族
// (storage/migrations/{migrationUid})与观察面子树内的
// storage/spaces/{uid} 结构互斥:重叠路径(如
// /api/v1/storage/migrations/grants、/api/v1/storage/spaces/grants)上
// 两边各赢一段,互不占优,同 mux 注册即 panic;方法前缀救不了同方法对
// (GET 对 GET)。故路径归队 spaces 族:/api/v1/storage/spaces/{uid}/
// grants[,/{subject}]——与 destroy/migrate 同族同形(管理面既有形状),
// 端点能力、门与负载形状逐字不变。
//
// 依赖方向(storage.go 同款,archtest 规则 (b)/(e)):api 不 import
// internal/domain/storage;域事实经 StorageGrantsSurface 消费者小接口
// 进入,视图是本文件投影类型(装配适配器逐字段搬运)。
//
// 面内纪律:全族过 adminGuard(会话门 → 注入的管理角色门;两步失败分别
// 401 / typed 拒绝——sharing.go adminGuard 同型);本面无请求体端点
// (PUT 无轴可设),严格解码管道不在此面。

import (
	"context"
	"net/http"
)

// StorageGrantView 是一条 storage_grants 行的投影(域 StorageGrantRow 的
// 逐字段镜像;Subject 是策略主体串,原样上屏,客户端不解析不改写)。
type StorageGrantView struct {
	SpaceUID  string `json:"spaceUid"`
	Subject   string `json:"subject"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// StorageGrantInheritanceView 是一行继承来源标注(域 GrantInheritance 的
// 逐字段镜像):祖先空间上的哪个主体行覆盖了本空间。
type StorageGrantInheritanceView struct {
	Subject         string `json:"subject"`
	SourceSpaceUID  string `json:"sourceSpaceUid"`
	SourceSpaceName string `json:"sourceSpaceName"`
	SourceSpacePath string `json:"sourceSpacePath"`
}

// StorageGrantsView 是一个空间的授权视图:直接行 + 继承来源标注。
type StorageGrantsView struct {
	SpaceUID  string                        `json:"spaceUid"`
	Grants    []StorageGrantView            `json:"grants"`
	Inherited []StorageGrantInheritanceView `json:"inherited"`
}

// StorageGrantsSurface 是授权面的消费者侧小接口(装配在
// internal/domain/storage 的行动词之上实现;typed 拒绝逐字透传)。
type StorageGrantsSurface interface {
	ListGrants(ctx context.Context, spaceUID string) (StorageGrantsView, error)
	SetGrant(ctx context.Context, spaceUID, subject, actor string) (StorageGrantView, error)
	DeleteGrant(ctx context.Context, spaceUID, subject, actor string) error
}

// StorageGrantsAuthorizer 是授权管理的角色门(§6.1 授权管理只归 NAS
// Admin;naslo-t80 同款注入形状)。装配逐请求读取当前角色;typed 拒绝
// 逐字透传。
type StorageGrantsAuthorizer func(principal SessionPrincipal) error

type storageGrantsResponse struct {
	SpaceUID  string                        `json:"spaceUid"`
	Grants    []StorageGrantView            `json:"grants"`
	Inherited []StorageGrantInheritanceView `json:"inherited"`
}

// handleListGrants 授权视图(直接行 + 继承来源标注;编辑视图数据)。未知
// 空间的 typed NOT_FOUND 不吞。
func (s *StorageSpacesService) handleStorageGrantsList(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.grants.ListGrants(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	if view.Grants == nil {
		view.Grants = []StorageGrantView{}
	}
	if view.Inherited == nil {
		view.Inherited = []StorageGrantInheritanceView{}
	}
	writeJSON(w, http.StatusOK, storageGrantsResponse{
		SpaceUID:  view.SpaceUID,
		Grants:    view.Grants,
		Inherited: view.Inherited,
	})
}

// handleSetGrant 设(或覆盖)一条直接授权行。授权编辑是管理动作,管理
// 角色门先于一切形状判定(naslo-t80)。subject 来自路径段(策略主体串,
// 含 "group:" 冒号形状),逐字透传;主体存在性/空间可寻址性/审计单点在
// 域(typed 拒绝逐字透传);upsert 成功应答库内实际行(200,不是 201——
// 覆盖也是常态结果)。无请求体:Storage 授权只有完整 RW 一级。
func (s *StorageSpacesService) handleStorageGrantSet(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	view, err := s.grants.SetGrant(r.Context(), r.PathValue("uid"), r.PathValue("subject"), p.UID)
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleDeleteGrant 移除一条直接授权行(回到「未授权」)。行不存在
// typed NOT_FOUND 逐字透传。
func (s *StorageSpacesService) handleStorageGrantDelete(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	if err := s.grants.DeleteGrant(r.Context(), r.PathValue("uid"), r.PathValue("subject"), p.UID); err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"spaceUid": r.PathValue("uid"),
		"subject":  r.PathValue("subject"),
	})
}
