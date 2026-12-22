package api

// backup.go — 备份恢复/验证 HTTP 面(naslo-3tc,architecture.md §8.1
// "恢复前展示来源、目标、覆盖范围和依赖;涉及覆盖时明确确认,不默默
// 丢弃较新历史;成功以数据读回复核为准")。恢复/验证语义的全部裁决在
// internal/domain/protection(restore.go/restore_service.go/verify.go,
// naslo-lrj.3):恢复默认隔离、冲突 FAIL only、选集 untrusted 再准入、
// 执行面 manifest digest 复核、verify 两级不继承。本面只是这些域面的
// 传输投影,不复制任何恢复/验证语义。
//
// 端点裁决(票面建议照 sync.go/trash.go 新文件先例;读域签名后定,
// 依据如下):
//
//	GET /api/v1/backup/tasks
//	    任务列表(域 ListTasks:enabled 与 disabled 全列,创建序)。任务
//	    create/update/disable/delete API 不在任何票面(lrj.2 收口注记),
//	    本面不发明写面;列表是恢复/验证流程的寻址读面。
//	GET /api/v1/backup/tasks/{taskUid}/points
//	    一个任务的恢复点列表(域 PointsByTask,捕获序旧→新)。恢复点
//	    账本没有全表列举的域导出面(只有 task-scoped 查询),本面因此
//	    不设 GET /api/v1/backup/points——不发明(工程纪律 10)。
//	GET /api/v1/backup/tasks/{taskUid}/orphans
//	    一个任务的孤儿快照读面(naslo-y7nqz,域 OrphanSnapshotsAuditByTask
//	    ——OPEN + RECLAIMED/PROVEN_ABSENT 审计史,ANCHORED 账本镜像不入
//	    读面;含终态全量更利于审计,择一并写明):任务详情投影段回答
//	    「空间泄漏可发现」——OPEN 数量、各条 snapshotId/slot/发现时间/
//	    处置状态、诊断 runKey。孤儿不是恢复点:独立投影段,绝不混入
//	    points 列表。读门与 points 同门同授权器(裁决「复用任务恢复点的
//	    授权链」);拒绝语义照快照列表 naslo-xdp3 先例逐字同判——
//	    PERMISSION_DENIED 与 NOT_FOUND 都按「不可见」,未授权主体与未知
//	    任务同一答词(200 + 空段),不泄露在册事实(handleListPoints 的
//	    403/404 寻址答词是 zcpo 既有形状,孤儿读面不改它,只对本端点收
//	    紧)。
//	POST /api/v1/backup/points/{pointUid}/restore/preview
//	    恢复前展示(§8.1:来源/目标/覆盖范围/依赖)。域 PreviewRestore
//	    与提交共用同一次受理推导(BuildRestorePlan:账本锚门引擎读回、
//	    覆盖冻结、planKey 派生),展示与冻结决策永不打架;不建操作、
//	    不碰任何目录。纯推导、无账本事实 → 不收幂等键(没有可重放的
//	    结局)。请求体 {target, include}(include 空 = 全覆盖);目标
//	    隔离与选集语法的词汇校验单点在域(typed 422),本面零复制。
//	POST /api/v1/backup/points/{pointUid}/restore
//	    提交恢复 Operation(kind protection.restore.run)→ 202。请求体
//	    同 preview;应答携带操作视图 + 冻结计划的展示(见
//	    RestoreSubmitView:域 SubmitRestore 双返回 (preview, op) 的逐字
//	    投影——应答里的 preview 就是冻结决策的展示,与 preview 端点同
//	    一推导,客户端所见即所冻)。
//	POST /api/v1/backup/points/{pointUid}/verify
//	    提交验证 Operation(kind protection.verify.run,请求体
//	    {level},词汇 CONTENT_METADATA|RESTORE_DRILL,校验单点在域)→
//	    202。verify 世界只读(drill 暂存是 run 私有 temp),但同样创建
//	    操作行、同样做真抽取,双提交浪费真功 → 幂等键与 restore 同
//	    纪律必绑。
//	GET /api/v1/backup/points/{pointUid}/verify/latest?level=
//	    点×level 的最新已完成验证证据(naslo-5lf;域 LatestVerifyEvidence
//	    读签名,不继承是查询形状:级不继承、点不继承)。level 必经查询
//	    参数、词汇校验单点在域(缺席/越界词 typed SCHEMA_INVALID 422 逐
//	    字透传,本面零复制)。无证据语义裁决(票面留题,依据如下):
//	    200 + evidence 省略,不是 404——域读面把 found=false 定义为寻常
//	    答案("never verified at this level",restore.go LatestVerifyEvidence
//	    注记),且该读面按 (point_uid, level) 直查证据行、不做点存在性
//	    门,未知点与从未验证在域形状里不可区分;答 404 会强迫本面发明
//	    一条域读面拒绝做的存在性断言(不发明,工程纪律 10),并把验证
//	    前的寻常前态伪装成客户端错误。与 handleListPoints 的诚实空答、
//	    lastScheduledSlot 的事实缺席省略同姿势。
//
// 确认语义裁决(NORMAL,不设确认流;票面留题,依据如下):§8.1 的
// 「涉及覆盖时明确确认」只在覆盖(overwrite)在能力面上存在时触发。
// 恢复面结构性地不能覆盖:冲突 FAIL only——决策 item 的目标路径已被
// 占用 → 域 typed RESTORE_CONFLICT(409 REPLAN)在任何引擎抽取之前
// 拒绝;发布是 os.Link 原子占位(EEXIST=拒绝,绝不 rename 覆盖);
// 目标隔离在受理校验(永不指向活动源或仓库)。危险的「覆盖能力」
// 不存在,确认无从授权任何东西。域证据:SubmitRestore/SubmitVerify
// 以 Danger 零值提交(operation.New 零值 = NORMAL,直进执行,Confirm
// NOT_REQUIRED 终身)——对比 trash purge(DANGEROUS+Confirm):purge
// 销毁数据,恢复只在隔离目标创建。冲突的解决是用户在目标侧的动作
// (清理/换目标后 re-plan),不是确认流;操作结局观察属操作读面
// (operations.go,naslo-can),本面不设 confirm/读取端点。
//
// 管理删除动词裁决(naslo-sfqdy 接线):域 ReclaimOrphans/
// ConfirmOrphanReclaim(naslo-vmbh1)与 ResubmitGC/ConfirmGCResubmit
// (naslo-scbx.1)此前零生产调用——操作员无法触发,修复是死代码。本面
// 补齐产品面(路由/门/幂等与 handleSubmitRun 逐字同款):
//
//	POST /api/v1/backup/tasks/{taskUid}/orphans/reclaim
//	    提交孤儿回收 Operation(kind protection.backup.orphan.reclaim,
//	    DANGEROUS/PENDING)→ 202。retention 关闭任务唯一的回收路径;
//	    域冻结「账本权威 + OPEN 登记」的当前孤儿集,零候选 typed 拒绝。
//	POST /api/v1/backup/orphans/reclaim/{opUid}/confirm
//	    确认腿 → 200。admin 门同提交;提交人绑定判定在域(他人确认
//	    typed PERMISSION_DENIED)。无幂等键:操作 uid 即幂等把手
//	    (trash purge / snapshot restore confirm 同纪律)。确认路由按操
//	    作寻址——提交按资源寻址、确认按操作寻址的不对称是 snapshot 面
//	    既有先例(/protection/snapshots/restores/{opUid}/confirm),本面
//	    不发明新形状。
//	POST /api/v1/backup/tasks/{taskUid}/gc/resubmit/{failedOpUid}
//	    提交 GC 显式重提交(kind protection.backup.gc.resubmit,
//	    DANGEROUS/PENDING)→ 202。FAILED GC 操作的用户显式重试入口
//	    (自动路径下一 tick 自会重提,故为附带接线;路由与回收同构、
//	    同门同账本)。失败 OP 引用逐字转发,是幂等语义形状的一部分。
//	POST /api/v1/backup/gc/resubmit/{opUid}/confirm
//	    重提交确认腿 → 200(与回收确认同纪律)。
//
// 两个域动词自身把确认绑定到冻结在 params 里的提交人(Subject);
// 本面把 principal 逐字转发进装配,装配转发进域——传输面零复制绑定
// 语义,绑定拒绝逐字透传(PERMISSION_DENIED 403)。
//
// 幂等(sync.go/trash purge 同款裁决链,一处域形状差异必须写明):
// restore/verify 提交必带 Idempotency-Key。缺席 428
// PRECONDITION_REQUIRED(upload commit 的 If-Match 必填先例);形状
// 预算 ≤200 字节(sync.go 的账本唯一键列传输预算);逐字转发
// (principal + key)。绑定判断在装配的账本实现(operation.Store
// .Create 的既有钉测):同 key + 语义同请求(pointUid+target+include
// 的 canonical 形状同)→ 重放已录结局,与首次同一 202 信封;同 key +
// 语义异请求 → 409 IDEMPOTENCY_KEY_REUSED,什么都不提交。
//
//	域形状差异(装配警告):protection.SubmitRestore 按 lrj.3 的手工
//	纪律自己铸造域内操作幂等键("protection:restore:<planKey>:<hex>"
//	——每次提交都是全新操作,resume 身份在账本 planKey,不在幂等键),
//	SubmitVerify 干脆不带键。因此 HTTP Idempotency-Key 不能转发进域:
//	装配必须在 (principal, key) 维度自建传输账本(record-and-replay),
//	同 key 重放时返回已录操作行、绝不二次调用域提交。裸转发会让重放
//	静默分裂成第二个操作(lrz.3 语义下无害但违背本契约的「重复不扩
//	影响」)。
//
// typed 透传:NOT_FOUND(未知任务/恢复点,404)、DEPENDENCY_BLOCKED
// (点非 ACTIVE/PRESENT/HEALTHY——restore 与 verify 的资格门同源,
// 409)、OBSERVATION_STALE(锚定读回漂移,409)、SCHEMA_INVALID(目标
// 隔离/选集语法/verify 词汇,422)都是域码,本面零重包——信封
// code/message/details 逐字、状态取域 Define 的固定映射。
//
// 依赖方向(sync.go/trash.go/notify.go 同款,archtest 规则 (b)/(e)):
// api 不 import internal/domain/protection;域事实经 BackupSurface 消
// 费者小接口进入,视图是本文件的投影类型(装配逐字段搬运;域
// RestorePreview 的 wire 标签逐字镜像,ManifestItem 同)。typed 拒绝
// 逐字透传。
//
// 面内纪律(identity-security.md §4):会话门复用 SessionCookieName +
// SessionResolver(trash.go 同型;protection 域面不收 principal——单
// 租户产品面,principal 只供传输账本 (principal, key) 键);JSON 严格
// 解码(unknown field/重复键=422);请求体预算:恢复计划 64 KiB(通
// 用档——include 选集可能携带大量路径,sync resolve 同档)、verify
// 16 KiB(单词小定形);错误一律 errs 信封;CSRF 由装配层既有
// CSRFMiddleware 包裹本 mux(POST 是 unsafe 方法,notify.go 同姿势,
// 不在此重复);读写管道是本面私有副本(独立命名,不与并行改动中的
// 既有文件共享非导出符号)。
//
// 逐请求授权门(naslo-1obz,zcpo 补齐残余;versions.go
// RestoreTargetAuthorizer 同族):恢复目标位置与恢复点读侧都有逐请求授
// 权半环(BackupAuthorizer),判定链在装配以 files 词汇的既有链闭合,门
// 先于域调用、surface 内不重复判定(versions_wiring.go 同姿势);授权面
// 不放假门:authorizer 缺席即构造拒绝(fail-closed)。naslo-zcpo 把半环
// 补到全端点:任务列表逐行过任务读门(与该任务恢复点枚举同一判定链,
// 无权行整行剔除——全量枚举不再泄露他人任务的名/源/仓库路径);verify
// 提交与验证证据读过恢复点读门(verify 做真抽取,读的是恢复点源内容,
// 与预览/恢复提交同一门)。

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// 传输面常量(幂等键头与预算复用 sync.go 的包级导出常量,trash.go 同)。
const (
	// MaxBackupPlanBodyBytes 是 preview/restore 请求体预算(通用 64 KiB
	// 档:include 选集可能携带大量路径;词汇上限单点在域)。
	MaxBackupPlanBodyBytes = 64 << 10
	// MaxBackupVerifyBodyBytes 是 verify 请求体预算(单词小定形)。
	MaxBackupVerifyBodyBytes = 16 << 10
)

