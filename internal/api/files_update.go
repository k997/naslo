package api

// files_update.go — Files 条件覆盖写面(naslo-98xy,architecture.md §6.2):
//
//	POST /api/v1/files/update  {rootId, path, objectToken?, content(base64)}  200
//
// 既有普通文件的整体内容替换。与既有面的分工:
//   - 新建文件内容走 TUS 上传面(发布绝不覆盖);本端点是唯一允许替换
//     既有内容的写入通道——「覆盖已有文件必须重新检查目标版本」由
//     objectToken 前置条件承载:令牌引用的版本与生效前的新鲜观察不符 →
//     域 typed RESOURCE_VERSION_CONFLICT(409),绝不替调用方覆盖;
//   - 授权与既有写动词同链:会话门之后的逐请求 files.write 判定在域
//     (wiring 的 filesAuthorizer 四级链),API 不持角色门;
//   - 内容以内联 base64 走 JSON(轻量编辑的量级:文本/代码/Markdown/
//     CSV,预算 32 MiB);更大或二进制协作写入是 Office 集成面的输入
//     (阶段 B),不扩张本端点的形状。
//
// 生效应答是更新后对象的新版本证据(写后必观察):新 objectToken + 强
// ETag + RFC3339 mtime,编辑器以它续用下游版本通道(stat/read 的同款
// 词汇),无需额外一次 stat 往返。

import (
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

const (
	// MaxFilesUpdateContentBytes 是单次更新的解码后内容预算(轻量编辑
	// 量级;超出即 413,分块/流式写入是上传面的形状)。
	MaxFilesUpdateContentBytes = 32 << 20
	// MaxFilesUpdateBodyBytes 是请求体预算:32 MiB 内容的 base64 膨胀
	// (4/3)加 JSON 包裹的余量。
	MaxFilesUpdateBodyBytes = 48 << 20
)

// FilesUpdateResult 是一次条件覆盖写生效后的重读观察(域 UpdateResult 的
// 传输投影):路径、新尺寸与新版本证据。
type FilesUpdateResult struct {
	RootID  string        `json:"rootId"`
	Path    string        `json:"path"`
	Size    int64         `json:"size"`
	Version ObjectVersion `json:"-"`
}

type filesUpdateRequest struct {
	RootID      string `json:"rootId"`
	Path        string `json:"path"`
	ObjectToken string `json:"objectToken,omitempty"`
	// Content 是完整替换内容(base64);指针形状区分「字段缺席」(422)
	// 与「显式空内容」(合法:替换为空文件)。
	Content *[]byte `json:"content"`
}

type filesUpdateResponse struct {
	RootID      string `json:"rootId"`
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	ObjectToken string `json:"objectToken"`
	ETag        string `json:"etag"`
	ModTime     string `json:"modTime"`
}

// handleUpdate lands POST /api/v1/files/update (synchronous; 200 + the new
// version evidence). objectToken, when presented, is the ifMatch
// precondition: its quoted version is judged against the FRESH observation
// in the domain (twice — once before the staged write, once on the pinned
// parent fd immediately before the atomic replace), so the response can
// never silently overwrite a concurrent edit.
func (s *FilesService) handleUpdate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req filesUpdateRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesUpdateBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	rel, ok := s.resolveRel(w, req.Path)
	if !ok || rel == "" {
		if ok {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
				"files: update requires a file path below the root", "field", "path"))
		}
		return
	}
	if req.Content == nil {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: update requires the content field (empty content is the explicit empty replacement)",
			"field", "content"))
		return
	}
	if int64(len(*req.Content)) > MaxFilesUpdateContentBytes {
		writeError(w, "files", errs.E(errs.CodePayloadTooLarge,
			"files: update content exceeds the inline budget; use the upload face for new objects",
			"field", "content", "limitBytes", strconv.Itoa(MaxFilesUpdateContentBytes)))
		return
	}
	// The presented token is the precondition carrier: its quoted version
	// (dev/ino/mtime/size) is what the domain judges the live object
	// against. Parsing enforces the signature and TTL here (typed 410s);
	// the identity judgment stays with the fresh observations in the
	// domain — the token is an observation, never a grant.
	var expect *ObjectVersion
	if req.ObjectToken != "" {
		c, e := s.parseObjectToken(req.ObjectToken)
		if e != nil {
			writeError(w, "files", e)
			return
		}
		if c.Root != req.RootID || c.Path != rel {
			writeError(w, "files", errs.E(CodeObjectDrifted,
				"files: the token was issued for a different object"))
			return
		}
		v := claimsVersion(c)
		expect = &v
	}
	res, err := s.write.UpdateFile(r.Context(), principal.UID, req.RootID, rel, *req.Content, expect)
	if err != nil {
		// 覆盖写的发布窗口(原子替换已可见而持久性未证):一帧所在目录。
		if errs.Is(err, errs.CodeOperationUncertain) {
			publishWriteFrames(s.events, req.RootID, rel)
		}
		writeError(w, "files", err)
		return
	}
	// 覆盖写改变所在目录列举的尺寸/mtime 列:一帧所在目录(naslo-nro6f)。
	// 发布在 token 铸造之后、应答写出之前——观察结果处的最后一个副作用。
	tok, terr := s.mintObjectToken(res.RootID, res.Path, res.Version, false)
	if terr != nil {
		writeError(w, "files", terr)
		return
	}
	publishWriteFrames(s.events, res.RootID, res.Path)
	writeJSON(w, http.StatusOK, filesUpdateResponse{
		RootID:      res.RootID,
		Path:        res.Path,
		Size:        res.Size,
		ObjectToken: tok,
		ETag:        strongObjectETag(res.Version),
		ModTime:     time.Unix(0, res.Version.MtimeNs).UTC().Format(time.RFC3339Nano),
	})
}
