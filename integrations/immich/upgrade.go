package immich

import "naslo/internal/errs"

// upgrade.go — 官方应用升级的版本支持矩阵(naslo-vpve;用户 2026-10-24
// 裁决:机制与兼容性分离)。与 jellyfin/upgrade.go 同形状同纪律:本文件
// 只装策展事实(源版本→目标版本、部署布局世代、固定 digest),纯数据 +
// 纯函数;升级的事务机械在 internal/domain/apps 的 upgradejournal.go
// (版本无关),本矩阵经它注入 from/to generation 标识。
//
// # 证据纪律(lessons 原则 9 + 用户"禁止编造版本")
//
// 每一行可回查两份证据:
//   - 上游发布记录:GitHub Releases API(immich-app/immich),2026-10-24
//     逐字取回:v3.2.2 = 2026-09-15T20:14:33Z、v3.2.4 = 2026-09-28T16:52:50Z
//     (均 stable,非 prerelease);更新的 v3.3.0–v3.3.5(2026-10-07 至
//     2026-10-21)已在矩阵外,理由见 SupportedUpgrades 注;
//   - 镜像 digest:ghcr.io manifest API 取回 + 本地 sha256 复算对账
//     (2026-10-24;ghcr.io 从实验床直连可达,digest 与所报
//     docker-content-digest 逐字节一致,无代理中转)。
//
// # 布局世代(部署布局世代 = 声明字节的形状)
//
// LayoutGeneration 描述本集成 compose 声明的形状:四服务栈(server/
// machine-learning/redis/database),data/database/model-cache 三张应用
// 自有数据面宿主绑定,External Library 只读挂载在 /naslo/photos/external
// 下,server 恰一条 127.0.0.1 发布端口,/api/server/ping 契约,数据库口令
// 经 .env 注入。同世代升级 = 四个镜像引用整体前进,声明形状不变。
//
// # digest 双形态(实机钉死的事实,2026-10-24)
//
// 同一镜像在本实验床有两个都真实的 digest 形态,矩阵如实记录两者、不
// 混为一个数:
//   - 上游 list/index digest(本文件常量):ghcr manifest API 所报,复算
//     一致;这是上游核对事实;
//   - 引擎记录的平台 manifest digest(docker image inspect 的
//     RepoDigests):containerd 镜像库拉取后记录的是当前平台(amd64)的
//     manifest digest,与 index digest 不同形。immich-server:v3.2.4 的
//     平台 digest 在一次陈旧本地镜像上观测为 c9dee8f1…(该镜像 7 天前
//     拉取),而当天 ghcr 的 index(d317916b…)amd64 子项是 04225d8…;重新
//     rmi+pull 后 docker pull 逐字报 Digest: d317916b…——陈旧观测来自
//
// tag 内容在此之前的形态,印证"固定 tag 会变、digest 才是钉"。
//
//	因此矩阵以上游 index digest 为核对基准,并在升级实验里以
//	docker pull 的 Digest 行做二次对账。
const LayoutGeneration = "immich-3.2-stack"

// 上游发布记录(GitHub Releases API,2026-10-24 取回;prerelease 不进
// 矩阵)。
const (
	Release322Published = "2026-09-15T20:14:33Z"
	Release324Published = "2026-09-28T16:52:50Z"
)

// 镜像 digest(ghcr.io manifest API 取回 + 本地 sha256 复算对账,
// 2026-10-24;digest 是上游核对事实,不进 compose 解析面——引擎对
// name@digest 的本地解析要求 RepoDigest 同名在册,经镜像代理分发的部署
// 拿不到该记录,compose up 会退化为强拉,immich.go 常量注同款实机结论)。
const (
	Server322Digest     = "sha256:79cc1623323d5894922686d8743b4780181428f98eecbfb58ce12c41ef02d1ea"
	Server324Digest     = "sha256:d317916b28090c33eb36b308464ea391f8b7df1d850fcfea227a39ec879718c2"
	ML322Digest         = "sha256:60dfcf266a9ef3b7376f5678e8c980d4fb61db5fc48c078fe8a326ab1535d60d"
	ML324Digest         = "sha256:e16c2f166a8174901959fdf85e2e4c7bd1ebc4b37e0b6655de97c41408a260c4"
	DatabaseDigest      = "sha256:bcf63357191b76a916ae5eb93464d65c07511da41e3bf7a8416db519b40b1c23"
	RedisDigestObserved = "sha256:418652cfb58ef879d4978c33553735d7147016032d5aefaa14c828e611eb9dfd"
)

