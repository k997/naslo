package main

// files_write.go — 写面补线(naslo-kid8):写动词族(mkdir/create/rename/
// delete/update 与 move/copy/batch)在 e2e 实例此前整族缺席——FilesDeps.
// WriteGateway/BatchGateway 未接线,路由按「无能力不显示入口」纪律不存在
// (internal/api/files.go 条件挂载)。Web 文档面保存(naslo-98xy)与既有写
// 动词因此不可达,files 族 e2e 无法覆盖任何写路径。本文件按 harness 单根
// 罐头补线:域 files.Service 之上的传输投影(typed 拒绝逐字透传,判定全
// 在域),授权词形与 upload 面同款(principal 非空 + files.write/move/
// delete + e2e 根;生产是 filesAuthorizer 四级链),审计用 no-op(trash
// 审计不进 e2e 断言面;与 api 包测试夹具同形状)。

import (
	"context"
	"database/sql"

	"naslo/internal/api"
	"naslo/internal/domain/files"
	"naslo/internal/errs"
)

// filesWriteActionRefuse 是写面授权的动作词词汇(与域内 write_ops.go 一致)。
func harnessWriteActions() map[string]bool {
	return map[string]bool{
		"files.write": true, "files.move": true, "files.delete": true,
		// 回收站个人对象动词(naslo-5ms8):submit 按路径判权入站,
		// restore 按条目 OriginRel 判权回原位。
		"files.trash": true, "files.restore": true,
	}
}

type harnessWriteAuthorizer struct {
	// rootIDs 与 files 根寻址同集(naslo-5ms8):vault ledger uid 上的
	// 读写与回收站动词和 spc-e2e 同权(同一视根,单管理员 e2e 世界)。
	rootIDs map[string]struct{}
}

func (a harnessWriteAuthorizer) Authorize(_ context.Context, principal, action, rootID, _ string) error {
	if !harnessWriteActions()[action] {
		return errs.E(errs.CodePermissionDenied, "files: unexpected write action", "action", action)
	}
	_, known := a.rootIDs[rootID]
	if principal == "" || !known {
		return errs.E(errs.CodePermissionDenied, "files: write authorization refused", "action", action, "rootId", rootID)
	}
	return nil
}

// AuthorizeRoot 根粒度每请求求值(naslo-df5ix):与逐路径判定同一词形。
func (a harnessWriteAuthorizer) AuthorizeRoot(_ context.Context, principal, action, rootID string) error {
	return a.Authorize(context.Background(), principal, action, rootID, "")
}

type harnessAuditEmitter struct{}

func (harnessAuditEmitter) AppendTrashAuditTx(context.Context, *sql.Tx, files.TrashAuditEvent) error {
	return nil
}

// harnessFilesWriteGateway 实现 api.FilesWriteGateway:同步单对象动词 +
// 条件覆盖写(naslo-98xy)的传输投影。版本身份(files.FileIdentity ↔
// api.ObjectVersion)逐字段同构,适配零判定。
type harnessFilesWriteGateway struct{ svc *files.Service }

func (a harnessFilesWriteGateway) Mkdir(ctx context.Context, principal, rootID, rel string) (api.FilesWriteResult, error) {
	res, err := a.svc.Mkdir(ctx, principal, rootID, rel)
	return harnessProjectWriteResult(res), err
}

func (a harnessFilesWriteGateway) CreateFile(ctx context.Context, principal, rootID, rel string) (api.FilesWriteResult, error) {
	res, err := a.svc.CreateFile(ctx, principal, rootID, rel)
	return harnessProjectWriteResult(res), err
}

func (a harnessFilesWriteGateway) Rename(ctx context.Context, principal, rootID, srcRel, dstRel string) (api.FilesWriteResult, error) {
	res, err := a.svc.Rename(ctx, principal, rootID, srcRel, dstRel)
	return harnessProjectWriteResult(res), err
}

func (a harnessFilesWriteGateway) Delete(ctx context.Context, principal, rootID, rel string) (api.FilesWriteResult, error) {
	res, err := a.svc.Delete(ctx, principal, rootID, rel)
	return harnessProjectWriteResult(res), err
}

func (a harnessFilesWriteGateway) UpdateFile(ctx context.Context, principal, rootID, rel string, content []byte, expect *api.ObjectVersion) (api.FilesUpdateResult, error) {
	var domainExpect *files.FileIdentity
	if expect != nil {
		v := files.FileIdentity{Dev: expect.Dev, Ino: expect.Ino, MtimeNs: expect.MtimeNs, Size: expect.Size}
		domainExpect = &v
	}
	res, err := a.svc.UpdateFile(ctx, principal, rootID, rel, content, domainExpect)
	if err != nil {
		return api.FilesUpdateResult{}, err
	}
	return api.FilesUpdateResult{
		RootID:  res.RootID,
		Path:    res.Path,
		Size:    res.Size,
		Version: api.ObjectVersion{Dev: res.Version.Dev, Ino: res.Version.Ino, MtimeNs: res.Version.MtimeNs, Size: res.Version.Size},
	}, nil
}

func harnessProjectWriteResult(res files.WriteResult) api.FilesWriteResult {
	return api.FilesWriteResult{RootID: res.RootID, Path: res.Path, SrcPath: res.SrcPath, IsDir: res.IsDir, Size: res.Size}
}

// harnessFilesBatchGateway 实现 api.FilesBatchGateway(move/copy/batch 的
// 202 Operation 视图;域事实经 api.OperationView 投影)。
type harnessFilesBatchGateway struct{ svc *files.Service }

func (a harnessFilesBatchGateway) SubmitBatch(ctx context.Context, principal string, req api.FilesBatchSubmitRequest) (api.OperationView, error) {
	items := make([]files.Item, len(req.Items))
	for i, item := range req.Items {
		items[i] = files.Item{Src: item.Src, Dst: item.Dst}
	}
	op, err := a.svc.Submit(ctx, files.BatchRequest{
		Kind: req.Kind, Principal: principal, RootID: req.RootID, DstRootID: req.DstRootID,
		Items: items, IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return api.OperationView{}, err
	}
	return api.OperationView{UID: op.ID, Kind: op.Kind, Target: op.Target, State: string(op.State),
		Danger: string(op.Danger), Confirm: string(op.Confirm), CreatedAt: op.CreatedAt}, nil
}