// BackupTaskView 是一条备份任务的投影(域 BackupTask 的客户端相关子
// 集,装配逐字段搬运)。Schedule/Retention 是任务行里存储的词汇文档
// 逐字(jsonx.RawMessage of ScheduleJSON/RetentionJSON——ParseSchedule/
// ParseRetention 是域的唯一解释点并在每次 scan 重钉,本面不重新解释);
// LastScheduledSlot 是调度窗口的消费事实(” = 从未消费,省略)。
// AppSource 是官方应用源(naslo-bshq):source 词为应用词的任务携带
// kind+appUid 投影;路径任务省略。
type BackupTaskView struct {
	UID               string                   `json:"uid"`
	Name              string                   `json:"name"`
	Source            string                   `json:"source"`
	Target            string                   `json:"target"`
	Schedule          json.RawMessage          `json:"schedule"`
	Retention         json.RawMessage          `json:"retention"`
	Enabled           bool                     `json:"enabled"`
	LastScheduledSlot string                   `json:"lastScheduledSlot,omitempty"`
	AppSource         *BackupTaskAppSourceView `json:"appSource,omitempty"`
	CreatedAt         string                   `json:"createdAt"`
	UpdatedAt         string                   `json:"updatedAt"`
}

// BackupTaskAppSourceView 是任务应用源的投影(域词法 app:<kind>:<uid> 的
// 结构化两词;域 AppSourceOf 是唯一解释点,本面零复制词法)。
type BackupTaskAppSourceView struct {
	Kind   string `json:"kind"`
	AppUID string `json:"appUid"`
}

