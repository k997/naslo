package protection

// external.go — 外部备份仓库的登记与复用词汇(naslo-dpt.4,
// architecture.md §8.1「复用已有仓库和可识别配置,不因为检测到纯 shell
// 脚本就取得脚本执行授权;无法理解的任务只登记外部信息」、问答 G18
// 「尽量发现/导入,纯脚本可作为 External/Custom Task」)。
//
// 产品裁决(与 lrj.2/lrj.3/dpt.1 同源,全部落在类型上):
//
//   - 登记 ≠ 接管。外部仓库是用户的东西:保留策略、维护(prune/check)、
//     其余快照的生命周期全部归用户,NAS 永不动。机制钉在两处——
//     ExternalRepoSession 端口只有 Verify/ListSnapshots/Inventory/Extract
//     四个读/提取动词,没有 capture/forget/prune(类型即边界,测试用
//     反射钉死方法集);登记行 ExternalRepoEntry 只存位置与观察事实,
//     没有 retention/schedule/capture 授权字段(词汇测试钉死)。
//   - 只登记可理解并可用部分。登记必须先通过真实引擎验证
//     (restic snapshots 真跑 + cat config 读回),验证失败 = 不登记
//     (probe-then-register;不可观察 ≠ 登记一个不可用的东西)。
//   - 凭据卫生。restic 密码与可选 S3 凭据只在登记时刻经过密封端口
//     (SecretSealer,装配以身份域密封 blob 兑现)一次,登记行只持密封引
//     用;此后浏览/验证/恢复每次经 Open 取回——凭据永不进登记行、JSON、
//     日志、错误、argv(canary 钉测;Provider 侧 env 白名单钉死)。
//   - 恢复出口只进不改。恢复到显式目标、暂存隔离、逐 item 发布、
//     绝不覆盖(external_restore.go;没有 overwrite 词,与 dpt.1 覆盖
//     恢复不同——外部仓库恢复没有"原位置"语义,原位置在用户的仓库里,
//     NAS 不碰)。
//
// 边界诚实(naslo-dpt.4 报告在案):
//
//   - 本机无 borg 二进制(2026-10-06 演练记录):引擎词词汇只有
//     "restic";"borg" 是 typed 拒绝 + 专用禁用词,绝不静默折成 restic,
//     也绝不伪造 borg 入口(discipline 7)。
//   - 登记簿持久面是 SQLite(external_store_sqlite.go,生产装配唯一
//     实现);进程内 Memory 版自 SQLite 落地起只剩测试替身身份
//     (external_memory_test.go,等价钉测的对照实现),不进生产装配。
//   - 停止管理(DeleteExternalRepo)只摘登记行;用户的仓库本体与密封
//     blob 都不动(身份域尚无密封删除面——边界在报告)。
//
// 端口分层与 port.go/snapshot.go 同款:本域声明消费方窄端口,装配
// (cmd/nasd)把 restic.Repo 适配注入;领域永不 import Provider 包。

import (
	"context"
	"time"

	"naslo/internal/errs"
)

// 外部登记面的 wire 词汇。CodeExternalUnsupported 是能力面家族
// (SNAPSHOT_UNSUPPORTED 同族)的第三个成员:409 + Blocked——能力缺席
// 是世界的既成事实,不是重试项。
const (
	// CodeExternalUnsupported:对未接线/未支持引擎词的外部登记面执行动词。
	CodeExternalUnsupported errs.Code = "EXTERNAL_UNSUPPORTED"
)

// 禁用态的 typed reason 词汇(details["reason"] 逐字上屏)。
const (
	// ReasonExternalNoEngine:本装配没有接入外部仓库引擎端口。
	ReasonExternalNoEngine = "EXTERNAL_ENGINE_NOT_WIRED"
	// ReasonExternalEngineWordUnsupported:引擎词在词汇表外(今天:
	// borg 未接入,本机无 borg 二进制——诚实边界,不伪造入口)。
	ReasonExternalEngineWordUnsupported = "EXTERNAL_ENGINE_WORD_UNSUPPORTED"
)

// 引擎词词汇。只有真正验证过的后端才进这个表;borg 是问答 G18 给出的
// 候选,本机无二进制(2026-10-06 演练),接入属后续票。
const ExternalEngineRestic = "restic"

// ExternalSecretPurpose 是密封引用的用途词:绑进密封信封的 AD,开放时
// 必须携带同一用途(身份域 SealSecret/OpenSecret 契约)。
const ExternalSecretPurpose = "protection.external-repo"

func init() {
	errs.Declare(CodeExternalUnsupported)
	errs.Define(CodeExternalUnsupported, 409, errs.Blocked)
}

// ExternalRepoIdentity 是一次验证读回的仓库身份与观察事实。全部来自
// 引擎自身的观察面(cat config + snapshots 重列),安静的回执不自证。
type ExternalRepoIdentity struct {
	RepoID        string `json:"repoId"`
	FormatVersion int    `json:"formatVersion"`
	EngineSeries  string `json:"engineSeries"`
	EngineVersion string `json:"engineVersion"`
	SnapshotCount int    `json:"snapshotCount"`
}

// ExternalRepoEntry 是一条外部仓库登记。位置与密封引用是登记的事实,
// Observed 是登记/最近一次验证时的读回快照。词汇表刻意没有
// retention/schedule/enabled/source:登记不是任务,不产生任何捕获或
// 清理授权(词汇测试钉死)。
type ExternalRepoEntry struct {
	UID      string `json:"uid"`
	Engine   string `json:"engine"`
	Location string `json:"location"`
	// SecretRef 是仓库访问凭据的密封引用(身份域密封 blob 的 ref)。材料
	// 永不在此结构出现——canary 钉测逐字节检查 JSON 投影。
	SecretRef string               `json:"secretRef"`
	Observed  ExternalRepoIdentity `json:"observed"`
	// RegisteredAt 是登记时刻;LastVerifiedAt 是最近一次验证读回时刻
	// (登记本身就是第一次验证,两值在登记后都非零)。
	RegisteredAt   time.Time `json:"registeredAt"`
	LastVerifiedAt time.Time `json:"lastVerifiedAt"`
}

