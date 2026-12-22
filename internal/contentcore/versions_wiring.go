package contentcore

// versions_wiring.go — 文件历史统一面的装配(naslo-dpt.2,internal/api/
// versions.go 的 VersionsSurface 与 RestoreTargetAuthorizer 两个消费者小
// 接口在本组合根闭合)。
//
// 装配形状:
//   - 域面是 *protection.Service(备份域服务;来源门/对象版本聚合/恢复
//     提交全部住在域,本面零复制语义)。快照引擎缺席的现状由域诚实回答
//     (ReasonSnapshotNoEngine),本面不伪造快照条目——0t4.3 ZFS 引擎落
//     地后自然出现。
//   - 对象寻址:客户端说 files 读面的词汇(rootId + 根内相对路径),本
//     面解析成域要的绝对路径与 (spaceUID, 空间内相对路径)。rootId 只认
//     Storage rootId(与 files 读面同一寻址词形);根内相对路径语法在本面钉
//     (逐段检查,保留段与 ".." 拒绝——files 读面 reservedReadSegments
//     同一集合,隔离区/暂存区不是用户对象);空间解析经 storage 域的
//     绑定事实(最长前缀,解析不到 → 空间串空,快照腿按
//     OBJECT_OUTSIDE_SPACES 诚实缺席)。
//   - 目标位授权(§6.3「其他已授权位置」):api 面的逐请求授权门
//     (RestoreTargetAuthorizer,构造期 fail-closed)在本面以
//     filesAuthorizer 闭合——既有 files 写词汇判定链,与文件批操作同一
//     结构、同一形状;original(对象原目录)与 explicit(显式目标)两
//     个目标位同过一门,不旁路。门先于域调用(api 面门序),surface 内
//     不重复判定(files 预览面同姿势:门在传输面,surface 是投影)。
//   - 提交幂等:域不收 HTTP 键(backup.go/snapshot.go 文件头同裁决),
//     装配持 (principal, key) 传输账本——同 key 语义同请求重放已录结局
//     (绝不二次提交),异请求 IDEMPOTENCY_KEY_REUSED;失败不绑键。持久
//     化边界同 cancel/resolve/backup 三账本(surfaces.go 文件头)。
//   - 投影零逻辑:域视图 → api 视图逐字段搬运;backup/snapshot 预览复
//     用 surfaces.go/snapshot_wiring.go 的既有投影(projectRestorePreview/
//     projectSnapshotPreview/projectBackupOperation),wire 标签零漂移。

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"naslo/internal/api"
	"naslo/internal/domain/files"
	"naslo/internal/domain/protection"
	"naslo/internal/domain/storage"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// 编译期端口钉:三个适配器是 api 消费者小接口的结构性满足——端口改形
// 编译即红(wiring.go 同款纪律)。
var (
	_ api.VersionsSurface           = versionsSurface{}
	_ api.VersionsAuthorizer        = versionsRestoreAuthorizerGate{}
	_ api.ProtectionOverviewSurface = overviewSurface{}
)

// versionsReservedSegments 是版本历史面对象寻址的保留段(files 读面
// reservedReadSegments 同一集合:ZFS 快照命名空间、files 暂存区、回收
// 站隔离区在任何深度不可见/不可寻址——它们不是用户对象)。
var versionsReservedSegments = map[string]bool{
	".zfs":           true,
	"snapshot":       true,
	".naslo-staging": true,
	".naslo-trash":   true,
}

