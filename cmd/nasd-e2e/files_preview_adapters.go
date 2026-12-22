package main

// files_preview_adapters.go — files 预览面的 harness 侧适配器
// (naslo-d9x.8 连带,naslo-b6o 集成轮补齐:预览面成为 FilesDeps 必填依赖后,
// harness 与生产装配同链 fail-closed)。
//
// 与生产装配(cmd/nasd content_wiring.go)的关系:harness 是单管理员 e2e
// 世界,fileGateway 的读路径本就无逐路径授权(会话门是唯一边界),故预览面
// 的逐请求 files.read 门按同一信任模型收窄:已认证主体 + 既有词汇 + 非空
// 路径才放行。生产世界的逐路径判定链是 contentAuthorizer(faccessat 内核
// 腿),两个世界各自诚实、不互相伪装——harness 不伪造逐路径判定。
//
// PreviewSurface 投影与 cmd/nasd previewSurface 同形:域 PreviewEngine 四
// 动词逐字段搬运,typed 拒绝零改写;Config 走域缺省,VideoPreview 恒 false
// (本构建无宿主视频能力探测缝,能力应答如实"不支持")。

import (
	"context"

	"naslo/internal/api"
	"naslo/internal/domain/content"
	"naslo/internal/errs"
)

var (
	_ api.PreviewSurface      = harnessPreviewSurface{}
	_ api.FilesReadAuthorizer = harnessReadAuthorizer{}
)

func newHarnessPreviewEngine() (*content.PreviewEngine, error) {
	return content.NewPreviewEngine(content.PreviewConfig{})
}

// harnessPreviewSurface 实现 api.PreviewSurface(逐字段投影,cmd/nasd
// previewSurface 同形)。
type harnessPreviewSurface struct {
	engine *content.PreviewEngine
}

func (p harnessPreviewSurface) Capabilities() api.PreviewCapabilities {
	c := p.engine.Capabilities()
	return api.PreviewCapabilities{
		Preview:   api.PreviewKindCaps{Image: c.ImagePreview, Text: c.TextPreview, Video: c.VideoPreview},
		Thumbnail: api.ThumbnailKindCaps{Image: c.ImageThumbnail},
		Limits: api.PreviewLimits{
			MaxPreviewBytes:         c.MaxPreviewBytes,
			MaxTextSampleBytes:      c.MaxTextSampleBytes,
			MaxThumbnailSourceBytes: c.MaxThumbnailSourceBytes,
		},
	}
}

func (p harnessPreviewSurface) Classify(ctx context.Context, src api.PreviewSource) (api.PreviewKind, string, error) {
	kind, mime, err := p.engine.Classify(ctx, content.PreviewSource{Size: src.Size, ReadAt: src.ReadAt})
	if err != nil {
		return "", "", err
	}
	return api.PreviewKind(kind), mime, nil
}

func (p harnessPreviewSurface) Thumbnail(ctx context.Context, src api.PreviewSource) ([]byte, error) {
	return p.engine.Thumbnail(ctx, content.PreviewSource{Size: src.Size, ReadAt: src.ReadAt})
}

func (p harnessPreviewSurface) TextSample(ctx context.Context, src api.PreviewSource) ([]byte, error) {
	return p.engine.TextSample(ctx, content.PreviewSource{Size: src.Size, ReadAt: src.ReadAt})
}

// harnessRootsSource 实现 api.FilesRootsSource(naslo-oivm.2 根列表退役的
// harness 机械连带)。ids[0] 是窗口默认根(既有 spec 的次序契约);vault
// 的 ledger uid 随行(naslo-5ms8:回收站策略锚定 ledger 空间,files 与
// 共享文件夹面必须寻址同一空间)。harness 是单管理员 e2e 世界,无逐根
// 授权行事实可判(生产 EffectiveStorageRW 投影在 cmd/nasd
// storageRootsSource)。
type harnessRootsSource struct {
	entries []api.FilesRootEntry
}

func (s harnessRootsSource) ListRoots(_ context.Context, _ string) ([]api.FilesRootEntry, error) {
	return append([]api.FilesRootEntry{}, s.entries...), nil
}

// harnessRootResolver 实现 files.RootResolver(naslo-oivm.3 写面根寻址缝
// 的 harness 罐头):ids 集合内的 rootId 恒答同一视根路径(spc-e2e 与
// vault 种子绑定同一路径,storage_seed.go);其余 typed NOT_FOUND,与生产
// 缝同词形。双 id 是回收站旅程的寻址前提:策略锚 vault(naslo-5ms8),
// files 读写直接以 vault 寻址同一目录。
type harnessRootResolver struct {
	rootIDs map[string]struct{}
	path    string
}

func (r harnessRootResolver) RootPath(_ context.Context, rootID string) (string, error) {
	_, ok := r.rootIDs[rootID]
	if !ok || r.path == "" {
		return "", errs.E(errs.CodeNotFound, "files: root is not addressable", "rootId", rootID)
	}
	return r.path, nil
}

func (r harnessRootResolver) RootPaths(_ context.Context) (map[string]string, error) {
	if r.path == "" {
		return map[string]string{}, nil
	}
	out := make(map[string]string, len(r.rootIDs))
	for id := range r.rootIDs {
		out[id] = r.path
	}
	return out, nil
}

// harnessReadAuthorizer 实现 api.FilesReadAuthorizer(读面 list/stat/read
// + preview 共用):会话门已解析出的主体 + files.read 词汇才放行;空主体/
// 异词汇 fail-closed。词形带 rootID(naslo-cqq9:判定词形与生产同形),但
// harness 是单管理员 e2e 世界,无逐根授权行事实可判——rootID 只随词形
// 携带,不做第二套裁决(生产判定链在 cmd/nasd filesReadAuthorizer)。
// rel 可为空——view 根列举(list path="")是读面的合法动词。
type harnessReadAuthorizer struct{}

func (harnessReadAuthorizer) Authorize(_ context.Context, principal, action, _, _ string) error {
	if principal == "" {
		return errs.E(errs.CodePermissionDenied, "files: read face requires an authenticated principal")
	}
	if action != api.FilesReadAction {
		return errs.E(errs.CodePermissionDenied, "files: unexpected read action", "action", action)
	}
	return nil
}

// harnessUploadAuthorizer mirrors the Storage-root authorization port for the
// single-root e2e fixture. Production uses filesAuthorizer with the live
// EffectiveStorageRW calculation.
type harnessUploadAuthorizer struct{}

func (harnessUploadAuthorizer) Authorize(_ context.Context, principal, action, rootID, _ string) error {
	if principal == "" || action != "files.write" || rootID != e2eRootID {
		return errs.E(errs.CodePermissionDenied, "files: upload authorization refused", "action", action, "rootId", rootID)
	}
	return nil
}

// AuthorizeRoot 根粒度每请求求值(naslo-df5ix):与逐路径判定同一词形。
func (harnessUploadAuthorizer) AuthorizeRoot(_ context.Context, principal, action, rootID string) error {
	return harnessUploadAuthorizer{}.Authorize(context.Background(), principal, action, rootID, "")
}
