package sync

// 域内数据面端口(§8.2:比较/复制经 port 进行)。真实适配器在包外
// ——消费者声明接口,装配注入实现;引擎测试用包内 fake(故障注入面
// 一并移植)。本文件复用旧仓 ports.go 的形状(考古裁决:整个包最好的
// 文件,reuse),依赖面换成 naslo 的 errs/jsonx。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strconv"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// EndpointSelector 为 transport 命名一个端点:已准入的 storage 加其视野
// 内的规范 scope。引擎从准入任务规格逐字推导,run 寻址的端点永远是准入
// 钉住的端点。
type EndpointSelector struct {
	StorageUID string
	Scope      string
}

// SelectorOf 把准入端点 ref 投影成 transport selector(每次 pass 唯一
// 的构造点;scope 走存储容差读取)。
func SelectorOf(ref EndpointRef) EndpointSelector {
	return EndpointSelector{
		StorageUID: ref.StorageUID,
		Scope:      CanonicalScopeOrEmpty(ref.Scope),
	}
}

// EndpointIdentity 是一个端点可验证的真实对象身份(§8.2:身份重建使
// 基线失效)。Incarnation 变化(重挂载、重绑、克隆恢复)使旧身份下
// 建立的一切基线不可信。
type EndpointIdentity struct {
	StorageUID     string
	Incarnation    int64
	IdentityDigest string
}

// FileEntry 是一个被枚举的文件(相对端点 scope)。Version 是 transport
// 的不透明、逐对象稳定 version token——真实对象身份,绝不是 mtime/size/
// 文件名(§8.2:mtime/size/inode 只能作扫描提示,不能单独证明内容未变)。
// Digest 是枚举期能产出的内容摘要("" = 只能经 Read/Verify 证明)。
type FileEntry struct {
	Rel     string
	Size    int64
	Version string
	Digest  string
}

// TreeScan 是一次枚举结果。任一部分读不到时 Complete=false——不完整
// 扫描是 BLOCKED,永远不是 keep/删除判断的依据(§8.2:枚举不完整…暂停
// 该轮,不把缺失当删除)。
type TreeScan struct {
	ScanID   string
	Entries  []FileEntry
	Complete bool
}

// SourceContent 是一次复制的稳定源窗口(§8.2:写入先在临时目标完成并
// 校验——校验的前提是窗口稳定;transport 无法证明稳定时报错)。
// Version/Digest 钉住被复制的内容。
//
// 窗口生命周期(NX-0471):端口只交出 io.Reader,窗口自身的纪律
// (EOF 自关闭、finalizer 兜底)永远看不到被消费者放弃的窗口。abandon
// 协议因此归引擎所有:每条丢弃窗口的退出路径——漂移拒绝、写拒绝、
// digest 不符——都经 abandonWindow 离开。窗口应当实现 io.Closer(真实
// 适配器都实现,适配器侧编译期钉断言),使放弃是确定性的:staged 临时
// 文件窗口在进程退出之前就被删除,finalizer 全程不参与。
type SourceContent struct {
	Version string
	Digest  string
	Size    int64
	Content io.Reader
}

// abandonWindow 放弃一个引擎不再消费的读窗口(NX-0471 的消费者侧)。
// Content 是端口上的 io.Reader,确定性释放搭在 best-effort io.Closer 上:
// 实现了 Closer 的窗口被关闭(幂等,与整窗耗尽的 EOF 自关闭可组合);
// 未实现的保持旧生命周期(适配器 finalizer,GC 何时收割不归引擎选)。
func abandonWindow(w SourceContent) {
	if w.Content == nil {
		return
	}
	if c, ok := w.Content.(io.Closer); ok {
		_ = c.Close()
	}
}

// DestWriteResult 记录一次持久目的端写的产出:目的端写后 version token
// (记入逐 item 基线)与实际写入字节的摘要。
type DestWriteResult struct {
	Version string
	Digest  string
}

// ObservedFile 是一次 Verify 的观察:目的端当前状态。
type ObservedFile struct {
	Version string
	Digest  string
	Size    int64
}