// BackupAppCompositionView 是恢复点应用组成的投影(域 AppComposition 的
// 逐字段镜像,wire 标签逐字一致,naslo-bshq)。Credentials 是密封凭据引
// 用(purpose+ref,凭据明文永不越过域面);External 是 external 依赖在
// 组合时刻的既有保护状态观察(COVERED 携带最新合格覆盖点;UNPROTECTED
// 是诚实缺席);Artifact 是上游产物事实文档逐字。
type BackupAppCompositionView struct {
	Kind              string                       `json:"kind"`
	AppUID            string                       `json:"appUid"`
	BackendInstanceID string                       `json:"backendInstanceId,omitempty"`
	SupportedContract string                       `json:"supportedContract,omitempty"`
	ArtifactVersion   string                       `json:"artifactVersion"`
	RecordedVersion   string                       `json:"recordedVersion"`
	Credentials       []BackupAppCredentialRefView `json:"credentials"`
	RawDataSource     string                       `json:"rawDataSource"`
	Artifact          json.RawMessage              `json:"artifact,omitempty"`
	External          []BackupAppExternalStateView `json:"external,omitempty"`
}

// BackupAppCredentialRefView 是一个密封凭据引用的投影(域 AppCredentialRef
// 逐字段镜像)。
type BackupAppCredentialRefView struct {
	Purpose string `json:"purpose"`
	Ref     string `json:"ref"`
}

// BackupAppExternalStateView 是一处 external 依赖保护状态的投影(域
// AppExternalState 逐字段镜像;state 词汇 COVERED|UNPROTECTED 由域钉)。
type BackupAppExternalStateView struct {
	Name       string   `json:"name"`
	Paths      []string `json:"paths"`
	State      string   `json:"state"`
	TaskUID    string   `json:"taskUid,omitempty"`
	PointUID   string   `json:"pointUid,omitempty"`
	CapturedAt string   `json:"capturedAt,omitempty"`
}

// BackupAppRestoreView 是恢复方向 app 腿能力词的投影(域
// AppRestoreAvailability 逐字段镜像):本面恢复的是恢复点的原始数据半
// 边(逐 item 隔离恢复语义零改动);应用半边的编排还原能力按 kind 如实
// 披露(jellyfin 上游 restore 事实在场但编排不在本面;immich 事实面无
// restore 动词——词逐字上屏,不发明事实面没有的动词)。
type BackupAppRestoreView struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// BackupPointView 是一条恢复点账本行的投影(域 RecoveryPoint 的客户端
// 相关子集)。State/Accessibility/Integrity 是决策三轴(restore 要求
// ACTIVE+PRESENT+HEALTHY,verify 要求 ACTIVE+PRESENT,资格门在域);
// runKey/tag(引擎侧重读名)、manifest digest/回执(验收内部事实)不
// 上 wire;验证证据关联是 verify/latest 读端点(naslo-5lf,证据行投影
// 见 BackupVerifyEvidenceView)。
type BackupPointView struct {
	UID           string `json:"uid"`
	TaskUID       string `json:"taskUid"`
	Slot          string `json:"slot,omitempty"` // '' = 手动运行
	SnapshotID    string `json:"snapshotId"`
	State         string `json:"state"`
	Accessibility string `json:"accessibility"`
	Integrity     string `json:"integrity"`
	CapturedAt    string `json:"capturedAt"`
	UpdatedAt     string `json:"updatedAt"`
	// App 是官方应用组成的披露(naslo-bshq;账本 receipt 的 app 块读回,
	// 路径任务省略)。单一点 = 原始数据半边(引擎锚定)+ 应用半边(组合
	// 事实)的单一恢复点。
	App *BackupAppCompositionView `json:"app,omitempty"`
}

// BackupManifestItemView 是覆盖清单里一项的投影(域 ManifestItem 的逐
// 字段镜像,wire 标签逐字一致)。Type 是引擎节点词("file"/"dir" 是恢
// 复面仅会发布的词——NAMES_CONTENTS_ONLY 在域受理钉死)。
type BackupManifestItemView struct {
	RelativePath string `json:"relativePath"`
	Type         string `json:"type"`
	Size         int64  `json:"size"`
}

