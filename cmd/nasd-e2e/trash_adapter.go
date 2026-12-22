//go:build linux

package main

// trash_adapter.go — 回收站面的 harness 适配器(naslo-5ms8):api.TrashSurface
// 在 files.Service 之上闭合,逐字段投影与 contentcore/trashSurface 同形
// (cmd 包 main 不可 import contentcore,e2e 自持一份;folder 枚举腿的
// 授权门/过滤/排序与生产装配同词,投影复用 assembly.ProjectFolder——
// contentcore 同款)。逐主体授权过滤(naslo-jalr)是装配义务:
// EffectiveStorageRW 覆盖集过滤,admin 全见,求值失败 fail-closed 上抛。

import (
	"context"
	"encoding/json"
	"sort"

	"naslo/internal/api"
	"naslo/internal/assembly"
	"naslo/internal/domain/files"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
)

type trashSurfaceAdapter struct {
	svc    *files.Service
	db     *sqlite.DB
	runner *operation.Runner
}

func (t trashSurfaceAdapter) ActiveEntries(ctx context.Context, principal string) ([]api.TrashEntryView, error) {
	covered, err := storage.EffectiveStorageRW(ctx, t.db, principal)
	if err != nil {
		return nil, err
	}
	rows, err := t.svc.ActiveTrashEntries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.TrashEntryView, 0, len(rows))
	for _, r := range rows {
		if _, ok := covered[r.RootID]; !ok {
			continue
		}
		out = append(out, projectTrashRecord(r))
	}
	return out, nil
}

func (t trashSurfaceAdapter) ExpiryCandidates(ctx context.Context, principal string) ([]api.TrashCandidateView, error) {
	covered, err := storage.EffectiveStorageRW(ctx, t.db, principal)
	if err != nil {
		return nil, err
	}
	rows, err := t.svc.ExpiryCandidates(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.TrashCandidateView, 0, len(rows))
	for _, r := range rows {
		if _, ok := covered[r.RootID]; !ok {
			continue
		}
		out = append(out, api.TrashCandidateView{
			UID: r.UID, FolderUID: r.FolderUID, RootID: r.RootID, OriginRel: r.OriginRel,
			DeletedAt: r.DeletedAt, RetentionUntil: r.RetentionUntil,
		})
	}
	return out, nil
}

// TrashFolders 枚举一个空间下「已启用回收站」的共享目录,按主体有效授权
// 过滤(naslo-atbqu,与 contentcore/trashSurface.TrashFolders 同词同序:
// AuthorizeStorageRW 门 → EnabledTrashPolicies ∪ sharing.ListFolders →
// SpaceUID 归属 + 锚空间一致的启用行过滤 → 名/uid 确定性序)。
func (t trashSurfaceAdapter) TrashFolders(ctx context.Context, principal, rootID string) ([]api.FolderView, error) {
	if err := storage.AuthorizeStorageRW(ctx, t.db, principal, rootID); err != nil {
		return nil, err
	}
	policies, err := t.svc.EnabledTrashPolicies(ctx)
	if err != nil {
		return nil, err
	}
	folders, err := sharing.ListFolders(ctx, t.db)
	if err != nil {
		return nil, err
	}
	enabled := make(map[string]string, len(policies))
	for _, p := range policies {
		enabled[p.FolderUID] = p.SpaceUID
	}
	out := make([]api.FolderView, 0, len(folders))
	for _, f := range folders {
		if f.SpaceUID != rootID || enabled[f.UID] != rootID {
			continue
		}
		out = append(out, assembly.ProjectFolder(f))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].UID < out[j].UID
	})
	return out, nil
}

func (t trashSurfaceAdapter) Submit(ctx context.Context, principal, folderUID, rootID, path string) (api.TrashEntryView, error) {
	rec, err := t.svc.SubmitTrash(ctx, files.TrashRequest{Principal: principal, FolderUID: folderUID, RootID: rootID, Path: path})
	if err != nil {
		return api.TrashEntryView{}, err
	}
	return projectTrashRecord(rec), nil
}

