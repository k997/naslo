package apps

// service.go — apps 域服务面(naslo-6xx.2):装配注入的持久化面、Runtime
// 接缝与两个托管布局根。依赖方向:domain 声明接口(consumer-side),
// internal/sqlite.DB 满足 ControlDB,container provider 经适配器满足
// Runtime,由 cmd/nasd 装配(装配债见票 naslo-6xx.2 note:providers/
// container 的生产接线属装配任务,本域只留 fail-closed 接缝)。

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// ControlDB is the persistence surface the apps domain consumes: the
// consumer-side small interface matching the control database's Mutate/Read
// (naslo/internal/sqlite.DB satisfies it; the assembly injects it). The raw
// query surface inside a transaction is sqlite.Querier.
type ControlDB interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// 布局上限(与 providers/container 的路径预算同款形状:绝对、无 NUL、
// 不像 flag、4096 字节封顶)。
const (
	// MaxPathBytes caps every stored absolute path (compose file, data dir).
	MaxPathBytes = 4096
	// MaxComposeBytes caps the compose content the domain places (bounded
	// data plane: a "compose file" beyond this is outside the envelope).
	MaxComposeBytes = 1 << 20
	// composeFileName is the managed compose file name inside an app's
	// compose directory (ComposeRoot/<appUID>/compose.yaml).
	composeFileName = "compose.yaml"
)

// Config configures a Service. Both roots are required ABSOLUTE paths
// (fail-closed at construction); they are created lazily on first use, and
// every filesystem step runs OUTSIDE any write transaction (lessons 原则 3:
// 昂贵计算不进写事务).
type Config struct {
	// DataRoot is the parent of the default per-app data layout
	// (<DataRoot>/<appUID>). Custom data dirs may point anywhere the user
	// chose (§7 默认布局可换为已有路径).
	DataRoot string
	// ComposeRoot is the parent of the managed compose layout
	// (<ComposeRoot>/<appUID>/compose.yaml) for Generic installs.
	ComposeRoot string
	// Runtime is the container lifecycle seam. nil is legal only for
	// assemblies that serve no compose-backed apps: every compose lifecycle
	// verb of a Generic app (Start/Stop/Observe/Uninstall) refuses with a
	// typed error instead of pretending (诚实降级,拒绝 fail-open,lessons
	// 原则 5). Imported ExternalCompose apps refuse their engine-effect
	// verbs at the domain gate regardless of this seam (naslo-yqg5: the
	// derived project name never matches the imported instance), and their
	// Uninstall runs zero engine legs, so it needs no Runtime either.
	Runtime Runtime
	// Compose 是 Compose 文件层预检的接缝(composecheck.go;naslo-bvc)。
	// nil 时域内默认构造同款适配器(composeparse.New(MaxComposeBytes))
	// ——裁决是「Compose 模型解析统一经窄适配层」,nil 不构成绕过预检的
	// 通道;显式注入供测试编排解析失败路径。
	Compose ComposePrecheck
	// Observer 是容器引擎全量观察缝(naslo-6xx.15 发现/导入面,
	// discovery.go)。nil 是诚实缺席:DiscoverExternal/ImportRunning
	// typed DEPENDENCY_BLOCKED(与 Runtime nil 同款纪律);生命周期动词
	// 对本缝零感知。
	Observer EngineObserver
	// VolumeRefCheck 是数据映射引用存在性的部署级权威缝(naslo-afde3):
	// 映射引用的 Space/Folder 行归 Core 库,apps 服务在生产挂载在
	// Manager 自持库上(该库这两张表契约恒零行),域内同库 SQL 校验
	// (validateVolumeRefTx)在两进程拓扑下读不到引用事实。非 nil 时,
	// 安装带映射与 AddVolume 在写事务外(§9:网络不进写事务)经本缝
	// 校验全部引用,typed 拒绝零写入,并跳过域内同库校验;nil 时保持
	// 同库拓扑的既有行为(单进程/域测)。缝的语义是存在性事实,不做
	// 引用的生命周期绑定(引用是行事实,不是锁)。
	VolumeRefCheck func(ctx context.Context, spec VolumeSpec) error
}

func (c Config) validate() error {
	for name, root := range map[string]string{"dataRoot": c.DataRoot, "composeRoot": c.ComposeRoot} {
		switch {
		case root == "":
			return errs.E(errs.CodeInternal, "apps: "+name+" is required")
		case strings.ContainsRune(root, 0):
			return errs.E(errs.CodeInternal, "apps: "+name+" must not contain NUL")
		case !filepath.IsAbs(root):
			return errs.E(errs.CodeInternal, "apps: "+name+" must be absolute", name, root)
		}
	}
	return nil
}

// Service is the app management domain service. All methods are safe for
// concurrent use.
type Service struct {
	db          ControlDB
	runtime     Runtime
	compose     ComposePrecheck
	observer    EngineObserver
	volumeRefs  func(ctx context.Context, spec VolumeSpec) error
	dataRoot    string
	composeRoot string
	// verbs serializes lifecycle verbs per app uid(§9:同一后端配置的
	// 冲突动作串行):外部证明(Runtime Down/盘面 place)与记录 CAS
	// 之间不加锁会让交错把「基于过期证明的记录」写成事实——Uninstall×
	// Start 的孤儿运行项目、Upgrade×Upgrade 的从未观察的指纹基线
	// (2026-10-05 审查裁决)。锁条目随 app uid 常驻(家庭 NAS 的 app
	// 数量级,无淘汰必要)。
	verbs verbLocks
}

// NewService builds the domain service over the control database.
func NewService(db ControlDB, cfg Config) (*Service, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "apps: ControlDB is required")
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &Service{
		db:          db,
		runtime:     cfg.Runtime,
		compose:     cfg.Compose,
		observer:    cfg.Observer,
		volumeRefs:  cfg.VolumeRefCheck,
		dataRoot:    cleanRoot(cfg.DataRoot),
		composeRoot: cleanRoot(cfg.ComposeRoot),
	}, nil
}

// cleanRoot strips a trailing slash so the ancestor comparisons in
// checkDestroyScope (filepath.Rel against cleaned paths) behave; roots are
// assembly-owned and already validated absolute at construction.
func cleanRoot(root string) string { return strings.TrimSuffix(root, "/") }

// errsInternal builds a typed INTERNAL error for package invariants (a bug
// or an unusable store, never a caller mistake).
func errsInternal(msg string) error {
	return errs.E(errs.CodeInternal, msg)
}
