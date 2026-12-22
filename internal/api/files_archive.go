package api

// files_archive.go — session-bound archive operation and immutable download
// surface. The archive UID is only a locator; every request resolves the
// current session, owner, and member authorization before returning bytes.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"naslo/internal/errs"
)

type FilesArchiveItem struct {
	Path  string
	Dev   int64
	Ino   int64
	IsDir bool
}

type FilesArchiveSubmitRequest struct {
	Principal      string
	RootID         string
	Items          []FilesArchiveItem
	Format         string
	OutputMode     string
	OutputRootID   string
	OutputPath     string
	IdempotencyKey string
}

type FilesArchiveSubmission struct {
	UID           string `json:"uid"`
	OperationID   string `json:"operationId"`
	State         string `json:"state"`
	ProgressDone  int64  `json:"progressDone"`
	ProgressTotal int64  `json:"progressTotal"`
}

type FilesArchiveSnapshot struct {
	UID           string
	OperationID   string
	State         string
	ProgressDone  int64
	ProgressTotal int64
	Size          int64
	ETag          string
	Format        string
	OutputMode    string
	SavedPath     string
	Reader        io.ReaderAt
	Close         func() error
}

type FilesArchiveGateway interface {
	SubmitArchive(ctx context.Context, req FilesArchiveSubmitRequest) (FilesArchiveSubmission, error)
	OpenArchive(ctx context.Context, principal, uid string) (FilesArchiveSnapshot, error)
	SettleArchive(ctx context.Context, principal, uid string) (FilesArchiveSubmission, error)
}

type archiveCreateWireItem struct {
	Path        string `json:"path"`
	ObjectToken string `json:"objectToken"`
}

type archiveCreateWireRequest struct {
	RootID string                  `json:"rootId"`
	Items  []archiveCreateWireItem `json:"items"`
	Format string                  `json:"format"`
	Output struct {
		Mode   string `json:"mode"`
		RootID string `json:"rootId,omitempty"`
		Path   string `json:"path,omitempty"`
	} `json:"output"`
}

