package apps

// Runtime 是 apps 域消费容器生命周期的消费者侧小接口(naslo-6xx.2):
// 接口声明在 domain,实现由装配层注入(container.Provider 经薄适配器
// 满足;domain 不 import internal/providers——与 storage.MountCommandCaller
// 同款消费方端口接缝)。零值/nil 是 fail-closed:compose
// 类生命周期动词对 nil Runtime 一律 typed 拒绝,绝不假装成功。
//
// 三值契约与 provider 面逐字对齐(internal/providers/container 的
// Receipt):Known=true 且 Err=nil 是"引擎读回证明了结局"(up/down 的
// 结局以 ps 读回复核,不以静默 stdout);Known=true 且 Err!=nil 是已
// 观察的确定失败;Known=false 是不可证(重驱+裁决后仍不可观察,腿已
// park)——域层不翻译、不折算、不伪造,把三值如实上抛给调用方。
// 启停状态不落库:运行/停止是观察事实,不是产品状态词(§7 基本状态
// 靠观察呈现;无 desired-state 自动回写)。

import "context"

// ServiceState is one service's honestly-presented observation (the
// engine's own words for state; health "none" = no HEALTHCHECK declared —
// never collapsed into healthy).
type ServiceState struct {
	Service   string
	Container string
	Image     string
	State     string
	Health    string
	ExitCode  int
}

// RuntimeReceipt is the domain's mirror of one lifecycle leg's three-value
// settlement. Err carries the typed failure (definite failure when Known,
// typed runtime-unavailable degradation when not).
type RuntimeReceipt struct {
	Command string // "up" | "down" | "ps" | "logs" | "upgrade" | "volumes"
	AppID   string
	Known   bool
	// Services is the observed read-back (meaningful only when Known).
	Services []ServiceState
	// LogText is the bounded log tail the logs leg read back (meaningful
	// only when Known and Command=="logs"; empty text is the honest fact a
	// quiet project produces, never a fabricated placeholder).
	LogText string
	// Digest is the observed registry digest the ImageDigest leg read back
	// (the "sha256:..." fact the engine recorded at pull time; meaningful
	// only when Known and Command=="image-digest"). An empty value is a
	// PROVEN absence of a registry record, never a guess.
	Digest string
	// Volumes is the engine named-volume names the volumes leg read back
	// under the app's compose project (meaningful only when Known and
	// Command=="volumes"; naslo-mcod). Names ride the engine's volume-name
	// grammar — compose's derived <project>_<key> shape, or a compose
	// `name:` override that still carries the project label. An empty list
	// is a PROVEN absence; Known=false means the residual state is unknown,
	// never "none".
	Volumes []string
	// Mounts is the per-container real-mount listing the mounts leg read
	// back from the engine (meaningful only when Known and
	// Command=="mounts"; naslo-0g55d runtime confirmation). Engine words
	// verbatim (bind|volume, host source, container destination); an empty
	// list is a PROVEN absence (nothing mounted / no containers), Known=false
	// means the mounted state is unknown, never "unmounted".
	Mounts []MountObservation
	Err    error

	// Redriven / Adjudicated / Parked mirror the provider's settlement
	// arms (重驱计数 / Observe 裁决收官 / 不可证 park),for surfacing and
	// tests; the domain never acts on them beyond honesty.
	Redriven    int
	Adjudicated bool
	Parked      bool
}

// Runtime is the consumer-declared lifecycle seam: the verbs the generic
// app lifecycle needs, keyed by the app's stable UID (which is also the
// appID the provider registry resolves — one identity, one derivation).
// naslo-4kl extends the 最小充分 port with the two §7-adjudicated verbs
// the ufl assembly lacked: Logs (日志在 §7 已裁决「NAS 只管理……日志」;
// 有界回看,不是长连流) and Upgrade (「Generic App 更新由用户触发」——
// 用户触发的拉新镜像+收敛;Health stays out until a ticket needs it).
type Runtime interface {
	Up(ctx context.Context, appID string) RuntimeReceipt
	Down(ctx context.Context, appID string) RuntimeReceipt
	Ps(ctx context.Context, appID string) RuntimeReceipt
	// Logs reads one bounded recent log tail (tail lines, 1..10000 — the
	// provider's pinned budget) of all services or one named service.
	// A bounded lookback, NOT a stream: the leg is a settled read whose
	// Known/Err follow the same three-value contract.
	Logs(ctx context.Context, appID, service string, tail int) RuntimeReceipt
	// Upgrade pulls newer images per the compose file and reconverges the
	// project (user-triggered, §7); the receipt is the converge leg's
	// read-back. A definite failure (e.g. registry unreachable) is never
	// re-driven.
	// Pull refreshes the project's images from their registries per the
	// compose file as it stands (naslo-vpve window 2: the pull is the
	// first leg of a cross-version upgrade and runs BEFORE the new
	// declaration is placed — a pull failure leaves the declaration
	// face untouched, so only this attempt's staging is reclaimable).
	// Same three-value contract; a definite pull failure is never
	// re-driven.
	Pull(ctx context.Context, appID string) RuntimeReceipt
	// ImageDigest reads one local image's recorded registry digest
	// (naslo-vpve): the cross-version upgrade's pull leg proves the target
	// image is present AT THE PINNED DIGEST when the registry refuses
	// (mirror-denied/offline deployments). Same three-value contract; a
	// proven absence of a digest record is Known with an empty Digest.
	ImageDigest(ctx context.Context, imageRef string) RuntimeReceipt
	Upgrade(ctx context.Context, appID string) RuntimeReceipt
	// ProjectVolumes reads back the engine named volumes carrying the app's
	// compose-project label (naslo-mcod) — DeleteData's settlement read:
	// the names answer "which engine volumes hold this app's data outside
	// data_dir", never a guess from the compose declaration. The same
	// three-value contract: Known with no Err is a proven listing (empty =
	// proven absence); Known=false is an unprovable read whose Err carries
	// the typed degradation — the caller must register the residual state
	// as unknown, never as none.
	ProjectVolumes(ctx context.Context, appID string) RuntimeReceipt
	// Mounts reads back the REAL mounts of the app's containers from the
	// engine inspect (naslo-0g55d runtime confirmation: the data-mapping
	// declarations face the engine's own facts, never the compose
	// declaration). Same three-value contract: Known with no Err is a
	// proven listing (empty = proven absence); Known=false is an unprovable
	// read whose Err carries the typed degradation — the caller must treat
	// that as "mounted state unknown", never as "unmounted".
	Mounts(ctx context.Context, appID string) RuntimeReceipt
}

// MountObservation is one container's real-mount listing: the container
// name is the engine's own (compose-derived naming), Mounts are the inspect
// .Mounts rows verbatim (empty = the container mounts nothing — a proven
// fact, not a parse gap).
type MountObservation struct {
	Container string
	Mounts    []ContainerMountState
}

// ContainerMountState is one inspect .Mounts row in the engine's own words
// (not translated, not folded): bind/volume type, host source, container
// destination, the mode/propagation strings the engine renders, and the RW
// bit. Name is the volume name for volume mounts (empty for binds).
type ContainerMountState struct {
	Type        string
	Name        string
	Source      string
	Destination string
	Mode        string
	RW          bool
	Propagation string
}
