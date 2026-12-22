package contentcore

// config.go — contentd 的部署配置解析(naslo-ujzr;cmd/nasd 的
// backup_config.go/push_config.go 与 main.go 的 notifyChannelWiring 复制
// 到本包改导出,纪律说明随码保留):纯函数形态,serve 只做 os.Getenv 与
// 传参;秘密只走 env 白名单,永不进 argv(RESTIC_PASSWORD/SMTP_PASSWORD/
// FCM/APNs 先例)。

import (
	"fmt"
	"strings"
	"time"

	"naslo/internal/platform/push"
	"naslo/internal/platform/smtpmail"
	"naslo/internal/platform/webhook"
	"naslo/internal/providers/restic"
)

// 部署秘密的 env 白名单常量(部署面契约,systemd 单元/安装脚本按它们供
// 凭据,改名 = 部署破坏——与 nasd 同名钉住)。
const (
	EnvResticPassword          = "NASLO_RESTIC_PASSWORD"
	EnvResticS3AccessKeyID     = "NASLO_RESTIC_S3_ACCESS_KEY_ID"
	EnvResticS3SecretAccessKey = "NASLO_RESTIC_S3_SECRET_ACCESS_KEY"
	EnvSMTPPassword            = "NASLO_SMTP_PASSWORD"
	EnvFCMServiceAccountJSON   = "NASLO_FCM_SERVICE_ACCOUNT_JSON"
	EnvAPNsPrivateKey          = "NASLO_APNS_PRIVATE_KEY"
	// EnvManagerToken 是 Core→Manager 代理的服务令牌(naslo-cztn Phase 2;
	// Manager 侧 managercore 同名钉住):Core 与 Manager 同值共享,经 env
	// 注入两侧进程,永不进 argv。
	EnvManagerToken = "NASLO_MANAGER_TOKEN"
)

// BackupEngineFlags contains non-secret backup deployment facts. Credentials
// are deliberately absent and enter only through the named environment keys.
type BackupEngineFlags struct {
	Repository string
	// BulkTimeout 是 backup/restore/dump 三类的统一墙钟预算(naslo-w3ed2
	// 装配旋钮;0 = 裁决默认 1h)。单次合法耗时 >1h 的大数据集备份靠它
	// 放宽——不是把默认数字改大,而是把预算变成部署事实。
	BulkTimeout time.Duration
}

// BackupEngineWiring translates serve deployment inputs to the optional
// assembly seam. Empty inputs mean honest absence. Any partial configuration
// is refused so credentials cannot be silently ignored and the server cannot
// appear configured while protection routes remain unwired.
func BackupEngineWiring(f BackupEngineFlags, password, s3AccessKeyID, s3SecretAccessKey string) (*BackupWiring, error) {
	s3CredentialsGiven := s3AccessKeyID != "" || s3SecretAccessKey != ""
	if f.Repository == "" && password == "" && !s3CredentialsGiven && f.BulkTimeout == 0 {
		return nil, nil
	}
	if f.Repository == "" {
		// 预算/凭据单给都被拒绝:静默忽略配置会让操作员以为旋钮生效了
		// (naslo-w3ed2 装配诚实:给了配置就必须真装配)。
		return nil, fmt.Errorf("contentd: backup configuration is set but -backup-repository is missing")
	}
	if password == "" {
		return nil, fmt.Errorf("contentd: -backup-repository requires %s", EnvResticPassword)
	}

	repo := restic.Config{Location: f.Repository, Password: password}
	if strings.HasPrefix(f.Repository, "s3:") {
		if s3AccessKeyID == "" || s3SecretAccessKey == "" {
			return nil, fmt.Errorf("contentd: an s3: -backup-repository requires both %s and %s",
				EnvResticS3AccessKeyID, EnvResticS3SecretAccessKey)
		}
		facts, err := restic.ParseS3Location(f.Repository)
		if err != nil {
			return nil, fmt.Errorf("contentd: -backup-repository: %w", err)
		}
		s3 := &restic.S3Session{
			Endpoint:  facts.Endpoint,
			Bucket:    facts.Bucket,
			Prefix:    facts.Prefix,
			AccessKey: s3AccessKeyID,
			SecretKey: s3SecretAccessKey,
			UseTLS:    facts.UseTLS,
		}
		// Parse accepts equivalent HTTPS spellings. Keep the exact canonical
		// location required by restic.Config/S3Session coherence validation.
		repo.Location = s3.Location()
		repo.S3 = s3
	} else if s3CredentialsGiven {
		return nil, fmt.Errorf("contentd: %s and %s require an s3: -backup-repository",
			EnvResticS3AccessKeyID, EnvResticS3SecretAccessKey)
	}

	wiring := &BackupWiring{Repo: repo}
	if f.BulkTimeout != 0 {
		// 三个批量类共用同一个部署旋钮(它们是同一类「耗时随数据量增长」
		// 的命令);各轴的差异化预算不在本票边界,显式配置时同值落地。
		wiring.Timeouts = restic.ClassTimeouts{
			Backup: f.BulkTimeout, Restore: f.BulkTimeout, Dump: f.BulkTimeout,
		}
		if err := wiring.Timeouts.Validate(); err != nil {
			return nil, fmt.Errorf("contentd: -backup-bulk-timeout: %w", err)
		}
	}
	return wiring, nil
}

// NotifyChannelFlags 是非 push 的 serve 通知渠道 flags 解析产物。
// SMTP 密码走 EnvSMTPPassword 白名单;push provider 凭据单独从 NAS 配置
// 秘密环境变量读取。
type NotifyChannelFlags struct {
	SMTPHost           string
	SMTPRelayIPs       string
	SMTPPort           int
	SMTPFrom           string
	SMTPUsername       string
	SMTPAllowPlaintext bool
	WebhookEndpoint    string
}