// ExternalSnapshot 是仓库快照列表读回的一条(引擎事实逐字段携带;
// paths/tags/hostname/username 是外部仓库自己的记录,NAS 不解释)。
type ExternalSnapshot struct {
	ID       string   `json:"id"`
	ShortID  string   `json:"shortId"`
	Time     string   `json:"time"`
	Paths    []string `json:"paths,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Hostname string   `json:"hostname,omitempty"`
	Username string   `json:"username,omitempty"`
}

// ExternalNode 是一份快照清单读回的一个节点。Path 是快照内绝对路径
// 词形(真实 restic 0.19.1 ls 逐字钉死:绝对路径 + 祖先链,竖切存证);
// Type 是引擎节点词——只有 "file"/"dir" 会被浏览/恢复面投影
// (NAMES_CONTENTS_ONLY),其余类型在域面计数/拒绝,绝不改词投影。
type ExternalNode struct {
	Path string  `json:"path"`
	Type string  `json:"type"`
	Size int64   `json:"size"`
	Mode *uint32 `json:"mode,omitempty"`
}

// ExternalEntry 是浏览投影的一项:快照内绝对寻址 + 投影词表
// ("file"/"dir")。按 Path 排序。
type ExternalEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// ExternalRepoFacts 是一次验证读回(ExternalRepoIdentity 的构造材料)。
type ExternalRepoFacts = ExternalRepoIdentity

// ExternalRepoSession 是一台外部仓库的只读会话(一个已打开的引擎
// 会话;认证系列锁在会话打开时裁决——装配适配的资格腿)。
//
// 方法集即边界(登记≠接管):四个动词全是读或向调用方提供只读 dump
// 流;没有 capture、没有 forget/prune、没有 init。反射钉测
// (TestExternalSessionPortHasNoMutationVerbs)把方法集钉死——未来任何
// 变更动词必须显式出现在这里与钉测里,不能顺手指入。
type ExternalRepoSession interface {
	// Verify 读回仓库身份与观察事实(cat config + snapshots 真跑)。
	Verify(ctx context.Context) (ExternalRepoFacts, error)
	// ListSnapshots 读回快照列表(引擎读回,本域不镜像台账)。
	ListSnapshots(ctx context.Context) ([]ExternalSnapshot, error)
	// Inventory 读回一份快照的完整节点清单。快照缺席是 typed 拒绝。
	Inventory(ctx context.Context, snapshotID string) ([]ExternalNode, error)
	// Dump returns one untrusted stdout stream for an absolute snapshot path.
	// The caller consumes it against anchored inventory and writes only via
	// its pinned staging directory fds; no destination path reaches restic.
	Dump(ctx context.Context, snapshotID, path string) (DumpStream, error)
}

// ExternalRepoEngine 是外部仓库会话的开口(装配把 restic.Repo 适配
// 进来)。资格裁决(版本系列锁)属于开会话:不支持系列 = typed 拒绝,
// 绝不静默服务。
type ExternalRepoEngine interface {
	OpenExternalSession(ctx context.Context, location string, credentials ExternalRepoCredentials) (ExternalRepoSession, error)
}

// ExternalRepoCredentials 是打开一个外部仓库会话所需的短期凭据。
// Password 是 restic 仓库密码；S3 凭据仅用于 s3: 位置。调用者只在
// 登记请求和解封的瞬间持有它们，持久化只能经过 SecretSealer。
type ExternalRepoCredentials struct {
	Password      string
	S3AccessKeyID string
	S3SecretKey   string
}

// SecretSealer 是密封引用端口(装配以身份域密封 blob 兑现:Seal 铸新
// ref 落 secret_blobs,Open 按 ref+purpose 取回材料)。凭据只在登记时刻
// Seal 一次,此后一律 Open——canary 钉测证明登记行不载材料。
// 材料只在进程内存穿越本端口,永不进本域的任何持久形状。
type SecretSealer interface {
	Seal(ctx context.Context, purpose string, plaintext []byte) (ref string, err error)
	Open(ctx context.Context, ref, purpose string) ([]byte, error)
}

// ExternalRepoStore 是登记簿端口。Put 按 UID 替换(验证刷新);
// (Engine, Location) 的去重由实现强制(另一 UID 已持同键 →
// ALREADY_EXISTS)。未知 UID 的 Get/Delete → NOT_FOUND;Delete 是停止
// 管理:生产实现(SQLite)在同一写事务销毁该行铸出的密封信封(行与
// 信封同生共死,naslo-iwjf)。生产实现是
// external_store_sqlite.go;进程内 Memory 替身见 external_memory_test.go
// (等价钉测的对照实现)。
type ExternalRepoStore interface {
	Put(ctx context.Context, entry ExternalRepoEntry, audit ...ExternalRepoAuditContext) error
	Get(ctx context.Context, uid string) (ExternalRepoEntry, error)
	List(ctx context.Context) ([]ExternalRepoEntry, error)
	Delete(ctx context.Context, uid string, audit ...ExternalRepoAuditContext) error
}

// ExternalRepoAuditContext carries only the trusted request identity and the
// lifecycle action into the registry's write transaction. The store derives
// safe details from the row it writes or removes.
type ExternalRepoAuditContext struct {
	Source  string
	ActorID string
	Action  string
}
