// sealer.go — 凭据密封的消费侧小接口(与 jellyfin 深度集成同款形状,
// 独立声明不共享代码:一个官方集成 = 一个目录,README §12)。管理 key、
// 初始化管理员密码、映射用户密码、用户 session token 一律密封落库
// (README §2.2 凭据分层;§8 凭据不向客户端返回)——密封机制
// 本身是 identity 域的 secret store(identity.SealSecret/OpenSecret),
// cmd/nasd 装配注入适配器;本包不 import 业务域(archtest (a)/(e):
// 跨域事实经小接口装配)。
//
// purpose 进密封信封的 AD:用其他 purpose 打开一律拒绝(与 identity
// secret store 的语义对齐;本包钉四个固定 purpose——Immich 比 Jellyfin
// 多一层"映射用户密码":§6.5 用户 session 靠密码登录,密码是必须可
// 开封的凭据,不是丢弃材料)。
package immich

import "context"

// 凭据用途词(密封信封 AD 绑定;不同的凭据层永不互换打开)。
const (
	// PurposeManagement 是 §6.3 长期 scoped 管理 key 的用途。
	PurposeManagement = "immich/management"
	// PurposeBootstrap 是 §6.3 初始化管理员密码的用途(recovery secret)。
	PurposeBootstrap = "immich/bootstrap"
	// PurposeUserPassword 是 §6.4 映射普通用户随机密码的用途(§6.5 登录
	// 凭据;泄露半径 = 单个映射普通用户,与管理层永不互换)。
	PurposeUserPassword = "immich/userpassword"
	// PurposeUserSession 是 §6.5 映射普通用户 accessToken 的用途。
	PurposeUserSession = "immich/usersession"
)

// CredentialSealer 是凭据密封面的最小消费接口(cmd 用 identity
// secret store 闭合;ref 由调用方铸造,如 "sec-<uid>")。
type CredentialSealer interface {
	Seal(ctx context.Context, ref, purpose string, plaintext []byte) error
	Open(ctx context.Context, ref, purpose string) ([]byte, error)
}
