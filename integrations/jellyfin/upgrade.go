package jellyfin

import "naslo/internal/errs"

// upgrade.go — 官方应用升级的版本支持矩阵(naslo-vpve;用户 2026-10-24
// 裁决:机制与兼容性分离)。本文件只装策展事实:哪一版可以升到哪一版、
// 部署布局世代、以及每个镜像的固定 digest。纯数据 + 纯函数,零持久化、
// 零编排——升级的事务机械在 internal/domain/apps 的 upgradejournal.go
// (版本无关),本矩阵经它注入 from/to generation 标识。
//
// # 证据纪律(lessons 原则 9 + 用户"禁止编造版本")
//
// 矩阵里每一行都能回查到两份证据:
//   - 上游发布记录:GitHub Releases API(jellyfin/jellyfin),发布状态与
//     发布日期逐字取回(2026-10-24: v12.0 = 2026-09-08,v12.1 = 2026-09-15,
//     v12.2 = 2026-10-05,v12.3 = 2026-10-23,全部 stable;12.0-rc* 是
//     prerelease);
//   - 镜像 digest:从注册表 manifest API 取回并本地复算 sha256 对账
//     (2026-10-24,见各常量注;Docker Hub 直连在本实验床被重置,经实验室
//     镜像代理取,digest 与代理所报 docker-content-digest 逐字节一致)。
//
// 版本支持矩阵不是"以后可能支持"的愿望表:只有本文件声明的一行是可执行
// 的升级路径,其余观测版本一律 typed 拒绝(不猜、不推断不存在的旧 naslo
// 布局)。
//
// # 布局世代(部署布局世代 = 声明字节的形状,不是上游版本号)
//
// LayoutGeneration 描述本集成 compose 声明的形状:单容器、config/cache
// 两张应用自有数据面挂载、媒体只读挂载在 /naslo/media 下、一条宿主发布
// 端口、/health 契约。同一世代内升级只换镜像引用,声明字节形状不变;
// 世代本身变化(例如多容器化、媒体路径重构)必须是新的矩阵行 + 新的实机
// 验收,不在升级 Verbs 里隐式发生。

// LayoutGeneration 是本集成当前策展声明的部署布局世代标识。进入升级
// journal 的 from/to generation 与此同行:同世代升级 = 镜像引用前进,
// 声明形状不变。
const LayoutGeneration = "jellyfin-12-single"

// 上游发布记录(GitHub Releases API,2026-10-24 取回;prerelease 不进
// 矩阵——契约验收只跑稳定构建,fail-closed 同 internal/integrations/
// jellyfin 的 supportedVersionPrefix 纪律)。
const (
	// Release120Published / Release1210Published 是矩阵两端版本的上游
	// 发布日期(逐字留证,不转述)。
	Release120Published  = "2026-09-08T01:38:39Z"
	Release1210Published = "2026-09-15T01:23:53Z"
)

// 镜像 digest(注册表 manifest API 取回 + 本地 sha256 复算对账,
// 2026-10-24;digest 是上游核对事实,不进 compose 解析面——引擎对
// name@digest 的本地解析要求 RepoDigest 同名在册,经镜像代理分发的部署
// 拿不到该记录,compose up 会退化为强拉,与 immich 集成同款实机结论)。
const (
	// Image120Digest 是 jellyfin/jellyfin:12.0 的 manifest list digest
	// (docker v2 list;取回时与所报 docker-content-digest 逐字节一致)。
	Image120Digest = "sha256:baba630419915985442f315f08b0cf46d9f4c8a0cc4bd38e94a6d35751dd5ef5"
	// Image1210Digest 是 jellyfin/jellyfin:12.1.0 的 digest。Docker Hub
	// 直连被重置,12.1.0 的 list digest 无法经 manifest API 取回;留存的
	// 是本机真实 docker pull 的记录(containerd 镜像库记平台 manifest,
	// 与 list digest 不同形——见 immich/upgrade.go 的同款注,digest 双
	// 形态的事实在此如实记录,不把两者混为一个数)。
	Image1210Digest = "sha256:df27d8d571a2fd37ca1566b8c5631756e05bad13790ffbd3d2a55cd8820223bb"
)

