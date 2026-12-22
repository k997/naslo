package contentcore

// surfaces.go — 域 → api 传输面的消费者侧适配器(naslo-ujzr 从 cmd/nasd(已退役,naslo-mht4)/
// surfaces.go 裁剪的内容面子集;archtest 规则 (e):api 是公共设施不 import
// 业务领域,域事实经消费者小接口进入,投影逐字段搬运,typed 拒绝逐字透
// 传)。本文件只翻译类型与闭合账本契约,不承载业务流程。管理面适配器
// (catalog/certs/bundle/logs/native 等)不随 Core 复制——对应路由在 Core
// 上是 typed 404。
//
// cancel、backup 提交、external registration 与 snapshot 创建/恢复提交
// 的传输绑定表仍在进程内,重启会丢失这些面自己的重放回执(snapshot 的
// 重启后果边界见 snapshot_wiring.go 文件头,naslo-kmys)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"naslo/internal/api"
	"naslo/internal/assembly"
	"naslo/internal/domain/files"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/protection"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/domain/system"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/observe"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
)

// --- TOTP 第二因子(naslo-hm4.2;auth.Store 之上的投影) -----------------------

// totpManagerAdapter 实现 api.TOTPCredentialManager:域 auth.Store 的
// Begin/Confirm/Disable 三动词转调(方法集逐字对钉;吊销钩子、防重放、
// 凭据代次语义全在域,本面零复制)。
type totpManagerAdapter struct {
	store *auth.Store
}

func (a totpManagerAdapter) BeginTOTPEnrollment(uid string, now time.Time) (secret, otpauthURI string, err error) {
	return a.store.BeginTOTPEnrollment(context.Background(), uid, now)
}

func (a totpManagerAdapter) ConfirmTOTPEnrollment(uid, code string, now time.Time) (credentialEpoch int64, err error) {
	return a.store.ConfirmTOTPEnrollment(context.Background(), uid, code, now)
}

func (a totpManagerAdapter) DisableTOTP(uid, code string, now time.Time) (credentialEpoch int64, err error) {
	return a.store.DisableTOTP(context.Background(), uid, code, now)
}

// totpJudgeAdapter 实现 api.LoginFactorJudge:域 JudgeTOTPLogin 的四值
// 判定逐值映射(同一 *auth.Store,与 Manager 同源——「能 enroll 必有判
// 定面」的装配不变式由此成立)。严格排在口令验证成功之后调用(api 顺序
// 裁决 4.5)。
type totpJudgeAdapter struct {
	store *auth.Store
}

func (a totpJudgeAdapter) JudgeLoginFactor(uid, code string, now time.Time) api.LoginFactor {
	switch a.store.JudgeTOTPLogin(context.Background(), uid, code, now) {
	case auth.TOTPFactorOK:
		return api.FactorOK
	case auth.TOTPFactorRequired:
		return api.FactorRequired
	case auth.TOTPFactorInvalid:
		return api.FactorInvalid
	default:
		return api.FactorNone
	}
}

// totpStatusAdapter 实现 api.TOTPStatusReader:域 HasActiveTOTP 的直投
// 影(同一 *auth.Store;PENDING 种子不算在册,naslo-zhop)。
type totpStatusAdapter struct {
	store *auth.Store
}

func (a totpStatusAdapter) TOTPActive(uid string) bool {
	return a.store.HasActiveTOTP(context.Background(), uid)
}

// --- operations(naslo-can 契约:读面 + 取消账本) -----------------------------

// cancelLedger 是取消面的 (principal, key) → operation uid 绑定账本
// (operations.go 头注释「账本契约(装配实现必须满足)」的组合根实现):
// 首次取消执行后记绑定;同键同 uid 重放已录行;同键异 uid
// IDEMPOTENCY_KEY_REUSED。持久化边界见文件头。
type cancelLedger struct {
	mu      sync.Mutex
	binding map[string]string
	// order 是逐主体的绑定键 FIFO(有界淘汰的次序证据)。
	order map[string][]string
}

func newCancelLedger() *cancelLedger {
	return &cancelLedger{
		binding: map[string]string{},
		order:   map[string][]string{},
	}
}

func cancelLedgerKey(principal, key string) string { return principal + "\x00" + key }

// cancelLedgerPerPrincipalBound 是单主体绑定配额(naslo-5y6b):账本只增
// 不减时,已认证主体可对运行中操作换新幂等键循环取消,线性刷大常驻
// 内存(纯累积型弱 DoS)。逐主体 FIFO 淘汰最老绑定——诚实重放发生在
// 原调用后的短窗内,被淘汰的键重走完整首次腿(属主鉴别+runner),语义
// 不变;非持久化边界维持文件头既有声明。
const cancelLedgerPerPrincipalBound = 128

func (l *cancelLedger) lookup(principal, key string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	uid, ok := l.binding[cancelLedgerKey(principal, key)]
	return uid, ok
}

func (l *cancelLedger) record(principal, key, uid string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := cancelLedgerKey(principal, key)
	if _, exists := l.binding[k]; !exists {
		q := append(l.order[principal], k)
		if len(q) > cancelLedgerPerPrincipalBound {
			delete(l.binding, q[0])
			q = q[1:]
		}
		l.order[principal] = q
	}
	l.binding[k] = uid
}

// operationsSurface 实现 api.OperationsSurface:读两腿直接投影 operation
// 域查询面,取消腿经 cancelLedger 满足幂等契约。属主鉴别(naslo-gzhd):
// scope 决定过滤与鉴权——非 Admin 只见/只能取消 subject 行;「存在但非属
// 主」与未知 uid 同答 typed NOT_FOUND(反枚举,不泄露存在性),非属主取
// 消零效应。
type operationsSurface struct {
	store  *operation.Store
	runner *operation.Runner
	ledger *cancelLedger
}

// operationSubjectFilter 把 scope 折进域查询的 Subject 过滤词:Admin
// 全量腿传 ""(域语义:空 = 不过滤),属主腿传会话主体 UID。
func operationSubjectFilter(scope api.OperationsScope) string {
	if scope.Admin {
		return ""
	}
	return scope.Subject
}

// operationVisible 报告 scope 是否可见该行:Admin 全量;属主只见
// subject 与自身一致的行(SYSTEM 行只随 Admin 腿可见)。
func operationVisible(scope api.OperationsScope, subject string) bool {
	return scope.Admin || subject == scope.Subject
}

// operationNotVisible 是「存在但非属主」的答案:与域 Get 的未知 uid
// NOT_FOUND 逐字同形(同一 code、同一句 message,反枚举)。
func operationNotVisible(uid string) error {
	return errs.E(errs.CodeNotFound, "operation "+uid+" not found")
}

func (s operationsSurface) ListOperations(ctx context.Context, scope api.OperationsScope, q api.OperationListQuery) ([]api.OperationView, bool, error) {
	ops, hasMore, err := s.store.ListOperations(ctx, operation.ListQuery{
		Kind:           q.Kind,
		State:          operation.State(q.State),
		Limit:          q.Limit,
		AfterCreatedAt: q.AfterCreatedAt,
		AfterID:        q.AfterID,
		Subject:        operationSubjectFilter(scope),
	})
	if err != nil {
		return nil, false, err
	}
	out := make([]api.OperationView, len(ops))
	for i, op := range ops {
		out[i] = projectOperationRow(op)
	}
	return out, hasMore, nil
}

func (s operationsSurface) GetOperation(ctx context.Context, scope api.OperationsScope, uid string) (api.OperationView, error) {
	op, err := s.store.Get(ctx, uid)
	if err != nil {
		return api.OperationView{}, err
	}
	if !operationVisible(scope, op.Subject) {
		return api.OperationView{}, operationNotVisible(uid)
	}
	return projectOperationRow(op), nil
}

// ConfirmOperation 确认一条 DANGEROUS 操作(naslo-tijz:files.delete 批的
// 确认门)。属主鉴别与 cancel 同款(非属主/未知 uid 同一 NOT_FOUND,反枚举);
// 确认 CAS 与派发同一变更落地,语义全部在域 Runner.Confirm(NORMAL →
// SCHEMA_INVALID,终态 → DEPENDENCY_BLOCKED,幂等重放)。
func (s operationsSurface) ConfirmOperation(ctx context.Context, scope api.OperationsScope, uid string) (api.OperationView, error) {
	op, err := s.store.Get(ctx, uid)
	if err != nil {
		return api.OperationView{}, err
	}
	if !operationVisible(scope, op.Subject) {
		return api.OperationView{}, operationNotVisible(uid)
	}
	confirmed, err := s.runner.Confirm(ctx, uid)
	if err != nil {
		return api.OperationView{}, err
	}
	return projectOperationRow(confirmed), nil
}

func (s operationsSurface) CancelOperation(ctx context.Context, scope api.OperationsScope, uid, key string) (api.OperationView, error) {
	// 幂等账本先于属主鉴别:账本只录过属主鉴权通过后的成功取消,
	// (principal, key) 命中本身就是该主体合法处置过该 uid 的证据——
	// 同 key 异 uid REUSED、同 key 同 uid 重放已录行,契约不变
	// (naslo-can)。首次执行腿在账本之后做属主鉴别:非属主的取消是
	// 零效应拒绝,不录账本、不触 runner(重试同一答案)。
	if bound, ok := s.ledger.lookup(scope.Subject, key); ok {
		if bound != uid {
			return api.OperationView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"operations: idempotency key was already used for a different operation request",
				"operation", bound)
		}
		// 重放已录行:不再执行取消,行视图按当前真实状态重读——同一
		// 200 信封,状态是该行的此刻事实(不回放陈旧快照)。
		op, err := s.store.Get(ctx, uid)
		if err != nil {
			return api.OperationView{}, err
		}
		return projectOperationRow(op), nil
	}
	op, err := s.store.Get(ctx, uid)
	if err != nil {
		return api.OperationView{}, err
	}
	if !operationVisible(scope, op.Subject) {
		return api.OperationView{}, operationNotVisible(uid)
	}
	cancelled, err := s.runner.Cancel(ctx, uid)
	if err != nil {
		// 失败不绑键:NOT_FOUND/DEPENDENCY_BLOCKED/UNCERTAIN 的重试重新
		// 执行,同一答案(确定性拒绝不因账本变形)。
		return api.OperationView{}, err
	}
	s.ledger.record(scope.Subject, key, uid)
	return projectOperationRow(cancelled), nil
}