// smtpGiven 报告操作员是否点名了 SMTP 渠道(任一 SMTP flag 在场;端口 0
// 永不合法,兼作「未给」哨兵)。
func (f NotifyChannelFlags) smtpGiven() bool {
	return f.SMTPHost != "" || f.SMTPPort != 0 || f.SMTPFrom != "" ||
		f.SMTPUsername != "" || f.SMTPAllowPlaintext || f.SMTPRelayIPs != ""
}

// NotifyChannelWiring 把渠道 flags 与 SMTP 密码 env 翻译成装配输入
// (纯函数:serve 只做 os.Getenv 与传参)。零 flags + 零密码 = nil(诚实
// 缺席,AssemblyConfig.Notify 的 nil 语义);点名了渠道但只给一半参数是
// 启动拒绝(能力不完整即拒绝,不猜另一半;密码 env 旁置而渠道 flags 缺
// 席同拒绝——静默忽略会把「以为配好了」变成假成功)。端点与地址形状归
// 平台构造期形状门(smtpmail.New/webhook.New/push.New,typed
// SCHEMA_INVALID,启动即红):本函数只裁 arity,不重复形状校验。
func NotifyChannelWiring(f NotifyChannelFlags, smtpPassword string) (*NotifyWiring, error) {
	if f.smtpGiven() && (f.SMTPHost == "" || f.SMTPPort == 0 || f.SMTPFrom == "") {
		return nil, fmt.Errorf("contentd: -notify-smtp-host/-notify-smtp-port/-notify-smtp-from 必须同给或缺省")
	}
	if smtpPassword != "" && !f.smtpGiven() {
		return nil, fmt.Errorf("contentd: %s 已设置但 SMTP 渠道 flags 缺席;凭据不悄悄旁置(-notify-smtp-host/-notify-smtp-port/-notify-smtp-from)", EnvSMTPPassword)
	}
	if !f.smtpGiven() && f.WebhookEndpoint == "" {
		return nil, nil
	}
	w := &NotifyWiring{}
	if f.smtpGiven() {
		policy := smtpmail.PolicyRequireStartTLS
		if f.SMTPAllowPlaintext {
			policy = smtpmail.PolicyAllowPlaintext
		}
		var relayIPs []string
		if f.SMTPRelayIPs != "" {
			relayIPs = strings.Split(f.SMTPRelayIPs, ",")
			for i := range relayIPs {
				relayIPs[i] = strings.TrimSpace(relayIPs[i])
			}
		}
		w.SMTP = &smtpmail.Config{
			RelayIPs:  relayIPs,
			Host:      f.SMTPHost,
			Port:      f.SMTPPort,
			From:      f.SMTPFrom,
			Username:  f.SMTPUsername,
			Password:  smtpPassword,
			TLSPolicy: policy,
		}
	}
	if f.WebhookEndpoint != "" {
		w.Webhook = &webhook.Config{Endpoint: f.WebhookEndpoint}
	}
	return w, nil
}

// PushChannelFlags 只含可公开的 provider 选择与 Apple topic 标识。
// 秘密单独从显式环境变量传入(反射测试保持 flags 形状无秘密字段,
// nasd push_config.go 同款)。
type PushChannelFlags struct {
	Provider     string
	APNSTeamID   string
	APNSKeyID    string
	APNSBundleID string
	APNSSandbox  bool
}

func (f PushChannelFlags) given() bool {
	return f.Provider != "" || f.APNSTeamID != "" || f.APNSKeyID != "" ||
		f.APNSBundleID != "" || f.APNSSandbox
}

// PushChannelWiring 翻译显式配置。渠道在场但 provider 或完整凭据缺失时
// 启动拒绝,防止静默忽略秘密或注册一个实际不可投递的 push channel。
func PushChannelWiring(f PushChannelFlags, fcmServiceAccountJSON, apnsPrivateKey string) (*push.Config, error) {
	if !f.given() && fcmServiceAccountJSON == "" && apnsPrivateKey == "" {
		return nil, nil
	}
	switch f.Provider {
	case string(push.ProviderFCM):
		if f.APNSTeamID != "" || f.APNSKeyID != "" || f.APNSBundleID != "" || f.APNSSandbox || apnsPrivateKey != "" {
			return nil, fmt.Errorf("contentd: FCM push 配置不能同时包含 APNs 配置")
		}
		if fcmServiceAccountJSON == "" {
			return nil, fmt.Errorf("contentd: -notify-push-provider fcm requires %s", EnvFCMServiceAccountJSON)
		}
		return &push.Config{Provider: push.ProviderFCM, ServiceAccountJSON: fcmServiceAccountJSON}, nil
	case string(push.ProviderAPNs):
		if fcmServiceAccountJSON != "" {
			return nil, fmt.Errorf("contentd: APNs push 配置不能同时包含 %s", EnvFCMServiceAccountJSON)
		}
		if f.APNSTeamID == "" || f.APNSKeyID == "" || f.APNSBundleID == "" || apnsPrivateKey == "" {
			return nil, fmt.Errorf("contentd: APNs push requires -notify-push-apns-team-id, -notify-push-apns-key-id, -notify-push-apns-bundle-id and %s", EnvAPNsPrivateKey)
		}
		return &push.Config{
			Provider: push.ProviderAPNs, APNSTeamID: f.APNSTeamID, APNSKeyID: f.APNSKeyID,
			APNSBundleID: f.APNSBundleID, APNSPrivateKey: apnsPrivateKey, APNSSandbox: f.APNSSandbox,
		}, nil
	default:
		return nil, fmt.Errorf("contentd: push credentials or provider metadata are set but -notify-push-provider must be fcm or apns")
	}
}