// RedisDigestUpstreamPinned 是上游 v3.2.4 compose 对 redis 的
// tag@digest 钉值(immich.go 常量注留证)。它与 RedisDigestObserved 不同:
// docker.io/valkey/valkey:9 是滚动 tag,上游发布日钉的 digest 与本次
// 实验日解析到的 digest 已经漂移。矩阵如实记录两个数——这正是"固定
// tag 不等于固定镜像"的实证,也是升级必须按 digest 对账的理由。
const RedisDigestUpstreamPinned = "sha256:70739f85ad2ee01a726a965584a0f94895f01b0c60b3cc8b0aeef11eaa6888cf"

// UpgradeSupport 是一条受支持的升级路径(源版本 → 目标版本)。多服务栈
// 的每一张镜像都在行内:部分服务前进 = 混合代际,cqi3 窗口 8 明令整体
// 不能 SUCCEEDED。
type UpgradeSupport struct {
	// FromVersion / ToVersion 是镜像 tag 形状的版本标识(上游 tag 带 v
	// 前缀;运行时从容器镜像引用观测到的就是这一形式)。
	FromVersion string
	ToVersion   string
	// Images 是栈内四服务在目标世代的镜像引用(必须恒等于本包常量,
	// 否则矩阵与策展漂移,升级拒绝)。
	ServerImage   string
	MLImage       string
	DatabaseImage string
	RedisImage    string
	// Digests 是目标世代四服务镜像的上游 digest(核对事实)。
	ServerDigest   string
	MLDigest       string
	DatabaseDigest string
	RedisDigest    string
	// SourceDigests 是源世代四服务镜像的上游 digest(升级前对账用:
	// 跑着的容器若不是这一版,矩阵不认)。
	SourceServerDigest string
	SourceMLDigest     string
	// LayoutGeneration 是两端共处的部署布局世代。
	LayoutGeneration string
	// ContractLine 是两端所属的已验收契约线(integrations/immich 的
	// SupportedContract)。3.2.2 与 3.2.4 同在线内:源实例本身是受支持
	// 实例,升级是在支持线内前进(与 jellyfin 的 12.0→12.1.0 相反,那里
	// 的源版本在线外)。
	ContractLine string
	// UpstreamRelease 是两端上游发布标识(发布记录留证)。
	UpstreamRelease string
}

// SupportedUpgrades 返回本集成当前全部受支持的升级路径。只有一行:
// v3.2.2 → v3.2.4(同 immich-3.2-stack 布局世代)。
//
// v3.3.x(2026-10-07 起发布)不在矩阵内:契约线 immich-3.2 未前进到它
// 们之前,升级到它们是未验收契约,fail-closed 拒绝(README §10.1:实际
// 支持必须由固定镜像通过契约与真实数据面测试后登记)。更早的 3.1.x 及
// 以下同理不在矩阵内——矩阵只声明实测过的源,不为"以后可能"预留行。
func SupportedUpgrades() []UpgradeSupport {
	return []UpgradeSupport{{
		FromVersion:        "v3.2.2",
		ToVersion:          "v3.2.4",
		ServerImage:        Image,
		MLImage:            MLImage,
		DatabaseImage:      DatabaseImage,
		RedisImage:         RedisImage,
		ServerDigest:       Server324Digest,
		MLDigest:           ML324Digest,
		DatabaseDigest:     DatabaseDigest,
		RedisDigest:        RedisDigestObserved,
		SourceServerDigest: Server322Digest,
		SourceMLDigest:     ML322Digest,
		LayoutGeneration:   LayoutGeneration,
		ContractLine:       "immich-3.2",
		UpstreamRelease:    "v3.2.2 (2026-09-15) -> v3.2.4 (2026-09-28)",
	}}
}

// ResolveUpgrade 按运行时观测到的源版本解析受支持的升级路径。观测版本
// 不在矩阵内 = typed 拒绝(UNSUPPORTED):不猜下一版、不把未验收版本当
// 可升目标。targetVersion 是调用方期望的目标(取自策展 server 镜像的
// tag);与矩阵行不符同样是拒绝——矩阵与策展必须同时在场且一致。
func ResolveUpgrade(observedVersion, targetVersion string) (UpgradeSupport, error) {
	for _, u := range SupportedUpgrades() {
		if u.FromVersion == observedVersion && u.ToVersion == targetVersion {
			return u, nil
		}
	}
	return UpgradeSupport{}, errUnsupportedUpgrade(observedVersion, targetVersion)
}

// TargetVersion 返回本集成的策展目标版本(server 镜像 tag 形状;策展前进
// 时随 Image 常量一同变化)。
func TargetVersion() string { return Image[len(ImageRefPrefix):] }

// ImageRefPrefix 是 server Image 常量的仓库前缀(策展引用形状的唯一
// 拆分点)。
const ImageRefPrefix = "ghcr.io/immich-app/immich-server:"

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