// RestorePreviewView 是恢复前展示的投影(§8.1 来源/目标/覆盖范围/依
// 赖;域 RestorePreview 的逐字段镜像,wire 标签逐字一致——展示与冻结
// 决策来自同一次受理推导,本面不改一字)。Source 是清单推导的捕获根、
// Repository 是依赖(必须保持可达的备份仓库)、Target 是隔离目标;
// Coverage 是完整锚定覆盖(选集只收窄发布集,Include 空 = 全覆盖)。
type RestorePreviewView struct {
	TaskUID        string                   `json:"taskUid"`
	TaskName       string                   `json:"taskName"`
	PointUID       string                   `json:"pointUid"`
	SnapshotID     string                   `json:"snapshotId"`
	CapturedAt     string                   `json:"capturedAt"`
	Source         string                   `json:"source"`
	Repository     string                   `json:"repository"`
	Target         string                   `json:"target"`
	Coverage       []BackupManifestItemView `json:"coverage"`
	CoverageDigest string                   `json:"coverageDigest"`
	Include        []string                 `json:"include,omitempty"`
	PlanKey        string                   `json:"planKey"`
	// App/AppRestore 是官方应用组成的披露(naslo-bshq;域 RestorePreview
	// 同名字段的逐字投影,应用任务专属,路径任务省略)。
	App        *BackupAppCompositionView `json:"app,omitempty"`
	AppRestore *BackupAppRestoreView     `json:"appRestore,omitempty"`
}

// BackupOperationView 是一条操作行的提交视图(装配从 operation.Operation
// 逐字段搬运;trash TrashPurgeView 同形状)。State 是 §9 六态词汇;
// restore/verify 以 NORMAL 提交 → Confirm NOT_REQUIRED 终身。Result 是
// 操作行 result_json 逐字(终态前为空,省略);进度与终局观察属操作
// 读面(operations.go),本视图只回答「受理了没有、把手是什么」。
type BackupOperationView struct {
	UID          string          `json:"uid"`
	Kind         string          `json:"kind"`
	Target       string          `json:"target"`
	State        string          `json:"state"`
	Danger       string          `json:"danger"`
	Confirm      string          `json:"confirm"`
	ErrorMessage string          `json:"errorMessage,omitempty"`
	Result       json.RawMessage `json:"result,omitempty"`
}

// RestoreSubmitView 是恢复提交的 202 应答(域 SubmitRestore 双返回
// (preview, op) 的投影):Operation 是异步把手,Preview 是冻结决策的
// 展示(与 preview 端点同一推导——客户端所见即所冻,preview 调用与
// 提交之间无漂移窗)。
type RestoreSubmitView struct {
	Operation BackupOperationView `json:"operation"`
	Preview   RestorePreviewView  `json:"preview"`
}

// BackupRestorePlan 是 preview/restore 共用的请求体(include 为空 =
// 全覆盖)。恢复目标寻址(naslo-oivm.3):(TargetRootID=spc-*, TargetRel)
// 过 EffectiveStorageRW——目标绝对化与隔离校验单点在装配(域收绝对路径,
// 词汇不变);'target' 视根词形退役。
type BackupRestorePlan struct {
	TargetRootID string   `json:"targetRootId"`
	TargetRel    string   `json:"targetRel"`
	Include      []string `json:"include,omitempty"`
}

// BackupVerifyPlan 是 verify 的请求体(level 词汇 CONTENT_METADATA|
// RESTORE_DRILL,校验单点在域)。
type BackupVerifyPlan struct {
	Level string `json:"level"`
}

// BackupAuthorizer 是 backup 面的逐请求授权门族(naslo-1obz;versions.go
// RestoreTargetAuthorizer 的同族半环,判定链在装配以 files 词汇的既有链
// 闭合,不旁路):恢复目标位置是写操作(§6.3「其他已授权位置」),恢复点
// 读侧是他人数据的内容读(§6.3「查询……均按当前权限检查」)。拒绝是
// typed PERMISSION_DENIED(或寻址事实缺席的域码),本面逐字透传。
type BackupAuthorizer interface {
	// AuthorizeRestoreTarget 恢复目标位置的逐请求授权门(显式目标)。
	AuthorizeRestoreTarget(ctx context.Context, principal string, plan BackupRestorePlan) error
	// AuthorizeTaskRead 一个备份任务元数据行的读授权(任务列表的逐行
	// 过滤门,naslo-zcpo;判定链与恢复点枚举同源:路径任务按捕获根过
	// files.read,应用源任务收 admin)。
	AuthorizeTaskRead(ctx context.Context, principal, taskUID string) error
	// AuthorizeTaskPointsRead 一个任务的恢复点枚举读授权。
	AuthorizeTaskPointsRead(ctx context.Context, principal, taskUID string) error
	// AuthorizePointRead 一个恢复点的读侧授权(预览/提交的源内容、
	// verify 提交与验证证据读,naslo-zcpo)。
	AuthorizePointRead(ctx context.Context, principal, pointUID string) error
}

// BackupVerifyEvidenceView 是一行验证证据的投影(域 VerifyEvidence 的逐
// 字段搬运,naslo-5lf 读面)。Evidence 是存储的证据文档逐字——域
// RecordVerifyEvidence 钉非空 canonical 单行 JSON(DDL CHECK 同钉
// length ≥ 2),json.RawMessage 嵌入即逐字(BackupTaskView.Schedule 同
// 纪律),本面不重新解释证据内容;Level/Outcome 是域两级词汇(词表由
// 域常量与 DDL CHECK 同钉);AnchorDigest 是该次验证所对照的账本锚。
type BackupVerifyEvidenceView struct {
	UID          string          `json:"uid"`
	PointUID     string          `json:"pointUid"`
	Level        string          `json:"level"`
	Outcome      string          `json:"outcome"`
	AnchorDigest string          `json:"anchorDigest"`
	Evidence     json.RawMessage `json:"evidence"`
	CreatedAt    string          `json:"createdAt"`
}

