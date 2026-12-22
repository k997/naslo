package assembly

// files.go — files 读面 gateway 与 upload 网关的装配投影(naslo-qko 收敛,
// cmd/nasd(已退役,naslo-mht4)/surfaces.go 与 cmd/nasd-e2e/harness.go 的成片复制在此同源):
// 在真域 datapath(OpenRoot 钉扎的 *files.Root)与真域 UploadService 之上
// 实现 api 的网关小接口——NodeInfo/FileIdentity → api DTO 投影,typed
// 拒绝逐字透传,不 mock 文件系统。rootID 判定按注册根集(未注册 404,
// 不泄露目录存在性)。

import (
	"context"

	"naslo/internal/api"
	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// FileGateway 在真域 datapath 上实现 api.FileGateway 三方法。PreCheck 是
// 每个读方法开头的可选前置门(e2e harness 的 files 故障注入缝,与域
// UploadHooks 同款「故障经真实缝注入」纪律;生产装配恒 nil = 直通)。
// Identity() 语义:打开 fd 的 fstat(NX-0446 比较轴),不是 stat-by-path 值。
type FileGateway struct {
	Root   *files.Root
	RootID string
	// PreCheck 在三个方法各自入口先于 rootID 判定调用;非 nil 且返回
	// 错误时该次调用以该 typed 错误拒绝(生产恒 nil)。
	PreCheck func() error
}

func (g FileGateway) StatObject(_ context.Context, rootID, rel string) (api.ObjectInfo, api.ObjectIdentity, error) {
	if g.PreCheck != nil {
		if err := g.PreCheck(); err != nil {
			return api.ObjectInfo{}, api.ObjectIdentity{}, err
		}
	}
	if rootID != g.RootID {
		return api.ObjectInfo{}, api.ObjectIdentity{},
			errs.E(errs.CodeNotFound, "files: root is not registered", "rootId", rootID)
	}
	info, present, err := g.Root.Stat(rel)
	if err != nil {
		return api.ObjectInfo{}, api.ObjectIdentity{}, err
	}
	if !present {
		return api.ObjectInfo{}, api.ObjectIdentity{},
			errs.E(errs.CodeNotFound, "files: object does not exist", "path", rel)
	}
	return api.ObjectInfo{Name: info.Name, IsDir: info.IsDir, Size: info.Size,
			ModTime: jsonx.FormatTime(info.ModTime), MtimeNs: info.Identity.MtimeNs},
		api.ObjectIdentity{Dev: info.Identity.Dev, Ino: info.Identity.Ino, BtimeNs: info.Identity.BtimeNs}, nil
}

func (g FileGateway) OpenObject(_ context.Context, rootID, rel string) (api.ObjectHandle, error) {
	if g.PreCheck != nil {
		if err := g.PreCheck(); err != nil {
			return nil, err
		}
	}
	if rootID != g.RootID {
		return nil, errs.E(errs.CodeNotFound, "files: root is not registered", "rootId", rootID)
	}
	h, err := g.Root.Open(rel)
	if err != nil {
		return nil, err
	}
	// FileHandleAdapter 的 Identity() 是打开 fd 的 fstat(NX-0446 比较轴),
	// 不是 stat-by-path 值。
	return FileHandleAdapter{FileHandle: h}, nil
}

func (g FileGateway) ListDir(_ context.Context, rootID, rel, after string, limit int) (
	[]api.DirEntry, string, bool, api.ObjectIdentity, error) {
	if g.PreCheck != nil {
		if err := g.PreCheck(); err != nil {
			return nil, "", false, api.ObjectIdentity{}, err
		}
	}
	if rootID != g.RootID {
		return nil, "", false, api.ObjectIdentity{},
			errs.E(errs.CodeNotFound, "files: root is not registered", "rootId", rootID)
	}
	page, dirID, err := g.Root.ListDir(rel, after, limit)
	if err != nil {
		return nil, "", false, api.ObjectIdentity{}, err
	}
	out := make([]api.DirEntry, 0, len(page.Entries))
	for _, e := range page.Entries {
		out = append(out, api.DirEntry{
			Name: e.Name, IsDir: e.IsDir, Size: e.Size,
			ModTime: jsonx.FormatTime(e.ModTime),
			Dev:     e.Identity.Dev, Ino: e.Identity.Ino,
			MtimeNs: e.Identity.MtimeNs,
		})
	}
	return out, page.NextAfter, page.Complete,
		api.ObjectIdentity{Dev: dirID.Dev, Ino: dirID.Ino, BtimeNs: dirID.BtimeNs}, nil
}

// ListDirOrdered 实现 api.FileListSorter(naslo-nub6p):size/mtime 等非缺省
// 排序键走域的广义列面,typed 拒绝逐字透传。返回值第三位是页窗口边界的
// 排序键值(size/mtime 键的续页锚一半;名字键恒 0)。sort/order 词形由域
// 再校验(纵深防御),api 层已先行归一。
func (g FileGateway) ListDirOrdered(_ context.Context, rootID, rel, after string, afterValue int64, limit int, sort, order string) (
	[]api.DirEntry, string, int64, bool, api.ObjectIdentity, error) {
	if g.PreCheck != nil {
		if err := g.PreCheck(); err != nil {
			return nil, "", 0, false, api.ObjectIdentity{}, err
		}
	}
	if rootID != g.RootID {
		return nil, "", 0, false, api.ObjectIdentity{},
			errs.E(errs.CodeNotFound, "files: root is not registered", "rootId", rootID)
	}
	page, dirID, err := g.Root.ListDirOrdered(rel, after, afterValue, limit,
		files.ListSortKey(sort), files.ListSortOrder(order))
	if err != nil {
		return nil, "", 0, false, api.ObjectIdentity{}, err
	}
	out := make([]api.DirEntry, 0, len(page.Entries))
	for _, e := range page.Entries {
		out = append(out, api.DirEntry{
			Name: e.Name, IsDir: e.IsDir, Size: e.Size,
			ModTime: jsonx.FormatTime(e.ModTime),
			Dev:     e.Identity.Dev, Ino: e.Identity.Ino,
			MtimeNs: e.Identity.MtimeNs,
		})
	}
	return out, page.NextAfter, page.NextValue, page.Complete,
		api.ObjectIdentity{Dev: dirID.Dev, Ino: dirID.Ino, BtimeNs: dirID.BtimeNs}, nil
}

var _ api.FileListSorter = FileGateway{}

// FileHandleAdapter 把 *files.FileHandle 适配成 api.ObjectHandle:ReadAt/
// Size/Close 直接提升,Identity 投影为 api 的 dev/ino 对,Observe 投影域
// fstat 的完整版本证据(naslo-hgxs:下载面按 dev/ino/mtime/size 钉扎与复检)。
type FileHandleAdapter struct {
	*files.FileHandle
}

func (h FileHandleAdapter) Identity() api.ObjectIdentity {
	id := h.FileHandle.Identity()
	return api.ObjectIdentity{Dev: id.Dev, Ino: id.Ino}
}

func (h FileHandleAdapter) Observe() (api.ObjectVersion, error) {
	id, _, err := h.FileHandle.Observe()
	if err != nil {
		return api.ObjectVersion{}, err
	}
	return api.ObjectVersion{Dev: id.Dev, Ino: id.Ino, MtimeNs: id.MtimeNs, Size: id.Size}, nil
}

// UploadGatewayAdapter 在真域 UploadService 之上实现 api.UploadGateway
// 六方法(naslo-226;d1a #12 起含 Abort/Adjudicate):Create/Chunk/Commit/
// Get/Abort/Adjudicate 一一映射,domain UploadSession/ChunkResult/
// CommitResult → api DTO,typed 错误逐字透传(COMMIT_UNCERTAIN 的 503+
// 结果由 api 层呈现)。
type UploadGatewayAdapter struct {
	Svc *files.UploadService
}

func (a UploadGatewayAdapter) CreateUpload(ctx context.Context, principal, rootID, rel string, totalSize int64, digest string) (api.UploadSessionView, error) {
	u, err := a.Svc.Create(ctx, files.CreateUploadRequest{
		Principal: principal, RootID: rootID, Path: rel, TotalSize: totalSize, Digest: digest,
	})
	if err != nil {
		return api.UploadSessionView{}, err
	}
	return projectUploadSession(u), nil
}

func (a UploadGatewayAdapter) WriteChunk(ctx context.Context, principal, uid string, offset int64, digest string, body []byte) (api.UploadChunkReceipt, error) {
	r, err := a.Svc.Chunk(ctx, files.ChunkRequest{
		Principal: principal, UID: uid, Offset: offset, Digest: digest, Body: body,
	})
	if err != nil {
		return api.UploadChunkReceipt{}, err
	}
	return api.UploadChunkReceipt{UID: r.UID, Frontier: r.Frontier, State: r.State, Revision: r.Revision}, nil
}

func (a UploadGatewayAdapter) CommitUpload(ctx context.Context, principal, uid string, revision int64) (api.UploadCommitResult, error) {
	res, err := a.Svc.Commit(ctx, files.CommitRequest{
		Principal: principal, UID: uid, Revision: revision,
	})
	view := api.UploadCommitResult{UID: res.UID, State: res.State, RootID: res.RootID,
		PublishedPath: res.PublishedPath, Revision: res.Revision, Uncertain: res.Uncertain}
	if err != nil {
		return view, err
	}
	return view, nil
}

func (a UploadGatewayAdapter) GetUpload(ctx context.Context, principal, uid string) (api.UploadSessionView, error) {
	u, err := a.Svc.Get(ctx, principal, uid)
	if err != nil {
		return api.UploadSessionView{}, err
	}
	return projectUploadSession(u), nil
}

func (a UploadGatewayAdapter) AbortUpload(ctx context.Context, principal, uid string) (api.UploadSessionView, error) {
	u, err := a.Svc.Abort(ctx, principal, uid)
	if err != nil {
		return api.UploadSessionView{}, err
	}
	return projectUploadSession(u), nil
}

func (a UploadGatewayAdapter) AdjudicateUpload(ctx context.Context, principal, uid, decision string) (api.UploadSessionView, error) {
	u, err := a.Svc.Adjudicate(ctx, principal, uid, decision)
	if err != nil {
		return api.UploadSessionView{}, err
	}
	return projectUploadSession(u), nil
}

// projectUploadSession 是域 UploadSession → api.UploadSessionView 的逐字段
// 投影(DestRel 同现 Path 与 TargetPath:上传目标在两个视图位都被消费)。
func projectUploadSession(u files.UploadSession) api.UploadSessionView {
	return api.UploadSessionView{
		UID: u.UID, RootID: u.RootID, Path: u.DestRel, TotalSize: u.TotalSize, State: u.State,
		Frontier: u.Frontier, Revision: u.Revision, TargetPath: u.DestRel,
		LastCode: u.LastCode, LastReason: u.LastReason,
	}
}
