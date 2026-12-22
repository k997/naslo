// Package configarchive — naslo 配置归档 wire 格式的单一事实来源
// (architecture.md §13「配置导出包含 NAS 原生状态、绑定/确认信息和恢复
// 密封凭据所需材料,使用加密包保护;数据库快照通过正规的 Online
// Backup API 取得,不能直接复制正在写入的主库」)。
//
// 包格式(age 公钥加密的受限 tar,恰两个成员):
//
//	manifest.json  格式标识 + schema 闸材料 + 快照 digest/size(上限
//	               MaxManifestBytes,严格 JSON,未知字段拒绝)
//	snapshot.db    Online Backup API 的整库快照(整库 = 原生状态 +
//	               绑定/确认 + secret_blobs 密封材料;不含用户文件)
//
// 本包收敛原先在 protection(configexport/configimport)与 recovery
// (archive)两侧逐字重复的格式词汇、受限 tar 读面与快照四道闸;消费域
// 保留自己的导出常量别名(域 API 面不变)与自己的 typed 码(Namespace
// 注入——码表 Declare 按进程去重,CONFIG_ARCHIVE_INVALID 与
// RECOVERY_ARCHIVE_INVALID 同义分立,故本包不声明任何归档码)。漂移
// 不再是「两侧同改」的约定:词汇只有一处,读面/闸只有一份。
//
// 本包不是域(archtest 规则 a 的域互斥不适用),是公共格式设施:只依赖
// errs/jsonx/sqlite,永不 import 域;加解密经消费域的 ArchiveVault 端口
// 在解包之前完成——本包只见明文 tar 与快照文件。
package configarchive

import (
	"crypto/sha256"
	"encoding/hex"

	"naslo/internal/errs"
)

// wire 格式常量(wire-stable:落盘契约,不随手改名;消费域的导出常量
// 是本组的别名,同值由编译期钉住)。
const (
	// Format 是 manifest 的 format 标识。
	Format = "naslo-config-export"
	// FormatVersion 是本格式当前的包版本。
	FormatVersion = 1

	// MemberManifest 是清单成员名。
	MemberManifest = "manifest.json"
	// MemberSnapshot 是快照成员名(读面按同名交付到工作目录)。
	MemberSnapshot = "snapshot.db"
)

// 归档预算(读之前先看 tar 头,写的时候不越)。
const (
	// MaxSnapshotBytes 是 snapshot.db 成员的字节上限:控制库是设置量级
	// 的库,256MiB 已是宽裕上界;超界是 typed PAYLOAD_TOO_LARGE,不解密
	// 不落盘。
	MaxSnapshotBytes = 256 << 20
	// MaxManifestBytes 是 manifest.json 成员的字节上限。
	MaxManifestBytes = 64 << 10
	// TarOverhead 是两个成员的 tar 头与 512 对齐垫的上界(2×512 头 +
	// 各自的尾垫 < 2KiB;4KiB 留裕)。解密预算 = 两成员之和 + 本值。
	TarOverhead = 4 << 10
)

// Manifest 是 manifest.json 的落盘形状(严格 JSON:未知字段拒绝——包
// 格式不漂移)。
type Manifest struct {
	Format        string `json:"format"`
	FormatVersion int    `json:"formatVersion"`
	SchemaVersion int64  `json:"schemaVersion"`
	DBIncarnation string `json:"dbIncarnation"`
	// DBRole 是快照库的 nas_meta 库角色词(naslo-816pl):"" 是旧包(格式
	// 版本 1 之前的世界)或尚未认领,core/manager 是装配进程写入的事实。
	// 闸比对两处:manifest 与快照自身 nas_meta 必须相等(窗完整性),且
	// 消费进程声明的角色必须匹配——错角色包永不进库。
	DBRole         string `json:"dbRole"`
	CreatedAt      string `json:"createdAt"`
	SnapshotDigest string `json:"snapshotDigest"` // sha256 hex of snapshot.db bytes
	SnapshotBytes  int64  `json:"snapshotBytes"`
}

// ManifestDigest 是 manifest 字节的 sha256 hex——Apply 阶段的决策锚
// (操作员确认过的那一份 manifest;preview→apply 窗口内换包即锚不符)。
func ManifestDigest(manifestBytes []byte) string {
	sum := sha256.Sum256(manifestBytes)
	return hex.EncodeToString(sum[:])
}

// ShortDigest 把 digest 截短到展示宽度(错误 details 的脱敏形状)。
func ShortDigest(d string) string {
	if len(d) > 16 {
		return d[:16]
	}
	return d
}

// Namespace 是消费域注入的归档面词汇:归档 typed 码与错误消息前缀。
// 同一份读面/闸实现,protection 与 recovery 各答各的码与消息(域 API
// 的错误码/文案逐字保持,由各域钉测钉住)。
type Namespace struct {
	// Code 是归档面 typed 码(消费域已 Declare/Define,如
	// CONFIG_ARCHIVE_INVALID / RECOVERY_ARCHIVE_INVALID)。
	Code errs.Code
	// Prefix 是错误消息前缀(域名,"protection"/"recovery")。
	Prefix string
	// Role 是消费进程的库角色(naslo-816pl):快照库的角色词必须与它
	// 相等才放行。空串 = 该消费面不设角色闸(只读工具/测试);
	// 生产装配恒给 core/manager。
	Role string
}

// invalid 是归档面 typed 拒绝的统一形状(码的 HTTP 语义由消费域的
// Define 承载,两侧同为 422 Terminal)。
func (ns Namespace) invalid(msg string, details ...string) error {
	return errs.E(ns.Code, ns.Prefix+": "+msg, details...)
}