// SyncTransport 是双侧文件树端口:枚举、读、写(仅 no-replace 与条件
// 替换)、verify。结构性没有 delete——删除能力是单独的可选端口
// (SyncDeleter,naslo-dpt.6),适配器不可能被「劝」去删除,除非它显式
// 实现了删除端口,且引擎只在已授权 MIRROR_MIRROR 作业的轮次里调用它。
//
// Durability 契约:两个写方法只在目的端 durable 之后返回(§8.2:写入
// 先在临时目标完成并校验,再发布并更新基线)。所有方法在端点不可用/
// 身份不明时 fail closed;瞬态不可用与逻辑冲突是分离的 typed 词。
type SyncTransport interface {
	// Identity 读取当前可验证的端点身份。错误 = 端点不可用或身份不明
	// ——两者都阻塞本轮,永远不被映射成「空树」。
	Identity(ctx context.Context, ep EndpointSelector) (EndpointIdentity, error)
	// Scan 枚举端点 scope 下的文件树(只列文件;目录由路径隐含)。
	Scan(ctx context.Context, ep EndpointSelector) (TreeScan, error)
	// Read 打开一个源文件的稳定读窗口。返回内容必须与 Version/Digest
	// 完全一致;无法证明稳定的源报错(SOURCE_UNSTABLE)。
	Read(ctx context.Context, ep EndpointSelector, rel string) (SourceContent, error)
	// Probe 以轻量存在性观察回答源端 rel 是否仍是可映射的常规文件
	// (naslo-08ceh②):不开数据流、零字节传输——存在性提问绝不为此
	// 打开读窗(修前消费面用 Read 提问,整个源文件先全量下载再弃)。
	// 三态:nil = 在场;ErrSourceAbsent = 可证缺席;其余错误 = 无法证明
	// (链接/非常规对象/不可达——绝不是缺席证据,消费面按 §8.2 末行
	// 「不把读失败当删除依据」处置)。
	Probe(ctx context.Context, ep EndpointSelector, rel string) error
	// WriteNoReplace 原子创建 rel,拒绝已存在的目的地(§8.2 矩阵:不
	// 自动覆盖)。目的地已存在是 ErrDestinationOccupied。
	WriteNoReplace(ctx context.Context, ep EndpointSelector, rel string, src SourceContent) (DestWriteResult, error)
	// WriteConditionalReplace 仅在目的端仍显示 expectedVersion 时替换
	// (写前重验对侧的 fence;§8.2:「仅一侧变化…传播变更,写前重验
	// 对侧」)。版本漂移是 ErrDestinationChanged;写绝不盲覆盖。
	WriteConditionalReplace(ctx context.Context, ep EndpointSelector, rel, expectedVersion string, src SourceContent) (DestWriteResult, error)
	// Verify 为 VERIFYING 阶段重读一个目的端文件。缺失是
	// ErrDestinationMissing。
	Verify(ctx context.Context, ep EndpointSelector, rel string) (ObservedFile, error)
}

// SyncDeleter 是删除传播的可选端口(naslo-dpt.6,§8.2「一侧删除…按已
// 明确启用的删除传播规则执行」+「已授权自动任务每轮仍冻结本轮范围并
// 重验」)。引擎只在同时满足以下条件时调用它:
//
//   - 作业 Mode == MIRROR_MIRROR 且作业级授权事实成立
//     (sync_jobs.delete_authorized_at,显式动作 AuthorizeMirrorDeletion
//     落账,v035 列)——授权是显式动作,不是模式词的隐含默认;
//   - 逐项对当轮冻结基线重验通过(目的端仍在计划钉扎版本上、源端仍
//     缺失该路径);漂移=跳过+如实入账,绝不盲删。
//
// 装配的 transport 不实现本端口时:授权动作本身 typed 拒绝(给执行不了
// 的mandate发授权是假授权,能力不完整就拒绝,工程纪律 7),已授权作业
// 的删除轮次 BLOCKED(DELETION_UNSUPPORTED),绝不静默降级为保留继续跑。
type SyncDeleter interface {
	// DeleteConditional 仅在目的端仍显示 expectedVersion 时删除 rel
	// (与 WriteConditionalReplace 同一围栏纪律:冻结版本是本轮计划
	// 钉扎的事实,写/删都绝不盲动)。版本漂移是 ErrDestinationChanged;
	// 对象已消失是 ErrDestinationMissing(对删除而言 = 冻结事实已漂移,
	// 由引擎按跳过+入账处置,绝不是成功删除)。durable 之后才返回。
	DeleteConditional(ctx context.Context, ep EndpointSelector, rel, expectedVersion string) error
}

// transport 结果的 typed 词汇(errs 码在 API 面落地时经 errs.Declare/
// Define 接线;引擎把它们作为 run 报告词与 item 失败原因词使用,不发明
// 每调用点的新词)。
const (
	CodeDestinationChanged = errs.Code("DESTINATION_CHANGED")
	CodeSourceUnstable     = errs.Code("SOURCE_UNSTABLE")
	CodeDestinationMissing = errs.Code("DESTINATION_MISSING")
	CodeSourceAbsent       = errs.Code("SOURCE_ABSENT")
)