// BackupOrphanView 是一行孤儿快照登记的投影(域 OrphanSnapshot 的读面子
// 集,naslo-y7nqz 任务详情投影段):快照已落仓库而账本没有行(或尚未有
// 行)的可回收证据。State 是登记面词汇 OPEN|RECLAIMED|PROVEN_ABSENT(域
// 常量与 DDL CHECK 同钉;ANCHORED 是账本镜像——那些快照已是恢复点、
// points 面可见,不入孤儿读面);Note 是结算注记(结算行才有,OPEN 行
// 省略);Tag 是引擎重读名,runKey+snapshotId 已唯一寻址同一事实,不上
// wire。孤儿不是恢复点:本段独立投影,绝不混入 points 列表。
type BackupOrphanView struct {
	UID          string `json:"uid"`
	SnapshotID   string `json:"snapshotId"`
	Slot         string `json:"slot,omitempty"` // '' = 手动运行
	RunKey       string `json:"runKey"`
	DiscoveredAt string `json:"discoveredAt"`
	State        string `json:"state"`
	Note         string `json:"note,omitempty"`
}

// BackupSurface 是 backup 传输面的消费者侧小接口(装配在
// internal/domain/protection 之上实现;typed 拒绝逐字透传)。
//
// SubmitRestore/SubmitVerify 的幂等账本契约(装配实现必须满足;见本
// 文件头「域形状差异」——域不收键,绑定在传输账本):
//   - 首次提交(账本未见该 key)→ 调域提交,结局记在 (principal, key) 下;
//   - 同 (principal, key) + 语义同请求(pointUid+target+include /
//     pointUid+level 的 canonical 形状同)→ 重放:返回已录结局,不再
//     调域(重复不扩影响);
//   - 同 (principal, key) + 语义异请求 → typed IDEMPOTENCY_KEY_REUSED
//     (409),什么都不提交。
type BackupSurface interface {
	// ListTasks 列全部任务(域 ListTasks;enabled+disabled,创建序)。
	ListTasks(ctx context.Context) ([]BackupTaskView, error)
	// ListPoints 列一个任务的恢复点(域 PointsByTask;捕获序旧→新)。
	ListPoints(ctx context.Context, taskUID string) ([]BackupPointView, error)
	// PreviewRestore 恢复前展示(域 PreviewRestore;纯推导,无副作用)。
	// 计划整体转发:目标 (rootId, rel) 的绝对化在装配(域收绝对路径)。
	PreviewRestore(ctx context.Context, pointUID string, plan BackupRestorePlan) (RestorePreviewView, error)
	// SubmitRestore 提交恢复 Operation(域 SubmitRestore;NORMAL 直进
	// 执行;幂等契约见上)。
	SubmitRestore(ctx context.Context, principal, pointUID, idempotencyKey string, plan BackupRestorePlan) (RestoreSubmitView, error)
	// SubmitVerify 提交验证 Operation(域 SubmitVerify;level 词汇校验
	// 单点在域;幂等契约见上)。
	SubmitVerify(ctx context.Context, principal, pointUID, idempotencyKey, level string) (BackupOperationView, error)
	// SubmitRun 受理一次任务的手动运行(naslo-y6b1):与定时任务同一条
	// Protection/Restic 运行链(域 SubmitRun;停用任务 typed 拒绝,仓库
	// 身份/目标一致性由域的 engine-repo 对账门把守;同任务第二个在途
	// run typed OPERATION_IN_PROGRESS——手动与定时互斥的同一道围栏)。
	// 幂等键按 (principal, key) 绑定(装配账本,restore/verify 同契约)。
	SubmitRun(ctx context.Context, principal, taskUID, idempotencyKey string) (BackupOperationView, error)
	// ReclaimOrphans 提交一次显式孤儿回收 Operation(naslo-sfqdy 接线,
	// 域 ReclaimOrphans naslo-vmbh1):retention 关闭任务唯一的回收路径。
	// 域冻结「账本权威 + OPEN 登记」的当前孤儿集为 DANGEROUS 计划
	// (Subject=提交人,确认绑定提交人;零候选 typed 拒绝)。幂等键按
	// (principal, key) 绑定(装配账本,run 同契约;verb 区分字使
	// run/reclaim 同 {taskUid} 形状在共享账本里可判异)。
	ReclaimOrphans(ctx context.Context, principal, taskUID, idempotencyKey string) (BackupOperationView, error)
	// ConfirmOrphanReclaim 确认一条孤儿回收 DANGEROUS 操作(域
	// ConfirmOrphanReclaim):提交人绑定判定在域——他人确认 typed
	// PERMISSION_DENIED,任何状态都不动。无幂等键:操作 uid 本身就是
	// 幂等把手(重放确认同答)。
	ConfirmOrphanReclaim(ctx context.Context, principal, opUID string) (BackupOperationView, error)
	// ResubmitGC 提交一次 GC 显式重提交 Operation(naslo-sfqdy 附带接线,
	// 域 ResubmitGC naslo-scbx.1:FAILED GC 的用户显式重试入口,冻结
	// 当前置决策集,自动轴键空间永不与之相交)。幂等契约与 reclaim 同
	// (装配账本;失败 OP 引用是语义请求形状的一部分)。
	ResubmitGC(ctx context.Context, principal, taskUID, failedOpUID, idempotencyKey string) (BackupOperationView, error)
	// ConfirmGCResubmit 确认一条 GC 重提交 DANGEROUS 操作(域
	// ConfirmGCResubmit;提交人绑定判定在域,与 reclaim 确认同纪律)。
	ConfirmGCResubmit(ctx context.Context, principal, opUID string) (BackupOperationView, error)
	// LatestVerifyEvidence 读一个点在精确一级的最新已完成验证证据(域
	// LatestVerifyEvidence 读签名;不继承是查询形状——级不继承、点不
	// 继承)。found=false 是寻常的"该级从未验证"答案,不是错误(无证据
	// 语义裁决见文件头 verify/latest 端点注记);level 词汇校验单点在域。
	LatestVerifyEvidence(ctx context.Context, pointUID, level string) (BackupVerifyEvidenceView, bool, error)
	// ListOrphans 列一个任务的孤儿快照读面(naslo-y7nqz,域
	// OrphanSnapshotsAuditByTask:OPEN + RECLAIMED/PROVEN_ABSENT 审计史,
	// ANCHORED 账本镜像不入读面;发现序旧→新)。第二个返回值是 OPEN 行数
	// (活泄漏计数;词汇比较单点在装配,本面不复制状态词)。孤儿不是恢复
	// 点:这是独立投影段,绝不混入 ListPoints。
	ListOrphans(ctx context.Context, taskUID string) ([]BackupOrphanView, int, error)
}