// validateVersionsRel 钉根内相对路径语法(files 读面同一形状:非空、
// 无前导斜杠、逐段非 "."/".."/保留段/NUL/flag 形、段长与段数有界)。
// 逃逸在第一道门拒绝;域侧对绝对路径再验一次(纵深防御)。
func validateVersionsRel(rel string) error {
	switch {
	case rel == "":
		return errs.E(errs.CodeSchemaInvalid, "versions: object path below the root is required", "field", "rel")
	case strings.HasPrefix(rel, "/"):
		return errs.E(errs.CodeSchemaInvalid, "versions: rel must be relative to the view root", "field", "rel")
	case strings.ContainsRune(rel, 0):
		return errs.E(errs.CodeSchemaInvalid, "versions: rel must not contain NUL", "field", "rel")
	case len(rel) > 4096:
		return errs.E(errs.CodeSchemaInvalid, "versions: rel exceeds the 4096-byte budget", "field", "rel")
	}
	segments := strings.Split(rel, "/")
	if len(segments) > 256 {
		return errs.E(errs.CodeSchemaInvalid, "versions: rel exceeds 256 path segments", "field", "rel")
	}
	for _, seg := range segments {
		switch {
		case seg == "" || seg == "." || seg == "..":
			return errs.E(errs.CodeSchemaInvalid, "versions: rel must not contain empty, '.' or '..' segments", "field", "rel")
		case versionsReservedSegments[seg]:
			return errs.E(errs.CodeSchemaInvalid, "versions: rel must not address a reserved namespace", "field", "rel", "segment", seg)
		case strings.HasPrefix(seg, "-"):
			return errs.E(errs.CodeSchemaInvalid, "versions: rel segments must not start with '-' (flag-shaped)", "field", "rel")
		case len(seg) > 255:
			return errs.E(errs.CodeSchemaInvalid, "versions: rel segment exceeds 255 bytes", "field", "rel")
		}
	}
	return nil
}

// versionsTargetPaths 解析一次恢复寻址(授权门与 surface 共用的单一形状,
// 两处调用零漂移):来源/目标模式词汇、rootId 可寻址性(注册 Storage 的
// 绑定存在,naslo-oivm.3)、根内语法、必填形状全部 typed 拒绝;返回对象
// 绝对路径、恢复目标绝对路径与原位置标志。original 模式的目标由对象地
// 址派生(对象原目录,同 Storage),targetRel/targetRootId 拒绝;explicit
// 模式按 (TargetRootID, TargetRel) 解析显式目标。
func versionsTargetPaths(ctx context.Context, db *sqlite.DB, plan api.ObjectRestorePlan) (string, string, bool, error) {
	switch plan.Source {
	case protection.VersionSourceBackup, protection.VersionSourceSnapshot:
	default:
		return "", "", false, errs.E(errs.CodeSchemaInvalid,
			"versions: restore source is outside the vocabulary", "field", "source", "source", plan.Source)
	}
	var original bool
	switch plan.TargetMode {
	case api.VersionsTargetOriginal:
		original = true
	case api.VersionsTargetExplicit:
	default:
		return "", "", false, errs.E(errs.CodeSchemaInvalid,
			"versions: restore targetMode is outside the vocabulary", "field", "targetMode", "targetMode", plan.TargetMode)
	}
	if err := validateVersionsRel(plan.Rel); err != nil {
		return "", "", false, err
	}
	objAbs, err := versionsObjectAbs(ctx, db, plan.RootID, plan.Rel)
	if err != nil {
		return "", "", false, err
	}
	if original {
		if plan.TargetRel != "" || plan.TargetRootID != "" {
			return "", "", false, errs.E(errs.CodeSchemaInvalid,
				"versions: the original-location restore derives its target; targetRootId/targetRel are refused",
				"field", "targetRel")
		}
		return objAbs, filepath.Dir(objAbs), true, nil
	}
	if plan.TargetRel == "" {
		return "", "", false, errs.E(errs.CodeSchemaInvalid,
			"versions: the explicit-target restore requires targetRel", "field", "targetRel")
	}
	if err := validateVersionsRel(plan.TargetRel); err != nil {
		return "", "", false, err
	}
	target, err := versionsObjectAbs(ctx, db, plan.TargetRootID, plan.TargetRel)
	if err != nil {
		return "", "", false, err
	}
	return objAbs, target, false, nil
}

