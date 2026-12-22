// connect.go — §4.1 路径 (a):连接操作员独立部署的 DS 实例
// (naslo-wsgw7)。与 jellyfin/immich 的 ConnectExternalInstance 同形,
// 凭据词汇不同:DS 没有账号体系可换 key——凭据是与 DS 共享的 JWT
// 签名密钥(操作员在 DS 部署侧配置 JWT_SECRET,连接时把同一密钥交
// 给 Naslo;正确性由版本命令的实测应答证明,不靠格式检查)。
//
// 流程(每步失败 typed 上抛;三态如实,原则 4/6):
//
//	恰好一个实例策略(已有任何登记行 = ALREADY_EXISTS;读错误
//	  fail-closed,证据不可读 ≠ 未登记,原则 5)
//	→ 基址形状准入(ProbeInstance 内判定,绝对 http(s))
//	→ 密钥形状准入(非空;长度下限 16 字节——太短的共享密钥在
//	  HS256 下是可穷举面,连接期拒绝,不等服务期回调验签失败)
//	→ ProbeInstance(可达性 + 密钥一致性 + 版本契约,一次实测三证)
//	→ 密封落库(PurposeJWT;ref 调用方铸造 ids.NewUID("sec-"))
//	→ PutInstance(写后读回,原则 1)
//
// 撤销(DisconnectExternalInstance)= 删行。DS 本体不动(独立部署,
// 停止连接 ≠ 销毁,原则 8);既有的进行中编辑会话不追杀——它们的
// 回调会因实例行缺席而 typed 拒绝,DS 侧保存失败如实上报编辑器。
package onlyoffice

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// ExternalConnectInstanceUID 是 connect-existing 登记行的稳定键(外部
// 实例没有 apps 行;实例行是唯一事实源,jellyfin externalConnect
// InstanceUID 同裁决)。键取集成定值而不是随机 UID——重复/并发连接
// 收敛到同一行(PutInstance 主键 upsert),「恰好一个实例」由行键
// 结构性保证。
const ExternalConnectInstanceUID = "app-onlyoffice-external"

// minJWTSecretBytes 是共享密钥的长度下限。
const minJWTSecretBytes = 16

// ExternalConnectSpec 是 connect-existing 的调用方声明。
type ExternalConnectSpec struct {
	// BaseURL 是 DS 的可达基址(必填:浏览器与 Naslo 出站都打它)。
	BaseURL string
	// JWTSecret 是与 DS 共享的 JWT 签名密钥(必填;DS 部署侧的
	// JWT_SECRET。只进密封面与探测请求,不进日志/库/错误)。
	JWTSecret string
	// CallbackBaseURL 是 DS→Naslo 方向的 Naslo 基址(可选;空 =
	// api 面按每次会话请求的 Host 推导)。操作员的部署里 DS 与浏览器
	// 不在同一网络视图时(如 DS 在容器/Naslo 只绑定回环),这里必须
	// 显式给出 DS 能打通的地址。
	CallbackBaseURL string
}

// Service 是 DS 集成的编排入口(装配注入面全字段 fail-closed)。
type Service struct {
	store  *Store
	sealer CredentialSealer
	client *http.Client
	now    func() time.Time
}

// ServiceConfig 是装配注入面。
type ServiceConfig struct {
	// DB 是登记持久面(v081 表)。
	DB ControlDB
	// Sealer 是凭据密封面(identity secret store 的适配)。
	Sealer CredentialSealer
	// Now 测试注入;nil = time.Now。
	Now func() time.Time
}