// transport 结果的 sentinel(类型化 *errs.Error,适配器可 wrap 且
// errors.Is 仍匹配)。
var (
	// ErrDestinationOccupied:CREATE 时目的地已出现——目的端独立变化
	// (冲突,绝不替换)。
	ErrDestinationOccupied = &errs.Error{Code: CodeDestinationChanged,
		Message: "destination appeared before the no-replace create"}
	// ErrDestinationChanged:条件替换输给并发目的端写(DESTINATION_CHANGED)。
	ErrDestinationChanged = &errs.Error{Code: CodeDestinationChanged,
		Message: "destination is not at the expected version"}
	// ErrDestinationMissing:VERIFY 发现目的端缺失。
	ErrDestinationMissing = &errs.Error{Code: CodeDestinationMissing,
		Message: "destination file is missing at verify"}
	// ErrSourceUnstable:源窗口无法证明版本稳定。
	ErrSourceUnstable = &errs.Error{Code: CodeSourceUnstable,
		Message: "source cannot prove a stable version for the copy window"}
	// ErrSourceAbsent:探针证实源文件缺席(NOT such file 的 typed 划界,
	// 2026-10-07 审查 P2-1)。删除传播的源缺失重验只认这个词——其余读
	// 错误(权限/网络/盘故障)区分不了缺失与不可读,按 §8.2 末行不把
	// 读失败当删除依据。
	ErrSourceAbsent = &errs.Error{Code: CodeSourceAbsent,
		Message: "source file is confirmed absent at the probe"}
)

// ---------------------------------------------------------------------------
// 基线「头」端口(sync_history_heads)与有效性判定
// ---------------------------------------------------------------------------

// EndpointIncarnation 是一个端点在基线头里的钉扎身份。
type EndpointIncarnation struct {
	StorageUID     string `json:"storageUid"`
	Incarnation    int64  `json:"incarnation"`
	IdentityDigest string `json:"identityDigest"`
}

// HeadRecord 是一行 sync_history_heads:一个 run 所信任的比较基线,
// 只在记录的端点化身与过滤代次下有效(§8.2:端点身份重建…要求重新确认
// 基线)。EndpointIncarnations 恒为 [source,destination] 侧序(三处
// RecordHeadTx 调用同序;readmissionCauseOf 按侧位匹配——同 StorageUID
// 双 scope 任务的两个化身共享 UID,不可按 UID 折叠,naslo-y4t9)。
type HeadRecord struct {
	JobUID               string
	Head                 string
	EndpointIncarnations []EndpointIncarnation
	FilterRevision       int64
	// Validity 是 HeadValid 或 HeadHistoryUnknown。
	Validity   string
	RecordedAt time.Time
}

// HistorySource 是基线有效性端口:回答任务是否还有可用的比较基线,
// 并记录新头。默认实现是控制库 store(dbHistory);测试注入 fake。
type HistorySource interface {
	// LatestHead 返回最近记录的头(任意有效性);ok=false = 从未记录。
	LatestHead(ctx context.Context, jobUID string) (HeadRecord, bool, error)
	// RecordHeadTx 在调用方事务内插入一个头行。
	RecordHeadTx(tx sqlTx, rec HeadRecord) error
	// MarkHeadUnknownTx 记录原基线不再可用(§8.2:失效即要求重新确认)。
	MarkHeadUnknownTx(tx sqlTx, jobUID, head string, now time.Time) error
}

// historyMaxAge 是扫描历史连续性预算。超龄只产生 HISTORY_WINDOW 诊断
// 词,不作废基线、不阻断轮次(2026-10-05 审查裁决:§8.2 的基线失效清单
// 是身份重建/完整扫描失败/基线丢失,年龄不在其中;旧仓"超 24h 暂停自动
// 覆盖"是删除传播经验,不能扩大为新需求,且 dailyAtUtc 日周期与 24h 窗
// 等宽必误触、失联>24h 必砖死)。删除传播启用后(naslo-dpt.6),此窗在
// 镜像计划器的删除门槛处生效(mirror.go ReasonDeleteHistoryStale):
// 超龄轮的删除候选保留+入账,本轮成功刷新头,下一轮自愈。
const historyMaxAge = 24 * time.Hour

// deletionContinuityOf 报告删除连续性门槛的单一判定(naslo-s42sv:预览
// 与执行轮此前各持一份实现,零值 RecordedAt 的分止单向存在——预览视为
// 连续、执行视为不连续,坏数据形态下预览投影删除面而执行轮实际保留)。
// 尺子按执行轮的保守方向钉:无头(从未基线化的首轮)不设限(dpt.6 裁决
// 首轮存量删除合法);已建立的头零值 RecordedAt = 「连续观察到当下」
// 不可证,视为不连续(删除面延后,本轮成功刷新头后自愈)。
func deletionContinuityOf(hasHead bool, recordedAt, now time.Time) bool {
	if !hasHead {
		return true
	}
	return !recordedAt.IsZero() && now.Sub(recordedAt) < historyMaxAge
}

// ReadmissionCause 分类基线为什么需要显式重新确认。"" = 头适用,无需
// 重新确认。这些词是 run 报告事实,不是 run 状态词。
type ReadmissionCause string

