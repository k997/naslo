package contentcore

// snapshot_wiring.go — Snapshot 统一产品面的装配(naslo-dpt.1,internal/api/
// snapshot.go 的 SnapshotSurface 消费者小接口在本组合根闭合)。
//
// 装配形状:
//   - 域面是 *protection.Service(备份域服务;快照能力探测/创建/历史读取
//     /恢复提交全部住在域,本面零复制语义)。当前装配以
//     EnableSnapshots(NoSnapshotEngine()) 交付:没有快照 Provider=全员
//     禁用态——能力读面如实逐空间答 NO_ENGINE,全部动词 typed
//     SNAPSHOT_UNSUPPORTED,诚实呈现而不是缺席伪装。
//   - 创建/恢复提交的幂等:域不收 HTTP 键(snapshot.go 文件头「域形状差
//     异」,backup.go 同裁决),装配持 (principal, key) 传输账本——同 key
//     语义同请求重放已录结局(创建绝不二次执行),异请求
//     IDEMPOTENCY_KEY_REUSED;失败不绑键(重试重新执行)。持久化边界
//     (naslo-kmys):账本是进程内 map,不跨 nasd 重启;域侧恢复提交的
//     幂等键掺随机后缀不落持久(lrj.3 裁决:每次提交都是新 operation),
//     重启后同 key 重放按新请求走完整首次腿。后果边界:plain restore 的
//     二次提交在目标已被占住时由受理门 RESTORE_CONFLICT 自限;overwrite
//     的二次提交在前一个操作未终结时撞 operation 占用围栏 typed
//     OPERATION_IN_PROGRESS,终结后是新的 DANGEROUS/PENDING 行,不自动
//     派发;快照创建可能二次执行(多占一个引擎快照)。重启后同 key 是
//     新请求的钉测在 snapshot_wiring_test.go。与 cancel/backup 账本同裁决
//     (进程生命周期,surfaces.go 文件头)。
//   - 投影零逻辑:域视图 → api 视图逐字段搬运,时间为 jsonx 定宽 UTC,
//     operation 行按终态纪律携带 Result(projectOperationRow 同款)。

import (
	"context"
	"encoding/json"
	"io"
	"sync"

	"naslo/internal/api"
	"naslo/internal/domain/protection"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
)

// 编译期端口钉:授权门与 surface 是 api 消费者小接口的结构性满足(端口
// 改形编译即红,versions_wiring.go 同款纪律)。
var (
	_ api.SnapshotAuthorizer = snapshotAuthorizerGate{}
	_ api.SnapshotSurface    = snapshotSurface{}
)

// snapshotRecord 是快照账本的一行:已录请求形状哈希 + 已录结局(创建与
// 恢复提交二选一,零值腿 = 未录)。
type snapshotRecord struct {
	reqHash string
	create  api.SnapshotCreateView
	submit  api.SnapshotRestoreSubmitView
}

// snapshotLedger 是创建/恢复提交的 (principal, key) 传输账本(snapshot.go
// 头注释「幂等账本契约(装配实现必须满足)」的本组合根实现)。进程内
// map,重启即失(naslo-kmys:重启后同 key 是新请求,后果边界见文件头)。
type snapshotLedger struct {
	mu      sync.Mutex
	binding map[string]snapshotRecord
	// order 是逐主体的绑定键 FIFO(有界淘汰的次序证据)。
	order map[string][]string
}

func newSnapshotLedger() *snapshotLedger {
	return &snapshotLedger{
		binding: map[string]snapshotRecord{},
		order:   map[string][]string{},
	}
}

func (l *snapshotLedger) lookup(principal, key string) (snapshotRecord, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.binding[principal+"\x00"+key]
	return rec, ok
}

// snapshotLedgerPerPrincipalBound 是单主体绑定配额(naslo-8gd6,与
// cancelLedger 的 naslo-5y6b 同族同判定):账本只增不减时,已认证主体可
// 对快照创建/恢复提交换新幂等键循环提交,线性刷大常驻内存(纯累积型弱
// DoS);且行体是整份应答视图,比 cancelLedger 的 uid 字符串大得多。逐主
// 体 FIFO 淘汰最老绑定——诚实重放发生在原调用后的短窗内,被淘汰的键重
// 走完整首次腿(域提交+账本),语义不变;非持久化边界维持 surfaces.go
// 文件头既有声明。
const snapshotLedgerPerPrincipalBound = 128

func (l *snapshotLedger) record(principal, key string, rec snapshotRecord) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := principal + "\x00" + key
	if _, exists := l.binding[k]; !exists {
		q := append(l.order[principal], k)
		if len(q) > snapshotLedgerPerPrincipalBound {
			delete(l.binding, q[0])
			q = q[1:]
		}
		l.order[principal] = q
	}
	l.binding[k] = rec
}

