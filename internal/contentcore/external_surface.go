package contentcore

// external_surface.go — 外部仓库传输面的消费者侧适配器(naslo-dpt.4 挂载
// 票;internal/api/externalrepo.go 的 ExternalSurface 消费者小接口在本组
// 合根闭合,archtest 规则 (e):api 不 import 业务领域,域事实经小接口进
// 入,投影逐字段搬运,typed 拒绝逐字透传)。
//
// 装配形状(snapshot_wiring.go 同款):
//   - 域面是 *protection.Service(登记验证先行/密封/浏览/恢复门序全部
//     住在域,本面零复制语义);引擎/密封/登记簿三件在 externalwiring.go,
//     EnableExternalRepos 接线在 wiring.go 备份块。
//   - 登记幂等由组合根持 (principal, key) 进程内账本,覆盖语义请求全量
//     (含口令的单向哈希);恢复提交则把 (principal, key) 的稳定摘要、原始
//     请求摘要和预览写入 operation 持久行,进程重启后先按 operation 键
//     接回原结局,不重新观察已变化目标。两面异请求都 typed
//     IDEMPOTENCY_KEY_REUSED;失败不绑定键。verify/delete/preview 无键。
//   - 投影零逻辑:域视图 → api 视图逐字段搬运,时间为 jsonx 定宽 UTC,
//     operation 行按终态纪律携带 Result(projectOperationRow 同款);
//     密封凭据引用只留在域和组合根内部,不进入公开投影。

import (
	"context"
	"encoding/json"
	"sync"

	"naslo/internal/api"
	"naslo/internal/domain/protection"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
)

// externalRecord 是外部面账本的一行:已录请求形状哈希 + 已录结局(登记
// 与恢复提交二选一,零值腿 = 未录)。
type externalRecord struct {
	reqHash  string
	register api.ExternalRepoView
}

// externalLedger keeps registration replay receipts in process. Restore
// submission receipts live in the durable operation row, whose creation is
// the atomic persistence point for both the operation and its response echo.
type externalLedger struct {
	mu      sync.Mutex
	binding map[string]externalRecord
	// order 是逐主体的绑定键 FIFO(有界淘汰的次序证据)。
	order map[string][]string
}

func newExternalLedger() *externalLedger {
	return &externalLedger{
		binding: map[string]externalRecord{},
		order:   map[string][]string{},
	}
}

func (l *externalLedger) lookup(principal, key string) (externalRecord, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.binding[principal+"\x00"+key]
	return rec, ok
}

// externalLedgerPerPrincipalBound 是单主体绑定配额(naslo-8gd6,与
// cancelLedger 的 naslo-5y6b 同族同判定):账本只增不减时,已认证主体可
// 对外接仓库登记换新幂等键循环提交,线性刷大常驻内存(纯累积型弱 DoS);
// 且行体是整份应答视图,比 cancelLedger 的 uid 字符串大得多。逐主体
// FIFO 淘汰最老绑定——诚实重放发生在原调用后的短窗内,被淘汰的键重走
// 完整首次腿(域登记+账本),语义不变;非持久化边界维持 surfaces.go 文
// 件头既有声明。
const externalLedgerPerPrincipalBound = 128

func (l *externalLedger) record(principal, key string, rec externalRecord) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := principal + "\x00" + key
	if _, exists := l.binding[k]; !exists {
		q := append(l.order[principal], k)
		if len(q) > externalLedgerPerPrincipalBound {
			delete(l.binding, q[0])
			q = q[1:]
		}
		l.order[principal] = q
	}
	l.binding[k] = rec
}

// externalSurface 实现 api.ExternalSurface:读面/验证/删除/浏览/预览直接
// 投影域动词,登记经 externalLedger,恢复提交经持久 operation 键。
type externalSurface struct {
	svc        *protection.Service
	ledger     *externalLedger
	operations *operation.Store
}

func (s externalSurface) ListExternalRepos(ctx context.Context) ([]api.ExternalRepoView, error) {
	rows, err := s.svc.ListExternalRepos(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.ExternalRepoView, len(rows))
	for i, r := range rows {
		out[i] = projectExternalRepoEntry(r)
	}
	return out, nil
}

func (s externalSurface) RegisterExternalRepo(ctx context.Context, principal, idempotencyKey, engine, location, password, s3AccessKeyID, s3SecretKey string) (api.ExternalRepoView, error) {
	hash, err := canonicalRequestHash(struct {
		Engine        string `json:"engine"`
		Location      string `json:"location"`
		Password      string `json:"password"`
		S3AccessKeyID string `json:"s3AccessKeyID"`
		S3SecretKey   string `json:"s3SecretAccessKey"`
	}{engine, location, password, s3AccessKeyID, s3SecretKey})
	if err != nil {
		return api.ExternalRepoView{}, err
	}
	if rec, ok := s.ledger.lookup(principal, idempotencyKey); ok {
		if rec.reqHash != hash {
			return api.ExternalRepoView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"external repos: idempotency key was already used for a different registration request")
		}
		return rec.register, nil // 重放已录结局,登记绝不二次密封
	}
	entry, err := s.svc.RegisterExternalRepoWithCredentials(ctx, engine, location, protection.ExternalRepoCredentials{
		Password: password, S3AccessKeyID: s3AccessKeyID, S3SecretKey: s3SecretKey,
	}, protection.ExternalRepoAuditContext{Source: protection.ExternalRepoAuditSourceAPI, ActorID: principal})
	if err != nil {
		return api.ExternalRepoView{}, err // 失败不绑键:重试重新执行
	}
	view := projectExternalRepoEntry(entry)
	s.ledger.record(principal, idempotencyKey, externalRecord{reqHash: hash, register: view})
	return view, nil
}

