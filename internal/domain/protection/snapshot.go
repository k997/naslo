package protection

// snapshot.go — Snapshot 产品面的域词汇与引擎端口(naslo-dpt.1,
// architecture.md §8.1「Snapshot 是 Storage Space 可选能力,使用后端
// 原生历史」、02-requirements §13「Storage Space 可选 capability」)。
//
// 分层裁决(与 port.go 的 Backup Engine 同族):快照的真相在后端原生
// 历史——本域不镜像快照台账、不建本地清单表;列表/读取/恢复的每一次
// 都从引擎自己的观察面读回。产品语义(能力探测、禁用态、覆盖守卫、
// 安全快照)全部在本域,引擎永不拥有覆盖语义(与 restore.go 红线同
// 源:覆盖门必须是域的前置门,不能是引擎的)。
//
// 能力裁决(discipline 7:能力不完整就拒绝,不伪造入口):
//
//   - Snapshot 是 Space 的可选 capability。本域看不见 storage 域
//     (archtest 规则 (a)),空间只以 UID 寻址,空间→后端的解析由装配
//     层的引擎适配承担——端口按 spaceUID 寻址,与 sharing/storage 的
//     消费方小接口同族。
//   - 引擎端口可选(nil = 本装配没有任何快照后端):这不是 fail-open
//     也不是构造拒绝,而是诚实降级——能力面如实回答「不支持」,全部
//     动词 typed 拒绝。快照后端缺席(现实:internal/providers 尚无
//     ZFS/快照 Provider)时「全员禁用态」是本票的合法交付。
//   - 每个动词执行前显式探测(probe-then-act):能力是产品的单一裁决
//     点,不支持 = typed SNAPSHOT_UNSUPPORTED,绝不落到引擎内部才
//     发现。
//
// 端口语义(读回优先,§8.1 成功以数据读回复核为准):
//
//   - CreateSnapshot 返回的 entry 必须来自引擎自身的事后重列,安静的
//     stdout 回执不自证创建;结局不可证明(被杀的创建)包 ErrUncertain
//     ——同步动词没有 operation 可封存,服务面把它译成 typed
//     OPERATION_UNCERTAIN,让客户端去重观察(列表),永不盲重试。
//   - 快照内的路径是快照根的相对路径,与 backup 的 manifest 同一套
//     语法与类型词("file"/"dir");NAMES_CONTENTS_ONLY 红线照旧——
//     历史读取与恢复只携带名字与内容,特权属性/特殊节点永不激活。

import (
	"context"
	"io"
	"time"

	"naslo/internal/errs"
)

// CodeSnapshotUnsupported 扩展 wire 错误词汇:对无快照能力的 Space
// 执行快照动词。409 + Blocked:能力是世界的既成事实,不是重试项——
// 先换有能力的后端/空间,而不是再试一次。
const CodeSnapshotUnsupported errs.Code = "SNAPSHOT_UNSUPPORTED"

func init() {
	errs.Declare(CodeSnapshotUnsupported)
	errs.Define(CodeSnapshotUnsupported, 409, errs.Blocked)
}

// 禁用态的 typed reason 词汇(details["reason"] 逐字上屏;能力读面与
// 动词拒绝共用一套词)。
const (
	// ReasonSnapshotNoEngine:本装配没有接入任何快照后端(internal/providers
	// 尚无快照 Provider 的现实)——全员禁用态的诚实原因。
	ReasonSnapshotNoEngine = "SNAPSHOT_ENGINE_NOT_WIRED"
	// ReasonSnapshotBackendUnsupported:引擎已接入,但探测判定该后端/
	// 空间不具备快照能力(非快照文件系统、数据集不支持等)。
	ReasonSnapshotBackendUnsupported = "BACKEND_NO_SNAPSHOT_SUPPORT"
)

// SnapshotSupport 是一次能力探测的裁决。Supported=false 时 Reason 必须携带
// 禁用词(缺 reason 的禁用态是伪造的诚实)。
type SnapshotSupport struct {
	Supported bool
	Reason    string `json:"reason,omitempty"`
}

// SnapshotEntry 是后端原生历史里的一条快照(引擎读回的事实)。Name 是
// 后端原生命名(空间内唯一,寻址键);CreatedAt 是引擎报告的创建时刻,
// 后端不报告时为零值——事实缺席就是缺席,不伪造时间。
type SnapshotEntry struct {
	Name      string
	CreatedAt time.Time
}

// SnapshotEngine 是快照后端的消费方窄端口(装配在 cmd/nasd 把具备快照
// 能力的 Provider 适配进来;领域永不 import Provider 包)。nil 引擎 =
// 全员禁用态(诚实降级,见文件头)。
//
// 每个方法都是读回优先的:返回的事实必须来自引擎自身的观察面;结局
// 不可证明(被杀的创建等)包 ErrUncertain(port.go);引擎对无快照能力
// 的空间在 Probe 中如实回答,动词面只服务已探测支持的空间。
type SnapshotEngine interface {
	// ProbeSnapshotSupport 探测一个空间的快照能力(产品动词的单一能力
	// 裁决点;probe-then-act 的前腿)。探测失败(后端不可达)返回错误,
	// 绝不折成"不支持"——不可观察≠不支持(可用性三态同纪律)。
	ProbeSnapshotSupport(ctx context.Context, spaceUID string) (SnapshotSupport, error)

	// ListSnapshots 读回一个空间的完整原生快照历史(后端原生历史是唯一
	// 真相,本域不镜像)。读失败返回错误。
	ListSnapshots(ctx context.Context, spaceUID string) ([]SnapshotEntry, error)

	// CreateSnapshot 创建一个快照并读回其事实:返回的 entry 必须来自
	// 创建后的引擎侧重列(安静回执不自证创建)。结局不可证明包
	// ErrUncertain。空间无能力由 Probe 前腿拒绝,这里不必重复裁决。
	CreateSnapshot(ctx context.Context, spaceUID string) (SnapshotEntry, error)

	// SnapshotEntries 读回快照内一个路径的观察:rel 是快照根的相对路径
	// (" " 根 = 根目录),目录返回其子项清单、文件返回单节点;快照缺席
	// 或路径不存在是 typed 错误。类型词与 ManifestItem 同词表
	// ("file"/"dir";其他类型是引擎的 typed 拒绝——NAMES_CONTENTS_ONLY
	// 的第一道门在引擎,第二道在域的 decidable)。
	SnapshotEntries(ctx context.Context, spaceUID, snapshotName, rel string) ([]ManifestItem, error)

	// OpenSnapshotFile 打开快照内一个文件的历史内容(非破坏性历史读取
	// ——只读句柄,永不落任何写路径)与引擎报告的字节数。返回的句柄由
	// 调用方关闭。快照/文件缺席是 typed 错误。
	OpenSnapshotFile(ctx context.Context, spaceUID, snapshotName, rel string) (io.ReadCloser, int64, error)
}