// UpgradeSupport 是一条受支持的升级路径(源版本 → 目标版本),携带两端
// 的镜像引用、digest 与布局世代。零值不是有效行。
type UpgradeSupport struct {
	// FromVersion / ToVersion 是镜像 tag 形状的版本标识(运行时从容器
	// 镜像引用观测到的就是这一形式,versionFromImageRef 同款词表)。
	FromVersion string
	ToVersion   string
	// FromImage / ToImage 是两端完整镜像引用。ToImage 必须恒等于本包
	// Image 常量(策展前进的唯一真相),否则矩阵与策展漂移,升级拒绝。
	FromImage string
	ToImage   string
	// FromImageDigest / ToImageDigest 是两端镜像的固定 digest(上游核对
	// 事实,见上方注)。
	FromImageDigest string
	ToImageDigest   string
	// LayoutGeneration 是两端共处的部署布局世代。
	LayoutGeneration string
	// SourceInContractLine 报告源实例是否落在本 NAS 构建已验收的契约
	// 线内(internal/integrations/jellyfin 的 SupportedContract)。12.0
	// 在 12.1 线外:数据面对 12.0 实例 typed 拒绝,升级正是进入受支持
	// 状态的路径——矩阵如实记录,不把源版本乔装成已验收。
	SourceInContractLine bool
	// ContractLine 是目标版本所属的已验收契约线。
	ContractLine string
	// UpstreamRelease 是两端上游发布标识(发布记录留证)。
	UpstreamRelease string
}

// SupportedUpgrades 返回本集成当前全部受支持的升级路径。只有一行:
// 12.0 → 12.1.0(同 jellyfin-12-single 布局世代)。更新的上游版本
// (12.2/12.3)不在矩阵内:契约线未前进到它们之前,升级到它们是未验收
// 契约,fail-closed 拒绝(README §10.1:实际支持必须由固定镜像通过契约
// 与真实数据面测试后登记)。
func SupportedUpgrades() []UpgradeSupport {
	return []UpgradeSupport{{
		FromVersion:          "12.0",
		ToVersion:            "12.1.0",
		FromImage:            "jellyfin/jellyfin:12.0",
		ToImage:              Image,
		FromImageDigest:      Image120Digest,
		ToImageDigest:        Image1210Digest,
		LayoutGeneration:     LayoutGeneration,
		SourceInContractLine: false,
		ContractLine:         "jellyfin-12.1",
		UpstreamRelease:      "v12.0 (2026-09-08) -> v12.1 (2026-09-15)",
	}}
}

// ResolveUpgrade 按运行时观测到的源版本解析受支持的升级路径。观测版本
// 不在矩阵内 = typed 拒绝(UNSUPPORTED):不猜下一版、不把未验收版本当
// 可升目标。targetVersion 是调用方期望的目标(取自策展 Image 的 tag);
// 与矩阵行不符同样是拒绝——矩阵与策展必须同时在场且一致。
func ResolveUpgrade(observedVersion, targetVersion string) (UpgradeSupport, error) {
	for _, u := range SupportedUpgrades() {
		if u.FromVersion == observedVersion && u.ToVersion == targetVersion {
			return u, nil
		}
	}
	return UpgradeSupport{}, errUnsupportedUpgrade(observedVersion, targetVersion)
}

// TargetVersion 返回本集成的策展目标版本(镜像 tag 形状;策展前进时随
// Image 常量一同变化)。
func TargetVersion() string { return Image[len(ImageRefPrefix):] }

// ImageRefPrefix 是 Image 常量的仓库前缀(策展引用形状的唯一拆分点)。
const ImageRefPrefix = "jellyfin/jellyfin:"

// errUnsupportedUpgrade 是版本支持矩阵的 typed 拒绝面:观测到的源版本
// 或请求的目标版本不在受支持路径内。UNSUPPORTED(Terminal)——这不是
// 可重试的瞬态,是契约事实,调用方不得自动重试或降级目标。
func errUnsupportedUpgrade(observedVersion, targetVersion string) error {
	return errs.E(errs.CodeUnsupported,
		"the observed application version is outside the supported upgrade matrix",
		"observedVersion", observedVersion, "targetVersion", targetVersion,
		"supportedFrom", SupportedUpgrades()[0].FromVersion,
		"supportedTo", SupportedUpgrades()[0].ToVersion,
		"layoutGeneration", LayoutGeneration)
}