// snapshotAuthorizerGate 实现 api.SnapshotAuthorizer(naslo-3ytn;
// versions_wiring.go 的 versionsRestoreAuthorizerGate 同族):快照历史读
// 与恢复目标都按 Storage 授权词形 (spaceUID/rootId, rel) 过
// filesAuthorizer 判定链(EffectiveStorageRW 判权,naslo-oivm.3——
// 旧视根相对寻址退役;rel 词形校验保证逃逸寻址不可表达,域侧另有
// 同形校验,纵深防御)。创建写面(naslo-zkuv)同链闭合:创建是空间上的
// 保护写动词,过 files.write(不寻址根内路径,无内核腿)。
type snapshotAuthorizerGate struct {
	auth filesAuthorizer
	db   *sqlite.DB
}

// AuthorizeSnapshotCreate 快照创建的空间写授权门(naslo-zkuv):创建冻结
// 空间当下内容并占用后端引擎——Storage 词形 RW(files.write;
// EffectiveStorageRW 判权,admin 全局权利、逐主体授权行与父级继承在域
// 求值内)。rel 为空:创建不寻址根内路径,内核腿不问询。
func (g snapshotAuthorizerGate) AuthorizeSnapshotCreate(ctx context.Context, principal, spaceUID string) error {
	return g.auth.Authorize(ctx, principal, "files.write", spaceUID, "")
}

func (g snapshotAuthorizerGate) AuthorizeSnapshotRead(ctx context.Context, principal, spaceUID string) error {
	return g.auth.Authorize(ctx, principal, "files.read", spaceUID, "")
}

func (g snapshotAuthorizerGate) AuthorizeSnapshotPathRead(ctx context.Context, principal, spaceUID, snapshotName, rel string) error {
	if rel != "" {
		if err := validateRootRel("snapshot", rel); err != nil {
			return err
		}
	}
	return g.auth.Authorize(ctx, principal, "files.read", spaceUID, rel)
}

func (g snapshotAuthorizerGate) AuthorizeRestoreTarget(ctx context.Context, principal string, plan api.SnapshotRestorePlan) error {
	if err := g.auth.Authorize(ctx, principal, "files.write", plan.TargetRootID, plan.TargetRel); err != nil {
		return err
	}
	if _, err := resolveRootTarget(ctx, g.db, "snapshot", plan.TargetRootID, plan.TargetRel); err != nil {
		return err
	}
	return nil
}

// snapshotSurface 实现 api.SnapshotSurface:能力面/历史读取直接投影域动词,
// 创建与恢复提交经 snapshotLedger,确认经域 ConfirmSnapshotRestore(重放
// 安全由 operation CAS 兑现,operation uid 本身就是幂等把手)。确认在调
// 域前重过目标授权门(principal 逐字转发,域绑定提交者——naslo-3ytn)。
// 授权判定不在此重复:创建/列表/能力投影的逐请求门在 api 面
// (naslo-zkuv,surfaces.go「门先于域调用,surface 内不重复判定」同款)。
type snapshotSurface struct {
	db         *sqlite.DB
	svc        *protection.Service
	ledger     *snapshotLedger
	authorizer api.SnapshotAuthorizer
}

// SnapshotCapabilities 全空间能力裁决(禁用态呈现面):逐空间域探测,
// 禁用 reason 逐字(探测失败上抛——不可观察不是不支持)。投影域全列;
// 逐主体可见性过滤在 api 面逐行空间读门(naslo-zkuv)。
func (s snapshotSurface) SnapshotCapabilities(ctx context.Context) ([]api.SnapshotCapabilityView, error) {
	spaces, err := storage.ListSpaces(ctx, s.db)
	if err != nil {
		return nil, err
	}
	out := make([]api.SnapshotCapabilityView, 0, len(spaces))
	for _, sp := range spaces {
		support, err := s.svc.SnapshotCapability(ctx, sp.UID)
		if err != nil {
			return nil, err
		}
		out = append(out, api.SnapshotCapabilityView{
			SpaceUID: sp.UID, Supported: support.Supported, Reason: support.Reason,
		})
	}
	return out, nil
}

func (s snapshotSurface) ListSnapshots(ctx context.Context, spaceUID string) ([]api.SnapshotEntryView, error) {
	entries, err := s.svc.ListSnapshots(ctx, spaceUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.SnapshotEntryView, len(entries))
	for i, e := range entries {
		out[i] = projectSnapshotEntry(e)
	}
	return out, nil
}

