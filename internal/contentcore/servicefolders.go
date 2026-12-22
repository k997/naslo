package contentcore

// servicefolders.go — folder/roots 事实投影子树(/api/v1/service/sharing
// 之下的 roots/folders 读腿,naslo-qm26;门在 serviceface.go):Manager
// sharing 协议面的渲染输入要消费 Core 库的目录资源行与 shared_folders 行
// (folder 事实归 Core,§1.1)。naslo-lxg8 挂载时误将通道指向 Core 的既有
// 会话面(GET /api/v1/roots 族)并声称服务令牌门对其放行——两进程实跑证
// 伪(naslo-qm26 取证):服务门只覆盖 /api/v1/service/*,roots 族仍在会话
// cookie 门后,Manager 通道 401 DOA。本面按 storageledger.go/serviceidentity.go
// 的同族先例在服务门内挂事实投影读腿,通道归位:
//
//	GET /api/v1/service/sharing/roots               全部已登记目录资源
//	                                                 (root registry 的
//	                                                 列表投影:有绑定行
//	                                                 的空间,宿主路径随
//	                                                 行)
//	GET /api/v1/service/sharing/roots/{uid}/folders  一个目录资源下的全部
//	                                                 Active folder(三维
//	                                                 产品位 readOnly/
//	protocolHidden/uiHidden 随行,naslo-lxg8)
//	GET /api/v1/service/sharing/folders/{uid}        单 folder 读取
//	                                                 (挂接动词的存在性
//	                                                 核验用;1 次通道调
//	                                                 用替代全集聚合)
//
// 复用纪律(零业务复制):三个读腿全部是既有装配面/域函数的直接调用——
// roots 列表 = assembly.RootRegistrySurface.ListRoots(assembly/roots.go,
// storage 域行读 + 排序),folders 列表 = assembly.RootFoldersSurface.
// ListRootFolders(assembly/folders.go,空间存在性 + Active 过滤 + 确定性
// 序),单 folder = sharing.GetFolder + assembly.ProjectFolder。本面只做
// 传输投影,不重排业务事实。
//
// 授权语义 = 服务令牌对端进程(8rsl 同款裁决,serviceface.go 文件头):
// 调用方是持有部署秘密的 Manager 进程;终端用户的 admin 角色已由 Manager
// 侧门逐请求核验,Core 不重复裁决。只读不写:folder 的写动词仍归 Core 的
// 会话面(/api/v1/roots/{uid}/folders 族,浏览器 admin 面),本面对它零
// 替代——会话面行为零变化(naslo-qm26 边界)。
//
// 墓碑纪律:事实通道只投射 Active folder(与列表同词;单读命中墓碑行按
// typed NOT_FOUND 结算)——通道不泄露墓碑,Manager 侧投影恒 Active 的既有
// 契约(projectCoreFolder 的「Status 恒 Active」钉)不因单读腿产生裂缝。

import (
	"net/http"

	"naslo/internal/assembly"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// newServiceFoldersOverlay 把 folder/roots 事实投影子树叠在既有服务协调
// 面前(naslo-qm26 组合点;7i4z 的 newServiceSharingOverlay 同款包装器形
// 状):最长前缀胜出,roots/folders 两子树归本文件,其余 /api/v1/service/*
// (含 sharing 的 protocol-access 读面)原样委托既有面,行为零变化。
func newServiceFoldersOverlay(db *sqlite.DB, inner http.Handler) http.Handler {
	mux := http.NewServeMux()
	foldersFace := newServiceFoldersFace(db)
	mux.Handle("/api/v1/service/sharing/roots", foldersFace)
	mux.Handle("/api/v1/service/sharing/roots/", foldersFace)
	mux.Handle("/api/v1/service/sharing/folders", foldersFace)
	mux.Handle("/api/v1/service/sharing/folders/", foldersFace)
	mux.Handle("/", inner)
	return mux
}

// newServiceFoldersFace 构造 folder/roots 事实投影读面(method+path 精确
// 分派,未注册方法 405)。调用方是持有部署服务令牌的 Manager 进程
// (newServiceFace 的门在外层);Manager 侧消费者:managercore 的
// coreclient_sharing.go(路径词任一侧漂移即契约破坏)。
func newServiceFoldersFace(db *sqlite.DB) http.Handler {
	roots := assembly.RootRegistrySurface{DB: db}
	folders := assembly.RootFoldersSurface{DB: db}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/service/sharing/roots", func(w http.ResponseWriter, r *http.Request) {
		rows, err := roots.ListRoots(r.Context())
		if err != nil {
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		writeLedgerJSON(w, http.StatusOK, map[string]any{"roots": rows})
	})
	mux.HandleFunc("GET /api/v1/service/sharing/roots/{uid}/folders", func(w http.ResponseWriter, r *http.Request) {
		uid := r.PathValue("uid")
		if uid == "" {
			writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid, "sharing: uid is required", "field", "uid"))
			return
		}
		rows, err := folders.ListRootFolders(r.Context(), uid)
		if err != nil {
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		writeLedgerJSON(w, http.StatusOK, map[string]any{"folders": rows})
	})
	mux.HandleFunc("GET /api/v1/service/sharing/folders/{uid}", func(w http.ResponseWriter, r *http.Request) {
		uid := r.PathValue("uid")
		if uid == "" {
			writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid, "sharing: uid is required", "field", "uid"))
			return
		}
		f, err := sharing.GetFolder(r.Context(), db, uid)
		if err != nil {
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		if f.Status != sharing.FolderActive {
			// 墓碑不进事实通道(与列表同词):挂接动词的存在性核验拒绝
			// 墓碑,GetFolder 投影面不泄露已删除行。
			writeManagerProxyError(w, errs.E(errs.CodeNotFound,
				"sharing: the referenced folder is not in the active fact channel (deleted folders are not served to the manager face)",
				"folderUid", uid))
			return
		}
		writeLedgerJSON(w, http.StatusOK, map[string]any{"folder": assembly.ProjectFolder(f)})
	})
	return mux
}
