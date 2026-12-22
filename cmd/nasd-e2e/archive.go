//go:build linux

package main

// archive.go — e2e harness 的归档/操作面装配(naslo-unoi,naslo-ndr9(a)
// Playwright 真后端腿的装配事实)。
//
// harness 此前只装读面 files(files.go 头注释的组装清单);归档链路
// (api/files_archive.go 的 archive-create/GET-HEAD-recover 路由)与操作
// 读/取消面(api/operations.go)在装配缺席时不挂载——FilesService 对
// nil ArchiveGateway 不挂归档路由(无能力不显示入口),浏览器层的选择→
// 创建→HEAD 轮询→下载因此从未有真后端可走。本文件补齐与 cmd/nasd
// 生产装配同形状的三块:
//
//   - files.ArchiveService + operation.Runner(真生成、真中断/恢复语义、
//     原子发布),经投影适配器接进 api.FilesDeps.ArchiveGateway;
//   - /api/v1/operations 读/取消面(web 归档取消腿与终态观察的真实
//     依赖):读两腿直连域查询面,取消腿经 (principal,key)→uid 绑定
//     账本兑现幂等契约(与 cmd/nasd surfaces.go 的 operationsSurface
//     同形状——两个 main 包,类型投影各自落地);
//   - 归档授权罐头:harnessUploadAuthorizer 同纪律的单根 e2e 世界判定,
//     外加 archive_stall 的确定性停靠(见 faults.go 文件头)。
//
// 产品源码(internal/...)零改动;这里只是装配。

import (
	"context"
	"encoding/json"
	"sync"

	"naslo/internal/api"
	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/operation"
)

// harnessArchiveAuthorizer 实现 files.Authorizer 的 harness 罐头:单管理
// 员 e2e 世界,无逐根授权行事实可判(harnessUploadAuthorizer 同纪律),
// 判定词形与域调用序一致(files.read 成员/提交项、files.write 保存输出)。
// archive_stall 停靠:全链唯一带 ctx deadline 的授权调用是域 handle 的
// 成员授权(deadlineCtx = WithTimeout(ctx, MaxArchiveDuration));Submit、
// 冻结扫描与 OpenArchive 的授权都骑普通请求 ctx。据此只对 handler 的
// 授权调用停靠,直到 ctx 取消(浏览器取消腿的确定性停靠点,竞态为零:
// POST/HEAD 的授权调用永不命中)。
type harnessArchiveAuthorizer struct{ faults *faultState }