// CreateSnapshot 创建快照:principal 只作 (principal, key) 账本键,创建
// 授权是 api 面写门的判定(先于本调用,surface 内不重复判定——naslo-zkuv)。
func (s snapshotSurface) CreateSnapshot(ctx context.Context, principal, spaceUID, idempotencyKey string) (api.SnapshotCreateView, error) {
	hash, err := canonicalRequestHash(struct {
		SpaceUID string `json:"spaceUid"`
	}{spaceUID})
	if err != nil {
		return api.SnapshotCreateView{}, err
	}
	if rec, ok := s.ledger.lookup(principal, idempotencyKey); ok {
		if rec.reqHash != hash {
			return api.SnapshotCreateView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"snapshot: idempotency key was already used for a different creation request")
		}
		return rec.create, nil // 重放已录结局,创建绝不二次执行
	}
	entry, err := s.svc.CreateSnapshot(ctx, spaceUID)
	if err != nil {
		return api.SnapshotCreateView{}, err // 失败不绑键:重试重新执行
	}
	view := api.SnapshotCreateView(projectSnapshotEntry(entry))
	s.ledger.record(principal, idempotencyKey, snapshotRecord{reqHash: hash, create: view})
	return view, nil
}

func (s snapshotSurface) ReadSnapshotEntries(ctx context.Context, spaceUID, snapshotName, rel string) ([]api.SnapshotNodeView, error) {
	nodes, err := s.svc.ReadSnapshotEntries(ctx, spaceUID, snapshotName, rel)
	if err != nil {
		return nil, err
	}
	out := make([]api.SnapshotNodeView, len(nodes))
	for i, n := range nodes {
		out[i] = api.SnapshotNodeView{RelativePath: n.RelativePath, Type: n.Type, Size: n.Size}
	}
	return out, nil
}

func (s snapshotSurface) OpenSnapshotFile(ctx context.Context, spaceUID, snapshotName, rel string) (io.ReadCloser, int64, error) {
	return s.svc.OpenSnapshotFile(ctx, spaceUID, snapshotName, rel)
}

func (s snapshotSurface) PreviewSnapshotRestore(ctx context.Context, spaceUID, snapshotName string, plan api.SnapshotRestorePlan) (api.SnapshotRestorePreviewView, error) {
	target, err := resolveRootTarget(ctx, s.db, "snapshot", plan.TargetRootID, plan.TargetRel)
	if err != nil {
		return api.SnapshotRestorePreviewView{}, err
	}
	placement := protection.RestorePlacement{RootID: plan.TargetRootID, Rel: plan.TargetRel, Abs: target}
	preview, err := s.svc.PreviewSnapshotRestore(ctx, spaceUID, snapshotName, placement, plan.Overwrite)
	if err != nil {
		return api.SnapshotRestorePreviewView{}, err
	}
	return projectSnapshotPreview(preview), nil
}

func (s snapshotSurface) SubmitSnapshotRestore(ctx context.Context, principal, spaceUID, snapshotName, idempotencyKey string, plan api.SnapshotRestorePlan) (api.SnapshotRestoreSubmitView, error) {
	hash, err := canonicalRequestHash(struct {
		SpaceUID     string `json:"spaceUid"`
		SnapshotName string `json:"snapshotName"`
		TargetRootID string `json:"targetRootId"`
		TargetRel    string `json:"targetRel"`
		Overwrite    bool   `json:"overwrite"`
	}{spaceUID, snapshotName, plan.TargetRootID, plan.TargetRel, plan.Overwrite})
	if err != nil {
		return api.SnapshotRestoreSubmitView{}, err
	}
	if rec, ok := s.ledger.lookup(principal, idempotencyKey); ok {
		if rec.reqHash != hash {
			return api.SnapshotRestoreSubmitView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"snapshot: idempotency key was already used for a different restore plan")
		}
		return rec.submit, nil // 重放已录结局,绝不二次调用域提交
	}
	target, err := resolveRootTarget(ctx, s.db, "snapshot", plan.TargetRootID, plan.TargetRel)
	if err != nil {
		return api.SnapshotRestoreSubmitView{}, err
	}
	// 目标位双形冻结(naslo-o6gl):Storage 锚 (rootId, rel) 供执行面重开
	// 钉扎+no-follow 遍历;绝对路径退化为展示/门材料。
	placement := protection.RestorePlacement{RootID: plan.TargetRootID, Rel: plan.TargetRel, Abs: target}
	// submitter 逐字转发:覆盖恢复的 DANGEROUS 确认绑定在提交者(naslo-3ytn)。
	preview, op, err := s.svc.SubmitSnapshotRestore(ctx, principal, spaceUID, snapshotName, placement, plan.Overwrite)
	if err != nil {
		return api.SnapshotRestoreSubmitView{}, err
	}
	view := api.SnapshotRestoreSubmitView{
		Operation: projectSnapshotOperation(op),
		Preview:   projectSnapshotPreview(preview),
	}
	s.ledger.record(principal, idempotencyKey, snapshotRecord{reqHash: hash, submit: view})
	return view, nil
}

