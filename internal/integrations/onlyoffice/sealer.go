package onlyoffice

import "context"

// 凭据用途词(密封信封 AD 绑定;不同的凭据层永不互换打开)。DS 集成
// 只有一层凭据:与 DS 共享的 JWT 签名密钥(jellyfin/sealer.go 同纪律:
// purpose 进密封信封的 AD,用其他 purpose 打开一律拒绝)。
const (
	// PurposeJWT 是编辑会话签名密钥的用途词。
	PurposeJWT = "onlyoffice/jwt"
)

// CredentialSealer 是凭据密封面的最小消费接口(identity secret store
// 的适配,cmd 装配注入;ref 由调用方铸造,如 "sec-<uid>")。密钥只经
// 密封面落地与开封,本包任何路径都不落明文(§8.1)。
type CredentialSealer interface {
	Seal(ctx context.Context, ref, purpose string, plaintext []byte) error
	Open(ctx context.Context, ref, purpose string) ([]byte, error)
}