// versionsObjectAbs 把 (rootId, rel) 对象寻址解析成域要的绝对路径:
// rootId 必须是注册 Storage(绑定存在且路径非空,与 files 读面同一词形
// ——不可寻址根 typed NOT_FOUND,不泄露存在性)。
func versionsObjectAbs(ctx context.Context, db *sqlite.DB, rootID, rel string) (string, error) {
	if rootID == "" {
		return "", errs.E(errs.CodeNotFound, "versions: root is not addressable", "rootId", rootID)
	}
	binding, err := storage.GetBinding(ctx, db, rootID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return "", errs.E(errs.CodeNotFound, "versions: root is not addressable", "rootId", rootID)
		}
		return "", err
	}
	host := strings.TrimSpace(binding.Path)
	if host == "" {
		return "", errs.E(errs.CodeNotFound, "versions: root is not addressable", "rootId", rootID)
	}
	root, err := files.OpenRoot(host)
	if err != nil {
		return "", fmt.Errorf("versions: pin Storage root: %w", err)
	}
	defer root.Close()
	// 根身份核对(naslo-m3p0i):文件历史寻址的根必须是账本登记的那个
	// 目录——同路径替身根 typed 拒绝(与 Files 读面同判)。
	if verr := verifyOpenedRootAnchor(binding, rootID, root); verr != nil {
		return "", verr
	}
	parts := strings.Split(rel, "/")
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
		if info.IsSymlink || (part != parts[len(parts)-1] && !info.IsDir) {
			return "", errs.E(errs.CodePermissionDenied,
				"versions: object path crosses a non-directory or symlink entry", "path", prefix)
		}
	}
	return filepath.Join(host, filepath.FromSlash(rel)), nil
}

// versionsRestoreAuthorizerGate 是恢复目标位置与对象源读的逐请求授权门
// (naslo-1obz 起为 api.VersionsAuthorizer 完整半环):判定链在
// filesAuthorizer(词汇→主体→rootId EffectiveStorageRW→内核腿,
// naslo-oivm.3),original 授权对象自身所在 Storage 的原目录(恢复回原目
// 录就是对该位置写),explicit 授权显式目标的 Storage;对象源读按 files
// 读面同一套 (rootId, rel) 寻址词汇授权。
type versionsRestoreAuthorizerGate struct {
	auth filesAuthorizer
	db   *sqlite.DB
}

func (g versionsRestoreAuthorizerGate) AuthorizeRestoreTarget(ctx context.Context, principal string, plan api.ObjectRestorePlan) error {
	rel := plan.Rel
	rootID := plan.RootID
	if plan.TargetMode == api.VersionsTargetOriginal {
		rel = path.Dir(plan.Rel)
		if rel == "." {
			rel = ""
		}
	} else {
		rel = plan.TargetRel
		rootID = plan.TargetRootID
	}
	if err := validateVersionsRel(rel); err != nil && rel != "" {
		return err
	}
	return g.auth.Authorize(ctx, principal, "files.write", rootID, rel)
}

// AuthorizeObjectRead 是对象源读半环(rootId+rel 是 files 读面同一套寻址
// 词汇):根内语法在装配单点,EffectiveStorageRW 判权在 filesAuthorizer。
func (g versionsRestoreAuthorizerGate) AuthorizeObjectRead(ctx context.Context, principal, rootID, rel string) error {
	if err := validateVersionsRel(rel); err != nil {
		return err
	}
	return g.auth.Authorize(ctx, principal, "files.read", rootID, rel)
}

// versionsRecord 是版本恢复账本的一行:已录请求形状哈希 + 已录结局。
type versionsRecord struct {
	reqHash string
	submit  api.ObjectRestoreSubmitView
}

// versionsLedger 是恢复提交的 (principal, key) 传输账本(versions.go 头
// 注释「幂等账本契约(装配实现必须满足)」的本组合根实现)。
type versionsLedger struct {
	mu      sync.Mutex
	binding map[string]versionsRecord
	// order 是逐主体的绑定键 FIFO(有界淘汰的次序证据)。
	order map[string][]string
}

func newVersionsLedger() *versionsLedger {
	return &versionsLedger{
		binding: map[string]versionsRecord{},
		order:   map[string][]string{},
	}
}

func (l *versionsLedger) lookup(principal, key string) (versionsRecord, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.binding[principal+"\x00"+key]
	return rec, ok
}

// versionsLedgerPerPrincipalBound 是单主体绑定配额(naslo-8gd6,与
// cancelLedger 的 naslo-5y6b 同族同判定):账本只增不减时,已认证主体可
// 对对象恢复提交换新幂等键循环提交,线性刷大常驻内存(纯累积型弱 DoS);
// 且行体是整份应答视图,比 cancelLedger 的 uid 字符串大得多。逐主体 FIFO
// 淘汰最老绑定——诚实重放发生在原调用后的短窗内,被淘汰的键重走完整首
// 次腿(域提交+账本),语义不变;非持久化边界维持 surfaces.go 文件头既
// 有声明。
const versionsLedgerPerPrincipalBound = 128