func (s *FilesService) handleArchiveCreate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req archiveCreateWireRequest
	if !decodeJSON(w, r, "files", &req, MaxFilesBodyBytes) {
		return
	}
	if !s.requireRoot(w, req.RootID) {
		return
	}
	// 输出根与源根同过虚拟聚合根词形门(403 先于授权门,files.go 契约;
	// save 模式携带可寻址根,download 模式域名已拒 RootID 非空)。
	if req.Output.RootID != "" && !s.requireRoot(w, req.Output.RootID) {
		return
	}
	if len(req.Items) == 0 {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid, "files: archive requires at least one selected item", "field", "items"))
		return
	}
	items := make([]FilesArchiveItem, 0, len(req.Items))
	for _, item := range req.Items {
		rel, err := normalizeReadPath(item.Path)
		if err != nil || rel == "" {
			if err == nil {
				err = errs.E(errs.CodeSchemaInvalid, "files: archive item path is required", "field", "items.path")
			}
			writeError(w, "files", err)
			return
		}
		if item.ObjectToken == "" {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid, "files: archive item requires an object token", "field", "items.objectToken"))
			return
		}
		claims, tokenErr := s.parseObjectToken(item.ObjectToken)
		if tokenErr != nil {
			writeError(w, "files", tokenErr)
			return
		}
		if claims.Root != req.RootID || claims.Path != rel {
			writeError(w, "files", errs.E(CodeObjectDrifted, "files: archive token does not match its selected path"))
			return
		}
		items = append(items, FilesArchiveItem{Path: rel, Dev: claims.Dev, Ino: claims.Ino, IsDir: claims.IsDir})
	}
	// 幂等键形状门(naslo-o37rq):与批族/purge/trash 统一的
	// MaxIdempotencyKeyBytes 纪律(在场即校验;域侧把键哈希进定长 uid,
	// 形状门防的是无界 header 的存储面)。
	idemKey := r.Header.Get("Idempotency-Key")
	if len(idemKey) > MaxIdempotencyKeyBytes {
		writeError(w, "files", errs.E(errs.CodeSchemaInvalid,
			"files: Idempotency-Key must be at most "+strconv.Itoa(MaxIdempotencyKeyBytes)+" bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return
	}
	submission, err := s.archives.SubmitArchive(r.Context(), FilesArchiveSubmitRequest{
		Principal: principal.UID, RootID: req.RootID, Items: items, Format: req.Format,
		OutputMode: req.Output.Mode, OutputRootID: req.Output.RootID, OutputPath: req.Output.Path,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		writeError(w, "files", err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusAccepted, submission)
}

func (s *FilesService) handleArchiveDownload(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	uid := r.PathValue("uid")
	streamReq := r
	if r.Method == http.MethodGet && s.streams != nil {
		var unregister func()
		var err error
		streamReq, unregister, err = trackRequestStream(r, s.streams, s.tokenHash, sessionToken(r), principal.UID)
		if err != nil {
			writeError(w, "files", err)
			return
		}
		defer unregister()
		current, err := s.sessions.ResolveSession(sessionToken(r), s.now())
		if err != nil {
			writeError(w, "files", err)
			return
		}
		if current.UID != principal.UID {
			writeError(w, "files", errs.E(errs.CodeUnauthorized, "files: session principal changed before archive streaming"))
			return
		}
	}
	snapshot, err := s.archives.OpenArchive(streamReq.Context(), principal.UID, uid)
	if err != nil {
		writeError(w, "files", err)
		return
	}
	if snapshot.Close != nil {
		defer func() { _ = snapshot.Close() }()
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Archive-Operation-Id", snapshot.OperationID)
	w.Header().Set("X-Archive-State", snapshot.State)
	w.Header().Set("X-Operation-Progress-Done", strconv.FormatInt(snapshot.ProgressDone, 10))
	w.Header().Set("X-Operation-Progress-Total", strconv.FormatInt(snapshot.ProgressTotal, 10))
	w.Header().Set("X-Archive-Output-Mode", snapshot.OutputMode)
	if snapshot.SavedPath != "" {
		w.Header().Set("X-Archive-Saved-Path", snapshot.SavedPath)
	}
	if snapshot.State != "succeeded" {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if snapshot.State == "queued" || snapshot.State == "running" {
			writeError(w, "files", errs.E(errs.CodeOperationInProgress, "files: archive generation is still in progress", "operationId", snapshot.OperationID))
		} else if snapshot.State == "interrupted" {
			writeError(w, "files", errs.E(errs.CodeOperationUncertain, "files: archive generation needs recovery observation", "operationId", snapshot.OperationID))
		} else {
			writeError(w, "files", errs.E(errs.CodeDependencyBlocked, fmt.Sprintf("files: archive operation ended in %s", snapshot.State), "operationId", snapshot.OperationID))
		}
		return
	}
	if snapshot.OutputMode == "save" {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		writeError(w, "files", errs.E(errs.CodeDependencyBlocked, "files: archive was saved to its Storage destination"))
		return
	}
	if snapshot.Reader == nil || snapshot.Close == nil || snapshot.Size < 0 || snapshot.ETag == "" {
		writeError(w, "files", errs.E(errs.CodeOperationUncertain, "files: archive download handle is incomplete"))
		return
	}
	w.Header().Set("ETag", snapshot.ETag)
	w.Header().Set("Accept-Ranges", "bytes")
	if snapshot.Format == "zip" {
		w.Header().Set("Content-Type", "application/zip")
	} else {
		w.Header().Set("Content-Type", "application/gzip")
	}
	ext := ".zip"
	if snapshot.Format == "tar.gz" {
		ext = ".tar.gz"
	}
	w.Header().Set("Content-Disposition", `attachment; filename="archive-`+uid+ext+`"`)
	if match := r.Header.Get("If-Match"); match != "" && !archiveIfMatch(match, snapshot.ETag) {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	rs := rangeSpec{kind: rangeNone}
	rangeHeader := r.Header.Get("Range")
	if ifRange := r.Header.Get("If-Range"); rangeHeader != "" && ifRange != "" && ifRange != snapshot.ETag {
		rangeHeader = ""
	}
	if rangeHeader != "" {
		var perr error
		rs, perr = parseRangeSpec(rangeHeader)
		if perr != nil {
			writeError(w, "files", perr)
			return
		}
		if rs.kind == rangeMulti {
			writeError(w, "files", errs.E(errs.CodeSchemaInvalid, "files: archive download accepts one byte range"))
			return
		}
	}
	start, end, rangeErr := rs.resolve(snapshot.Size)
	if rangeErr != nil {
		w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(snapshot.Size, 10))
		writeError(w, "files", rangeErr)
		return
	}
	length := int64(0)
	if snapshot.Size > 0 {
		length = end - start + 1
	}
	status := http.StatusOK
	if rs.kind == rangeSingle {
		status = http.StatusPartialContent
		w.Header().Set("Content-Range", "bytes "+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(end, 10)+"/"+strconv.FormatInt(snapshot.Size, 10))
	}
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	if r.Method == http.MethodHead {
		w.WriteHeader(status)
		return
	}
	w.WriteHeader(status)
	copyArchiveRange(streamReq.Context(), w, snapshot.Reader, start, length)
}

// handleArchiveRecover 触发一条 interrupted 归档的领域级重新观察/结算
// (naslo-i3wz(b);architecture.md §9「API 提供任务查询、取消及具体领域
// 的重新观察/恢复动作,不提供跳过证据的通用结算入口」):证据齐 → 结算
// succeeded 携带核实结果;证据不完整 → 重排续做(handler 恢复腿重建/
// 补齐);观察不可证 → typed 拒绝,行保持 interrupted。无请求体(动作在
// 路径里,trash confirm 同姿势);CSRF 由装配层 CSRFMiddleware 把守。
// 重放:恢复是证据型动作,重放零新效果(仅 interrupted 行可被作用);
// 终态行的 typed DEPENDENCY_BLOCKED 拒绝携带实际状态词,调用方据此区分
// 「我的恢复已结算」与「别的终态先落」——不引入 cancel 面的幂等账本
// (取消是效果型动作,账本是它的证据;这里的证据在 spool 里)。
func (s *FilesService) handleArchiveRecover(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	submission, err := s.archives.SettleArchive(r.Context(), principal.UID, r.PathValue("uid"))
	if err != nil {
		writeError(w, "files", err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, submission)
}

func archiveIfMatch(value, etag string) bool {
	for _, candidate := range strings.Split(value, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || candidate == etag {
			return true
		}
	}
	return false
}

func copyArchiveRange(ctx context.Context, dst io.Writer, src io.ReaderAt, off, remaining int64) {
	buf := make([]byte, streamBufferSize)
	for remaining > 0 {
		if ctx.Err() != nil {
			return
		}
		nwant := int64(len(buf))
		if remaining < nwant {
			nwant = remaining
		}
		n, err := src.ReadAt(buf[:int(nwant)], off)
		if n > 0 {
			written, werr := dst.Write(buf[:n])
			off += int64(written)
			remaining -= int64(written)
			if werr != nil || written != n {
				return
			}
		}
		if err != nil || n == 0 {
			return
		}
	}
}