// SubmitBatch 投影域批量入站(kind files.trash.batch;与
// contentcore/trashSurface.SubmitBatch 同形)。
func (t trashSurfaceAdapter) SubmitBatch(ctx context.Context, principal, folderUID, rootID string, paths []string, idempotencyKey string) (api.TrashPurgeView, error) {
	op, err := t.svc.SubmitTrashBatch(ctx, files.TrashBatchRequest{
		Principal: principal, FolderUID: folderUID, RootID: rootID,
		Paths: paths, IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return api.TrashPurgeView{}, err
	}
	return projectPurgeOperation(op), nil
}

func (t trashSurfaceAdapter) Restore(ctx context.Context, principal, uid string) (api.TrashEntryView, error) {
	rec, err := t.svc.RestoreTrash(ctx, principal, uid)
	if err != nil {
		return api.TrashEntryView{}, err
	}
	return projectTrashRecord(rec), nil
}

func (t trashSurfaceAdapter) EnablePolicy(ctx context.Context, actor, folderUID, spaceUID, anchorRel string) error {
	return t.svc.EnableTrash(ctx, folderUID, spaceUID, anchorRel, actor)
}

func (t trashSurfaceAdapter) DisablePolicy(ctx context.Context, actor, folderUID string) error {
	return t.svc.DisableTrash(ctx, folderUID, actor)
}

func (t trashSurfaceAdapter) SubmitPurge(ctx context.Context, principal, idempotencyKey string) (api.TrashPurgeView, error) {
	op, err := t.svc.SubmitPurge(ctx, principal, idempotencyKey)
	if err != nil {
		return api.TrashPurgeView{}, err
	}
	return projectPurgeOperation(op), nil
}

func (t trashSurfaceAdapter) ConfirmPurge(ctx context.Context, actor, uid string) (api.TrashPurgeView, error) {
	op, err := t.svc.ConfirmPurge(ctx, actor, uid)
	if err != nil {
		return api.TrashPurgeView{}, err
	}
	return projectPurgeOperation(op), nil
}

// projectTrashRecord 是域 TrashRecord → api.TrashEntryView 的客户端相关
// 子集投影(slot 布局/inode 锚不上 wire——api 裁决)。
func projectTrashRecord(r files.TrashRecord) api.TrashEntryView {
	return api.TrashEntryView{
		UID: r.UID, FolderUID: r.FolderUID, RootID: r.RootID, Principal: r.Principal,
		OriginRel: r.OriginRel, State: r.State,
		DeletedAt: r.DeletedAt, RetentionUntil: r.RetentionUntil,
		ErrorCode: r.ErrorCode, ErrorReason: r.ErrorReason, UpdatedAt: r.UpdatedAt,
	}
}

// projectPurgeOperation 是 operation.Operation → api.TrashPurgeView 的
// 逐字段投影(Result 只在终态携带)。
func projectPurgeOperation(op operation.Operation) api.TrashPurgeView {
	var result json.RawMessage
	if op.State.Terminal() {
		result = op.Result
	}
	return api.TrashPurgeView{
		UID: op.ID, Kind: op.Kind, Target: op.Target,
		State: string(op.State), Danger: string(op.Danger), Confirm: string(op.Confirm),
		ErrorMessage: op.ErrorMessage, Result: result,
	}
}

// dualRootFileGateway 把 vault ledger uid 的读调用翻译到 e2eRootID(同一
// 视根,rel 不变)——回收站旅程以 vault 寻址 files 读面的寻址前提
// (naslo-5ms8;生产缝是 storageRootsResolver 的绑定行,无此翻译)。
type dualRootFileGateway struct {
	inner api.FileGateway
	from  string
}

func (g dualRootFileGateway) mapID(rootID string) string {
	if rootID == g.from {
		return e2eRootID
	}
	return rootID
}

func (g dualRootFileGateway) StatObject(ctx context.Context, rootID, rel string) (api.ObjectInfo, api.ObjectIdentity, error) {
	return g.inner.StatObject(ctx, g.mapID(rootID), rel)
}

func (g dualRootFileGateway) OpenObject(ctx context.Context, rootID, rel string) (api.ObjectHandle, error) {
	return g.inner.OpenObject(ctx, g.mapID(rootID), rel)
}

func (g dualRootFileGateway) ListDir(ctx context.Context, rootID, rel, after string, limit int) (
	[]api.DirEntry, string, bool, api.ObjectIdentity, error,
) {
	return g.inner.ListDir(ctx, g.mapID(rootID), rel, after, limit)
}