func (h harnessArchiveAuthorizer) Authorize(ctx context.Context, principal, action, rootID, rel string) error {
	if principal == "" || rootID != e2eRootID {
		return errs.E(errs.CodePermissionDenied, "files: archive authorization refused",
			"action", action, "rootId", rootID, "principal", principal)
	}
	switch action {
	case "files.read", "files.write":
	default:
		return errs.E(errs.CodePermissionDenied, "files: unexpected archive action", "action", action)
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline && h.faults.archiveStall() {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

// AuthorizeRoot 是根粒度每请求求值(naslo-df5ix):归档面以一次根段判定
// 替代逐成员全链。archive_stall 停靠词形不变:域 handle 的根段调用是
// 全链唯一携带 ctx deadline 的授权调用,停靠点仍只命中它。
func (h harnessArchiveAuthorizer) AuthorizeRoot(ctx context.Context, principal, action, rootID string) error {
	return h.Authorize(ctx, principal, action, rootID, "")
}

// harnessArchiveGateway 与 cmd/nasd 的 filesArchiveGatewayAdapter
// (surfaces.go)同形状:真域服务投影到 api.FilesArchiveGateway 端口。
type harnessArchiveGateway struct{ svc *files.ArchiveService }

func (a harnessArchiveGateway) SubmitArchive(ctx context.Context, req api.FilesArchiveSubmitRequest) (api.FilesArchiveSubmission, error) {
	items := make([]files.ArchiveItem, len(req.Items))
	for i, item := range req.Items {
		items[i] = files.ArchiveItem{Path: item.Path, Dev: item.Dev, Ino: item.Ino, IsDir: item.IsDir}
	}
	op, uid, err := a.svc.Submit(ctx, files.ArchiveRequest{
		Principal: req.Principal, RootID: req.RootID, Items: items, Format: req.Format,
		Output:         files.ArchiveOutput{Mode: req.OutputMode, RootID: req.OutputRootID, Path: req.OutputPath},
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return api.FilesArchiveSubmission{}, err
	}
	return api.FilesArchiveSubmission{UID: uid, OperationID: op.ID, State: string(op.State),
		ProgressDone: op.ProgressDone, ProgressTotal: op.ProgressTotal}, nil
}

func (a harnessArchiveGateway) OpenArchive(ctx context.Context, principal, uid string) (api.FilesArchiveSnapshot, error) {
	snapshot, err := a.svc.OpenArchive(ctx, principal, uid)
	if err != nil {
		return api.FilesArchiveSnapshot{}, err
	}
	return api.FilesArchiveSnapshot{UID: snapshot.UID, OperationID: snapshot.OperationID, State: snapshot.State,
		ProgressDone: snapshot.Done, ProgressTotal: snapshot.Total, Size: snapshot.Size, ETag: snapshot.ETag,
		Format: snapshot.Format, OutputMode: snapshot.OutputMode, SavedPath: snapshot.SavedPath,
		Reader: snapshot.Reader, Close: snapshot.Close}, nil
}

func (a harnessArchiveGateway) SettleArchive(ctx context.Context, principal, uid string) (api.FilesArchiveSubmission, error) {
	op, err := a.svc.SettleArchive(ctx, principal, uid)
	if err != nil {
		return api.FilesArchiveSubmission{}, err
	}
	return api.FilesArchiveSubmission{UID: uid, OperationID: op.ID, State: string(op.State),
		ProgressDone: op.ProgressDone, ProgressTotal: op.ProgressTotal}, nil
}

// harnessCancelLedger 是取消面的 (principal, key) → operation uid 绑定账本,
// 与 cmd/nasd 的 cancelLedger(surfaces.go)同契约:首次取消执行后记绑定;
// 同键同 uid 重放已录行;同键异 uid IDEMPOTENCY_KEY_REUSED。
type harnessCancelLedger struct {
	mu      sync.Mutex
	binding map[string]string
}

func newHarnessCancelLedger() *harnessCancelLedger {
	return &harnessCancelLedger{binding: map[string]string{}}
}

func harnessCancelLedgerKey(principal, key string) string { return principal + "\x00" + key }

func (l *harnessCancelLedger) lookup(principal, key string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	uid, ok := l.binding[harnessCancelLedgerKey(principal, key)]
	return uid, ok
}

func (l *harnessCancelLedger) record(principal, key, uid string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.binding[harnessCancelLedgerKey(principal, key)] = uid
}

// harnessOperationsSurface 实现 api.OperationsSurface(与 cmd/nasd 的
// operationsSurface 同形状:读两腿直连域查询面,取消腿经绑定账本;
// naslo-gzhd 属主鉴别同判——Admin 全量,普通会话只见/只能取消自身
// 提交行,「存在但非属主」与未知 uid 同答 NOT_FOUND)。
type harnessOperationsSurface struct {
	store  *operation.Store
	runner *operation.Runner
	ledger *harnessCancelLedger
}

func (s harnessOperationsSurface) ListOperations(ctx context.Context, scope api.OperationsScope, q api.OperationListQuery) ([]api.OperationView, bool, error) {
	subject := ""
	if !scope.Admin {
		subject = scope.Subject
	}
	ops, hasMore, err := s.store.ListOperations(ctx, operation.ListQuery{
		Kind:           q.Kind,
		State:          operation.State(q.State),
		Limit:          q.Limit,
		AfterCreatedAt: q.AfterCreatedAt,
		AfterID:        q.AfterID,
		Subject:        subject,
	})
	if err != nil {
		return nil, false, err
	}
	out := make([]api.OperationView, len(ops))
	for i, op := range ops {
		out[i] = harnessProjectOperationRow(op)
	}
	return out, hasMore, nil
}

func (s harnessOperationsSurface) GetOperation(ctx context.Context, scope api.OperationsScope, uid string) (api.OperationView, error) {
	op, err := s.store.Get(ctx, uid)
	if err != nil {
		return api.OperationView{}, err
	}
	if !(scope.Admin || op.Subject == scope.Subject) {
		return api.OperationView{}, errs.E(errs.CodeNotFound, "operation "+uid+" not found")
	}
	return harnessProjectOperationRow(op), nil
}

// ConfirmOperation 确认一条 DANGEROUS 操作(naslo-tijz:files.delete 批的
// 确认门;与 cmd/nasd operationsSurface 同判——属主鉴别 + 域 Runner.Confirm)。
func (s harnessOperationsSurface) ConfirmOperation(ctx context.Context, scope api.OperationsScope, uid string) (api.OperationView, error) {
	op, err := s.store.Get(ctx, uid)
	if err != nil {
		return api.OperationView{}, err
	}
	if !(scope.Admin || op.Subject == scope.Subject) {
		return api.OperationView{}, errs.E(errs.CodeNotFound, "operation "+uid+" not found")
	}
	confirmed, err := s.runner.Confirm(ctx, uid)
	if err != nil {
		return api.OperationView{}, err
	}
	return harnessProjectOperationRow(confirmed), nil
}

func (s harnessOperationsSurface) CancelOperation(ctx context.Context, scope api.OperationsScope, uid, key string) (api.OperationView, error) {
	// 幂等账本先于属主鉴别(与 cmd/nasd operationsSurface 同判:账本只录
	// 过属主鉴权通过后的成功取消);首次执行腿做属主鉴别(零效应拒绝)。
	if bound, ok := s.ledger.lookup(scope.Subject, key); ok {
		if bound != uid {
			return api.OperationView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"operations: idempotency key was already used for a different operation request",
				"operation", bound)
		}
		op, err := s.store.Get(ctx, uid)
		if err != nil {
			return api.OperationView{}, err
		}
		return harnessProjectOperationRow(op), nil
	}
	op, err := s.store.Get(ctx, uid)
	if err != nil {
		return api.OperationView{}, err
	}
	if !(scope.Admin || op.Subject == scope.Subject) {
		return api.OperationView{}, errs.E(errs.CodeNotFound, "operation "+uid+" not found")
	}
	cancelled, err := s.runner.Cancel(ctx, uid)
	if err != nil {
		return api.OperationView{}, err
	}
	s.ledger.record(scope.Subject, key, uid)
	return harnessProjectOperationRow(cancelled), nil
}

// harnessProjectOperationRow 是 operation.Operation → api.OperationView 的
// 逐字段投影(cmd/nasd surfaces.go projectOperationRow 同形状)。
func harnessProjectOperationRow(op operation.Operation) api.OperationView {
	var result json.RawMessage
	if op.State.Terminal() {
		result = op.Result
	}
	return api.OperationView{
		UID:           op.ID,
		Kind:          op.Kind,
		Target:        op.Target,
		State:         string(op.State),
		Danger:        string(op.Danger),
		Confirm:       string(op.Confirm),
		ProgressDone:  op.ProgressDone,
		ProgressTotal: op.ProgressTotal,
		Result:        result,
		ErrorMessage:  op.ErrorMessage,
		CreatedAt:     op.CreatedAt,
		StartedAt:     op.StartedAt,
		FinishedAt:    op.FinishedAt,
		UpdatedAt:     op.UpdatedAt,
	}
}