func (s externalSurface) GetExternalRepo(ctx context.Context, repoUID string) (api.ExternalRepoView, error) {
	entry, err := s.svc.GetExternalRepo(ctx, repoUID)
	if err != nil {
		return api.ExternalRepoView{}, err
	}
	return projectExternalRepoEntry(entry), nil
}

func (s externalSurface) DeleteExternalRepo(ctx context.Context, principal, repoUID string) error {
	return s.svc.DeleteExternalRepo(ctx, repoUID, protection.ExternalRepoAuditContext{Source: protection.ExternalRepoAuditSourceAPI, ActorID: principal})
}

func (s externalSurface) VerifyExternalRepo(ctx context.Context, principal, repoUID string) (api.ExternalRepoView, error) {
	entry, err := s.svc.VerifyExternalRepo(ctx, repoUID, protection.ExternalRepoAuditContext{Source: protection.ExternalRepoAuditSourceAPI, ActorID: principal})
	if err != nil {
		return api.ExternalRepoView{}, err
	}
	return projectExternalRepoEntry(entry), nil
}

func (s externalSurface) ListExternalSnapshots(ctx context.Context, repoUID string) ([]api.ExternalSnapshotView, error) {
	snaps, err := s.svc.ListExternalSnapshots(ctx, repoUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.ExternalSnapshotView, len(snaps))
	for i, sn := range snaps {
		out[i] = api.ExternalSnapshotView{
			ID: sn.ID, ShortID: sn.ShortID, Time: sn.Time,
			Paths: sn.Paths, Tags: sn.Tags, Hostname: sn.Hostname, Username: sn.Username,
		}
	}
	return out, nil
}

func (s externalSurface) ReadExternalEntries(ctx context.Context, repoUID, snapshotID, dir string) (api.ExternalEntriesView, error) {
	entries, skipped, err := s.svc.ReadExternalEntries(ctx, repoUID, snapshotID, dir)
	if err != nil {
		return api.ExternalEntriesView{}, err
	}
	out := make([]api.ExternalEntryView, len(entries))
	for i, e := range entries {
		out[i] = api.ExternalEntryView{Name: e.Name, Path: e.Path, Type: e.Type, Size: e.Size}
	}
	return api.ExternalEntriesView{
		RepoUID: repoUID, SnapshotID: snapshotID, Path: dir,
		Entries: out, Skipped: skipped,
	}, nil
}

func (s externalSurface) PreviewExternalRestore(ctx context.Context, repoUID, snapshotID, targetRootID, targetRel string) (api.ExternalRestorePreviewView, error) {
	placement := protection.RestorePlacement{RootID: targetRootID, Rel: targetRel}
	preview, err := s.svc.PreviewExternalRestore(ctx, repoUID, snapshotID, placement)
	if err != nil {
		return api.ExternalRestorePreviewView{}, err
	}
	return projectExternalPreview(preview), nil
}

func (s externalSurface) SubmitExternalRestore(ctx context.Context, principal, idempotencyKey, repoUID, snapshotID, targetRootID, targetRel string) (api.ExternalRestoreSubmitView, error) {
	hash, err := canonicalRequestHash(struct {
		RepoUID      string `json:"repoUid"`
		SnapshotID   string `json:"snapshotId"`
		TargetRootID string `json:"targetRootId"`
		TargetRel    string `json:"targetRel"`
	}{repoUID, snapshotID, targetRootID, targetRel})
	if err != nil {
		return api.ExternalRestoreSubmitView{}, err
	}
	operationKey, err := externalRestoreOperationKey(principal, idempotencyKey)
	if err != nil {
		return api.ExternalRestoreSubmitView{}, err
	}
	if s.operations == nil {
		return api.ExternalRestoreSubmitView{}, errs.E(errs.CodeInternal,
			"external repos: durable operation lookup is not configured")
	}
	if replay, found, err := s.externalRestoreReplay(ctx, operationKey, hash); err != nil {
		return api.ExternalRestoreSubmitView{}, err
	} else if found {
		return replay, nil
	}
	placement := protection.RestorePlacement{RootID: targetRootID, Rel: targetRel}
	preview, op, err := s.svc.SubmitExternalRestoreWithIdempotency(ctx, principal, repoUID, snapshotID, placement, operationKey, hash)
	if err != nil {
		// The idempotency lookup and operation creation are separate reads. A
		// concurrent same-key submit may be accepted while this request is
		// deriving its preview; the target may then have changed enough for
		// planning to fail or produce a different operation signature. Reconnect
		// to the durable receipt before returning that stale planning result.
		if replay, found, lookupErr := s.externalRestoreReplay(ctx, operationKey, hash); lookupErr != nil {
			return api.ExternalRestoreSubmitView{}, lookupErr
		} else if found {
			return replay, nil
		}
		return api.ExternalRestoreSubmitView{}, err
	}
	view := api.ExternalRestoreSubmitView{
		Operation: projectExternalOperation(op),
		Preview:   projectExternalPreview(preview),
	}
	return view, nil
}

