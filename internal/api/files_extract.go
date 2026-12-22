package api

// files_extract.go — Files 归档解压 HTTP 面(naslo-d9x.9,architecture.md
// §6.2「归档解压同样拒绝路径逃逸和超出授权范围的内容」):
//
//	POST /api/v1/files/extract   {rootId, path, destDir}
//	    把 rootId 根下 path 处的归档(zip/tar.gz/tar,naslo-vkvt)解到同一根
//	    的 destDir 目录范围。
//	    结果是三态业务事实(SUCCEEDED/FAILED/UNCERTAIN + 逐条目失败行),
//	    200 携带;逐请求授权在域(ExtractGateway 实现的 Authorizer 门:
//	    files.read on 归档源、files.write on 目标范围)判定,拒绝逐字透传
//	    (ARCHIVE_ESCAPE 403 / PAYLOAD_TOO_LARGE 413 / PERMISSION_DENIED
//	    403 / NOT_FOUND 404 / SCHEMA_INVALID 422)。
//
// 变更提示(naslo-nro6f):同步应答观察处发布 files.changed,变化目录就是
// destDir 本身(成员落在 destDir 子树,它的列举至少变了),帧词形
// {destRootId, destDir}——不是父目录腿,粒度沿 notifySaved「已证实的最深
// 可枚举目录」先例;嵌套子目录的变化由周期扫描权威兜底。三态全发(裁决
// 依据见 handleExtract 内注释);发布走 FilesService.events 缝(nil 安全),
// 不新造机制。
//
// 面形状与 files.go 读面同款:会话门复用 guard,rootId 交给 Storage 授权门
// 求值(虚拟/不可达根均 typed 403),路径形状经 resolveRel 的传输侧
// 校验(fd 级权威校验在域)。ExtractGateway 是可选依赖:nil = 本面未接线
// → 路由不存在(§2 无能力时不显示入口;构造不拒绝,装配决定是否挂载)。

import (
	"context"
	"net/http"

	"naslo/internal/errs"
)

// FilesExtractFailure is one member's evidence row on the wire.
type FilesExtractFailure struct {
	Entry  string `json:"entry"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// FilesExtractResult is the extraction pass's business fact. State is the
// honest three-state settlement (SUCCEEDED / FAILED / UNCERTAIN — UNCERTAIN
// 时效果可见而持久性未证,轮询/人工裁决,绝不盲目重跑).
type FilesExtractResult struct {
	UID               string                `json:"uid"`
	State             string                `json:"state"`
	Total             int                   `json:"total"`
	Done              int                   `json:"done"`
	Failed            int                   `json:"failed"`
	Unresolved        int                   `json:"unresolved"`
	Failures          []FilesExtractFailure `json:"failures,omitempty"`
	FailuresTruncated bool                  `json:"failuresTruncated,omitempty"`
	Errors            []string              `json:"errors,omitempty"`
}

// FilesExtractGateway is the consumer-side view of the Files extraction face
// (internal/domain/files.ExtractService; the assembly adapts). The domain
// owns the per-request authorization, path/escape refusals and resource caps;
// all typed refusals flow through verbatim.
type FilesExtractGateway interface {
	// Extract 的归档源与目标目录分别归因 Storage 各自判权(oivm.3):
	// rootID 是归档所在 Storage,destRootID 是目标目录所在 Storage。
	Extract(ctx context.Context, principal, rootID, archiveRel, destRootID, destDir string) (FilesExtractResult, error)
}

type filesExtractRequest struct {
	RootID     string `json:"rootId"`
	Path       string `json:"path"`
	DestRootID string `json:"destRootId"`
	DestDir    string `json:"destDir"`
}

// handleExtract lands POST /api/v1/files/extract.
func (s *FilesService) handleExtract(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req filesExtractRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	archiveRel, ok := s.resolveRel(w, req.Path)
	if !ok {
		return
	}
	if archiveRel == "" {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: extract requires the archive path", "field", "path"))
		return
	}
	destDir, ok := s.resolveRel(w, req.DestDir)
	if !ok {
		return
	}
	if destDir == "" {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: extract requires a destination directory", "field", "destDir"))
		return
	}
	if req.DestRootID == "" {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: extract requires a destination root", "field", "destRootId"))
		return
	}
	// 目标根与源根同过虚拟聚合根词形门(403 先于授权门,files.go 契约)。
	if !s.requireRoot(w, req.DestRootID) {
		return
	}
	res, err := s.extract.Extract(r.Context(), principal.UID, req.RootID, archiveRel, req.DestRootID, destDir)
	if err != nil {
		// typed 拒绝默认零效果(域的预检/配额各拒绝腿都回零值结果,树未
		// 动——拒绝先于效果,零效果零帧);但执行腿的中断(staging 建立
		// 失败等,域 extract.go 的 return res, err 形)可能已落地成员——
		// 装配适配器把部分结果逐字段带过错误腿,res.Done>0 是已证实的
		// 真实效果,先发刷新提示再呈现拒绝。
		if res.Done > 0 {
			publishExtractChanged(s.events, req.DestRootID, destDir)
		}
		writeError(w, "files", err)
		return
	}
	// 三态全发的裁决依据(域 files/extract.go 三态结算,文件头 86-90):
	//   - SUCCEEDED:全部成员落地,destDir 列举必变;
	//   - UNCERTAIN:落地后 durability 腿未证或成员未决——发布窗口的效果
	//     已可见,必发(upload UNCERTAIN 腿同裁决);
	//   - FAILED:逐条目证据行是「该成员零落地」的拒绝,但部分产物仍可能
	//     存在——其余成员已落地(Done>0),且失败文件成员的锚定父目录链
	//     (mkdirAllWrite)先于落地腿执行,目录残留不随成员失败回滚;
	//     结果只携带失败条目的归档内名字(无逐条目目标路径),调用方无法
	//     区分零产物形状——诚实 hint 优先于节省,FAILED 一帧照发(多一次
	//     重列永远优于陈旧列举)。
	// Total==0(空归档,域无最小条目门,真实可达)零落地零变化,不发。
	if res.Total > 0 {
		publishExtractChanged(s.events, req.DestRootID, destDir)
	}
	writeJSON(w, http.StatusOK, res)
}

// publishExtractChanged 是解压面的发布腿:变化目录是 destDir 本身(成员
// 落在其子树),帧词形 {destRootId, destDir};空根不发布(publishChangedDirs
// 契约,臆造根比少一帧更糟)。
func publishExtractChanged(events ChangePublisher, destRootID, destDir string) {
	publishChangedDirs(events, []changedPath{{rootID: destRootID, dirRel: destDir}})
}