// projectOperationRow 是 operation.Operation → api.OperationView 的逐字段
// 投影。Result 纪律(api 文件裁决):终态前投影为空省略;终态行逐字。
func projectOperationRow(op operation.Operation) api.OperationView {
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

// --- trash(naslo-4hs/6xg TrashSurface) --------------------------------------

// trashSurface 实现 api.TrashSurface:域 files.Service 的回收站入口逐字
// 透传;purge 提交的幂等绑定由域 operation.Store.Create 兑现。db 供候选列
// 表的逐主体有效授权过滤(naslo-jalr)。
type trashSurface struct {
	svc    *files.Service
	runner *operation.Runner
	db     *sqlite.DB
}

// ExpiryCandidates 投影域候选列表,并按主体有效授权过滤(naslo-jalr):
// 候选行携带 OriginRel/RootID/删除者主体,是被删文件的路径事实——逐
// EffectiveStorageRW(principal) 求值一次,只保留 RootID 落在覆盖集内的
// 行;admin = 全部有绑定空间(§6.1 全局权利,域求值原样);rootId 无绑定
// /不可寻址的行没有授权词形,对任何人都不可见(fail-closed)。求值失败
// fail-closed 上抛,绝不以「无授权」静默降级(纪律 5)。
func (s trashSurface) ExpiryCandidates(ctx context.Context, principal string) ([]api.TrashCandidateView, error) {
	covered, err := storage.EffectiveStorageRW(ctx, s.db, principal)
	if err != nil {
		return nil, err
	}
	rows, err := s.svc.ExpiryCandidates(ctx)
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

// ActiveEntries 投影全部 ACTIVE 条目,按主体有效授权过滤(naslo-jalr
// 同款:EffectiveStorageRW 覆盖集过滤,admin 全见,失败 fail-closed
// 上抛)——与 ExpiryCandidates 同一纪律,只是不过到期闸(naslo-5ms8:
// 回收站视图要看见全部在册条目,不只到期候选)。
func (s trashSurface) ActiveEntries(ctx context.Context, principal string) ([]api.TrashEntryView, error) {
	covered, err := storage.EffectiveStorageRW(ctx, s.db, principal)
	if err != nil {
		return nil, err
	}
	rows, err := s.svc.ActiveTrashEntries(ctx)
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

// TrashFolders 枚举一个空间下「已启用回收站」的共享目录,按主体有效授权
// 过滤(naslo-atbqu,35lga 裁决票 A;naslo-jalr 同款逐主体纪律)。空间存
// 在性/授权词形走 storage.AuthorizeStorageRW 单点(不存在 typed NOT_FOUND
// 、存在而未覆盖 typed PERMISSION_DENIED——现有拒绝族原词,词形零复制;
// admin 腿 = 全部有绑定空间,域求值原样);folder 清单再按「Active +
// SpaceUID 归属 rootId + 策略行 enabled 且锚空间一致」过滤——未启用回收
// 站的 folder 不出现,策略钉的锚空间与请求根不一致的行同样不出现(与域
// policyGate 的根一致性判定同词)。序与 assembly.ListRootFolders 同款
// (名,uid 确定性序)。证据通道失效 fail-closed 上抛,绝不以「无启用目
// 录」静默降级(纪律 5)。
func (s trashSurface) TrashFolders(ctx context.Context, principal, rootID string) ([]api.FolderView, error) {
	if err := storage.AuthorizeStorageRW(ctx, s.db, principal, rootID); err != nil {
		return nil, err
	}
	policies, err := s.svc.EnabledTrashPolicies(ctx)
	if err != nil {
		return nil, err
	}
	folders, err := sharing.ListFolders(ctx, s.db)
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

func (s trashSurface) Submit(ctx context.Context, principal, folderUID, rootID, path string) (api.TrashEntryView, error) {
	rec, err := s.svc.SubmitTrash(ctx, files.TrashRequest{Principal: principal, FolderUID: folderUID, RootID: rootID, Path: path})
	if err != nil {
		return api.TrashEntryView{}, err
	}
	return projectTrashRecord(rec), nil
}

// SubmitBatch 投影域批量入站(kind files.trash.batch 的 NORMAL
// Operation;principal/key 逐字转发,逐项授权/锚定/冻结在域受理门)。
func (s trashSurface) SubmitBatch(ctx context.Context, principal, folderUID, rootID string, paths []string, idempotencyKey string) (api.TrashPurgeView, error) {
	op, err := s.svc.SubmitTrashBatch(ctx, files.TrashBatchRequest{
		Principal: principal, FolderUID: folderUID, RootID: rootID,
		Paths: paths, IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return api.TrashPurgeView{}, err
	}
	return projectPurgeOperation(op), nil
}

func (s trashSurface) Restore(ctx context.Context, principal, uid string) (api.TrashEntryView, error) {
	rec, err := s.svc.RestoreTrash(ctx, principal, uid)
	if err != nil {
		return api.TrashEntryView{}, err
	}
	return projectTrashRecord(rec), nil
}

func (s trashSurface) EnablePolicy(ctx context.Context, actor, folderUID, spaceUID, anchorRel string) error {
	return s.svc.EnableTrash(ctx, folderUID, spaceUID, anchorRel, actor)
}

func (s trashSurface) DisablePolicy(ctx context.Context, actor, folderUID string) error {
	return s.svc.DisableTrash(ctx, folderUID, actor)
}

func (s trashSurface) SubmitPurge(ctx context.Context, principal, idempotencyKey string) (api.TrashPurgeView, error) {
	op, err := s.svc.SubmitPurge(ctx, principal, idempotencyKey)
	if err != nil {
		return api.TrashPurgeView{}, err
	}
	return projectPurgeOperation(op), nil
}

func (s trashSurface) ConfirmPurge(ctx context.Context, actor, uid string) (api.TrashPurgeView, error) {
	op, err := s.svc.ConfirmPurge(ctx, actor, uid)
	if err != nil {
		return api.TrashPurgeView{}, err
	}
	return projectPurgeOperation(op), nil
}

// projectTrashRecord 是域 TrashRecord → api.TrashEntryView 的客户端相关
// 子集投影(slot 布局/inode 锚是隔离区内部事实,不上 wire——api 裁决)。
func projectTrashRecord(r files.TrashRecord) api.TrashEntryView {
	return api.TrashEntryView{
		UID: r.UID, FolderUID: r.FolderUID, RootID: r.RootID, Principal: r.Principal,
		OriginRel: r.OriginRel, State: r.State,
		DeletedAt: r.DeletedAt, RetentionUntil: r.RetentionUntil,
		ErrorCode: r.ErrorCode, ErrorReason: r.ErrorReason, UpdatedAt: r.UpdatedAt,
	}
}

// projectPurgeOperation 是 operation.Operation → api.TrashPurgeView 的
// 逐字段投影(Result 纪律同 projectOperationRow)。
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

// --- sync(naslo-4lo/d2j SyncSurface) -----------------------------------------

// syncSurface 实现 api.SyncSurface:冲突呈现与决议直接投影引擎面;决议
// 幂等经域的持久 Operation(resolveop.go:(principal, key) 绑定随
// operations 表跨进程持久,重放不重复审计,异请求 typed REUSED)。
// 读面按主体可见端点集过滤(naslo-awqh + naslo-bfvli B 半):任务行/
// 冲突 PathKey/预览清单/run 历史都携带任务双侧端点的路径事实,可见集 =
// Storage 有效授权集(EffectiveStorageRW,trash 候选过滤同一原语;admin
// 腿 = 全部有绑定空间,普通主体 = 直接 ∪ 组 ∪ 继承)∪ admin 腿的
// sync_endpoints 已登记端点;判定失败 fail-closed 上抛,绝不以「无授权」
// 静默降级(纪律 5)。
type syncSurface struct {
	store  *domainsync.Store
	engine *domainsync.Engine
	db     *sqlite.DB
}

// syncVisibleEndpoints 求主体的 sync 读面可见端点集(naslo-awqh 判定
// 材料的 naslo-bfvli B 半并集;naslo-jalr trash 过滤同款 EffectiveStorageRW
// 调用形状):
//
//   - 本机 storage 空间:EffectiveStorageRW 既有判据零变化(有效授权集,
//     admin 腿 = 全部有绑定空间);
//   - sync_endpoints 已登记端点(SFTP):无空间绑定,不存在可表达「哪些
//     主体可用该端点」的既有授权事实——可见性判据取 admin 角色(naslo-
//     bfvli 票面 2026-11-18 代裁决):admin 可见全部已登记端点的任务,
//     非 admin 不可见(缺席 → 与未知任务同形 NOT_FOUND,反枚举不破)。
//     与任务写面管理门(naslo-7pn)同族:读可见 ≠ 写可使用是既有权限
//     模型。
//
// 角色证据通道失效 fail-closed 上抛,绝不以「非 admin」静默降级(纪律 5);
// 登记簿读失败同样上抛。EffectiveStorageRW 每次调用返回新建集合,就地并
// 入端点 uid 不共享。判定只做集合并集,不改 NOT_FOUND 生成处——不可见与
// 未知的同形性由门维持(authorizeSyncJobRead/list 过滤)。
func (s syncSurface) syncVisibleEndpoints(ctx context.Context, principal string) (map[string]struct{}, error) {
	visible, err := storage.EffectiveStorageRW(ctx, s.db, principal)
	if err != nil {
		return nil, err
	}
	role, ok, err := identity.PrincipalRole(ctx, s.db, principal)
	if err != nil {
		return nil, err
	}
	if !ok || role != identity.RoleAdmin {
		return visible, nil
	}
	endpoints, err := domainsync.NewEndpointStore(s.db).ListEndpoints(ctx)
	if err != nil {
		return nil, err
	}
	for _, ep := range endpoints {
		visible[ep.UID] = struct{}{}
	}
	return visible, nil
}

// syncJobCovered 钉任务可见性:source 与 destination 引用的端点都在主体
// 可见集内(任务的路径材料覆盖双侧——冲突 PathKey 是源端 scope 与相对
// 路径的组合,预览清单同一事实;单侧可见不是任务可见)。可见集 =
// syncVisibleEndpoints 的并集(naslo-bfvli B 半):本机空间按 Storage 有
// 效授权集(fail-closed,admin 腿 = 全部有绑定空间),SFTP 端点按 admin
// 角色;不可见主体对引用任务答与未知同一词形的 NOT_FOUND(反枚举)。
func syncJobCovered(visible map[string]struct{}, job domainsync.JobRow) bool {
	_, src := visible[job.Source.StorageUID]
	_, dst := visible[job.Destination.StorageUID]
	return src && dst
}

// authorizeSyncJobRead 是 job 寻址读面的门(naslo-awqh):先读任务行
// (未知 uid typed NOT_FOUND 逐字),再按主体可见集判可见性——不可见
// 任务答与未知任务同一词形的 typed NOT_FOUND(反枚举,不泄露在册事实);
// 授权证据通道失效 fail-closed 上抛。门先于域(backup 面 AuthorizeTaskRead
// 同族),surface 内不重复判定。
func (s syncSurface) authorizeSyncJobRead(ctx context.Context, principal, jobUID string) error {
	job, err := s.store.GetJob(ctx, jobUID)
	if err != nil {
		return err
	}
	visible, err := s.syncVisibleEndpoints(ctx, principal)
	if err != nil {
		return err
	}
	if !syncJobCovered(visible, job) {
		return errs.E(errs.CodeNotFound, "sync job "+jobUID+" not found")
	}
	return nil
}

func (s syncSurface) ListConflicts(ctx context.Context, principal, jobUID string) ([]api.SyncConflictView, error) {
	if err := s.authorizeSyncJobRead(ctx, principal, jobUID); err != nil {
		return nil, err
	}
	rows, err := s.engine.ListConflicts(ctx, jobUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.SyncConflictView, len(rows))
	for i, r := range rows {
		out[i] = api.SyncConflictView{
			UID: r.UID, RunUID: r.RunUID, PathKey: r.PathKey, State: r.State,
			Reason: r.Reason, Policy: r.Policy,
			Source: r.Source, Dest: r.Dest, Detail: r.Detail, CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

func (s syncSurface) ResolveConflicts(ctx context.Context, principal, jobUID, idempotencyKey string, in api.SyncResolveInput) (api.SyncResolveResult, error) {
	// 幂等键逐字移交域:持久 Operation 在授权事务里原子判定接回/REUSED。
	out, err := s.engine.ResolveConflicts(ctx, jobUID, domainsync.ResolveInput{
		Selections: projectSelections(in.Selections),
	}, domainsync.ResolveSubmit{Principal: principal, IdempotencyKey: idempotencyKey},
		domainsync.AuditContext{Source: domainsync.AuditSourceAPI, ActorID: principal})
	if err != nil {
		return api.SyncResolveResult{}, err
	}
	res := api.SyncResolveResult{JobUID: out.JobUID, Applied: make([]api.SyncResolvedConflict, len(out.Applied))}
	for i, rc := range out.Applied {
		res.Applied[i] = api.SyncResolvedConflict{
			ConflictUID: rc.ConflictUID, PathKey: rc.PathKey, Decision: rc.Decision,
			Outcome: rc.Outcome, ConflictObject: rc.ConflictObject, Detail: rc.Detail,
		}
	}
	return res, nil
}

func (s syncSurface) CreateJob(ctx context.Context, principal string, in api.SyncJobSpec) (api.SyncJobView, error) {
	// uid 由服务端铸造(域签名的空 uid 路径);principal 是账本词汇,任务
	// 行是部署级事实,域 Spec 不携带(v004/v016 同形)。
	row, err := s.store.CreateJob(ctx, "", domainsync.Spec{
		Source:         projectEndpointRef(in.Source),
		Destination:    projectEndpointRef(in.Destination),
		Direction:      in.Direction,
		Mode:           in.Mode,
		ConflictPolicy: in.ConflictPolicy,
		DeletePolicy:   in.DeletePolicy,
		FilterRevision: in.FilterRevision,
	}, domainsync.AuditContext{Source: domainsync.AuditSourceAPI, ActorID: principal})
	if err != nil {
		return api.SyncJobView{}, err
	}
	return api.SyncJobView{
		UID:            row.UID,
		Source:         projectEndpointRefFromDomain(row.Source),
		Destination:    projectEndpointRefFromDomain(row.Destination),
		Direction:      row.Direction,
		Mode:           row.Mode,
		ConflictPolicy: row.ConflictPolicy,
		DeletePolicy:   row.DeletePolicy,
		FilterRevision: row.FilterRevision,
	}, nil
}

// PreviewSync 投影域差异预览(naslo-dpt.6):只读面的逐字段搬运;主体可
// 见性门先于域(naslo-awqh,与冲突面同一判定——预览清单携带双侧路径)。
func (s syncSurface) PreviewSync(ctx context.Context, principal, jobUID string) (api.SyncPreview, error) {
	if err := s.authorizeSyncJobRead(ctx, principal, jobUID); err != nil {
		return api.SyncPreview{}, err
	}
	p, err := s.engine.PreviewSync(ctx, jobUID)
	if err != nil {
		return api.SyncPreview{}, err
	}
	items := make([]api.SyncPreviewItem, len(p.Items))
	for i, it := range p.Items {
		items[i] = api.SyncPreviewItem{
			PathKey: it.PathKey, Action: it.Action,
			RequiresAuthorization: it.RequiresAuthorization,
		}
	}
	return api.SyncPreview{
		JobUID: p.JobUID, Mode: p.Mode,
		DeleteAuthorized: p.DeleteAuthorized, BaselineState: p.BaselineState,
		Complete: p.Complete, SourceItems: p.SourceItems, DestItems: p.DestItems,
		Creates: p.Creates, Updates: p.Updates, Keeps: p.Keeps,
		KeptRemote: p.KeptRemote, Deletions: p.Deletions,
		Items: items, ItemsTruncated: p.ItemsTruncated,
	}, nil
}

// AuthorizeDeletion 投影域显式授权动作(naslo-dpt.6):词汇/能力准入在域
// typed 拒绝,本面零复制。
func (s syncSurface) AuthorizeDeletion(ctx context.Context, principal, jobUID string) (api.SyncAuthorizeDeletionResult, error) {
	res, err := s.engine.AuthorizeMirrorDeletion(ctx, jobUID,
		domainsync.AuditContext{Source: domainsync.AuditSourceAPI, ActorID: principal})
	if err != nil {
		return api.SyncAuthorizeDeletionResult{}, err
	}
	return api.SyncAuthorizeDeletionResult{
		JobUID: res.JobUID, AuthorizedAt: res.AuthorizedAt,
		AlreadyAuthorized: res.AlreadyAuthorized,
	}, nil
}

// ListJobs 投影域只读查询面(naslo-0t4.5.2):域 JobSummary 逐字段搬运为
// api.SyncJobSummary;日程词拍平(DailyAtUTC 空串 = 手动任务,wire 省略),
// 时间列是存储定宽原值原样透传(续页锚逐字一致,sync.go 裁决)。主体可
// 见集(naslo-awqh)作为过滤词传给域查询——页大小与 hasMore 契约对可见
// 集成立(域内按批推进锚,不先取页后剔);求值失败 fail-closed 上抛。
func (s syncSurface) ListJobs(ctx context.Context, principal string, q api.SyncJobListQuery) ([]api.SyncJobSummary, bool, error) {
	visible, err := s.syncVisibleEndpoints(ctx, principal)
	if err != nil {
		return nil, false, err
	}
	rows, hasMore, err := s.store.ListJobs(ctx, domainsync.JobListQuery{
		Limit:          q.Limit,
		AfterCreatedAt: q.AfterCreatedAt,
		AfterUID:       q.AfterUID,
		VisibleSpaces:  visible,
	})
	if err != nil {
		return nil, false, err
	}
	out := make([]api.SyncJobSummary, len(rows))
	for i, r := range rows {
		out[i] = projectSyncJobSummary(r)
	}
	return out, hasMore, nil
}

// --- sync 任务手动控制(naslo-y6b1;sync_control.go 的装配侧) ----------------

// RunJob 受理一次手动运行:域 SubmitRun(与调度共用引擎/单 run 卫兵)之上
// 的 Operation 行投影(202 语义——受理不等于完成)。
func (s syncSurface) RunJob(ctx context.Context, principal, jobUID, idempotencyKey string) (api.SyncRunAccepted, error) {
	op, err := s.engine.SubmitRun(ctx, principal, jobUID, idempotencyKey)
	if err != nil {
		return api.SyncRunAccepted{}, err
	}
	return api.SyncRunAccepted{
		UID: op.ID, Kind: op.Kind, Target: op.Target, State: string(op.State),
		Subject: op.Subject, CreatedAt: op.CreatedAt,
		ErrorMessage: op.ErrorMessage, Result: string(op.Result),
	}, nil
}

// PauseJob/ResumeJob 是调度门的两个方向(审计 actor = 会话主体,与 CAS
// 同一事务)。
func (s syncSurface) PauseJob(ctx context.Context, principal, jobUID string) (api.SyncJobSummary, error) {
	return s.setJobPaused(ctx, principal, jobUID, true)
}

func (s syncSurface) ResumeJob(ctx context.Context, principal, jobUID string) (api.SyncJobSummary, error) {
	return s.setJobPaused(ctx, principal, jobUID, false)
}

func (s syncSurface) setJobPaused(ctx context.Context, principal, jobUID string, paused bool) (api.SyncJobSummary, error) {
	// 期望值按当前库存事实读取(域内 CAS 双写第二个 typed 冲突)。
	current, err := s.store.GetJob(ctx, jobUID)
	if err != nil {
		return api.SyncJobSummary{}, err
	}
	if _, err := s.store.SetJobPaused(ctx, jobUID, paused, current.Paused,
		domainsync.AuditContext{Source: domainsync.AuditSourceAPI, ActorID: principal}); err != nil {
		return api.SyncJobSummary{}, err
	}
	// 应答是暂停位落定后的任务摘要(重读,不把受理时的旧状态当事实;
	// 也不把「不在 ListJobs 首页」当缺席——任务超过一页时首页线性找会把
	// 已落库的暂停答成 404(读回截断不是缺席证据,naslo-udunp①):
	// 锚续页扫完整库存直到命中。CAS 已提交,行必然在库;扫尽仍不见维持
	// 原 NOT_FOUND 词形。应答形状仍是完整摘要(GetJob 的 JobRow 没有
	// last_scheduled_slot/active_run_state/open_conflicts/定宽时间列,
	// 拿它造摘要就是造零值冒充)。
	anchor := domainsync.JobListQuery{Limit: domainsync.ListMaxLimit}
	for {
		rows, hasMore, err := s.store.ListJobs(ctx, anchor)
		if err != nil {
			return api.SyncJobSummary{}, err
		}
		for _, row := range rows {
			if row.UID == jobUID {
				return projectSyncJobSummary(row), nil
			}
		}
		if !hasMore || len(rows) == 0 {
			break
		}
		last := rows[len(rows)-1]
		anchor.AfterCreatedAt, anchor.AfterUID = last.CreatedAt, last.UID
	}
	return api.SyncJobSummary{}, errs.E(errs.CodeNotFound, "sync job "+jobUID+" not found")
}

func projectSyncJobSummary(r domainsync.JobSummary) api.SyncJobSummary {
	return api.SyncJobSummary{
		UID:                r.UID,
		Source:             projectEndpointRefFromDomain(r.Source),
		Destination:        projectEndpointRefFromDomain(r.Destination),
		Direction:          r.Direction,
		Mode:               r.Mode,
		ConflictPolicy:     r.ConflictPolicy,
		DeletePolicy:       r.DeletePolicy,
		FilterRevision:     r.FilterRevision,
		DailyAtUTC:         r.Schedule.DailyAtUTC,
		DeleteAuthorized:   r.DeleteAuthorized,
		DeleteAuthorizedAt: r.DeleteAuthorizedAt,
		LastScheduledSlot:  r.LastScheduledSlot,
		ActiveRunState:     r.ActiveRunState,
		OpenConflicts:      r.OpenConflicts,
		Paused:             r.Paused,
		CreatedAt:          r.CreatedAt,
		UpdatedAt:          r.UpdatedAt,
	}
}

// ListRuns/GetRun 是 run 历史读面(域投影,纯读)。主体可见性门先于域
// (naslo-awqh):run 行经其 JobUID 归因任务可见性,不可见任务的 run 与
// 未知 uid 同一 typed NOT_FOUND(反枚举)。
func (s syncSurface) ListRuns(ctx context.Context, principal, jobUID string, limit int) ([]api.SyncRunView, error) {
	if err := s.authorizeSyncJobRead(ctx, principal, jobUID); err != nil {
		return nil, err
	}
	rows, err := s.store.ListRuns(ctx, jobUID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]api.SyncRunView, len(rows))
	for i, r := range rows {
		out[i] = projectSyncRunView(r)
	}
	return out, nil
}

func (s syncSurface) GetRun(ctx context.Context, principal, runUID string) (api.SyncRunView, error) {
	row, err := s.store.GetRun(ctx, runUID)
	if err != nil {
		return api.SyncRunView{}, err
	}
	if err := s.authorizeSyncJobRead(ctx, principal, row.JobUID); err != nil {
		// 不可见任务的 run 行与未知 uid 同一 NOT_FOUND 词形(反枚举)。
		return api.SyncRunView{}, errs.E(errs.CodeNotFound, "sync run "+runUID+" not found")
	}
	return projectSyncRunView(row), nil
}

func projectSyncRunView(r domainsync.RunSummary) api.SyncRunView {
	return api.SyncRunView{
		UID: r.UID, JobUID: r.JobUID, State: r.State,
		Complete: r.Coverage.Complete, SourceItems: r.Coverage.SourceItems,
		DestItems: r.Coverage.DestItems, Created: r.Coverage.Created,
		Updated: r.Coverage.Updated, Kept: r.Coverage.Kept,
		KeptRemote: r.Coverage.KeptRemote, Conflicts: r.Coverage.Conflicts,
		Failures: r.Coverage.Failures, DeletionsPlanned: r.Coverage.DeletionsPlanned,
		DeletionsExecuted: r.Coverage.DeletionsExecuted, BaselineHead: r.BaselineHead,
		ReadmissionCause: r.Coverage.ReadmissionCause, RecoveryCause: r.Coverage.RecoveryCause,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func projectSelections(sel []api.SyncConflictSelection) []domainsync.ConflictSelection {
	out := make([]domainsync.ConflictSelection, len(sel))
	for i, s := range sel {
		out[i] = domainsync.ConflictSelection{
			ConflictUID: s.ConflictUID, Decision: s.Decision,
			SourceVersion: s.SourceVersion, SourceDigest: s.SourceDigest,
			DestVersion: s.DestVersion, DestDigest: s.DestDigest,
		}
	}
	return out
}

func projectEndpointRef(r api.SyncEndpointRef) domainsync.EndpointRef {
	out := domainsync.EndpointRef{StorageUID: r.StorageUID, Scope: r.Scope}
	if r.Filters != nil {
		out.Filters = &domainsync.FilterSpec{Include: r.Filters.Include, Exclude: r.Filters.Exclude}
	}
	return out
}

// projectEndpointRefFromDomain 是反向投影(域 JobRow → wire 视图)。
func projectEndpointRefFromDomain(r domainsync.EndpointRef) api.SyncEndpointRef {
	out := api.SyncEndpointRef{StorageUID: r.StorageUID, Scope: r.Scope}
	if r.Filters != nil {
		out.Filters = &api.SyncFilterSpec{Include: r.Filters.Include, Exclude: r.Filters.Exclude}
	}
	return out
}

// canonicalRequestHash 是选集 Plan 的语义签名:canonical JSON(语义同形
// 的请求哈希相等)后再 sha256。账本键比对的「同请求」判据(sync.go 契约)。
func canonicalRequestHash(v any) (string, error) {
	b, err := jsonx.CanonicalJSON(v)
	if err != nil {
		return "", errs.E(errs.CodeSchemaInvalid, "contentd: request is not canonicalizable")
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// --- backup(naslo-lrz BackupSurface + 提交传输账本) --------------------------

// backupRecord 是备份提交账本的一行:已录请求形状哈希 + 已录结局(restore
// 与 verify 二选一,零值腿 = 未录)。
type backupRecord struct {
	reqHash string
	restore api.RestoreSubmitView
	op      api.BackupOperationView
}

// backupSubmitLedger 是 restore/verify/run 提交的 (principal, key) 传输账本
// (backup.go 头注释「域形状差异」的裁决:域不收 HTTP 键,装配必须
// record-and-replay,重放绝不二次调用域提交)。持久化边界见文件头。
type backupSubmitLedger struct {
	mu      sync.Mutex
	binding map[string]backupRecord
	// order 是逐主体的绑定键 FIFO(有界淘汰的次序证据)。
	order map[string][]string
}

func newBackupSubmitLedger() *backupSubmitLedger {
	return &backupSubmitLedger{
		binding: map[string]backupRecord{},
		order:   map[string][]string{},
	}
}

func (l *backupSubmitLedger) lookup(principal, key string) (backupRecord, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.binding[principal+"\x00"+key]
	return rec, ok
}

// backupSubmitLedgerPerPrincipalBound 是单主体绑定配额(naslo-8gd6,与
// cancelLedger 的 naslo-5y6b 同族同判定):账本只增不减时,已认证主体可
// 对 restore/verify/run 提交换新幂等键循环提交,线性刷大常驻内存(纯累
// 积型弱 DoS);且行体是整份应答视图,比 cancelLedger 的 uid 字符串大得
// 多。逐主体 FIFO 淘汰最老绑定——诚实重放发生在原调用后的短窗内,被淘
// 汰的键重走完整首次腿(域提交+账本),语义不变;非持久化边界维持文件
// 头既有声明。
const backupSubmitLedgerPerPrincipalBound = 128

func (l *backupSubmitLedger) record(principal, key string, rec backupRecord) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := principal + "\x00" + key
	if _, exists := l.binding[k]; !exists {
		q := append(l.order[principal], k)
		if len(q) > backupSubmitLedgerPerPrincipalBound {
			delete(l.binding, q[0])
			q = q[1:]
		}
		l.order[principal] = q
	}
	l.binding[k] = rec
}

// backupSurface 实现 api.BackupSurface:任务/点/证据读面投影包级域函数,
// 恢复预览与提交投影 protection.Service;提交幂等经 backupSubmitLedger。
type backupSurface struct {
	db     *sqlite.DB
	svc    *protection.Service
	ledger *backupSubmitLedger
}

func (s backupSurface) ListTasks(ctx context.Context) ([]api.BackupTaskView, error) {
	tasks, err := protection.ListTasks(ctx, s.db)
	if err != nil {
		return nil, err
	}
	out := make([]api.BackupTaskView, len(tasks))
	for i, t := range tasks {
		view := api.BackupTaskView{
			UID: t.UID, Name: t.Name, Source: t.Source, Target: t.Target,
			Schedule:  json.RawMessage(t.ScheduleJSON),
			Retention: json.RawMessage(t.RetentionJSON),
			Enabled:   t.Enabled, LastScheduledSlot: t.LastScheduledSlot,
			CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
		}
		// 官方应用源(naslo-bshq):域词法唯一解释点的结构化投影;路径
		// 任务省略(事实缺席省略,同 lastScheduledSlot)。
		if kind, appUID, isApp, err := protection.AppSourceOf(t); err != nil {
			return nil, err
		} else if isApp {
			view.AppSource = &api.BackupTaskAppSourceView{Kind: kind, AppUID: appUID}
		}
		out[i] = view
	}
	return out, nil
}

func (s backupSurface) ListPoints(ctx context.Context, taskUID string) ([]api.BackupPointView, error) {
	points, err := protection.PointsByTask(ctx, s.db, taskUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.BackupPointView, len(points))
	for i, p := range points {
		view := api.BackupPointView{
			UID: p.UID, TaskUID: p.TaskUID, Slot: p.Slot,
			SnapshotID: p.SnapshotID, State: p.State,
			Accessibility: p.Accessibility, Integrity: p.Integrity,
			CapturedAt: p.CapturedAt, UpdatedAt: p.UpdatedAt,
		}
		// 官方应用组成(naslo-bshq):账本 receipt 的 app 块读回;路径
		// 任务/存量 receipt 省略(nil 是寻常事实),读回失败 typed 透传。
		if comp, err := protection.AppCompositionOf(p.ReceiptJSON); err != nil {
			return nil, err
		} else if comp != nil {
			view.App = projectAppComposition(comp)
		}
		out[i] = view
	}
	return out, nil
}

func (s backupSurface) PreviewRestore(ctx context.Context, pointUID string, plan api.BackupRestorePlan) (api.RestorePreviewView, error) {
	target, err := resolveRootTarget(ctx, s.db, "backup", plan.TargetRootID, plan.TargetRel)
	if err != nil {
		return api.RestorePreviewView{}, err
	}
	placement := protection.RestorePlacement{RootID: plan.TargetRootID, Rel: plan.TargetRel, Abs: target}
	preview, err := s.svc.PreviewRestore(ctx, pointUID, placement, plan.Include)
	if err != nil {
		return api.RestorePreviewView{}, err
	}
	return projectRestorePreview(preview), nil
}

func (s backupSurface) SubmitRestore(ctx context.Context, principal, pointUID, idempotencyKey string, plan api.BackupRestorePlan) (api.RestoreSubmitView, error) {
	hash, err := canonicalRequestHash(struct {
		PointUID     string   `json:"pointUid"`
		TargetRootID string   `json:"targetRootId"`
		TargetRel    string   `json:"targetRel"`
		Include      []string `json:"include"`
	}{pointUID, plan.TargetRootID, plan.TargetRel, plan.Include})
	if err != nil {
		return api.RestoreSubmitView{}, err
	}
	if rec, ok := s.ledger.lookup(principal, idempotencyKey); ok {
		if rec.reqHash != hash {
			return api.RestoreSubmitView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"backup: idempotency key was already used for a different restore plan")
		}
		return rec.restore, nil // 重放已录结局,绝不二次调用域提交
	}
	target, err := resolveRootTarget(ctx, s.db, "backup", plan.TargetRootID, plan.TargetRel)
	if err != nil {
		return api.RestoreSubmitView{}, err
	}
	// 目标位双形冻结(naslo-o6gl):Storage 锚 (rootId, rel) 供执行面重开
	// 钉扎+no-follow 遍历;绝对路径退化为展示/隔离门材料。
	placement := protection.RestorePlacement{RootID: plan.TargetRootID, Rel: plan.TargetRel, Abs: target}
	preview, op, err := s.svc.SubmitRestore(ctx, principal, pointUID, placement, plan.Include)
	if err != nil {
		return api.RestoreSubmitView{}, err
	}
	view := api.RestoreSubmitView{Operation: projectBackupOperation(op), Preview: projectRestorePreview(preview)}
	s.ledger.record(principal, idempotencyKey, backupRecord{reqHash: hash, restore: view})
	return view, nil
}

func (s backupSurface) SubmitVerify(ctx context.Context, principal, pointUID, idempotencyKey, level string) (api.BackupOperationView, error) {
	hash, err := canonicalRequestHash(struct {
		PointUID string `json:"pointUid"`
		Level    string `json:"level"`
	}{pointUID, level})
	if err != nil {
		return api.BackupOperationView{}, err
	}
	if rec, ok := s.ledger.lookup(principal, idempotencyKey); ok {
		if rec.reqHash != hash {
			return api.BackupOperationView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"backup: idempotency key was already used for a different verify request")
		}
		return rec.op, nil
	}
	op, err := s.svc.SubmitVerify(ctx, principal, pointUID, level)
	if err != nil {
		return api.BackupOperationView{}, err
	}
	view := projectBackupOperation(op)
	s.ledger.record(principal, idempotencyKey, backupRecord{reqHash: hash, op: view})
	return view, nil
}

// SubmitRun 受理一次任务的手动运行(naslo-y6b1):域 SubmitRun 之上的
// (principal, key) record-and-replay 账本(restore/verify 同契约:同键
// 同请求重放已录 Operation 行,同键异请求 typed IDEMPOTENCY_KEY_REUSED)。
// 手动执行与定时任务同一条运行链,不隐式变更任何任务配置。
func (s backupSurface) SubmitRun(ctx context.Context, principal, taskUID, idempotencyKey string) (api.BackupOperationView, error) {
	hash, err := canonicalRequestHash(struct {
		TaskUID string `json:"taskUid"`
	}{taskUID})
	if err != nil {
		return api.BackupOperationView{}, err
	}
	if rec, ok := s.ledger.lookup(principal, idempotencyKey); ok {
		if rec.reqHash != hash {
			return api.BackupOperationView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"backup: idempotency key was already used for a different run request")
		}
		return rec.op, nil
	}
	op, err := s.svc.SubmitRun(ctx, principal, taskUID)
	if err != nil {
		return api.BackupOperationView{}, err
	}
	view := projectBackupOperation(op)
	s.ledger.record(principal, idempotencyKey, backupRecord{reqHash: hash, op: view})
	return view, nil
}

func (s backupSurface) LatestVerifyEvidence(ctx context.Context, pointUID, level string) (api.BackupVerifyEvidenceView, bool, error) {
	ev, found, err := protection.LatestVerifyEvidence(ctx, s.db, pointUID, level)
	if err != nil || !found {
		return api.BackupVerifyEvidenceView{}, found, err
	}
	return api.BackupVerifyEvidenceView{
		UID: ev.UID, PointUID: ev.PointUID, Level: ev.Level, Outcome: ev.Outcome,
		AnchorDigest: ev.AnchorDigest, Evidence: json.RawMessage(ev.EvidenceJSON),
		CreatedAt: ev.CreatedAt,
	}, true, nil
}

// ListOrphans 一个任务的孤儿快照读面(naslo-y7nqz):域
// OrphanSnapshotsAuditByTask(OPEN + RECLAIMED/PROVEN_ABSENT 审计史,
// ANCHORED 账本镜像不入读面)的逐字段投影。openCount 是 OPEN 行数——
// 状态词汇比较单点在这里(域常量 protection.OrphanSnapshotOpen),api 面
// 不复制状态词;发现序旧→新由域保证。
func (s backupSurface) ListOrphans(ctx context.Context, taskUID string) ([]api.BackupOrphanView, int, error) {
	rows, err := protection.OrphanSnapshotsAuditByTask(ctx, s.db, taskUID)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.BackupOrphanView, 0, len(rows))
	openCount := 0
	for _, row := range rows {
		if row.State == protection.OrphanSnapshotOpen {
			openCount++
		}
		out = append(out, api.BackupOrphanView{
			UID: row.UID, SnapshotID: row.SnapshotID, Slot: row.Slot,
			RunKey: row.RunKey, DiscoveredAt: row.DiscoveredAt,
			State: row.State, Note: row.OutcomeNote,
		})
	}
	return out, openCount, nil
}

// backupAdminVerbShape 是管理删除动词(reclaim/resubmit)提交的幂等请
// 求形状。Verb 区分字是共享账本的判异输入:run 与 reclaim 的语义形状
// 都是 {taskUid}——裸 {taskUid} 哈希会让「同键先 run 后 reclaim」静默
// 重放 run 的已录行(REUSED 判不出来),verb 字把动词语义纳入绑定。
type backupAdminVerbShape struct {
	Verb       string `json:"verb"`
	TaskUID    string `json:"taskUid"`
	ResubmitOf string `json:"resubmitOf,omitempty"`
}

// ReclaimOrphans 提交显式孤儿回收(naslo-sfqdy 接线,域 ReclaimOrphans
// naslo-vmbh1):(principal, key) record-and-replay 账本(run 同契约;
// 语义形状 = {verb: orphan-reclaim, taskUid})。域冻结当前孤儿集为
// DANGEROUS 计划并冻结提交人(Subject=principal)——确认绑定提交人的
// 授权事实从这里开始。
func (s backupSurface) ReclaimOrphans(ctx context.Context, principal, taskUID, idempotencyKey string) (api.BackupOperationView, error) {
	hash, err := canonicalRequestHash(backupAdminVerbShape{Verb: "orphan-reclaim", TaskUID: taskUID})
	if err != nil {
		return api.BackupOperationView{}, err
	}
	if rec, ok := s.ledger.lookup(principal, idempotencyKey); ok {
		if rec.reqHash != hash {
			return api.BackupOperationView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"backup: idempotency key was already used for a different orphan reclaim request")
		}
		return rec.op, nil
	}
	op, err := s.svc.ReclaimOrphans(ctx, principal, taskUID)
	if err != nil {
		return api.BackupOperationView{}, err
	}
	view := projectBackupOperation(op)
	s.ledger.record(principal, idempotencyKey, backupRecord{reqHash: hash, op: view})
	return view, nil
}

// ConfirmOrphanReclaim 确认孤儿回收 DANGEROUS 操作(域 ConfirmOrphanReclaim:
// 提交人绑定判定在域,他人 typed 拒绝)。无传输账本:操作 uid 本身就是
// 幂等把手(重放确认同答)。
func (s backupSurface) ConfirmOrphanReclaim(ctx context.Context, principal, opUID string) (api.BackupOperationView, error) {
	op, err := s.svc.ConfirmOrphanReclaim(ctx, principal, opUID)
	if err != nil {
		return api.BackupOperationView{}, err
	}
	return projectBackupOperation(op), nil
}

// ResubmitGC 提交 GC 显式重提交(naslo-sfqdy 附带接线,域 ResubmitGC
// naslo-scbx.1):(principal, key) 账本同 reclaim;失败 OP 引用是语义
// 形状的一部分(同键换引用必 REUSED)。
func (s backupSurface) ResubmitGC(ctx context.Context, principal, taskUID, failedOpUID, idempotencyKey string) (api.BackupOperationView, error) {
	hash, err := canonicalRequestHash(backupAdminVerbShape{Verb: "gc-resubmit", TaskUID: taskUID, ResubmitOf: failedOpUID})
	if err != nil {
		return api.BackupOperationView{}, err
	}
	if rec, ok := s.ledger.lookup(principal, idempotencyKey); ok {
		if rec.reqHash != hash {
			return api.BackupOperationView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"backup: idempotency key was already used for a different GC resubmit request")
		}
		return rec.op, nil
	}
	op, err := s.svc.ResubmitGC(ctx, principal, taskUID, failedOpUID)
	if err != nil {
		return api.BackupOperationView{}, err
	}
	view := projectBackupOperation(op)
	s.ledger.record(principal, idempotencyKey, backupRecord{reqHash: hash, op: view})
	return view, nil
}

// ConfirmGCResubmit 确认 GC 重提交 DANGEROUS 操作(域 ConfirmGCResubmit,
// 提交人绑定判定在域)。无传输账本(操作 uid 即幂等把手)。
func (s backupSurface) ConfirmGCResubmit(ctx context.Context, principal, opUID string) (api.BackupOperationView, error) {
	op, err := s.svc.ConfirmGCResubmit(ctx, principal, opUID)
	if err != nil {
		return api.BackupOperationView{}, err
	}
	return projectBackupOperation(op), nil
}

// --- backup/snapshot 授权门(naslo-1obz/naslo-3ytn,zcpo 补齐残余) -----------
//
// 恢复面与快照面的逐请求授权半环:判定链复用 filesAuthorizer(files 词
// 汇:files.write 无内核腿、files.read 带 faccessat 内核腿),与文件批操作
// 同一结构同一形状,不旁路。门先于域调用(api 面门序),surface 内不重复
// 判定。

// storageAttribution 把一个绝对宿主路径归因到其覆盖 Storage(bindings 最
// 长前缀;naslo-oivm.3 的授权词形 (rootId, rel) 反推腿):不在任何绑定路
// 径之下(或绑定空)的路径没有 Storage 授权词形——typed 拒绝(fail-
// closed),绝不拼出 ../ 逃逸词形。命中根自身时 rel 为空串(根级寻址)。
func storageAttribution(ctx context.Context, db *sqlite.DB, abs string) (string, string, error) {
	bindings, err := storage.ListBindings(ctx, db)
	if err != nil {
		return "", "", err
	}
	bestRoot, bestUID := "", ""
	clean := filepath.Clean(abs)
	for _, b := range bindings {
		root := filepath.Clean(b.Path)
		if root == "" {
			continue
		}
		if clean != root && !strings.HasPrefix(clean, root+string(filepath.Separator)) {
			continue
		}
		if len(root) > len(bestRoot) {
			bestRoot, bestUID = root, b.SpaceUID
		}
	}
	if bestUID == "" {
		return "", "", errs.E(errs.CodePermissionDenied,
			"nasd: the addressed path is not covered by any bound storage and carries no authorization word",
			"path", abs)
	}
	rel := ""
	if clean != bestRoot {
		rel = filepath.ToSlash(strings.TrimPrefix(clean, bestRoot+string(filepath.Separator)))
	}
	return bestUID, rel, nil
}

// validateRootRel 钉根内相对路径授权词形(无 ".."/前导斜杠/NUL/超长/
// 保留段——穿越与保留命名空间在授权词形上不可表达,fail-closed;域侧对
// 受理路径另有同形校验,纵深防御)。
func validateRootRel(field, rel string) error {
	switch {
	case strings.HasPrefix(rel, "/"):
		return errs.E(errs.CodeSchemaInvalid, field+": rel must be relative to its storage root", "field", field)
	case strings.ContainsRune(rel, 0):
		return errs.E(errs.CodeSchemaInvalid, field+": rel must not contain NUL", "field", field)
	case len(rel) > 4096:
		return errs.E(errs.CodeSchemaInvalid, field+": rel exceeds the 4096-byte budget", "field", field)
	}
	for _, seg := range strings.Split(rel, "/") {
		switch {
		case seg == "" || seg == "." || seg == "..":
			return errs.E(errs.CodeSchemaInvalid, field+": rel must not contain empty, '.' or '..' segments", "field", field)
		case seg == ".naslo-staging" || seg == ".naslo-trash" || seg == ".zfs" || seg == "snapshot":
			return errs.E(errs.CodeSchemaInvalid, field+": rel must not address a reserved namespace", "field", field, "segment", seg)
		}
	}
	return nil
}

// resolveRootTarget 把 (rootId, rel) 恢复目标寻址解析成域要的绝对路径
// (授权门与 surface 共用的单一形状):rootId 必须可寻址(绑定存在且路径
// 非空),rel 过授权词形校验。
func resolveRootTarget(ctx context.Context, db *sqlite.DB, field, rootID, rel string) (string, error) {
	if rootID == "" {
		return "", errs.E(errs.CodeSchemaInvalid, field+": target root is required", "field", "targetRootId")
	}
	if rel != "" {
		if err := validateRootRel(field, rel); err != nil {
			return "", err
		}
	}
	binding, err := storage.GetBinding(ctx, db, rootID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return "", errs.E(errs.CodeNotFound, field+": target root is not addressable", "rootId", rootID)
		}
		return "", err
	}
	host := strings.TrimSpace(binding.Path)
	if host == "" {
		return "", errs.E(errs.CodeNotFound, field+": target root is not addressable", "rootId", rootID)
	}
	// Resolve the target through the pinned Files root and refuse any
	// existing symlink/non-directory prefix. The protection executor receives
	// the absolute destination after this request gate; this check ensures the
	// submitted path is rooted in the selected Storage tree.
	root, err := files.OpenRoot(host)
	if err != nil {
		return "", fmt.Errorf("%s: pin target Storage root: %w", field, err)
	}
	defer root.Close()
	// 目标根身份核对(naslo-m3p0i):恢复目标必须是账本登记的那个目录——
	// 同路径替身根 typed 拒绝,恢复绝不向替身树写入。
	if verr := verifyOpenedRootAnchor(binding, rootID, root); verr != nil {
		return "", verr
	}
	parts := strings.Split(rel, "/")
	if rel == "" {
		parts = nil
	}
	var prefix string
	for _, part := range parts {
		if prefix == "" {
			prefix = part
		} else {
			prefix += "/" + part
		}
		info, present, err := root.Stat(prefix)
		if err != nil {
			return "", err
		}
		if !present {
			break
		}
		if !info.IsDir {
			return "", errs.E(errs.CodePermissionDenied,
				field+": target path crosses a non-directory or symlink entry", "path", prefix)
		}
	}
	return filepath.Join(host, filepath.FromSlash(rel)), nil
}

// restoreRootResolver 实现 protection.RestoreRootResolver(naslo-o6gl 的
// 执行面端口):rootId → 绑定宿主路径,恢复执行面据此在执行时**重开并钉
// 住** Storage root(§5.1 根身份逐次重核)。求值与受理门共用同一事实源
// storage.GetBinding:无绑定行/空路径 = 不可寻址,typed NOT_FOUND(与
// resolveRootTarget 同词形,不泄露存在性);读失败逐字上抛(fail-closed)。
type restoreRootResolver struct {
	db *sqlite.DB
}

func (r restoreRootResolver) RestoreRootPath(ctx context.Context, rootID string) (string, error) {
	binding, err := storage.GetBinding(ctx, r.db, rootID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return "", errs.E(errs.CodeNotFound,
				"restore root is not addressable", "rootId", rootID)
		}
		return "", err
	}
	return strings.TrimSpace(binding.Path), nil
}

// authorizeAppDataAdmin 是应用源任务读侧的角色门(naslo-t80 家族):应用
// 源是管理面登记的组合(app:<kind>:<uid>),其恢复点读侧收 admin——路径
// 词形在应用源上不存在,收归管理角色既不收窄 admin 流程,也不给普通用户
// 开跨用户枚举/恢复应用数据的口。角色证据通道失效同样 fail-closed。
func authorizeAppDataAdmin(ctx context.Context, db *sqlite.DB, principal string) error {
	role, ok, err := identity.PrincipalRole(ctx, db, principal)
	if err != nil || !ok || role != identity.RoleAdmin {
		return errs.E(errs.CodePermissionDenied,
			"nasd: recovery point reads of an app-source task require the admin role", "principal", principal)
	}
	return nil
}

// backupAuthorizerGate 实现 api.BackupAuthorizer(naslo-1obz):恢复目标过
// files.write(寻址 (TargetRootID, TargetRel),EffectiveStorageRW 判权,
// naslo-oivm.3);恢复点读侧过 files.read(路径任务按绑定归因的 Storage 词
// 形,内核腿以本进程有效凭据实测;应用任务收 admin)。
type backupAuthorizerGate struct {
	auth filesAuthorizer
	db   *sqlite.DB
}

// externalRestoreAuthorizerGate 给外接仓库恢复目标执行逐请求的 files.write
// 判权和根路径解析,与 backup/snapshot 恢复面保持同一目标门。
type externalRestoreAuthorizerGate struct {
	auth filesAuthorizer
	db   *sqlite.DB
}

func (g externalRestoreAuthorizerGate) AuthorizeRestoreTarget(ctx context.Context, principal string, target api.ExternalRestoreRequest) error {
	if err := g.auth.Authorize(ctx, principal, "files.write", target.TargetRootID, target.TargetRel); err != nil {
		return err
	}
	if _, err := resolveRootTarget(ctx, g.db, "external", target.TargetRootID, target.TargetRel); err != nil {
		return err
	}
	return nil
}

// externalSnapshotAuthorizerGate 给外接仓库快照读面(浏览与恢复的来源
// 半环,naslo-xdp3;backup 恢复点读门 zcpo 同族)执行逐请求的捕获根读授
// 权:快照捕获根(仓库自己的 paths 记录,引擎读回)按绑定归因成 Storage
// 授权词形(storageAttribution 最长前缀)过 files.read。所有捕获根都要可
// 读——快照携带多空间数据时部分授权不构成整快照读授权(fail-closed,
// admin 的全 Storage 覆盖由判定链自身兑现);无捕获根/不可归因根拼不出
// 授权词形,typed PERMISSION_DENIED(不泄露登记在册事实)。
type externalSnapshotAuthorizerGate struct {
	auth filesAuthorizer
	db   *sqlite.DB
	svc  *protection.Service
}

// AuthorizeSnapshotRead 一个外接快照的读侧授权(entries 与 restore
// preview/submit 的源内容门):经 protection.Service 重读快照列表(引擎
// 真跑,与域受理同款在册重读;登记缺席与禁用态 typed 逐字透传),按全
// ID 定位快照,缺席 = typed NOT_FOUND(域 presence 同词),在场则按其
// 捕获根判权。
func (g externalSnapshotAuthorizerGate) AuthorizeSnapshotRead(ctx context.Context, principal, repoUID, snapshotID string) error {
	snaps, err := g.svc.ListExternalSnapshots(ctx, repoUID)
	if err != nil {
		return err
	}
	for _, sn := range snaps {
		if sn.ID != snapshotID {
			continue
		}
		return g.AuthorizeSnapshotPathsRead(ctx, principal, sn.Paths)
	}
	return errs.E(errs.CodeNotFound,
		"snapshot is not present in the repository", "snapshotId", snapshotID)
}

// AuthorizeSnapshotPathsRead 一份捕获根集合的读授权(浏览列表的逐行
// 过滤门;判定材料是列表行携带的 paths,本动词不触引擎)。
func (g externalSnapshotAuthorizerGate) AuthorizeSnapshotPathsRead(ctx context.Context, principal string, paths []string) error {
	if len(paths) == 0 {
		return errs.E(errs.CodePermissionDenied,
			"nasd: the snapshot records no capture root and carries no authorization word")
	}
	for _, root := range paths {
		spaceUID, rel, err := storageAttribution(ctx, g.db, root)
		if err != nil {
			return err
		}
		if err := g.auth.Authorize(ctx, principal, "files.read", spaceUID, rel); err != nil {
			return err
		}
	}
	return nil
}

func (g backupAuthorizerGate) AuthorizeRestoreTarget(ctx context.Context, principal string, plan api.BackupRestorePlan) error {
	if err := g.auth.Authorize(ctx, principal, "files.write", plan.TargetRootID, plan.TargetRel); err != nil {
		return err
	}
	if _, err := resolveRootTarget(ctx, g.db, "backup", plan.TargetRootID, plan.TargetRel); err != nil {
		return err
	}
	return nil
}

// AuthorizeTaskRead 一个备份任务元数据行的读授权(naslo-zcpo,任务列表
// 的逐行过滤门):与恢复点枚举同一判定链——任务行在册事实(名/源/仓
// 库路径)与该任务的恢复点同源同权,authorizeSourceRead 单点判定。
func (g backupAuthorizerGate) AuthorizeTaskRead(ctx context.Context, principal, taskUID string) error {
	task, err := protection.GetTask(ctx, g.db, taskUID)
	if err != nil {
		return err
	}
	return g.authorizeSourceRead(ctx, principal, task)
}

func (g backupAuthorizerGate) AuthorizeTaskPointsRead(ctx context.Context, principal, taskUID string) error {
	task, err := protection.GetTask(ctx, g.db, taskUID)
	if err != nil {
		return err
	}
	return g.authorizeSourceRead(ctx, principal, task)
}

func (g backupAuthorizerGate) AuthorizePointRead(ctx context.Context, principal, pointUID string) error {
	point, found, err := protection.PointByUID(ctx, g.db, pointUID)
	if err != nil {
		return err
	}
	if !found {
		return errs.E(errs.CodeNotFound, "recovery point not found", "uid", pointUID)
	}
	task, err := protection.GetTask(ctx, g.db, point.TaskUID)
	if err != nil {
		return err
	}
	return g.authorizeSourceRead(ctx, principal, task)
}

// authorizeSourceRead 是恢复点源内容的读门:路径任务的捕获根按绑定归因
// 成 Storage 授权词形(naslo-oivm.3;最长前缀,任务源保持 admin 管理现状
// ——归因只换词形,不收窄 admin 全 Storage 覆盖);应用任务收 admin(t80
// 家族,见 authorizeAppDataAdmin)。
func (g backupAuthorizerGate) authorizeSourceRead(ctx context.Context, principal string, task protection.BackupTask) error {
	if _, _, isApp, err := protection.AppSourceOf(task); err != nil {
		return err
	} else if isApp {
		return authorizeAppDataAdmin(ctx, g.db, principal)
	}
	spaceUID, rel, err := storageAttribution(ctx, g.db, task.Source)
	if err != nil {
		return err
	}
	return g.auth.Authorize(ctx, principal, "files.read", spaceUID, rel)
}

// projectRestorePreview 是域 RestorePreview → api.RestorePreviewView 的
// 逐字段搬运(wire 标签域侧已镜像,这里只搬类型)。
func projectRestorePreview(p protection.RestorePreview) api.RestorePreviewView {
	coverage := make([]api.BackupManifestItemView, len(p.Coverage))
	for i, it := range p.Coverage {
		coverage[i] = api.BackupManifestItemView{RelativePath: it.RelativePath, Type: it.Type, Size: it.Size}
	}
	out := api.RestorePreviewView{
		TaskUID: p.TaskUID, TaskName: p.TaskName, PointUID: p.PointUID,
		SnapshotID: p.SnapshotID, CapturedAt: p.CapturedAt,
		Source: p.Source, Repository: p.Repository, Target: p.Target,
		Coverage: coverage, CoverageDigest: p.CoverageDigest,
		Include: p.Include, PlanKey: p.PlanKey,
	}
	// 官方应用组成披露(naslo-bshq;应用任务专属,路径任务省略)。
	if p.App != nil {
		out.App = projectAppComposition(p.App)
	}
	if p.AppRestore != nil {
		out.AppRestore = &api.BackupAppRestoreView{Available: p.AppRestore.Available, Reason: p.AppRestore.Reason}
	}
	return out
}

// projectAppComposition 是域 AppComposition → api.BackupAppCompositionView
// 的逐字段搬运(naslo-bshq;wire 标签域侧已镜像,凭据只搬密封引用)。
func projectAppComposition(c *protection.AppComposition) *api.BackupAppCompositionView {
	out := &api.BackupAppCompositionView{
		Kind: c.Kind, AppUID: c.AppUID,
		BackendInstanceID: c.BackendInstanceID, SupportedContract: c.SupportedContract,
		ArtifactVersion: c.ArtifactVersion, RecordedVersion: c.RecordedVersion,
		RawDataSource: c.RawDataSource, Artifact: c.Artifact,
	}
	if len(c.Credentials) > 0 {
		out.Credentials = make([]api.BackupAppCredentialRefView, len(c.Credentials))
		for i, cred := range c.Credentials {
			out.Credentials[i] = api.BackupAppCredentialRefView{Purpose: cred.Purpose, Ref: cred.Ref}
		}
	}
	if len(c.External) > 0 {
		out.External = make([]api.BackupAppExternalStateView, len(c.External))
		for i, ext := range c.External {
			out.External[i] = api.BackupAppExternalStateView{
				Name: ext.Name, Paths: ext.Paths, State: ext.State,
				TaskUID: ext.TaskUID, PointUID: ext.PointUID, CapturedAt: ext.CapturedAt,
			}
		}
	}
	return out
}

// projectBackupOperation 是 operation.Operation → api.BackupOperationView
// 的逐字段投影(Result 纪律同 projectOperationRow)。
func projectBackupOperation(op operation.Operation) api.BackupOperationView {
	var result json.RawMessage
	if op.State.Terminal() {
		result = op.Result
	}
	return api.BackupOperationView{
		UID: op.ID, Kind: op.Kind, Target: op.Target,
		State: string(op.State), Danger: string(op.Danger), Confirm: string(op.Confirm),
		ErrorMessage: op.ErrorMessage, Result: result,
	}
}

// --- status(naslo-0t4.2 的 Core 形态:健康轴 + 缺席的磁盘轴) -----------------
//
// statusReader 实现 api.StatusReader(naslo-ujzr Core 适配):健康快照缓存
// 之上的三态投影(Peek 的 Known=false 是 Unknown,不是错误,也绝不化妆成
// 健康)。磁盘轴在 Core 缺席(smartctl 经 helper 的观察链不组装)——按
// status.go 既有的缺席语义如实呈现:磁盘轴空集 + Note 说明缺席原因(诊断
// 面),不冒充「还没有观察完成」。
type statusReader struct {
	health *observe.Cache[system.HealthSnapshot]
}

func (r statusReader) ReadStatus(_ context.Context) (api.StatusView, bool, error) {
	snap := r.health.Peek()
	if !snap.Known {
		return api.StatusView{}, false, nil
	}
	view := projectHealthSnapshot(snap.Value, snap.CollectedAt)
	// Core 诚实缺席:磁盘观察(smartctl 经 nas-helper)不在此装配,磁盘轴
	// 如实空集 + Note(与 nasd「smartctl absent」同款缺席语义,措辞区分
	// Core 的结构性缺席与 nasd 的工具缺席)。
	view.Disks = []api.DiskView{}
	view.Notes = append(view.Notes,
		"disks: disk observation is not assembled in the content core (smartctl path requires the management plane)")
	return view, true, nil
}

// statusHistoryLimit 是 /status/history 的读视界(nasd 同值:沿用 jaq 内存
// 环的 240 条视界,保持已交付客户端契约不变)。
const statusHistoryLimit = 240

// historyReader 实现 api.StatusHistoryReader(naslo-jaq 端点,naslo-tcq6 接
// 落库):域 ListHistory 读 metric_samples 落库历史(升序)。空表返回空集
// ——「还没有历史」是短期历史的诚实形态,不是错误。
type historyReader struct {
	db system.ControlDB
}

func (h historyReader) ReadHistory(ctx context.Context) (api.StatusHistoryView, error) {
	samples, err := system.ListHistory(ctx, h.db, system.HistoryQuery{Limit: statusHistoryLimit})
	if err != nil {
		return api.StatusHistoryView{}, err
	}
	out := make([]api.StatusSampleView, 0, len(samples))
	for _, s := range samples {
		view := api.StatusSampleView{CollectedAt: jsonx.FormatTime(s.CollectedAt)}
		if s.CPUPercent != nil {
			v := *s.CPUPercent
			view.CPUPercent = &v
		}
		if s.Mem != nil {
			view.Mem = &api.MemView{
				TotalBytes:     s.Mem.TotalBytes,
				AvailableBytes: s.Mem.AvailableBytes,
				UsedBytes:      s.Mem.UsedBytes(),
			}
		}
		if len(s.Temps) > 0 {
			max := s.Temps[0].Celsius
			for _, t := range s.Temps[1:] {
				if t.Celsius > max {
					max = t.Celsius
				}
			}
			view.TempMax = &max
		}
		out = append(out, view)
	}
	return api.StatusHistoryView{Samples: out}, nil
}

// hostReader 实现 api.HostReader(naslo-jaq):域 ObserveHostname 的两态
// 适配(即时属性读,无缓存无 Unknown;typed 拒绝逐字透传)。
type hostReader struct{}

func (hostReader) ReadHost(_ context.Context) (api.HostView, error) {
	name, err := system.ObserveHostname(system.HostSources{})
	if err != nil {
		return api.HostView{}, err
	}
	return api.HostView{Hostname: name}, nil
}

// projectHealthSnapshot 是 system.HealthSnapshot → api.StatusView 的逐字段
// 投影:缺席词汇(nil/空集)原样保留,绝不折叠成零值读数。
func projectHealthSnapshot(h system.HealthSnapshot, at time.Time) api.StatusView {
	view := api.StatusView{CollectedAt: jsonx.FormatTime(at), Temps: []api.TempView{}}
	if h.Sample.CPUPercent != nil {
		v := *h.Sample.CPUPercent
		view.CPUPercent = &v
	}
	if h.Sample.Mem != nil {
		view.Mem = &api.MemView{
			TotalBytes:     h.Sample.Mem.TotalBytes,
			AvailableBytes: h.Sample.Mem.AvailableBytes,
			UsedBytes:      h.Sample.Mem.UsedBytes(),
		}
	}
	for _, t := range h.Sample.Temps {
		view.Temps = append(view.Temps, api.TempView{Name: t.Name, Type: t.Type, Celsius: t.Celsius})
	}
	if h.UPS != nil {
		view.UPS = &api.UpsView{
			Condition: string(h.UPS.Condition), OnBattery: h.UPS.OnBattery,
			UpsName: h.UPS.UpsName, Reason: h.UPS.Reason,
		}
	}
	view.Notes = h.Sample.Notes
	return view
}

// --- files 写面/批操作网关(naslo-tijz) ----------------------------------------

// filesWriteGatewayAdapter 实现 api.FilesWriteGateway:域 files.Service
// 同步写动词(mkdir/create/rename/delete)之上的传输投影,typed 拒绝逐字
// 透传(逐请求授权/保留命名空间/目标占用/UNCERTAIN 判定都在域,本适配零
// 判定)。寻址归 naslo-oivm.3 的 Storage 判权:rootID 是 spc-*,不可寻址根
// 由域 typed 拒(NOT_FOUND 不泄露存在性)。
type filesWriteGatewayAdapter struct {
	svc *files.Service
}

func (a filesWriteGatewayAdapter) Mkdir(ctx context.Context, principal, rootID, rel string) (api.FilesWriteResult, error) {
	res, err := a.svc.Mkdir(ctx, principal, rootID, rel)
	return projectFilesWriteResult(res), err
}

func (a filesWriteGatewayAdapter) CreateFile(ctx context.Context, principal, rootID, rel string) (api.FilesWriteResult, error) {
	res, err := a.svc.CreateFile(ctx, principal, rootID, rel)
	return projectFilesWriteResult(res), err
}

func (a filesWriteGatewayAdapter) Rename(ctx context.Context, principal, rootID, srcRel, dstRel string) (api.FilesWriteResult, error) {
	res, err := a.svc.Rename(ctx, principal, rootID, srcRel, dstRel)
	return projectFilesWriteResult(res), err
}

func (a filesWriteGatewayAdapter) Delete(ctx context.Context, principal, rootID, rel string) (api.FilesWriteResult, error) {
	res, err := a.svc.Delete(ctx, principal, rootID, rel)
	return projectFilesWriteResult(res), err
}

// UpdateFile 投影域条件覆盖写(naslo-98xy):域 UpdateResult 的版本身份
// (dev/ino/mtime/size)与 api.ObjectVersion 逐字段同构,本适配只搬运,
// 判定(授权/版本前置/原子替换/UNCERTAIN)全在域。
func (a filesWriteGatewayAdapter) UpdateFile(ctx context.Context, principal, rootID, rel string, content []byte, expect *api.ObjectVersion) (api.FilesUpdateResult, error) {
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
	}, err
}

func projectFilesWriteResult(res files.WriteResult) api.FilesWriteResult {
	return api.FilesWriteResult{
		RootID: res.RootID, Path: res.Path, SrcPath: res.SrcPath,
		IsDir: res.IsDir, Size: res.Size,
	}
}

// filesBatchGatewayAdapter 实现 api.FilesBatchGateway:域 files.Service.Submit
// 之上的传输投影。受理即返回 Operation 行视图(202 语义——已接纳不等于
// 已完成,结局经操作面/事件观察);目录源的树展开、身份锚定、配额预留、
// DANGEROUS 判定全部在域。
type filesBatchGatewayAdapter struct {
	svc *files.Service
}

func (a filesBatchGatewayAdapter) SubmitBatch(ctx context.Context, principal string, req api.FilesBatchSubmitRequest) (api.OperationView, error) {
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
	return projectOperationRow(op), nil
}

// filesBatchEventEvidence 实现 api.FilesBatchEvidence(naslo-nro6f):操作
// 行 → params $.batchUid(域 files/service.go batchParams 的形状,组合根
// 侧本地解码)→ 域证据列(file_op_items)投影。typed 拒绝逐字透传;操作
// 行缺失是域 typed NOT_FOUND(终态迁移与行删除之间不存在该窗口——终态行
// 不可变,证据列随操作行同生共死)。
type filesBatchEventEvidence struct {
	svc   *files.Service
	store *operation.Store
}

func (a filesBatchEventEvidence) ItemsOfOperation(ctx context.Context, operationUID string) ([]api.FilesBatchItemEvidence, error) {
	op, err := a.store.Get(ctx, operationUID)
	if err != nil {
		return nil, err
	}
	var params struct {
		BatchUID string `json:"batchUid"`
	}
	if err := json.Unmarshal(op.Params, &params); err != nil || params.BatchUID == "" {
		return nil, errs.E(errs.CodeInternal,
			"contentcore: files operation "+operationUID+" params do not name a batch uid")
	}
	items, err := a.svc.Ledger().Items(ctx, params.BatchUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.FilesBatchItemEvidence, 0, len(items))
	for _, it := range items {
		out = append(out, api.FilesBatchItemEvidence{
			OpKind: it.OpKind, SrcRootID: it.SrcRootID, SrcRel: it.SrcRel,
			DstRootID: it.DstRootID, DstRel: it.DstRel, State: it.State,
		})
	}
	return out, nil
}

// --- files 归档/解压网关(naslo-d9x.9) ----------------------------------------

// filesExtractGatewayAdapter 实现 api.FilesExtractGateway(naslo-d9x.9,§6.2
// 归档解压):域 files.ExtractService 之上的传输投影,typed 拒绝逐字透传
// (路径逃逸/资源上限/授权拒绝都在域,本适配零判定)。寻址归 naslo-oivm.3
// 的 Storage 判权:rootID/destRootID 都是 spc-*,不可寻址根由域的解析/
// 授权门 typed 拒(NOT_FOUND 不泄露存在性)。
type filesExtractGatewayAdapter struct {
	svc *files.ExtractService
}

type filesArchiveGatewayAdapter struct{ svc *files.ArchiveService }

func (a filesArchiveGatewayAdapter) SubmitArchive(ctx context.Context, req api.FilesArchiveSubmitRequest) (api.FilesArchiveSubmission, error) {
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

func (a filesArchiveGatewayAdapter) OpenArchive(ctx context.Context, principal, uid string) (api.FilesArchiveSnapshot, error) {
	snapshot, err := a.svc.OpenArchive(ctx, principal, uid)
	if err != nil {
		return api.FilesArchiveSnapshot{}, err
	}
	return api.FilesArchiveSnapshot{UID: snapshot.UID, OperationID: snapshot.OperationID, State: snapshot.State,
		ProgressDone: snapshot.Done, ProgressTotal: snapshot.Total, Size: snapshot.Size, ETag: snapshot.ETag,
		Format: snapshot.Format, OutputMode: snapshot.OutputMode, SavedPath: snapshot.SavedPath,
		Reader: snapshot.Reader, Close: snapshot.Close}, nil
}

// SettleArchive 投影 naslo-i3wz(b) 的领域级重观察/结算入口:返回结算或
// 重排后的操作行视图。
func (a filesArchiveGatewayAdapter) SettleArchive(ctx context.Context, principal, uid string) (api.FilesArchiveSubmission, error) {
	op, err := a.svc.SettleArchive(ctx, principal, uid)
	if err != nil {
		return api.FilesArchiveSubmission{}, err
	}
	return api.FilesArchiveSubmission{UID: uid, OperationID: op.ID, State: string(op.State),
		ProgressDone: op.ProgressDone, ProgressTotal: op.ProgressTotal}, nil
}

func (a filesExtractGatewayAdapter) Extract(ctx context.Context, principal, rootID, archiveRel, destRootID, destDir string) (api.FilesExtractResult, error) {
	res, err := a.svc.Extract(ctx, files.ExtractRequest{
		Principal: principal, RootID: rootID, ArchiveRel: archiveRel,
		DestRootID: destRootID, DestDirRel: destDir,
	})
	out := api.FilesExtractResult{
		UID: res.UID, State: res.State, Total: res.Total, Done: res.Done,
		Failed: res.Failed, Unresolved: res.Unresolved,
		FailuresTruncated: res.FailuresTruncated, Errors: res.Errors,
	}
	if len(res.Failures) > 0 {
		out.Failures = make([]api.FilesExtractFailure, len(res.Failures))
		for i, f := range res.Failures {
			out.Failures[i] = api.FilesExtractFailure{Entry: f.Entry, Code: f.Code, Reason: f.Reason}
		}
	}
	if err != nil {
		// 部分结果随 typed 拒绝逐字带过(域执行腿中断的 return res, err
		// 形,naslo-nro6f):预检腿的零值结果照旧是零值,带落地成员的中断
		// 腿让传输面的变更提示腿能观察 res.Done——typed 拒绝本身照常
		// 逐字透传,本适配不改写任何拒绝。
		return out, err
	}
	return out, nil
}

// --- dupefind(naslo-z5cpk DupefindSurface) ----------------------------------

// dupefindSurface 实现 api.DupefindSurface:域 files.Service 的重复文件
// 查找入口逐字透传(SubmitScan 的幂等绑定由域 operation.Store.Create 兑
// 现)。扫描提交的逐根授权/预算归一/保留期 sweep 全部在域受理门,本面零
// 复制;分组/成员读取的属主鉴别与 operations 同词形(非属主/未知=同一
// typed NOT_FOUND),scope(Admin/Subject)由 api 层求值后逐字到达。
type dupefindSurface struct {
	svc *files.Service
}

// SubmitScan 投影域扫描提交(kind files.dupefind.scan 的 NORMAL
// Operation;principal/key 逐字转发;budget=nil = 域默认预算)。
func (s dupefindSurface) SubmitScan(ctx context.Context, principal string, rootIDs []string, budget *api.DupefindBudgetWire, idempotencyKey string) (api.OperationView, error) {
	var dom *files.DupefindBudget
	if budget != nil {
		dom = &files.DupefindBudget{
			MaxFiles: budget.MaxFiles, MaxHashBytes: budget.MaxHashBytes, DeadlineMs: budget.DeadlineMs,
		}
	}
	op, err := s.svc.SubmitDupefindScan(ctx, files.DupefindRequest{
		Principal: principal, RootIDs: rootIDs, Budget: dom, IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return api.OperationView{}, err
	}
	return projectOperationRow(op), nil
}

// ScanGroups 投影分组结果页(keyset seq 分页;属主鉴别在域读面)。
func (s dupefindSurface) ScanGroups(ctx context.Context, principal string, admin bool, scanUID string, afterSeq int64, limit int) ([]api.DupefindGroupView, bool, error) {
	rows, hasMore, err := s.svc.DupefindScanGroups(ctx, principal, admin, scanUID, afterSeq, limit)
	if err != nil {
		return nil, false, err
	}
	out := make([]api.DupefindGroupView, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.DupefindGroupView{
			Seq: r.Seq, Digest: r.Digest, Size: r.Size, Count: r.Count,
			WastedBytes: r.WastedBytes, KeepSeq: r.KeepSeq,
		})
	}
	return out, hasMore, nil
}

// ScanMembers 投影一个组的成员页(keyset seq 分页)。
func (s dupefindSurface) ScanMembers(ctx context.Context, principal string, admin bool, scanUID string, groupSeq, afterSeq int64, limit int) ([]api.DupefindMemberView, bool, error) {
	rows, hasMore, err := s.svc.DupefindScanMembers(ctx, principal, admin, scanUID, groupSeq, afterSeq, limit)
	if err != nil {
		return nil, false, err
	}
	out := make([]api.DupefindMemberView, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.DupefindMemberView{
			Seq: r.Seq, RootID: r.RootID, RelPath: r.RelPath,
			Size: r.Size, MtimeNs: r.MtimeNs, Ino: r.Ino,
		})
	}
	return out, hasMore, nil
}