func (s externalSurface) externalRestoreReplay(ctx context.Context, operationKey, requestHash string) (api.ExternalRestoreSubmitView, bool, error) {
	op, ok, err := s.operations.FindByIdempotencyKey(ctx, operationKey)
	if err != nil || !ok {
		return api.ExternalRestoreSubmitView{}, false, err
	}
	if op.Kind != protection.KindExternalRestore {
		return api.ExternalRestoreSubmitView{}, false, errs.E(errs.CodeIdempotencyKeyReused,
			"external repos: idempotency key was already used for a different operation")
	}
	var plan protection.ExternalRestorePlan
	if err := jsonx.DecodeStrict(op.Params, &plan); err != nil {
		return api.ExternalRestoreSubmitView{}, false, errs.E(errs.CodeInternal,
			"external repos: stored restore operation has an unreadable replay receipt", "cause", err.Error())
	}
	if plan.Submission == nil || plan.Submission.RequestHash != requestHash {
		return api.ExternalRestoreSubmitView{}, false, errs.E(errs.CodeIdempotencyKeyReused,
			"external repos: idempotency key was already used for a different restore request")
	}
	return api.ExternalRestoreSubmitView{
		Operation: projectExternalOperation(op),
		Preview:   projectExternalPreview(plan.Submission.Preview),
	}, true, nil
}

// externalRestoreOperationKey stores no raw principal or transport key in
// the operations table. The stable digest lets retries find the original
// operation after an API process restart.
func externalRestoreOperationKey(principal, idempotencyKey string) (string, error) {
	hash, err := canonicalRequestHash(struct {
		Principal string `json:"principal"`
		Key       string `json:"key"`
	}{principal, idempotencyKey})
	if err != nil {
		return "", err
	}
	return "protection:external-restore:api:" + hash, nil
}

// projectExternalRepoEntry 是域 ExternalRepoEntry → api.ExternalRepoView 的
// 公开元数据投影;密封凭据引用只供域内执行使用,不离开组合根。
func projectExternalRepoEntry(e protection.ExternalRepoEntry) api.ExternalRepoView {
	return api.ExternalRepoView{
		UID:      e.UID,
		Engine:   e.Engine,
		Location: e.Location,
		Observed: api.ExternalRepoIdentityView{
			RepoID:        e.Observed.RepoID,
			FormatVersion: e.Observed.FormatVersion,
			EngineSeries:  e.Observed.EngineSeries,
			EngineVersion: e.Observed.EngineVersion,
			SnapshotCount: e.Observed.SnapshotCount,
		},
		RegisteredAt:   jsonx.FormatTime(e.RegisteredAt),
		LastVerifiedAt: jsonx.FormatTime(e.LastVerifiedAt),
	}
}

// projectExternalPreview 是域 ExternalRestorePreview → api 视图的逐字段
// 搬运(wire 标签域侧已镜像;Occupied/Coverage 的 nil 集保留由 api 面
// [] 化)。
func projectExternalPreview(p protection.ExternalRestorePreview) api.ExternalRestorePreviewView {
	coverage := make([]api.ExternalCoverageItemView, len(p.Coverage))
	for i, it := range p.Coverage {
		coverage[i] = api.ExternalCoverageItemView{RelativePath: it.RelativePath, Type: it.Type, Size: it.Size}
	}
	occupied := make([]api.SnapshotScopeItemView, len(p.Occupied))
	for i, it := range p.Occupied {
		occupied[i] = api.SnapshotScopeItemView{RelPath: it.RelPath, Size: it.Size}
	}
	return api.ExternalRestorePreviewView{
		RepoUID: p.RepoUID, SnapshotID: p.SnapshotID, SnapshotTime: p.SnapshotTime,
		Target: p.Target, TargetRootID: p.TargetRootID, TargetRel: p.TargetRel,
		Coverage: coverage, CoverageDigest: p.CoverageDigest,
		Occupied: occupied, ScopeDigest: p.ScopeDigest, PlanKey: p.PlanKey,
	}
}

// projectExternalOperation 是 operation.Operation → api.ExternalOperationView
// 的逐字段投影(Result 纪律同 projectOperationRow:终态前省略)。
func projectExternalOperation(op operation.Operation) api.ExternalOperationView {
	var result json.RawMessage
	if op.State.Terminal() {
		result = op.Result
	}
	return api.ExternalOperationView{
		UID: op.ID, Kind: op.Kind, Target: op.Target,
		State: string(op.State), Danger: string(op.Danger), Confirm: string(op.Confirm),
		ErrorMessage: op.ErrorMessage, Result: result,
	}
}
