// sealer.go — 凭据密封的消费侧小接口。管理 key、bootstrap 密码、用户
// session token 一律密封落库(README §2.2 凭据分层;§8.1 ticket/存储
// 不含明文 token)——密封机制本身是 identity 域的 secret store
// (identity.SealSecret/OpenSecret),cmd/nasd 装配注入适配器;本包不
// import 业务域(archtest (e) 的精神:跨域事实经小接口装配)。
//
// purpose 进密封信封的 AD:用其他 purpose 打开一律拒绝(与 identity
// secret store 的语义对齐;本包钉三个固定 purpose)。
package jellyfin

import "context"

// 凭据用途词(密封信封 AD 绑定;不同的凭据层永不互换打开)。
const (
	// PurposeManagement 是长期管理 key 的用途。
	PurposeManagement = "jellyfin/management"
	// PurposeBootstrap 是初始化期管理员密码的用途(recovery secret)。
	PurposeBootstrap = "jellyfin/bootstrap"
	// PurposeUserSession 是映射普通用户 session token 的用途。
	PurposeUserSession = "jellyfin/usersession"
)

// CredentialSealer 是凭据密封面的最小消费接口(cmd 用 identity
// secret store 闭合;ref 由调用方铸造,如 "sec-<uid>")。
type CredentialSealer interface {
	Seal(ctx context.Context, ref, purpose string, plaintext []byte) error
	Open(ctx context.Context, ref, purpose string) ([]byte, error)
}
