package contentcore

// officeconnect.go — ONLYOFFICE DS 集成的 Core 侧装配(naslo-wsgw7):
// onlyoffice.Service 之上的三个消费者侧适配(编辑会话引擎面、能力
// 报告面、连接面三动词),plus 服务构造(密封面 = identity secret
// store 之上的零逻辑转调,jfSealer 同构)。
//
// 归属裁决(integrationsconnect.go 同形):DS 由操作员独立部署,没有
// apps 行,实例行是唯一事实源;连接是浏览器会话门 + admin 角色门的
// 普通内容面路由,不经 Manager。api 不 import 集成包(archtest (e)),
// 类型投影在本组合根闭合(typed 拒绝逐字透传,不吞不改)。

import (
	"context"
	"fmt"
	"path/filepath"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	onlyofficeint "naslo/internal/integrations/onlyoffice"
	"naslo/internal/sqlite"
)

// ooSealer 实现 onlyofficeint.CredentialSealer:identity secret store
// 之上的零逻辑转调(jfSealer 同构;purpose 进密封信封的 AD)。
type ooSealer struct {
	db identity.ControlDB
	mk *identity.MasterKey
}

func (s ooSealer) Seal(ctx context.Context, ref, purpose string, plaintext []byte) error {
	_, err := identity.SealSecret(ctx, s.db, s.mk, ref, purpose, plaintext)
	return err
}

func (s ooSealer) Open(ctx context.Context, ref, purpose string) ([]byte, error) {
	return identity.OpenSecret(ctx, s.db, s.mk, ref, purpose)
}

// newOnlyOfficeAssembly 构造 DS 集成服务(主密钥 idempotent 装载;
// 构造期 fail-closed,带病不上线)。
func newOnlyOfficeAssembly(db *sqlite.DB, dataDir string) (*onlyofficeint.Service, error) {
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(dataDir, identity.MasterKeyFileName))
	if err != nil {
		return nil, fmt.Errorf("contentd: identity master key: %w", err)
	}
	svc, err := onlyofficeint.NewService(onlyofficeint.ServiceConfig{
		DB:     db,
		Sealer: ooSealer{db: db, mk: mk},
	})
	if err != nil {
		return nil, fmt.Errorf("contentd: onlyoffice service: %w", err)
	}
	return svc, nil
}

// --- api.OfficeEngineSurface(编辑会话引擎面)----------------------------------

// officeEngineSurface 实现 api.OfficeEngineSurface:onlyoffice.Service
// 的 Status/SignConfig/VerifyCallback 与包级词表函数的逐字段投影
// (typed 拒绝逐字透传;密钥开封在本适配之下,api 面不见明文)。
type officeEngineSurface struct {
	svc *onlyofficeint.Service
}

func (a officeEngineSurface) Status(ctx context.Context) (api.OfficeInstanceView, error) {
	st, err := a.svc.Status(ctx)
	if err != nil {
		return api.OfficeInstanceView{}, err
	}
	v := st.View()
	return api.OfficeInstanceView{
		BaseURL:           v.BaseURL,
		CallbackBaseURL:   v.CallbackBaseURL,
		BackendVersion:    v.BackendVersion,
		SupportedContract: v.SupportedContract,
	}, nil
}

func (a officeEngineSurface) SignConfig(ctx context.Context, config api.OfficeEditorConfig) (string, error) {
	return a.svc.SignConfig(ctx, config)
}

func (a officeEngineSurface) VerifyCallback(ctx context.Context, authorization string, body []byte) (api.OfficeCallbackBody, error) {
	cb, err := a.svc.VerifyCallback(ctx, authorization, body)
	if err != nil {
		return api.OfficeCallbackBody{}, err
	}
	return api.OfficeCallbackBody{
		Key:         cb.Key,
		Status:      cb.Status,
		URL:         cb.URL,
		ChangesURL:  cb.ChangesURL,
		FileType:    cb.FileType,
		LastSave:    cb.LastSave,
		NotModified: cb.NotModified,
		Users:       cb.Users,
	}, nil
}

func (a officeEngineSurface) DocumentTypeForExt(ext string) (string, bool) {
	return onlyofficeint.DocumentTypeForExt(ext)
}

func (a officeEngineSurface) Formats() []string {
	return onlyofficeint.EditFormats
}