func (l *versionsLedger) record(principal, key string, rec versionsRecord) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := principal + "\x00" + key
	if _, exists := l.binding[k]; !exists {
		q := append(l.order[principal], k)
		if len(q) > versionsLedgerPerPrincipalBound {
			delete(l.binding, q[0])
			q = q[1:]
		}
		l.order[principal] = q
	}
	l.binding[k] = rec
}

// versionsSurface 实现 api.VersionsSurface(投影与寻址解析;授权在
// api 面的 versionsRestoreAuthorizerGate,门序在传输面)。
type versionsSurface struct {
	db     *sqlite.DB
	svc    *protection.Service
	ledger *versionsLedger
}

// VersionSources 产品级来源门:快照腿逐托管空间探测(域裁决),备份腿
// 全域账本。
func (s versionsSurface) VersionSources(ctx context.Context) ([]api.VersionSourceView, error) {
	spaces, err := storage.ListSpaces(ctx, s.db)
	if err != nil {
		return nil, err
	}
	uids := make([]string, 0, len(spaces))
	for _, sp := range spaces {
		uids = append(uids, sp.UID)
	}
	statuses, err := s.svc.VersionSources(ctx, uids)
	if err != nil {
		return nil, err
	}
	out := make([]api.VersionSourceView, 0, len(statuses))
	for _, st := range statuses {
		out = append(out, api.VersionSourceView{
			Source: st.Source, Available: st.Available, Reason: st.Reason,
		})
	}
	return out, nil
}

// versionAddress 是一次对象寻址的解析结果:绝对路径(备份腿)+ 空间寻
// 址二元组(快照腿)。naslo-oivm.3:rootId 就是空间 UID(注册 Storage
// 直寻),relInSpace = rel——不再有视根 Join 后的最长前缀反推。
type versionAddress struct {
	abs        string
	spaceUID   string
	relInSpace string
}

// resolveObjectAddress 把 files 词汇的对象寻址解析成域坐标:rootId 必须
// 是注册 Storage(绑定事实,versionsObjectAbs 单点);rel 语法本面钉。
func (s versionsSurface) resolveObjectAddress(ctx context.Context, rootID, rel string) (versionAddress, error) {
	if err := validateVersionsRel(rel); err != nil {
		return versionAddress{}, err
	}
	abs, err := versionsObjectAbs(ctx, s.db, rootID, rel)
	if err != nil {
		return versionAddress{}, err
	}
	return versionAddress{abs: abs, spaceUID: rootID, relInSpace: rel}, nil
}

func (s versionsSurface) ObjectVersions(ctx context.Context, rootID, rel string) (api.ObjectVersionsView, error) {
	addr, err := s.resolveObjectAddress(ctx, rootID, rel)
	if err != nil {
		return api.ObjectVersionsView{}, err
	}
	agg, err := s.svc.ObjectVersions(ctx, addr.abs, addr.spaceUID, addr.relInSpace)
	if err != nil {
		return api.ObjectVersionsView{}, err
	}
	return projectObjectVersions(rootID, rel, agg), nil
}

// resolveRestore 解析一次恢复请求:versionsTargetPaths 的共享形状;快照
// 腿的空间寻址 = (RootID, Rel) 直取(naslo-oivm.3)。目标位双形冻结
// (naslo-o6gl):original 模式的目标由对象地址派生(对象原目录,同
// Storage),锚 = (RootID, parentRel(Rel));explicit 模式锚 = (TargetRootID,
// TargetRel);绝对路径退化为展示/隔离门材料。
func (s versionsSurface) resolveRestore(ctx context.Context, plan api.ObjectRestorePlan) (versionAddress, protection.RestorePlacement, bool, error) {
	objAbs, targetAbs, original, err := versionsTargetPaths(ctx, s.db, plan)
	if err != nil {
		return versionAddress{}, protection.RestorePlacement{}, false, err
	}
	addr := versionAddress{abs: objAbs, spaceUID: plan.RootID, relInSpace: plan.Rel}
	var target protection.RestorePlacement
	if original {
		rel := plan.Rel
		if i := strings.LastIndexByte(rel, '/'); i >= 0 {
			rel = rel[:i]
		} else {
			rel = ""
		}
		target = protection.RestorePlacement{RootID: plan.RootID, Rel: rel, Abs: targetAbs}
	} else {
		target = protection.RestorePlacement{RootID: plan.TargetRootID, Rel: plan.TargetRel, Abs: targetAbs}
	}
	return addr, target, original, nil
}