// NewService 构造服务(构造期 fail-closed)。
func NewService(cfg ServiceConfig) (*Service, error) {
	switch {
	case cfg.DB == nil:
		return nil, errs.E(errs.CodeInternal, "onlyoffice: service requires a control db")
	case cfg.Sealer == nil:
		return nil, errs.E(errs.CodeInternal, "onlyoffice: service requires a credential sealer")
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Service{
		store:  NewStore(cfg.DB),
		sealer: cfg.Sealer,
		client: NewOutboundClient(),
		now:    now,
	}, nil
}

// ConnectExternalInstance 连接一个独立部署的 DS 实例并登记(返回登记
// 后读回的实例状态,原则 1)。
func (s *Service) ConnectExternalInstance(ctx context.Context, spec ExternalConnectSpec) (InstanceState, error) {
	// 恰好一个实例策略:已有任何登记行即拒绝(jellyfin 同策略;读
	// 错误原样上抛)。
	list, err := s.store.ListInstances(ctx)
	if err != nil {
		return InstanceState{}, err
	}
	if len(list) > 0 {
		return InstanceState{}, errs.E(errs.CodeAlreadyExists,
			"onlyoffice: a document server instance is already connected; disconnect it first",
			"appInstanceUid", list[0].AppInstanceUID)
	}
	// 基址归一:去首尾空白与尾斜杠(登记的是归一形态,会话期 URL
	// 拼接不再二次判断)。
	spec.BaseURL = strings.TrimRight(strings.TrimSpace(spec.BaseURL), "/")
	spec.CallbackBaseURL = strings.TrimRight(strings.TrimSpace(spec.CallbackBaseURL), "/")
	if len(spec.JWTSecret) < minJWTSecretBytes {
		return InstanceState{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("onlyoffice: connect requires the shared JWT secret (at least %d bytes)",
				minJWTSecretBytes),
			"field", "jwtSecret")
	}
	// 实测三证:可达 + 密钥一致 + 契约内(typed 拒绝逐字上抛)。
	version, err := ProbeInstance(ctx, s.client, spec.BaseURL, spec.JWTSecret)
	if err != nil {
		return InstanceState{}, err
	}
	// 密封落库:ref 本包铸造(密文在 secret_blobs,行里只持 ref)。
	ref, err := newSecretRef()
	if err != nil {
		return InstanceState{}, errs.E(errs.CodeInternal, "onlyoffice: mint the secret reference: randomness unavailable")
	}
	if err := s.sealer.Seal(ctx, ref, PurposeJWT, []byte(spec.JWTSecret)); err != nil {
		return InstanceState{}, fmt.Errorf("onlyoffice: seal the shared jwt secret: %w", err)
	}
	nowText := jsonx.FormatTime(s.now())
	st, err := s.store.PutInstance(ctx, InstanceState{
		AppInstanceUID:    ExternalConnectInstanceUID,
		BaseURL:           spec.BaseURL,
		CallbackBaseURL:   spec.CallbackBaseURL,
		JWTSecretRef:      ref,
		BackendVersion:    version,
		SupportedContract: SupportedContract,
		CreatedAt:         nowText,
		UpdatedAt:         nowText,
	})
	if err != nil {
		return InstanceState{}, err
	}
	return st, nil
}

// DisconnectExternalInstance 摘除登记行(撤销 = 删行)。缺席 = typed
// NOT_FOUND(没有「断开一个没连接的东西还是成功」的形状;UI 先读
// Status 再画按钮)。
//
// 密封 blob 不在本动词摘除:密封面(jellyfin 同款最小端口)只有
// Seal/Open,跨域直删 secret_blobs 不是集成包的通道。行删除后旧密文
// 成为本再引用的孤儿(主密钥密封,ref 随行消失,永不复活);重连
// 铸新 ref。密钥的权威失效在 DS 侧:操作员重配 DS 的 JWT_SECRET 即
// 废除旧密钥。
func (s *Service) DisconnectExternalInstance(ctx context.Context) error {
	deleted, err := s.store.DeleteInstance(ctx, ExternalConnectInstanceUID)
	if err != nil {
		return err
	}
	if !deleted {
		return errs.E(errs.CodeNotFound,
			"onlyoffice: no document server instance is connected")
	}
	return nil
}

// Status 读回连接状态;缺席 = typed NOT_FOUND(调用方投影"未连接")。
func (s *Service) Status(ctx context.Context) (InstanceState, error) {
	st, err := s.store.GetInstance(ctx, ExternalConnectInstanceUID)
	if err != nil {
		if errors.Is(err, ErrInstanceAbsent) {
			return InstanceState{}, errs.E(errs.CodeNotFound,
				"onlyoffice: no document server instance is connected")
		}
		return InstanceState{}, err
	}
	return st, nil
}

// Connected 是能力面的可用事实(实例行在场 = 可用;读错误 fail-closed
// typed 上抛,不把读失败答成"未连接"冒充事实,原则 5)。
func (s *Service) Connected(ctx context.Context) (bool, error) {
	_, err := s.store.GetInstance(ctx, ExternalConnectInstanceUID)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, ErrInstanceAbsent) {
		return false, nil
	}
	return false, err
}

// openSecret 是开封的内聚路径(Status + Open 一次完成;密钥 ref 只在
// 本包内存活,调用方拿到的是开封后的密钥材料,不落任何日志/错误)。
func (s *Service) openSecret(ctx context.Context) ([]byte, error) {
	st, err := s.store.GetInstance(ctx, ExternalConnectInstanceUID)
	if err != nil {
		if errors.Is(err, ErrInstanceAbsent) {
			return nil, errs.E(errs.CodeNotFound,
				"onlyoffice: no document server instance is connected")
		}
		return nil, err
	}
	secret, err := s.sealer.Open(ctx, st.JWTSecretRef, PurposeJWT)
	if err != nil {
		return nil, fmt.Errorf("onlyoffice: open the shared jwt secret: %w", err)
	}
	return secret, nil
}

// SignConfig 用共享密钥签发编辑配置(HS256 JWT,payload-is-body 实机
// 形态;未连接 = typed NOT_FOUND)。
func (s *Service) SignConfig(ctx context.Context, config any) (string, error) {
	secret, err := s.openSecret(ctx)
	if err != nil {
		return "", err
	}
	token, err := SignToken(secret, config)
	if err != nil {
		return "", err
	}
	return token, nil
}

// VerifyCallback 验签并解析一次保存回调(authorization 是请求的
// Authorization 头原值;DS 头/体双携带的实测形状由 unwrapCallback 兜住)。
// 未连接 = typed NOT_FOUND;验签失败 = typed UNAUTHORIZED(DS 拿到
// 401,密钥不一致的部署在回调上如实暴露)。
func (s *Service) VerifyCallback(ctx context.Context, authorization string, body []byte) (CallbackBody, error) {
	secret, err := s.openSecret(ctx)
	if err != nil {
		return CallbackBody{}, err
	}
	cb, err := UnwrapCallback(secret, authorization, body)
	if err != nil {
		return CallbackBody{}, errs.E(errs.CodeUnauthorized,
			"onlyoffice: the callback JWT is not one this service accepts")
	}
	return cb, nil
}

// InstanceView 是面向 api 投影的登记事实(无密封引用;密钥不出包)。
type InstanceView struct {
	BaseURL           string
	CallbackBaseURL   string
	BackendVersion    string
	SupportedContract string
}

// View 把登记行投影成对外视图(密封引用不出包,§8.1)。
func (st InstanceState) View() InstanceView {
	return InstanceView{
		BaseURL:           st.BaseURL,
		CallbackBaseURL:   st.CallbackBaseURL,
		BackendVersion:    st.BackendVersion,
		SupportedContract: st.SupportedContract,
	}
}

// newSecretRef 铸造密封引用(sec- + 128 位随机 hex;jellyfin 同词)。
func newSecretRef() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "sec-" + hex.EncodeToString(b[:]), nil
}