// 编译期钉:接口改形编译即红,不静默漂移。
var _ api.OfficeEngineSurface = officeEngineSurface{}

// --- api.OfficeCapsSurface(能力报告 office 轴)--------------------------------

// officeCapsSurface 实现 api.OfficeCapsSurface:连接事实(实例行在场)
// + 编辑词表。读错误 fail-closed typed 上抛(证据通道失效不答
// 「不可用」冒充事实,原则 5);未连接是诚实的事实应答
// (available:false),不是错误。
type officeCapsSurface struct {
	svc *onlyofficeint.Service
}

func (a officeCapsSurface) Capabilities(ctx context.Context) (api.OfficeCaps, error) {
	connected, err := a.svc.Connected(ctx)
	if err != nil {
		return api.OfficeCaps{}, err
	}
	if !connected {
		return api.OfficeCaps{Available: false, Formats: []string{}}, nil
	}
	formats := onlyofficeint.EditFormats
	out := make([]string, len(formats))
	copy(out, formats)
	return api.OfficeCaps{Available: true, Formats: out}, nil
}

var _ api.OfficeCapsSurface = officeCapsSurface{}

// --- 官方集成连接面的 office 三动词(integrationsconnect.go 同面)--------------

// connectOnlyOffice 把 api.OfficeConnectRequest 投影到
// onlyoffice.Service 的 ConnectExternalInstance;实例行登记事实逐字段
// 投回(JWTSecret 只进密封面与探测请求,不出本函数)。
func (s officialConnectSurface) ConnectOnlyOffice(ctx context.Context, req api.OfficeConnectRequest) (api.OfficeConnectView, error) {
	if s.onlyoffice == nil {
		return api.OfficeConnectView{}, errs.E(errs.CodeDependencyBlocked,
			"contentd: the onlyoffice integration service is not wired in this assembly; the connect verb cannot be served")
	}
	st, err := s.onlyoffice.ConnectExternalInstance(ctx, onlyofficeint.ExternalConnectSpec{
		BaseURL:         req.BaseURL,
		JWTSecret:       req.JWTSecret,
		CallbackBaseURL: req.CallbackBaseURL,
	})
	if err != nil {
		return api.OfficeConnectView{}, err
	}
	v := st.View()
	return api.OfficeConnectView{
		AppInstanceUID:    st.AppInstanceUID,
		BaseURL:           v.BaseURL,
		CallbackBaseURL:   v.CallbackBaseURL,
		BackendVersion:    v.BackendVersion,
		SupportedContract: v.SupportedContract,
	}, nil
}

// DisconnectOnlyOffice 摘除登记行(typed 拒绝逐字透传)。
func (s officialConnectSurface) DisconnectOnlyOffice(ctx context.Context) error {
	if s.onlyoffice == nil {
		return errs.E(errs.CodeDependencyBlocked,
			"contentd: the onlyoffice integration service is not wired in this assembly; the disconnect verb cannot be served")
	}
	return s.onlyoffice.DisconnectExternalInstance(ctx)
}

// OnlyOfficeStatus 回答连接状态(未连接 = connected:false,不是错误;
// 实例行登记事实逐字段投影,密封引用不出包)。
func (s officialConnectSurface) OnlyOfficeStatus(ctx context.Context) (api.OfficeStatusView, error) {
	if s.onlyoffice == nil {
		return api.OfficeStatusView{}, errs.E(errs.CodeDependencyBlocked,
			"contentd: the onlyoffice integration service is not wired in this assembly; the status verb cannot be served")
	}
	st, err := s.onlyoffice.Status(ctx)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return api.OfficeStatusView{Connected: false}, nil
		}
		return api.OfficeStatusView{}, err
	}
	v := st.View()
	return api.OfficeStatusView{
		Connected: true,
		Instance: &api.OfficeConnectView{
			AppInstanceUID:    st.AppInstanceUID,
			BaseURL:           v.BaseURL,
			CallbackBaseURL:   v.CallbackBaseURL,
			BackendVersion:    v.BackendVersion,
			SupportedContract: v.SupportedContract,
		},
	}, nil
}

// 编译期钉:officialConnectSurface 仍结构性满足扩展后的
// api.OfficialConnectSurface(integrationsconnect.go 的既有钉在改形
// 后逐字生效)。
var _ api.OfficialConnectSurface = officialConnectSurface{}