func (s versionsSurface) PreviewObjectRestore(ctx context.Context, principal string, plan api.ObjectRestorePlan) (api.ObjectRestorePreviewView, error) {
	addr, target, original, err := s.resolveRestore(ctx, plan)
	if err != nil {
		return api.ObjectRestorePreviewView{}, err
	}
	if plan.Source == protection.VersionSourceBackup {
		preview, err := s.svc.PreviewRestoreObject(ctx, plan.PointUID, protection.RestorePlacement{
			RootID: plan.RootID, Rel: plan.Rel, Abs: addr.abs,
		}, target, original)
		if err != nil {
			return api.ObjectRestorePreviewView{}, err
		}
		projected := projectRestorePreview(preview)
		return api.ObjectRestorePreviewView{
			Source: protection.VersionSourceBackup, Original: original, Backup: &projected,
		}, nil
	}
	preview, err := s.svc.PreviewSnapshotRestore(ctx, addr.spaceUID, plan.SnapshotName, target, plan.Overwrite)
	if err != nil {
		return api.ObjectRestorePreviewView{}, err
	}
	projected := projectSnapshotPreview(preview)
	return api.ObjectRestorePreviewView{
		Source: protection.VersionSourceSnapshot, Original: original, Snapshot: &projected,
	}, nil
}

func (s versionsSurface) SubmitObjectRestore(ctx context.Context, principal string, plan api.ObjectRestorePlan, idempotencyKey string) (api.ObjectRestoreSubmitView, error) {
	hash, err := canonicalRequestHash(plan)
	if err != nil {
		return api.ObjectRestoreSubmitView{}, err
	}
	if rec, ok := s.ledger.lookup(principal, idempotencyKey); ok {
		if rec.reqHash != hash {
			return api.ObjectRestoreSubmitView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"versions: idempotency key was already used for a different restore plan")
		}
		return rec.submit, nil // 重放已录结局,绝不二次提交
	}
	view, err := s.submitObject(ctx, principal, plan)
	if err != nil {
		return api.ObjectRestoreSubmitView{}, err // 失败不绑键:重试重新执行
	}
	s.ledger.record(principal, idempotencyKey, versionsRecord{reqHash: hash, submit: view})
	return view, nil
}

func (s versionsSurface) submitObject(ctx context.Context, principal string, plan api.ObjectRestorePlan) (api.ObjectRestoreSubmitView, error) {
	addr, target, original, err := s.resolveRestore(ctx, plan)
	if err != nil {
		return api.ObjectRestoreSubmitView{}, err
	}
	object := protection.RestorePlacement{RootID: plan.RootID, Rel: plan.Rel, Abs: addr.abs}
	if plan.Source == protection.VersionSourceBackup {
		preview, op, err := s.svc.SubmitRestoreObject(ctx, principal, plan.PointUID, object, target, original)
		if err != nil {
			return api.ObjectRestoreSubmitView{}, err
		}
		projected := projectRestorePreview(preview)
		return api.ObjectRestoreSubmitView{
			Operation: projectBackupOperation(op),
			Preview: api.ObjectRestorePreviewView{
				Source: protection.VersionSourceBackup, Original: original, Backup: &projected,
			},
		}, nil
	}
	// submitter 逐字转发:快照覆盖恢复的 DANGEROUS 确认绑定在提交者
	// (naslo-3ytn;versions 面提交与 snapshot 面提交同一绑定语义)。
	preview, op, err := s.svc.SubmitSnapshotRestore(ctx, principal, addr.spaceUID, plan.SnapshotName, target, plan.Overwrite)
	if err != nil {
		return api.ObjectRestoreSubmitView{}, err
	}
	projected := projectSnapshotPreview(preview)
	return api.ObjectRestoreSubmitView{
		Operation: projectBackupOperation(op),
		Preview: api.ObjectRestorePreviewView{
			Source: protection.VersionSourceSnapshot, Original: original, Snapshot: &projected,
		},
	}, nil
}