// ConfirmSnapshotRestore 覆盖恢复确认(naslo-3ytn):确认前重过目标授权
// 门(冻结 params 里的目标位——确认也是对目标位置的授权,提交与确认之
// 间权限可能漂移),principal 逐字转发进域(域绑定提交者,非提交者
// typed 拒绝)。任何一门拒绝都不移动确认状态。
func (s snapshotSurface) ConfirmSnapshotRestore(ctx context.Context, principal, opUID string) (api.SnapshotOperationView, error) {
	op, err := operation.NewStore(s.db).Get(ctx, opUID)
	if err != nil {
		return api.SnapshotOperationView{}, err
	}
	var p protection.SnapshotRestorePlan
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return api.SnapshotOperationView{}, errs.E(errs.CodeSchemaInvalid,
			"snapshot: operation params are not a frozen snapshot restore plan", "cause", err.Error())
	}
	// 冻结目标是域绝对路径;确认门沿 bindings 最长前缀归因回 Storage 词形
	//(storageAttribution)重过授权——确认也是对目标位置的授权,提交与确认
	// 之间权限可能漂移(naslo-3ytn 契约,oivm.3 词形)。
	spaceUID, rel, err := storageAttribution(ctx, s.db, p.Target)
	if err != nil {
		return api.SnapshotOperationView{}, err
	}
	if err := s.authorizer.AuthorizeRestoreTarget(ctx, principal,
		api.SnapshotRestorePlan{TargetRootID: spaceUID, TargetRel: rel, Overwrite: p.Overwrite}); err != nil {
		return api.SnapshotOperationView{}, err
	}
	op, err = s.svc.ConfirmSnapshotRestore(ctx, principal, opUID)
	if err != nil {
		return api.SnapshotOperationView{}, err
	}
	return projectSnapshotOperation(op), nil
}

// projectSnapshotEntry 是域 SnapshotEntry → api 列表视图的逐字段投影
// (引擎不报告创建时刻时零值 = 事实缺席,omit;创建应答是同形状类型,
// 调用点直接转换)。
func projectSnapshotEntry(e protection.SnapshotEntry) api.SnapshotEntryView {
	view := api.SnapshotEntryView{Name: e.Name}
	if !e.CreatedAt.IsZero() {
		view.CreatedAt = jsonx.FormatTime(e.CreatedAt)
	}
	return view
}

// projectSnapshotPreview 是域 SnapshotRestorePreview → api 视图的逐字段
// 搬运(wire 标签域侧已镜像;Occupied/Coverage 的 nil 集保留由 api 面 []
// 化)。
func projectSnapshotPreview(p protection.SnapshotRestorePreview) api.SnapshotRestorePreviewView {
	coverage := make([]api.SnapshotNodeView, len(p.Coverage))
	for i, it := range p.Coverage {
		coverage[i] = api.SnapshotNodeView{RelativePath: it.RelativePath, Type: it.Type, Size: it.Size}
	}
	occupied := make([]api.SnapshotScopeItemView, len(p.Occupied))
	for i, it := range p.Occupied {
		occupied[i] = api.SnapshotScopeItemView{RelPath: it.RelPath, Size: it.Size}
	}
	return api.SnapshotRestorePreviewView{
		SpaceUID: p.SpaceUID, SnapshotName: p.SnapshotName,
		SnapshotCreatedAt: p.SnapshotCreatedAt, Target: p.Target, Overwrite: p.Overwrite,
		Coverage: coverage, CoverageDigest: p.CoverageDigest,
		Occupied: occupied, ScopeDigest: p.ScopeDigest, PlanKey: p.PlanKey,
	}
}

// projectSnapshotOperation 是 operation.Operation → api.SnapshotOperationView
// 的逐字段投影(Result 纪律同 projectOperationRow:终态前省略)。
func projectSnapshotOperation(op operation.Operation) api.SnapshotOperationView {
	var result json.RawMessage
	if op.State.Terminal() {
		result = op.Result
	}
	return api.SnapshotOperationView{
		UID: op.ID, Kind: op.Kind, Target: op.Target,
		State: string(op.State), Danger: string(op.Danger), Confirm: string(op.Confirm),
		ErrorMessage: op.ErrorMessage, Result: result,
	}
}