const (
	// ReadmissionCauseNone:头适用。
	ReadmissionCauseNone ReadmissionCause = ""
	// ReadmissionCauseHistoryWindow:头超过历史连续窗——两棵树没有被
	// 可证地连续观察到现在。运行时不阻断轮次(见 historyMaxAge 注释),
	// 仅作为删除门槛的输入(naslo-dpt.6 删除传播已启用)。
	ReadmissionCauseHistoryWindow ReadmissionCause = "HISTORY_WINDOW_EXCEEDED"
	// ReadmissionCauseIdentityDrift:头建立时的端点身份与当前观察不同
	// (同端点凭据轮换、远端 namespace 重建都是身份漂移;路径相同不
	// 证明端点相同)。
	ReadmissionCauseIdentityDrift ReadmissionCause = "ENDPOINT_IDENTITY_DRIFT"
	// ReadmissionCauseFilterRevision:头建立于不同过滤代次。
	ReadmissionCauseFilterRevision ReadmissionCause = "FILTER_REVISION_CHANGED"
	// ReadmissionCauseHeadInvalid:既有头已是 HISTORY_UNKNOWN(上一次
	// 判定已失效且此后无人重新接纳)。
	ReadmissionCauseHeadInvalid ReadmissionCause = "HEAD_HISTORY_UNKNOWN"
)

// readmissionCauseOf 对当前事实分类头的适用性——单一权威:引擎的运行
// 时判定与 Rebaseline 共用它,headApplies 是它的布尔投影,两者永不漂移。
// 头适用时返回 ReadmissionCauseNone。
func readmissionCauseOf(rec HeadRecord, src, dst EndpointIdentity, filterRevision int64, now time.Time) ReadmissionCause {
	if rec.Validity != HeadValid {
		return ReadmissionCauseHeadInvalid
	}
	if rec.FilterRevision != filterRevision {
		return ReadmissionCauseFilterRevision
	}
	if len(rec.EndpointIncarnations) != 2 {
		return ReadmissionCauseIdentityDrift
	}
	// 化身按侧位匹配(naslo-y4t9):记录腿恒写 [source,destination] 侧序
	// (engine 两处与 Rebaseline 的 RecordHeadTx 同序)。端点身份是
	// per-(storage,scope) 的——同 StorageUID 双 scope 任务的两个化身共享
	// UID,按 UID 折叠会让源侧对上目的侧化身,合法配置被误判漂移。
	srcInc, dstInc := rec.EndpointIncarnations[0], rec.EndpointIncarnations[1]
	if srcInc.StorageUID != src.StorageUID || srcInc.Incarnation != src.Incarnation || srcInc.IdentityDigest != src.IdentityDigest ||
		dstInc.StorageUID != dst.StorageUID || dstInc.Incarnation != dst.Incarnation || dstInc.IdentityDigest != dst.IdentityDigest {
		return ReadmissionCauseIdentityDrift
	}
	// 24h 连续窗最后判(naslo-pah④):身份漂移的严重性不因头的年龄
	// 降低——先判龄窗会把「既超龄又身份重建」的头报成 HISTORY_WINDOW
	// 直通枚举,§8.2「端点身份重建…停止删除传播」在日周期任务上系统性
	// 失效。超龄头——或记录时刻不可证(零值)的头——无法证明两棵树被
	// 连续观察到现在,但内容事实不随年龄失效(2026-10-05 审查裁决):
	// 该词只作为删除门槛输入(mirror.go ReasonDeleteHistoryStale),
	// 不走头作废路径。
	if rec.RecordedAt.IsZero() || now.Sub(rec.RecordedAt) >= historyMaxAge {
		return ReadmissionCauseHistoryWindow
	}
	return ReadmissionCauseNone
}

// newHeadDigest 为一个完成的基线推导头标识:双侧端点身份、过滤代次与
// 逐 item 基线摘要的摘要——相同基线哈希相同,任何变化产生新头。
// itemBaseline 传 "unbaselined" 记录「本轮观察到身份但无基线」的状态。
func newHeadDigest(jobUID string, src, dst EndpointIdentity, filterRevision int64, baselineDigest string) string {
	b, err := jsonx.CanonicalJSON(map[string]any{
		"job": jobUID, "filterRevision": filterRevision,
		"source":       src.IdentityDigest + "@" + itoa(src.Incarnation),
		"destination":  dst.IdentityDigest + "@" + itoa(dst.Incarnation),
		"itemBaseline": baselineDigest,
	})
	if err != nil {
		// 不可达(输入是纯 string/map);退化为随机 id,绝不猜一个假稳定头。
		return "head-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// errInternal 构造包内统一 typed INTERNAL。
func errInternal(msg string) error { return errs.E(errs.CodeInternal, msg) }