// projectObjectVersions 是域 ObjectVersions → api 视图的逐字段搬运(空
// 集的 [] 化由 api 面 normalize 兜底)。
func projectObjectVersions(rootID, rel string, agg protection.ObjectVersions) api.ObjectVersionsView {
	out := api.ObjectVersionsView{
		RootID: rootID, Rel: rel, Path: agg.Path, SpaceUID: agg.SpaceUID,
		Truncated: agg.Truncated,
		Sources:   make([]api.VersionSourceView, 0, len(agg.Sources)),
		Versions:  make([]api.ObjectVersionView, 0, len(agg.Versions)),
		Notes:     make([]api.VersionNoteView, 0, len(agg.Notes)),
	}
	for _, st := range agg.Sources {
		out.Sources = append(out.Sources, api.VersionSourceView{
			Source: st.Source, Available: st.Available, Reason: st.Reason,
		})
	}
	for _, v := range agg.Versions {
		out.Versions = append(out.Versions, api.ObjectVersionView{
			Source: v.Source, Name: v.Name, Time: v.Time, ItemType: v.ItemType,
			Size: v.Size, Accessibility: v.Accessibility,
			TaskUID: v.TaskUID, TaskName: v.TaskName, SnapshotID: v.SnapshotID,
		})
	}
	for _, n := range agg.Notes {
		out.Notes = append(out.Notes, api.VersionNoteView{Ref: n.Ref, Reason: n.Reason})
	}
	return out
}

// ---- 数据保护四分区聚合(naslo-dpt.3,architecture.md §8.1) ----------------
//
// overviewSurface 实现 api.ProtectionOverviewSurface:全域问法把托管空间
// 全集交给域(快照腿逐空间探测,与 VersionSources 同源);folder 问法把
// spaceUid+path 解析成域 FolderScope(锚 = 所属空间的绑定挂载根,
// space_bindings.space_id UNIQUE 一空间一绑定;解析不到绑定 = typed
// NOT_FOUND——folder 的保护状态无法在不存在的挂载事实上评估,拒绝评估
// 而不是答「无保护」)。单边寻址 typed SCHEMA_INVALID(寻址不完整不猜)。
// 投影零逻辑:域四分区应答逐字段搬运,缺席词逐字。
type overviewSurface struct {
	db       *sqlite.DB
	svc      *protection.Service
	syncJobs protection.SyncJobsSource
	// taskRead 是 backup 任务事实的逐行读门(naslo-6u7jx):与 /backup/tasks
	// 的 AuthorizeTaskRead 同一判定链(backupAuthorizerGate);nil = 装配
	// 缺授权半环,构造期 fail-closed 不允许。
	taskRead *backupAuthorizerGate
}

// ProtectionOverview 逐主体授权半环(naslo-6u7jx):全域问法把探测空间
// 收窄到主体可见集(storage.EffectiveStorageRW——sync 读面可见性同一
// 原语),backup 任务逐行过 AuthorizeTaskRead 同链(PERMISSION_DENIED/
// NOT_FOUND 行静默剔除,backup 列表面同形),sync 任务按双端可见过滤;
// folder 问法先过空间读授权,不可见空间答与未知空间同词形 NOT_FOUND
// (反枚举,authorizeSyncJobRead 同款)。授权证据通道失效 fail-closed
// 上抛,不以「无保护」伪装。
func (s overviewSurface) ProtectionOverview(ctx context.Context, principal, spaceUid, path string) (api.ProtectionOverviewView, error) {
	if s.taskRead == nil {
		return api.ProtectionOverviewView{}, errs.E(errs.CodeInternal,
			"contentcore: protection overview requires the per-task read gate (naslo-6u7jx)")
	}
	visible, err := storage.EffectiveStorageRW(ctx, s.db, principal)
	if err != nil {
		return api.ProtectionOverviewView{}, err
	}
	q, err := s.resolveOverviewQuery(ctx, spaceUid, path, visible)
	if err != nil {
		return api.ProtectionOverviewView{}, err
	}
	agg, err := s.svc.ProtectionOverview(ctx, syncJobsVisible{source: s.syncJobs, visible: visible}, q)
	if err != nil {
		return api.ProtectionOverviewView{}, err
	}
	agg.Backup.Tasks, err = filterOverviewTasksAuthorized(ctx, s.taskRead, principal, agg.Backup.Tasks)
	if err != nil {
		return api.ProtectionOverviewView{}, err
	}
	return projectProtectionOverview(agg), nil
}