// BackupDeps 是装配注入面。Surface、Sessions 与 Authorizer 必填(构造期
// fail-closed:没有会话门,或没有目标/恢复点授权门的备份面不允许存在——
// 恢复是写操作,写位置无授权门的面不诚实;versions.go 构造纪律同款)。
type BackupDeps struct {
	Surface    BackupSurface
	Sessions   SessionResolver
	Authorizer BackupAuthorizer
	// AdminAuthorize 是本面管理动词(手动运行 naslo-y6b1、孤儿回收与 GC
	// 重提交 naslo-sfqdy)的 admin 角色门:备份任务是部署级事实——手动
	// 运行把 admin 登记的仓库凭据与捕获根投入执行,孤儿回收/GC 重提交
	// 是部署级仓库的删除授权,都不是个人范围(与 sync 任务写面同权威)。
	// nil 构造参数是装配错误——没有角色门的管理动词面不允许存在
	// (fail-open 禁止)。
	AdminAuthorize func(principal SessionPrincipal) error
	Now            func() time.Time // nil → time.Now
}

// BackupService 服务 /api/v1/backup。
type BackupService struct {
	surface        BackupSurface
	sessions       SessionResolver
	authorize      BackupAuthorizer
	adminAuthorize func(principal SessionPrincipal) error
	now            func() time.Time
}

// NewBackupService 接线备份恢复/验证面。
func NewBackupService(deps BackupDeps) (*BackupService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: backup requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: backup requires a session resolver")
	}
	if deps.Authorizer == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: backup requires a restore target and point authorizer (写位置无授权门的恢复面不允许存在)")
	}
	if deps.AdminAuthorize == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: backup requires an admin authorizer (没有角色门的管理动词面不允许存在)")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &BackupService{surface: deps.Surface, sessions: deps.Sessions,
		authorize: deps.Authorizer, adminAuthorize: deps.AdminAuthorize, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *BackupService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "backup")
	mux.Handle("GET /api/v1/backup/tasks", g.session(s.handleListTasks))
	mux.Handle("GET /api/v1/backup/tasks/{taskUid}/points", g.session(s.handleListPoints))
	// naslo-y7nqz:孤儿快照读面(任务详情投影段——OPEN 数量/发现时间/处置
	// 状态;孤儿不是恢复点,独立段不混入 points)。读门与 handleListPoints
	// 同门同授权器(裁决「复用任务恢复点的授权链」;拒绝语义照快照列表
	// naslo-xdp3 先例逐字同判,见 handleListOrphans)。
	mux.Handle("GET /api/v1/backup/tasks/{taskUid}/orphans", g.session(s.handleListOrphans))
	mux.Handle("POST /api/v1/backup/points/{pointUid}/restore/preview", g.session(s.handlePreviewRestore))
	mux.Handle("POST /api/v1/backup/points/{pointUid}/restore", g.session(s.handleSubmitRestore))
	mux.Handle("POST /api/v1/backup/points/{pointUid}/verify", g.session(s.handleSubmitVerify))
	mux.Handle("GET /api/v1/backup/points/{pointUid}/verify/latest", g.session(s.handleLatestVerifyEvidence))
	// naslo-y6b1:任务手动运行(admin 角色门——部署级任务,手动运行投入
	// 仓库凭据与捕获根;与定时任务同一条运行链,幂等键必填)。
	mux.Handle("POST /api/v1/backup/tasks/{taskUid}/run", g.admin(principalAdmin(s.adminAuthorize), s.handleSubmitRun))
	// naslo-sfqdy:孤儿回收(naslo-vmbh1 动词的产品面)与 GC 显式重提交
	// (naslo-scbx.1 动词的产品面,附带接线)——admin 角色门 + 幂等键
	// (handleSubmitRun 同款);确认腿同门、op uid 寻址、提交人绑定判定
	// 在域(DANGEROUS confirm 纪律,确认路由形状照 snapshot restores
	// confirm 先例:提交按资源寻址,确认按操作寻址)。
	mux.Handle("POST /api/v1/backup/tasks/{taskUid}/orphans/reclaim",
		g.admin(principalAdmin(s.adminAuthorize), s.handleSubmitOrphanReclaim))
	mux.Handle("POST /api/v1/backup/orphans/reclaim/{opUid}/confirm",
		g.admin(principalAdmin(s.adminAuthorize), s.handleConfirmOrphanReclaim))
	mux.Handle("POST /api/v1/backup/tasks/{taskUid}/gc/resubmit/{failedOpUid}",
		g.admin(principalAdmin(s.adminAuthorize), s.handleSubmitGCResubmit))
	mux.Handle("POST /api/v1/backup/gc/resubmit/{opUid}/confirm",
		g.admin(principalAdmin(s.adminAuthorize), s.handleConfirmGCResubmit))
	return mux
}

