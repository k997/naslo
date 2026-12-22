package api

// files_roots.go — Files roots 枚举面(naslo-oivm.2,architecture.md
// §6.2「Files …显示当前主体有效读写授权覆盖的全部 Storage,并标注父子
// 嵌套关系」):
//
//	GET /api/v1/files/roots
//	    当前主体有效授权覆盖的 Storage 集合(装配注入的
//	    FilesRootsSource——EffectiveStorageRW 的投影)+ 父子嵌套标注
//	    (bindings 路径前缀)+ 虚拟聚合根标记。无任何 Storage = 空数组
//	    诚实空态。虚拟聚合根只可列出:读/写动词对其 id 一律 typed 拒
//	    (requireRoot 的词形门)。

import (
	"context"
	"net/http"
)

// FilesVirtualRootID 是虚拟聚合根的常驻 id:roots 应答恒携带该标记;它
// 只在本枚举里可列出——list/stat/read/preview/thumbnail/extract 等
// 动词以它为 rootId 时一律 typed PERMISSION_DENIED(它不是可寻址根,
// 没有目录身份;寻址只认 spc-* Storage)。
const FilesVirtualRootID = "vroot:aggregate"

// FilesRoot 是 roots 枚举里一个当前主体可见的 Storage:ID 是空间稳定
// UID(读面 rootId 的唯一词形),Name 是空间产品名,NestedUnder 是父
// Storage 的 UID(绑定路径最长前缀,段边界;父不在当前可见集内时不
// 标注——可见树只画可见边,不泄露不可见 id)。
type FilesRoot struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	NestedUnder string `json:"nestedUnder,omitempty"`
}

// FilesRootsView 是 GET /api/v1/files/roots 的应答形状。
type FilesRootsView struct {
	Roots []FilesRoot `json:"roots"`
	// VirtualRootID 是虚拟聚合根标记(恒 FilesVirtualRootID):客户端
	// 由此识别聚合视图词汇;该 id 不可寻址(动词一律 typed 拒)。
	VirtualRootID string `json:"virtualRootId"`
}

// FilesRootEntry 是装配侧事实源的单行投影输入(域事实 → 传输 DTO 的
// 中性形状;装配从 EffectiveStorageRW + 空间/绑定行投影)。
type FilesRootEntry struct {
	ID          string
	Name        string
	NestedUnder string
}

// FilesRootsSource 是 roots 枚举的消费者小接口(archtest 规则 (e):api
// 不 import storage 域,EffectiveStorageRW 的求值在装配闭合)。nil 是
// 构造错误——没有事实源的 roots 枚举面不允许存在。
type FilesRootsSource interface {
	// ListRoots 返回当前主体有效授权覆盖的 Storage(含嵌套标注)。空集
	// 是诚实空态(无任何 Storage);错误逐字透传。
	ListRoots(ctx context.Context, principal string) ([]FilesRootEntry, error)
}

// handleRoots lands GET /api/v1/files/roots: the session principal's
// effective-authority-covered Storage set, projected by the assembly's
// FilesRootsSource (EffectiveStorageRW + binding-path nesting), wrapped
// with the virtual aggregate root marker. An empty covered set is the
// honest empty answer (roots: []) — never an error, never a fabricated
// default root. Source refusals flow through verbatim.
func (s *FilesService) handleRoots(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	entries, err := s.rootsSrc.ListRoots(r.Context(), principal.UID)
	if err != nil {
		writeError(w, "files", err)
		return
	}
	roots := make([]FilesRoot, 0, len(entries))
	for _, e := range entries {
		roots = append(roots, FilesRoot{ID: e.ID, Name: e.Name, NestedUnder: e.NestedUnder})
	}
	writeJSON(w, http.StatusOK, FilesRootsView{Roots: roots, VirtualRootID: FilesVirtualRootID})
}
