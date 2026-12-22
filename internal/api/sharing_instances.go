package api

import (
	"context"
	"net/http"

	"naslo/internal/errs"
)

// SharingInstanceImpactView describes effects; it conveys no write permission.
type SharingInstanceImpactView struct {
	InstanceUID string   `json:"instanceUid"`
	Provider    string   `json:"provider"`
	Action      string   `json:"action"`
	Affected    []string `json:"affected"`
	Reason      string   `json:"reason,omitempty"`
}

// SharingInstanceListView 是一条 provider_instances 登记行的投影
// (naslo-6gtip):实例是本 NAS 装配时自动铸造的登记行,不是待发现的
// 外部事实,所以产品面如实列出本机登记(原「产品面不列实例」的裁决随
// 该现实推翻;理由见 naslo-6gtip 提交信息)。字段与登记行逐字对齐
// (§3.2 的身份/归属事实;Provider 定义的指纹与争执现场证据是登记面的
// 内部证据,不在产品投影里)。IdentityState 是 Confirmed/Disputed 两态,
// Disputed 行如实带着状态词出现(管理写入已被域闸暂停,这是行的事实,
// 不是清单的过滤条件)。
type SharingInstanceListView struct {
	InstanceUID    string `json:"instanceUid"`
	Provider       string `json:"provider"`
	Creation       string `json:"creation"`
	IdentityState  string `json:"identityState"`
	CreationMarker string `json:"creationMarker"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
}

type sharingInstancesResponse struct {
	Instances []SharingInstanceListView `json:"instances"`
}

// SharingInstancesSurface is the authenticated read-only instance face:
// the registration rows of THIS assembly plus the per-instance impact
// query. Production assembly resolves registry identities and provider
// affected resources. Management writes pass a separate current NAS Admin
// API gate. Unknown instances/actions remain typed NOT_FOUND/SCHEMA_INVALID.
type SharingInstancesSurface interface {
	// InstanceImpact 预检:实例 + 动作的影响资源清单(不落副作用)。
	InstanceImpact(ctx context.Context, instanceUID string, action string) (SharingInstanceImpactView, error)
	// List 返回本装配登记的实例行(§3.2;纯读;admin 门——登记行是本机
	// 基础设施拓扑事实)。接口即约束:装配注入 Instances 时实现体必然
	// 同时提供两个读动词,不存在「清单方法缺失」的静默形态。
	List(ctx context.Context) ([]SharingInstanceListView, error)
}

// handleListInstances 登记实例清单(纯读)。admin 门(naslo-t80 同判法、
// naslo-5exs 读面提门同族):登记行是本机基础设施拓扑事实(类别词 ×
// 实例 ID × 身份连续性),与 protocol-access 派生面把授权行视为不离开
// 管理面的拓扑事实同族;普通会话的完整实例拓扑是 §11.1 的侦察面,不
// 开。空集列如实归一为 [](空库是事实,不是错误,也不落 null)。
func (s *SharingService) handleListInstances(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	views, err := s.instances.List(r.Context())
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	if views == nil {
		views = []SharingInstanceListView{}
	}
	writeJSON(w, http.StatusOK, sharingInstancesResponse{Instances: views})
}

// handleInstanceImpact 影响面预检。action 是必带查询参数(缺席是传输形状
// 缺口,422 本面;词汇校验经 surface 单点在域)。空集列如实归一为 []
// (不落 null)。纯读预检,保持登录会话门。
func (s *SharingService) handleInstanceImpact(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	action := r.URL.Query().Get("action")
	if action == "" {
		writeError(w, "sharing", errs.E(errs.CodeSchemaInvalid,
			"sharing: instance impact requires an action query parameter (e.g. config.apply)",
			"field", "action"))
		return
	}
	view, err := s.instances.InstanceImpact(r.Context(), r.PathValue("instanceUid"), action)
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	writeJSON(w, http.StatusOK, sharingInstanceImpactNotNil(view))
}

// 空集列归一为 [](nil 切片在 wire 上是 null,诚实缺席是 [])。
func sharingInstanceImpactNotNil(v SharingInstanceImpactView) SharingInstanceImpactView {
	if v.Affected == nil {
		v.Affected = []string{}
	}
	return v
}