// filterOverviewTasksAuthorized 逐行过滤 backup 任务事实:判定链与
// AuthorizeTaskRead 完全同源;拒绝行(PERMISSION_DENIED/NOT_FOUND)静默
// 剔除,与 /backup/tasks 列表逐行 continue 同形;授权证据通道失效
// fail-closed 上抛,不以空集伪装「无任务」。
func filterOverviewTasksAuthorized(ctx context.Context, gate *backupAuthorizerGate, principal string, tasks []protection.BackupTaskFact) ([]protection.BackupTaskFact, error) {
	out := make([]protection.BackupTaskFact, 0, len(tasks))
	for _, t := range tasks {
		if err := gate.AuthorizeTaskRead(ctx, principal, t.UID); err != nil {
			if errs.Is(err, errs.CodePermissionDenied) || errs.Is(err, errs.CodeNotFound) {
				continue
			}
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// syncJobsVisible 把 sync 任务事实按主体可见集过滤后交给域聚合
// (naslo-6u7jx):可见性判定与 sync 读面 syncJobCovered 同一原语——双端
// 空间 UID 都在主体可见集内才可见;对谁都不可见的任务不出现在聚合里。
type syncJobsVisible struct {
	source  protection.SyncJobsSource
	visible map[string]struct{}
}

func (s syncJobsVisible) ListSyncJobFacts(ctx context.Context) ([]protection.SyncJobFact, error) {
	facts, err := s.source.ListSyncJobFacts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]protection.SyncJobFact, 0, len(facts))
	for _, j := range facts {
		_, srcOK := s.visible[j.SourceSpaceUID]
		_, dstOK := s.visible[j.DestSpaceUID]
		if srcOK && dstOK {
			out = append(out, j)
		}
	}
	return out, nil
}

// resolveOverviewQuery 把 HTTP 寻址解析成域问法:同空 = 全域(空间全集
// 探测集);同非空 = folder(锚裁决在本面);单边 = typed SCHEMA_INVALID。
func (s overviewSurface) resolveOverviewQuery(ctx context.Context, spaceUid, path string, visible map[string]struct{}) (protection.OverviewQuery, error) {
	switch {
	case spaceUid == "" && path == "":
		spaces, err := storage.ListSpaces(ctx, s.db)
		if err != nil {
			return protection.OverviewQuery{}, err
		}
		uids := make([]string, 0, len(spaces))
		for _, sp := range spaces {
			if _, ok := visible[sp.UID]; !ok {
				continue // 主体不可见空间不进探测集(授权先决定可见集合)
			}
			uids = append(uids, sp.UID)
		}
		return protection.OverviewQuery{SpaceUIDs: uids}, nil
	case spaceUid != "" && path != "":
		if _, ok := visible[spaceUid]; !ok {
			// 反枚举:不可见空间答与未知空间同词形(authorizeSyncJobRead 同款)。
			return protection.OverviewQuery{}, errs.E(errs.CodeNotFound,
				"protection: folder overview requires read access to the space", "spaceUid", spaceUid)
		}
		anchor, err := overviewSpaceAnchor(ctx, s.db, spaceUid)
		if err != nil {
			return protection.OverviewQuery{}, err
		}
		return protection.OverviewQuery{Folder: &protection.FolderScope{
			SpaceUID: spaceUid, Path: path, Anchor: anchor,
		}}, nil
	default:
		return protection.OverviewQuery{}, errs.E(errs.CodeSchemaInvalid,
			"protection: spaceUid and path must be provided together",
			"field", map[bool]string{true: "spaceUid", false: "path"}[spaceUid == ""])
	}
}

// overviewSpaceAnchor 解析 folder 所属空间的绑定挂载根(sharing/
// delete_guard.go backupTaskBlockersForFolder 的同源锚事实;一空间一绑定
// 由 space_bindings.space_id UNIQUE 钉死)。空路径的绑定行同样无法作为
// 评估事实,与无绑定同答。
func overviewSpaceAnchor(ctx context.Context, db *sqlite.DB, spaceUid string) (string, error) {
	bindings, err := storage.ListBindings(ctx, db)
	if err != nil {
		return "", err
	}
	for _, b := range bindings {
		if b.SpaceUID == spaceUid && b.Path != "" {
			return b.Path, nil
		}
	}
	return "", errs.E(errs.CodeNotFound,
		"protection: the folder's space carries no bound mount root", "spaceUid", spaceUid)
}

// projectProtectionOverview 是域四分区应答 → api 视图的逐字段搬运(缺席
// 词零漂移;空集 [] 化由 api 面 normalize 兜底)。
func projectProtectionOverview(agg protection.ProtectionOverview) api.ProtectionOverviewView {
	out := api.ProtectionOverviewView{
		Scope:    agg.Scope,
		SpaceUID: agg.SpaceUID,
		Path:     agg.Path,
		Snapshot: projectOverviewPartition(agg.Snapshot),
		Backup: api.BackupOverviewView{
			Status:       projectOverviewPartition(agg.Backup.Status),
			LastActivity: agg.Backup.LastActivity,
			Tasks:        make([]api.BackupTaskFactView, 0, len(agg.Backup.Tasks)),
		},
		Sync: api.SyncOverviewView{
			Status: projectOverviewPartition(agg.Sync.Status),
			Jobs:   make([]api.SyncJobFactView, 0, len(agg.Sync.Jobs)),
		},
		Versions: api.VersionsOverviewView{
			Status:  projectOverviewPartition(agg.Versions.Status),
			Sources: make([]api.VersionSourceView, 0, len(agg.Versions.Sources)),
		},
	}
	for _, t := range agg.Backup.Tasks {
		out.Backup.Tasks = append(out.Backup.Tasks, api.BackupTaskFactView{
			UID: t.UID, Name: t.Name, Source: t.Source, Enabled: t.Enabled,
			LastActivity: t.LastActivity,
		})
	}
	for _, j := range agg.Sync.Jobs {
		out.Sync.Jobs = append(out.Sync.Jobs, api.SyncJobFactView{
			UID: j.UID, Direction: j.Direction, Mode: j.Mode,
			SourceSpaceUID: j.SourceSpaceUID, SourceScope: j.SourceScope,
			DestSpaceUID: j.DestSpaceUID, DestScope: j.DestScope,
			ActiveRunState: j.ActiveRunState, OpenConflicts: j.OpenConflicts,
			DeleteAuthorized: j.DeleteAuthorized,
		})
	}
	for _, st := range agg.Versions.Sources {
		out.Versions.Sources = append(out.Versions.Sources, api.VersionSourceView{
			Source: st.Source, Available: st.Available, Reason: st.Reason,
		})
	}
	return out
}

func projectOverviewPartition(p protection.PartitionStatus) api.ProtectionPartitionView {
	return api.ProtectionPartitionView{Partition: p.Partition, Available: p.Available, Reason: p.Reason}
}

// overviewSyncJobs 实现 protection.SyncJobsSource(sync 分区的消费者侧
// 端口):sync 域只读查询面(ListJobs)的投影,域间零 import(protection
// 不看 sync,archtest 规则 (a);适配住在组合根)。分页由本源穷尽(keyset
// 续页到 hasMore=false——聚合面不静默截断)。端点坐标系是 sync V1
// EndpointRef:storageUid 即 folder 所属空间(sync_jobs.source_storage/
// destination_storage 列与 sharing/delete_guard.go 同源)。
type overviewSyncJobs struct {
	db *sqlite.DB
}

func (s overviewSyncJobs) ListSyncJobFacts(ctx context.Context) ([]protection.SyncJobFact, error) {
	store := domainsync.NewStore(s.db)
	out := make([]protection.SyncJobFact, 0)
	q := domainsync.JobListQuery{Limit: domainsync.ListMaxLimit}
	for {
		jobs, hasMore, err := store.ListJobs(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, j := range jobs {
			out = append(out, protection.SyncJobFact{
				UID:              j.UID,
				Direction:        j.Direction,
				Mode:             j.Mode,
				SourceSpaceUID:   j.Source.StorageUID,
				SourceScope:      j.Source.Scope,
				DestSpaceUID:     j.Destination.StorageUID,
				DestScope:        j.Destination.Scope,
				ActiveRunState:   j.ActiveRunState,
				OpenConflicts:    j.OpenConflicts,
				DeleteAuthorized: j.DeleteAuthorized,
			})
		}
		if !hasMore || len(jobs) == 0 {
			return out, nil
		}
		last := jobs[len(jobs)-1]
		q.AfterCreatedAt, q.AfterUID = last.CreatedAt, last.UID
	}
}
