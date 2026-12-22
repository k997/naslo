package recovery

// layout.go — 数据目录权威态的布局词汇与恢复产物名。
//
// 布局常量的单一事实来源在 internal/assembly(数据目录文件名常量,
// contentcore 经 assembly.* 同值引用——两进程形态 naslo-mht4 起 cmd/nasd
// 组合根已退役;package main 不可 import,故此处仍以字面量复述,出处逐条
// 标注为 assembly 侧常量)。漂移防护:cmd/nas-recovery 的钉测对可 import
// 侧(identity/auth)逐字比对;库文件名等装配侧由真实构建产物演练
// (contentd 起真库、nas-recovery 盘点同一目录)对齐。

import (
	"path/filepath"

	"naslo/internal/configarchive"
)

// 数据目录权威态成员名(出处逐条标注)。
const (
	// ControlDBFileName:internal/assembly/identity.go ControlDBFileName
	// (SQLite 内容控制库 naslo.db,§1 唯一内容控制面数据库;两进程形态归
	// contentd 数据目录 /var/lib/naslo-content)。naslo-avp 起会话也是库内
	// 事实(sessions 表),不再有库旁会话店文件。
	ControlDBFileName = "naslo.db"
	// ManagerDBFileName:internal/managercore/config.go ManagerDBFileName
	// (SQLite 管理控制库 naslo-manager.db,§1.1「Manager 自持独立库,两库
	// 不互写」;归 nas-manager 数据目录 /var/lib/naslo-manager。恢复面的
	// 挂载台账盘点[cleanup 的 mount_records]与 apps 布局引用都读这边——
	// storage/apps 是 Manager 域)。
	ManagerDBFileName = "naslo-manager.db"
	// PrincipalsFileName:identity/auth store.go PrincipalsFileName
	// (首装 bootstrap token 的带外通道;naslo-avp 起收缩为纯 bootstrap
	// 窗口文件,凭据材料在控制库)。
	PrincipalsFileName = "principals.json"
	// MasterKeyFileName:identity secret_material.go MasterKeyFileName
	// (密封 secret 的主密钥,0600)。
	MasterKeyFileName = "secret-master.key"
	// TokenKeyFileName:internal/assembly/identity.go TokenKeyFileName
	// (files 读面 objectToken 的 HMAC 签名密钥)。
	TokenKeyFileName = "token.key"
	// LoginLimitsFileName:internal/assembly/identity.go
	// LoginLimiterFileName(持久化登录限流器快照)。
	LoginLimitsFileName = "login_limits.json"
	// StateDirName:internal/assembly/identity.go StateDirName(首装向导
	// 状态)。
	StateDirName = "state"
	// SupportDirName:internal/assembly/identity.go SupportStateDirName
	// (support bundle grant store)。
	SupportDirName = "support"
	// AppsDirName / AppsComposeDirName:internal/managercore/wiring.go
	// appsDataDirName / appsComposeDirName(app 管理域两个根;两进程形态
	// 归 Manager 数据目录)。
	AppsDirName        = "apps"
	AppsComposeDirName = "apps-compose"
	// TLSDirName:internal/managercore/wiring.go 证书代际存储根(TLS 证书
	// 管理归 Manager,§1.1;两进程形态归 Manager 数据目录)。
	TLSDirName = "tls"
	// ViewRootDirName:internal/assembly/identity.go ViewRootDirName
	// (files 批服务默认视根——用户数据面,恢复动作永不触碰)。
	ViewRootDirName = "data"
)

// 恢复面自身的 wire 契约(本包定义,落盘形状)。
const (
	// RecoveryDirName 是数据目录下恢复面的工作与产物子目录。
	RecoveryDirName = "recovery"
	// CommitMarkerFileName 是替库 commit marker 相对数据目录的路径
	// (Nexora reality.go 同名约定:候选与 marker 同住一个系统目录)。
	CommitMarkerFileName = RecoveryDirName + "/commit-marker.json"

	// rollbackArtifactSuffix 标记替库保留的旧控制库(§4 step 5「原库
	// 保留为受限 rollback artifact」的形状;Nexora 同后缀)。三件套:
	// 主文件与 -wal/-shm 各加本后缀成对保留。
	rollbackArtifactSuffix = ".pre-restore"
	// discardArtifactSuffix 标记回滚置换下来的恢复世界(可指认,不删)。
	discardArtifactSuffix = ".pre-rollback"
	// snapshotMemberName 是归档解包后交付的快照文件名(恢复工作目录
	// 内)= 归档快照成员名,唯一出处 internal/configarchive.MemberSnapshot。
	snapshotMemberName = configarchive.MemberSnapshot
)

// authoritativeMembers 是盘点面报告的数据目录权威态成员(相对路径;
// 用户数据面带永不触碰的明示)。顺序固定:同一状态永远同一盘点。
type memberFact struct {
	Name string // 相对 dataDir 的路径(正斜杠词汇,与 Go filepath 无关)
	Kind string // file | dir
	Role string // 控制库 | 身份凭据 | 密封材料 | TLS 材料 | 应用面 | 向导状态 | 用户数据面 | 恢复面
	Note string // 盘点注记(如实,机器可读词汇)
}

func authoritativeMembers() []memberFact {
	return []memberFact{
		{Name: ControlDBFileName, Kind: "file", Role: "控制库", Note: "SQLite 控制库(替库与回滚的对象;凭据/会话为库内事实——identity_credentials/sessions 表)"},
		{Name: ControlDBFileName + "-wal", Kind: "file", Role: "控制库", Note: "WAL side file(三件套之一)"},
		{Name: ControlDBFileName + "-shm", Kind: "file", Role: "控制库", Note: "SHM side file(三件套之一)"},
		{Name: PrincipalsFileName, Kind: "file", Role: "身份凭据", Note: "首装 bootstrap token 带外通道(纯 bootstrap 窗口;凭据/会话在控制库)"},
		{Name: MasterKeyFileName, Kind: "file", Role: "密封材料", Note: "密封 secret 的主密钥(恢复世界 secret_blobs 可开的前提)"},
		{Name: TokenKeyFileName, Kind: "file", Role: "密封材料", Note: "objectToken HMAC 签名密钥"},
		{Name: LoginLimitsFileName, Kind: "file", Role: "身份凭据", Note: "登录限流器快照"},
		{Name: StateDirName, Kind: "dir", Role: "向导状态", Note: "首装向导状态"},
		{Name: SupportDirName, Kind: "dir", Role: "恢复面", Note: "support bundle grant store"},
		{Name: AppsDirName, Kind: "dir", Role: "应用面", Note: "app 管理数据根"},
		{Name: AppsComposeDirName, Kind: "dir", Role: "应用面", Note: "app compose 托管根"},
		{Name: TLSDirName, Kind: "dir", Role: "TLS 材料", Note: "TLS 证书代际存储"},
		{Name: ViewRootDirName, Kind: "dir", Role: "用户数据面", Note: "用户数据面——恢复动作永不触碰"},
		{Name: RecoveryDirName, Kind: "dir", Role: "恢复面", Note: "恢复工作目录与 commit marker"},
	}
}

// dbPath 是控制库主文件在数据目录下的路径。
func dbPath(dataDir string) string { return filepath.Join(dataDir, ControlDBFileName) }

// markerPath 是 commit marker 在数据目录下的路径。
func markerPath(dataDir string) string {
	return filepath.Join(dataDir, filepath.FromSlash(CommitMarkerFileName))
}