// handleSubmitRun 受理一次任务的手动运行(§2.3/§2.4)。顺序即语义:会话门
// → admin 角色门 → 幂等键形状(必填 428、预算 422)→ 域受理(任务存在性/
// 停用拒绝/仓库对账/占用围栏)。202 + 已接纳的 Operation 行——受理不等于
// 完成,结局(恢复点、验证状态)经操作面/事件观察;手动执行不隐式变更
// Schedule/Retention/Snapshot 配置,也不创建新仓库。
func (s *BackupService) handleSubmitRun(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	view, err := s.surface.SubmitRun(r.Context(), principal.UID, r.PathValue("taskUid"), key)
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// handleSubmitOrphanReclaim 提交一次显式孤儿回收(naslo-sfqdy 接线,
// 域 ReclaimOrphans naslo-vmbh1):retention 关闭任务唯一的孤儿回收路径。
// 顺序即语义:admin 角色门 → 幂等键形状(handleSubmitRun 同款)→ 域
// 受理(冻结当前孤儿集为 DANGEROUS 计划;零候选/未知任务 typed 拒绝)。
// 202 + 已接纳的操作行——受理不等于回收,结局经操作面观察;确认绑定
// 提交人(确认腿),本腿只冻结「谁请求了删除什么」。
func (s *BackupService) handleSubmitOrphanReclaim(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	view, err := s.surface.ReclaimOrphans(r.Context(), principal.UID, r.PathValue("taskUid"), key)
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// handleConfirmOrphanReclaim 确认一条孤儿回收 DANGEROUS 操作(提交人
// 绑定判定在域:他人确认 typed PERMISSION_DENIED,任何状态都不动)。
// 确认 CAS 与派发是同一变更,同步落库答 200;forget 由 runner 异步认领。
// 无幂等键:操作 uid 本身就是幂等把手(重放确认同答)。
func (s *BackupService) handleConfirmOrphanReclaim(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.ConfirmOrphanReclaim(r.Context(), principal.UID, r.PathValue("opUid"))
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleSubmitGCResubmit 提交一次 GC 显式重提交(naslo-sfqdy 附带接线,
// 域 ResubmitGC naslo-scbx.1:FAILED GC 操作的用户显式重试入口——人再
// 次决策,系统绝不自动递增尝试)。顺序即语义:admin 角色门 → 幂等键
// 形状 → 域受理(retention 关闭/原操作非 FAILED/任务错配 typed 拒绝;
// 当前置决策集冻结为 DANGEROUS 计划)。202 + 已接纳的操作行;失败 OP
// 引用经路径寻址,逐字转发。
func (s *BackupService) handleSubmitGCResubmit(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	view, err := s.surface.ResubmitGC(r.Context(), principal.UID,
		r.PathValue("taskUid"), r.PathValue("failedOpUid"), key)
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// handleConfirmGCResubmit 确认一条 GC 重提交 DANGEROUS 操作(提交人
// 绑定判定在域,与回收确认同纪律)。无幂等键:操作 uid 即幂等把手。
func (s *BackupService) handleConfirmGCResubmit(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.ConfirmGCResubmit(r.Context(), principal.UID, r.PathValue("opUid"))
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// requireIdempotencyKey 是提交端点的键形状门(必填 428、预算 422;
// sync.go/trash.go 同款,独立实现不共享非导出符号)。
func requireIdempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "backup", errs.E(errs.CodePreconditionRequired,
			"backup: submission requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return "", false
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "backup", errs.E(errs.CodeSchemaInvalid,
			"backup: Idempotency-Key must be at most 200 bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return "", false
	}
	return key, true
}

type backupTasksResponse struct {
	Tasks []BackupTaskView `json:"tasks"`
}

// handleListTasks 列当前主体可读的任务(域 ListTasks 全列,读侧逐行过
// 授权门)。顺序即语义:会话门 → 域全列 → 逐行任务读门(与该任务恢复
// 点枚举同一判定链:路径任务按捕获根过 files.read,应用源任务收
// admin)——无权行整行剔除,任务名与源/仓库路径零泄露;拒绝
// (PERMISSION_DENIED)与行已不在册(NOT_FOUND,列表与门读回之间的并
// 发消失)都按「不可见」处理,门的其他 typed 错误如实上抛(证据通道失
// 效不是过滤理由,也不是放行理由)。全不可读是 200 + [](诚实空答,不
// 是 403——与 handleListPoints 的空答同姿势;403 是寻址读的答案,列表
// 没有单一寻址)。
func (s *BackupService) handleListTasks(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	tasks, err := s.surface.ListTasks(r.Context())
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	visible := make([]BackupTaskView, 0, len(tasks))
	for _, task := range tasks {
		if err := s.authorize.AuthorizeTaskRead(r.Context(), principal.UID, task.UID); err != nil {
			if errs.Is(err, errs.CodePermissionDenied) || errs.Is(err, errs.CodeNotFound) {
				continue
			}
			writeError(w, "backup", err)
			return
		}
		visible = append(visible, task)
	}
	writeJSON(w, http.StatusOK, backupTasksResponse{Tasks: visible})
}

type backupPointsResponse struct {
	TaskUID string            `json:"taskUid"`
	Points  []BackupPointView `json:"points"`
}

// handleListPoints 列一个任务的恢复点(域 PointsByTask)。顺序即语义:
// 会话门 → 恢复点读侧授权门(任务寻址逐字交给装配判定链)→ 域。未知
// 任务的存在性答案在授权门(装配以域读回裁决,不泄露他人任务的在册事
// 实);空集是 [] 不是 null。
func (s *BackupService) handleListPoints(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	taskUID := r.PathValue("taskUid")
	if err := s.authorize.AuthorizeTaskPointsRead(r.Context(), principal.UID, taskUID); err != nil {
		writeError(w, "backup", err)
		return
	}
	points, err := s.surface.ListPoints(r.Context(), taskUID)
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	if points == nil {
		points = []BackupPointView{}
	}
	writeJSON(w, http.StatusOK, backupPointsResponse{TaskUID: taskUID, Points: points})
}

type backupOrphansResponse struct {
	TaskUID   string             `json:"taskUid"`
	Orphans   []BackupOrphanView `json:"orphans"`
	OpenCount int                `json:"openCount"`
}

// handleListOrphans 列一个任务的孤儿快照读面(naslo-y7nqz 任务详情投影
// 段:OPEN 孤儿数量/发现时间/处置状态/必要诊断 runKey;孤儿不是恢复点,
// 独立投影段,绝不混入 points 列表)。读门与 handleListPoints 同门同授权
// 器(裁决「复用任务恢复点的授权链」:AuthorizeTaskPointsRead——路径任务
// 按捕获根归因 files.read,应用任务收 admin)。拒绝语义照快照列表的授权
// 先例(naslo-xdp3「全不可读为空列表」)逐字同判:PERMISSION_DENIED 与
// NOT_FOUND 都按「不可见」处理——未授权主体与未知任务同一答词(200 +
// 诚实空段,openCount 0),不泄露任务在册事实;门的其他 typed 错误如实
// 上抛(证据通道失效不是过滤理由,也不是放行理由)。本端点是 GET 纯读,
// 无幂等键、无请求体;空集是 [] 不是 null。
func (s *BackupService) handleListOrphans(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	taskUID := r.PathValue("taskUid")
	if err := s.authorize.AuthorizeTaskPointsRead(r.Context(), principal.UID, taskUID); err != nil {
		if errs.Is(err, errs.CodePermissionDenied) || errs.Is(err, errs.CodeNotFound) {
			writeJSON(w, http.StatusOK, backupOrphansResponse{TaskUID: taskUID, Orphans: []BackupOrphanView{}})
			return
		}
		writeError(w, "backup", err)
		return
	}
	orphans, openCount, err := s.surface.ListOrphans(r.Context(), taskUID)
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	if orphans == nil {
		orphans = []BackupOrphanView{}
	}
	writeJSON(w, http.StatusOK, backupOrphansResponse{TaskUID: taskUID, Orphans: orphans, OpenCount: openCount})
}

// handlePreviewRestore 恢复前展示(§8.1):来源/目标/覆盖范围/依赖逐字
// 投影。无幂等键:纯推导,不建操作、不碰目录、无账本事实。顺序即语义:
// 会话门 → 体 → 恢复点读侧授权门(源内容)→ 目标位置授权门 → 域。
func (s *BackupService) handlePreviewRestore(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var in BackupRestorePlan
	if !decodeJSON(w, r, "backup", &in, MaxBackupPlanBodyBytes) {
		return
	}
	pointUID := r.PathValue("pointUid")
	if err := s.authorize.AuthorizePointRead(r.Context(), principal.UID, pointUID); err != nil {
		writeError(w, "backup", err)
		return
	}
	if err := s.authorize.AuthorizeRestoreTarget(r.Context(), principal.UID, in); err != nil {
		writeError(w, "backup", err)
		return
	}
	preview, err := s.surface.PreviewRestore(r.Context(), pointUID, in)
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	writeJSON(w, http.StatusOK, normalizePreview(preview))
}

// handleSubmitRestore 提交恢复 Operation。顺序即语义:会话门 → 幂等键
// 形状(必填 428、预算 422)→ 计划严格解码 → 恢复点读侧授权门(源内
// 容)→ 目标位置授权门 → 传输账本(principal + key + 计划逐字交给装配;
// 绑定判断在装配,域不收键——见文件头)。202 + 操作视图 + 冻结计划展
// 示;重放已录结局与首次提交同一 202 信封。
func (s *BackupService) handleSubmitRestore(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var in BackupRestorePlan
	if !decodeJSON(w, r, "backup", &in, MaxBackupPlanBodyBytes) {
		return
	}
	pointUID := r.PathValue("pointUid")
	if err := s.authorize.AuthorizePointRead(r.Context(), principal.UID, pointUID); err != nil {
		writeError(w, "backup", err)
		return
	}
	if err := s.authorize.AuthorizeRestoreTarget(r.Context(), principal.UID, in); err != nil {
		writeError(w, "backup", err)
		return
	}
	view, err := s.surface.SubmitRestore(r.Context(), principal.UID, pointUID, key, in)
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	view.Preview = normalizePreview(view.Preview)
	writeJSON(w, http.StatusAccepted, view)
}

// handleSubmitVerify 提交验证 Operation。level 词汇校验单点在域
// (越界词 typed 422 逐字透传);幂等键纪律与 restore 同(见文件头)。
// 顺序即语义:会话门 → 幂等键形状 → 体严格解码 → 恢复点读侧授权门
// (verify 做真抽取,读的是恢复点源内容——naslo-zcpo;预览/恢复提交
// 同一门)→ 域。202 + 操作视图。
func (s *BackupService) handleSubmitVerify(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var in BackupVerifyPlan
	if !decodeJSON(w, r, "backup", &in, MaxBackupVerifyBodyBytes) {
		return
	}
	pointUID := r.PathValue("pointUid")
	if err := s.authorize.AuthorizePointRead(r.Context(), principal.UID, pointUID); err != nil {
		writeError(w, "backup", err)
		return
	}
	view, err := s.surface.SubmitVerify(r.Context(), principal.UID, pointUID, key, in.Level)
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// backupVerifyEvidenceResponse 是 verify/latest 的应答信封:寻址两键逐
// 字回显,evidence 是证据行投影(有则出现、无则省略——事实缺席省略,
// lastScheduledSlot/Result 同纪律)。
type backupVerifyEvidenceResponse struct {
	PointUID string                    `json:"pointUid"`
	Level    string                    `json:"level"`
	Evidence *BackupVerifyEvidenceView `json:"evidence,omitempty"`
}

// handleLatestVerifyEvidence 读点×level 的最新已完成验证证据(naslo-5lf,
// §8.1「成功以数据读回复核为准」的查询面)。顺序即语义:会话门 → 恢复
// 点读侧授权门(证据是点侧在册事实,与预览/提交同一门——naslo-zcpo)→
// level 逐字转发(词汇校验单点在域:缺席/越界词由域 typed
// SCHEMA_INVALID 422 逐字透传,本面不前置复制词汇表)→ 域读签名。无证
// 据是 200 + evidence 省略的寻常答案(裁决依据见文件头 verify/latest
// 端点注记:域 found=false 是寻常答案、点存在性不在读面形状里,404 会
// 发明语义);本端点是 GET 纯读,无幂等键、无请求体。
func (s *BackupService) handleLatestVerifyEvidence(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	pointUID := r.PathValue("pointUid")
	if err := s.authorize.AuthorizePointRead(r.Context(), principal.UID, pointUID); err != nil {
		writeError(w, "backup", err)
		return
	}
	level := r.URL.Query().Get("level")
	ev, found, err := s.surface.LatestVerifyEvidence(r.Context(), pointUID, level)
	if err != nil {
		writeError(w, "backup", err)
		return
	}
	resp := backupVerifyEvidenceResponse{PointUID: pointUID, Level: level}
	if found {
		resp.Evidence = &ev
	}
	writeJSON(w, http.StatusOK, resp)
}

// normalizePreview 把空覆盖正规化为 [](覆盖是展示列表,空集是 [] 不是
// null——notify/trash 同纪律;域投影零改字的边界内正规化)。
func normalizePreview(v RestorePreviewView) RestorePreviewView {
	if v.Coverage == nil {
		v.Coverage = []BackupManifestItemView{}
	}
	return v
}
