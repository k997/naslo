package auth

// Passkey(WebAuthn)登录面(naslo-bnw;architecture.md §12「认证包括口令、
// TOTP、满足可信 secure origin 时的 Passkey…」。用户 2026-10-07 裁决:
// 协议用现成库 github.com/go-webauthn/webauthn,协议实现禁止自研——本
// 文件只做存储、装配与动词塑形,CBOR/attestation/assertion 验证全部是
// 库的事实)。
//
// 形状裁决:
//   - 登录语义:passkey 是「加法」登录方法,不是口令的替代品——口令
//     凭据保持完整(断言成功签发会话,与口令+TOTP 链平行);这同时就是
//     设备丢失恢复面:passkey 设备丢失 → 口令登录不受影响 → 移除丢失
//     设备的 passkey → 绑定新设备。因此绑定的前置门槛与 TOTP 相同
//     (totpGate:必须有本地口令凭据行)——口令是恢复地板,只有 passkey
//     而无口令的主体丢设备即永久锁死,那不是能力是陷阱。
//   - 用户句柄(WebAuthnID):主体 uid 字节。uid 是不透明随机 id
//     ("usr-"+hex,人类主体永不复用,store.go),≤64 字节,不含 PII
//     (登录名是独立字段);凭据与句柄的绑定因此随 principals 行的存亡
//     走,不需要额外的句柄铸造面。
//   - 存储:凭据行落 identity_passkeys(migrations/v041,每枚凭据一行;
//     公钥是公开事实不入 secret_blobs——密封纪律针对需要保密的材料,
//     把公钥密封只会制造「开封失败拒绝认证」的假故障面,无安全增益);
//     仪式挑战(SessionData)落 identity_webauthn_ceremonies,begin/finish
//     以挑战字符串关联,finish 以一次原子 DELETE 认领(0 行 = 已消费/
//     未知,typed 拒绝)——同一响应永不被验证两次,这是零计数
//     authenticator(passkey 常见,签名计数恒 0,计数器检测失效)之外的
//     重放防线。挑战行带 TTL,插入时顺手修剪过期行(与 sessions 死行
//     修剪同姿态)。
//   - 凭据代次语义与 TOTP 完全同构:绑定确认与移除都是「凭据变更」——
//     凭据代次 +1,提交后锁外触发吊销钩子(既有会话全灭,包括发起绑定的
//     会话)。断言(登录)的签名计数推进不是凭据变更:只更新计数水位,不
//     触代次、不吊销会话。
//   - 克隆检测:库的 UpdateCounter 按 §7.2 步骤 17 判定计数回退
//     (CloneWarning)。裁决:怀疑克隆 = typed UNAUTHORIZED 拒绝(保守
//     方向),不推进计数、不签发会话;登录面公开应答与其他拒绝逐字同形,
//     结构化事实交登录失败审计缝(loginFailPasskeyClone)。
//   - 三态:断言验证失败是确定性 FAILED(typed UNAUTHORIZED);库表读
//     失败/凭据行缺失 typed 上抛(INTERNAL/SCHEMA_INVALID),绝不折叠成
//     「断言无效」之外的语义错位(fail-closed:基础设施失效不得读成
//     凭据事实,也不得读成成功)。
//
// 诚实边界:断言面没有登录名入请求,限流门无法在验证前按键(口令面的
// 退避前置门在 passkey 面没有等价物);失败记账发生在解析出主体之后
// (api 层,键 loginName+peerIP),未解析的失败不进任何账户账。挑战铸造
// 面无凭证参与,滥用由 TTL+修剪+64KiB body 预算约束,不声明更强的限流。

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// PasskeyCeremonyTTL 是仪式挑战行的生存期:覆盖用户摆弄生物识别的合理
// 时长;过期仪式在下次插入时修剪,finish 读到过期行按已消费拒绝。
const PasskeyCeremonyTTL = 5 * time.Minute

// PasskeyLabelMaxBytes 是设备标签的域上限(schema 边在 api 面,与
// MaxLoginFieldBytes 同款姿态)。
const PasskeyLabelMaxBytes = 256

// ceremony kinds(v041 CHECK 词表)。
const (
	ceremonyRegistration = "REGISTRATION"
	ceremonyAssertion    = "ASSERTION"
)

// PasskeyConfig 是 WebAuthn 依赖方配置(RP ID/展示名/可信 origin 集合)。
// RPID 必须是可注册域(库拒绝 IP 字面量);RPOrigins 逐字匹配浏览器
// origin。装配从部署事实(topology/listen 地址)导出,域不做猜测。
type PasskeyConfig struct {
	RPID          string
	RPDisplayName string
	RPOrigins     []string
}

// PasskeyFace 是 Store 之上的 WebAuthn 动词面:持有库实例与同一控制库/
// 密封面。构造经 Store.PasskeyFace(装配入口,配置非法启动期红)。
type PasskeyFace struct {
	store *Store
	lib   *webauthn.WebAuthn
}

// PasskeyFace 装配 WebAuthn 面。配置缺项/非法(库的 validate,含 RPID
// 域名校验)typed 拒绝——无配置的 passkey 面不是诚实缺席而是假能力。
func (s *Store) PasskeyFace(cfg PasskeyConfig) (*PasskeyFace, error) {
	if cfg.RPID == "" || cfg.RPDisplayName == "" || len(cfg.RPOrigins) == 0 {
		return nil, errs.E(errs.CodeInternal,
			"auth: passkey face requires an RP id, display name and at least one RP origin")
	}
	lib, err := webauthn.New(&webauthn.Config{
		RPID:          cfg.RPID,
		RPDisplayName: cfg.RPDisplayName,
		RPOrigins:     cfg.RPOrigins,
		// Passkey 语义钉死:凭据必须客户端可发现(discoverable,登录面
		// 无用户名)+ 用户验证必须(注册与断言两侧 UV=required——门手势
		// 是 passkey 的安全本体);证明偏好 none(隐私姿态:本地 NAS 无需
		// attestation 供应链证据)。
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationRequired,
		},
		AttestationPreference: protocol.PreferNoAttestation,
	})
	if err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: passkey face configuration invalid: %v", err))
	}
	return &PasskeyFace{store: s, lib: lib}, nil
}

// webAuthnUser 是库 User 接口的域视图:uid 即句柄(见文件头裁决),
// name 即 principals.name(LOCAL 主体的登录名)。
type webAuthnUser struct {
	uid   string
	name  string
	creds []webauthn.Credential
}

func (u webAuthnUser) WebAuthnID() []byte                         { return []byte(u.uid) }
func (u webAuthnUser) WebAuthnName() string                       { return u.name }
func (u webAuthnUser) WebAuthnDisplayName() string                { return u.name }
func (u webAuthnUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

// loadWebAuthnUser 装配可用主体的完整库用户视图(生命周期门 + 口令凭据
// 门槛 + 全部 passkey)。主体不可用/无凭据行按各自 typed 语义拒绝。
func (f *PasskeyFace) loadWebAuthnUser(ctx context.Context, uid string) (webAuthnUser, error) {
	p, err := requireUsablePrincipal(ctx, f.store.db, uid)
	if err != nil {
		return webAuthnUser{}, err
	}
	if _, ok, err := readCredentialRow(ctx, f.store.db, uid); err != nil {
		return webAuthnUser{}, err
	} else if !ok {
		return webAuthnUser{}, errs.E(errs.CodeSchemaInvalid,
			"auth: a passkey requires a local password credential; set the password first",
			"uid", uid)
	}
	creds, err := f.loadCredentials(ctx, uid)
	if err != nil {
		return webAuthnUser{}, err
	}
	return webAuthnUser{uid: p.UID, name: p.Name, creds: creds}, nil
}

// passkeyRow 是 identity_passkeys 一行的域视图。
type passkeyRow struct {
	CredentialID      string // base64url(无填充)
	PrincipalUID      string
	Label             string
	PublicKey         []byte // COSE
	AttestationFormat string
	AAGUID            string // canonical uuid 文本
	SignCount         uint32
	Transports        []string
	BackupEligible    bool
	BackupState       bool
	CreatedAt         time.Time
	LastUsedAt        time.Time // 零值 = 从未用
}

// toCredential 重建库验证所需的 Credential 视图(BE/BS 旗标与计数水位
// 是验证输入;attestation 原料只服务 MDS,本面无 MDS,不回载)。坏行
// fail-closed(CREDENTIAL_INVALID)。
func (r passkeyRow) toCredential() (webauthn.Credential, error) {
	origin := r.CredentialID
	if len(origin) > 12 {
		origin = origin[:12]
	}
	id, err := base64.RawURLEncoding.DecodeString(r.CredentialID)
	if err != nil || len(id) == 0 {
		return webauthn.Credential{}, errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: passkey row %s… carries an unusable credential id", origin))
	}
	if len(r.PublicKey) == 0 {
		return webauthn.Credential{}, errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: passkey row %s… carries no public key", origin))
	}
	aaguid := uuid.Nil
	if r.AAGUID != "" {
		if u, err := uuid.Parse(r.AAGUID); err == nil {
			aaguid = u
		}
	}
	return webauthn.Credential{
		ID:            id,
		PublicKey:     r.PublicKey,
		Authenticator: webauthn.Authenticator{AAGUID: aaguid[:], SignCount: r.SignCount},
		Flags:         webauthn.CredentialFlags{BackupEligible: r.BackupEligible, BackupState: r.BackupState},
	}, nil
}

// loadCredentials 读回主体的全部凭据并重建库视图;坏行 fail-closed
// (绝不静默跳过——跳过会把损坏读成「凭据不存在」)。
func (f *PasskeyFace) loadCredentials(ctx context.Context, uid string) ([]webauthn.Credential, error) {
	rows, err := readPasskeyRows(ctx, f.store.db, uid)
	if err != nil {
		return nil, err
	}
	creds := make([]webauthn.Credential, 0, len(rows))
	for _, r := range rows {
		c, err := r.toCredential()
		if err != nil {
			return nil, err
		}
		creds = append(creds, c)
	}
	return creds, nil
}

// BeginPasskeyRegistration 开始绑定:门槛(可用主体+口令凭据)→ 库铸
// creation options(挑战是库内 CSPRNG)→ SessionData 落仪式行
// (kind REGISTRATION,带主体)。返回逐字给浏览器的 publicKey options
// JSON({"publicKey":{...}},库的 wire 形状)。
func (f *PasskeyFace) BeginPasskeyRegistration(ctx context.Context, uid string, now time.Time) (json.RawMessage, error) {
	user, err := f.loadWebAuthnUser(ctx, uid)
	if err != nil {
		return nil, err
	}
	// excludeCredentials:已绑凭据不再提示重复注册(同一 authenticator
	// 的同一凭据)。
	exclusions := make([]protocol.CredentialDescriptor, 0, len(user.creds))
	for _, c := range user.creds {
		exclusions = append(exclusions, protocol.CredentialDescriptor{
			CredentialID: c.ID,
			Type:         protocol.PublicKeyCredentialType,
		})
	}
	creation, session, err := f.lib.BeginRegistration(user, webauthn.WithExclusions(exclusions))
	if err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: begin passkey registration: %v", err))
	}
	if err := f.putCeremony(ctx, session, ceremonyRegistration, uid, now); err != nil {
		return nil, err
	}
	buf, err := json.Marshal(creation)
	if err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: encode passkey creation options: %v", err))
	}
	return json.RawMessage(buf), nil
}

// FinishPasskeyRegistration 确认绑定:认领仪式行(原子 DELETE,0 行 =
// 已消费/未知)→ 库验证 attestation 响应 → 凭据行落 identity_passkeys
// + 凭据代次 +1 同一写事务,提交后锁外触发吊销钩子(与 ConfirmTOTP
// 同构:发起绑定的会话自己也会死)。label 是用户命名的设备标签。重复
// 凭据(同 credential id)是 typed ALREADY_EXISTS——同一 authenticator
// 二次注册按冲突拒绝,不静默覆盖。
func (f *PasskeyFace) FinishPasskeyRegistration(ctx context.Context, uid, label string, response []byte, now time.Time) (credentialID string, epoch int64, err error) {
	if uid == "" {
		return "", 0, errs.E(errs.CodeUnauthorized, "passkey: registration requires a session principal")
	}
	if len(bytes.TrimSpace([]byte(label))) == 0 || len(label) > PasskeyLabelMaxBytes {
		return "", 0, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("passkey: label must be 1-%d bytes", PasskeyLabelMaxBytes))
	}
	user, err := f.loadWebAuthnUser(ctx, uid)
	if err != nil {
		return "", 0, err
	}
	session, err := f.claimCeremony(ctx, ceremonyChallenge(response), ceremonyRegistration, uid, now)
	if err != nil {
		return "", 0, err
	}
	credential, err := f.lib.FinishRegistration(user, *session, rawJSONRequest(response))
	if err != nil {
		// 库的验证失败(attestation/origin/挑战/形状)是确定性拒绝:
		// 管理面语义(会话已证明身份),与 TOTP 确认码失败的 UNAUTHORIZED
		// 同姿态;库错误文本描述形状事实,不携带凭据材料。
		return "", 0, errs.E(errs.CodeUnauthorized,
			fmt.Sprintf("passkey: registration response did not verify: %v", err))
	}
	row, ok, err := readCredentialRow(ctx, f.store.db, uid)
	if err != nil {
		return "", 0, err
	}
	if !ok {
		return "", 0, errs.E(errs.CodeSchemaInvalid,
			"auth: passkey confirmation lost its credential row", "uid", uid)
	}
	id := base64.RawURLEncoding.EncodeToString(credential.ID)
	// epoch CAS(naslo-mh2j):row.Epoch 是本次决策(门槛+attestation 验证)
	// 依据的世界代次,作为期望值传入;并发凭据变更先赢时 0 行 typed 冲突,
	// 绝不把两次变更坍缩成一次代次提升。
	epoch, err = insertPasskeyRow(ctx, f.store.db, passkeyRow{
		CredentialID:      id,
		PrincipalUID:      uid,
		Label:             label,
		PublicKey:         credential.PublicKey,
		AttestationFormat: credential.AttestationFormat,
		AAGUID:            aaguidText(credential.Authenticator.AAGUID),
		SignCount:         credential.Authenticator.SignCount,
		Transports:        transportTexts(credential.Transport),
		BackupEligible:    credential.Flags.BackupEligible,
		BackupState:       credential.Flags.BackupState,
		CreatedAt:         now.UTC(),
	}, row.Epoch, now)
	if err != nil {
		return "", 0, err
	}
	f.store.fireCredentialSessionRevoke(uid)
	return id, epoch, nil
}

// BeginPasskeyLogin 开始断言(discoverable/passkey 登录:无用户名,
// session.UserID 为空——库的 ValidatePasskeyLogin 据此拒绝非 discoverable
// 会话)。挑战行 kind ASSERTION,无主体。
func (f *PasskeyFace) BeginPasskeyLogin(ctx context.Context, now time.Time) (json.RawMessage, error) {
	assertion, session, err := f.lib.BeginDiscoverableLogin(
		webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: begin passkey login: %v", err))
	}
	if err := f.putCeremony(ctx, session, ceremonyAssertion, "", now); err != nil {
		return nil, err
	}
	buf, err := json.Marshal(assertion)
	if err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: encode passkey assertion options: %v", err))
	}
	return json.RawMessage(buf), nil
}

// FinishPasskeyLogin 验证断言:认领仪式行 → userHandle 解析主体(句柄
// 即 uid 字节;不可用主体与未知句柄同判据)→ 库验证签名/计数/旗标 →
// 成功推进计数水位并返回会话签发输入。
//
// 返回 (creds, ok, err):ok=true 成功;ok=false 时 err 是 typed 拒绝,
// creds 可为零值(句柄未解析——无账可记)或已解析身份(签名/克隆拒绝
// ——api 据此把失败记进该主体的限流键)。typed 事实逐字透传,库的协议
// 失败统一折叠成 UNAUTHORIZED「assertion did not verify」单一公开答案。
func (f *PasskeyFace) FinishPasskeyLogin(ctx context.Context, response []byte, now time.Time) (PasskeyLoginIdentity, bool, error) {
	session, err := f.claimCeremony(ctx, ceremonyChallenge(response), ceremonyAssertion, "", now)
	if err != nil {
		return PasskeyLoginIdentity{}, false, err
	}
	resolved := PasskeyLoginIdentity{}
	_, credential, err := f.lib.FinishPasskeyLogin(func(rawID, userHandle []byte) (webauthn.User, error) {
		user, err := f.loadWebAuthnUser(ctx, string(userHandle))
		if err != nil {
			return nil, err
		}
		// 仅解析成功(可用主体)才记账:禁用/未知主体不喂限流键。
		resolved = PasskeyLoginIdentity{UID: user.uid, Name: user.name}
		return user, nil
	}, *session, rawJSONRequest(response))
	if err != nil {
		// typed 事实分层(经库 Unwrap 透出的 handler typed 错误同判):
		//   - UNAUTHORIZED(仪式已消费)/INTERNAL(基础设施失效)/
		//     CREDENTIAL_INVALID(store 完整性):逐字透传——基础设施与
		//     存储完整性事实不得伪装成断言失败,仪式拒绝本就是公开答案。
		//   - 生命周期/存在性门(NOT_FOUND/PERMISSION_DENIED/
		//     SCHEMA_INVALID 的「无口令凭据行」):折叠进单一公开答案——
		//     未知/不可用/缺地板的主体对断言面是同一个「无效」,不构成
		//     账号存在性或配置 oracle。
		switch {
		case errs.Is(err, errs.CodeUnauthorized), errs.Is(err, errs.CodeInternal),
			errs.Is(err, CodeCredentialInvalid):
			return resolved, false, err
		}
		return resolved, false, errs.E(errs.CodeUnauthorized,
			fmt.Sprintf("passkey: assertion did not verify: %v", err))
	}
	// 克隆怀疑:计数回退是「私钥可能已存在第二份」的信号——拒绝签发,
	// 不推进水位。公开应答与任何其他断言失败同形;结构化事实交审计缝。
	if credential.Authenticator.CloneWarning {
		f.store.auditLoginFailure(resolved.Name, loginFailPasskeyClone)
		return resolved, false, errs.E(errs.CodeUnauthorized,
			"passkey: assertion did not verify: signature counter regression")
	}
	// 成功:推进计数水位与最后使用时刻(尽力语义:失败只记日志,不吞掉
	// 已验证的断言——与 TOTP 水位推进同姿态)。回写时刻是动词注入的
	// 时钟(包纪律:每个动词携带 now——naslo-ju8xx②)。
	f.advancePasskeyCounter(ctx, credential, now)
	row, ok, err := readCredentialRow(ctx, f.store.db, resolved.UID)
	if err != nil {
		// 凭据行读失败:签名已验证但会话签发需要的代次拿不到——typed
		// 上抛,绝不静默当成功。
		return resolved, false, err
	}
	if !ok {
		return resolved, false, errs.E(errs.CodeSchemaInvalid,
			"auth: passkey login lost its credential row", "uid", resolved.UID)
	}
	resolved.CredentialEpoch = row.Epoch
	return resolved, true, nil
}

// advancePasskeyCounter 把库已推进的计数水位/备份旗标与最后使用时刻写回
// 凭据行(尽力语义;TOTP 水位同款:失败只记日志,不吞掉已验证的登录)。
// 回写时刻取动词注入的 now,不直呼 time.Now(naslo-ju8xx②)。
func (f *PasskeyFace) advancePasskeyCounter(ctx context.Context, c *webauthn.Credential, now time.Time) {
	id := base64.RawURLEncoding.EncodeToString(c.ID)
	if err := touchPasskeyRow(ctx, f.store.db, id, c.Authenticator.SignCount, c.Flags.BackupState, now); err != nil {
		log.Printf("auth: passkey sign counter not persisted for %s: %v", id, err)
	}
}

// ListPasskeys 投影主体的全部凭据(管理面只读;门槛与绑定一致)。
func (f *PasskeyFace) ListPasskeys(ctx context.Context, uid string) ([]PasskeyInfo, error) {
	if _, err := f.store.requireUsableWithPassword(ctx, uid); err != nil {
		return nil, err
	}
	rows, err := readPasskeyRows(ctx, f.store.db, uid)
	if err != nil {
		return nil, err
	}
	out := make([]PasskeyInfo, 0, len(rows))
	for _, r := range rows {
		out = append(out, PasskeyInfo{
			ID:             r.CredentialID,
			Label:          r.Label,
			AAGUID:         r.AAGUID,
			SignCount:      r.SignCount,
			Transports:     append([]string(nil), r.Transports...),
			BackupEligible: r.BackupEligible,
			BackupState:    r.BackupState,
			CreatedAt:      r.CreatedAt,
			LastUsedAt:     r.LastUsedAt,
		})
	}
	return out, nil
}

// RemovePasskey 移除一枚凭据(设备丢失恢复面):凭据行删除 + 凭据代次
// +1 同一写事务,提交后锁外触发吊销钩子。不需要丢失设备在场或证明
// (会话已证明身份;这正是恢复路径——设备不在了才需要移除)。无此凭据
// typed NOT_FOUND;uid 范围钉死行(够不到别人的凭据)。代次是 CAS 写
// (naslo-mh2j):门槛读到的 row.Epoch 作期望值,并发凭据变更先赢时
// typed 版本冲突,整支回滚。
func (f *PasskeyFace) RemovePasskey(ctx context.Context, uid, credentialID string, now time.Time) (int64, error) {
	if credentialID == "" {
		return 0, errs.E(errs.CodeSchemaInvalid, "passkey: remove requires a credential id")
	}
	row, err := f.store.requireUsableWithPassword(ctx, uid)
	if err != nil {
		return 0, err
	}
	epoch, err := removePasskeyRow(ctx, f.store.db, uid, credentialID, row.Epoch, now)
	if err != nil {
		return 0, err
	}
	f.store.fireCredentialSessionRevoke(uid)
	return epoch, nil
}

// requireUsableWithPassword 是 passkey 管理动词的共同门槛(与 totpGate
// 同语义:可用主体 + 本地口令凭据行——口令是设备丢失的恢复地板,见文件
// 头)。返回凭据行(代次推进的宿主)。
func (s *Store) requireUsableWithPassword(ctx context.Context, uid string) (credentialRow, error) {
	if _, err := requireUsablePrincipal(ctx, s.db, uid); err != nil {
		return credentialRow{}, err
	}
	row, ok, err := readCredentialRow(ctx, s.db, uid)
	if err != nil {
		return credentialRow{}, err
	}
	if !ok {
		return credentialRow{}, errs.E(errs.CodeSchemaInvalid,
			"auth: a passkey requires a local password credential; set the password first",
			"uid", uid)
	}
	return row, nil
}

// PasskeyLoginIdentity 是一次断言成功解析出的登录身份投影(会话签发的
// 输入;api 面有自己的镜像 DTO,装配适配器逐字段映射——域不认识 api)。
type PasskeyLoginIdentity struct {
	UID             string
	Name            string
	CredentialEpoch int64
}

// PasskeyInfo 是一枚在册 passkey 的只读投影(管理面列表;无凭据材料)。
type PasskeyInfo struct {
	ID             string
	Label          string
	AAGUID         string
	SignCount      uint32
	Transports     []string
	BackupEligible bool
	BackupState    bool
	CreatedAt      time.Time
	LastUsedAt     time.Time // 零值 = 从未用
}

// putCeremony 落仪式行:SessionData JSON + TTL,同事务顺手修剪过期行
// (表体积有界;固定宽度时间戳的字典序即时序)。
func (f *PasskeyFace) putCeremony(ctx context.Context, session *webauthn.SessionData, kind, uid string, now time.Time) error {
	buf, err := json.Marshal(session)
	if err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: encode webauthn ceremony: %v", err))
	}
	return f.store.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		createdAt := jsonx.FormatTime(now.UTC())
		expiresAt := jsonx.FormatTime(now.UTC().Add(PasskeyCeremonyTTL))
		principal := sql.NullString{String: uid, Valid: uid != ""}
		n, err := queries.AuthInsertWebAuthnCeremony(ctx, opdb.AuthInsertWebAuthnCeremonyParams{
			Challenge: session.Challenge, Kind: kind, PrincipalUid: principal,
			SessionData: string(buf), CreatedAt: createdAt, ExpiresAt: expiresAt,
		})
		if err != nil {
			return fmt.Errorf("auth: insert webauthn ceremony: %w", err)
		}
		// RowsAffected 两段式(纪律 2):仪式行是单行 INSERT,n!=1 不是
		// 成功——半落的仪式行会让随后的认领读不到刚写的 challenge。
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: webauthn ceremony insert affected %d rows, want 1", n))
		}
		stored, err := queries.AuthGetWebAuthnCeremony(ctx, session.Challenge)
		if err != nil {
			return err
		}
		if stored.Kind != kind || stored.PrincipalUid != principal || stored.SessionData != string(buf) ||
			stored.CreatedAt != createdAt || stored.ExpiresAt != expiresAt {
			return errs.E(errs.CodeInternal, "auth: inserted webauthn ceremony read-back disagrees with accepted values; refusing")
		}
		// 修剪 DELETE 也走两段式:err 先上抛;行数本身自由(0 行 = 无
		// 过期行,是合法修剪结果,不是失败)。
		cutoff := jsonx.FormatTime(now.UTC())
		expiredBefore, err := queries.AuthCountExpiredWebAuthnCeremonies(ctx, cutoff)
		if err != nil {
			return fmt.Errorf("auth: count expired webauthn ceremonies before prune: %w", err)
		}
		removed, err := queries.AuthPruneWebAuthnCeremonies(ctx, cutoff)
		if err != nil {
			return fmt.Errorf("auth: prune webauthn ceremonies: %w", err)
		}
		remaining, err := queries.AuthCountExpiredWebAuthnCeremonies(ctx, cutoff)
		if err != nil {
			return fmt.Errorf("auth: verify webauthn ceremony prune: %w", err)
		}
		if removed != expiredBefore || remaining != 0 {
			return errs.E(errs.CodeInternal, "auth: webauthn ceremony prune read-back found expired rows; refusing",
				"expectedRemoved", fmt.Sprint(expiredBefore), "removed", fmt.Sprint(removed),
				"remaining", fmt.Sprint(remaining))
		}
		return nil
	})
}

// errCeremonyConsumed 是认领失败的内部哨兵:未知行/kind 错位/主体错位/
// 过期/已消费——对外统一 typed UNAUTHORIZED(「认证手势」类拒绝,单一
// 公开答案)。
var errCeremonyConsumed = errors.New("auth: webauthn ceremony unknown, expired or already consumed")

// claimCeremony 以一次原子 DELETE 认领仪式行(SELECT 形状校验 + DELETE
// 消费在同一写事务):重复 finish 永不二次验证。uid 参数钉 REGISTRATION
// 的主体归属(空串 = ASSERTION,行主体必须也是 NULL)。形状/所有权读取
// 失败 typed 上抛,绝不读成「已消费」。
func (f *PasskeyFace) claimCeremony(ctx context.Context, challenge, kind, uid string, now time.Time) (*webauthn.SessionData, error) {
	if challenge == "" {
		return nil, errs.E(errs.CodeUnauthorized, "passkey: response carries no usable challenge")
	}
	var session webauthn.SessionData
	err := f.store.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		row, err := queries.AuthGetWebAuthnCeremony(ctx, challenge)
		if errors.Is(err, sql.ErrNoRows) {
			return errCeremonyConsumed
		}
		if err != nil {
			return errs.E(errs.CodeInternal, fmt.Sprintf("auth: read webauthn ceremony: %v", err))
		}
		if row.Kind != kind || row.PrincipalUid.Valid != (uid != "") ||
			(uid != "" && row.PrincipalUid.String != uid) {
			// kind 错位(注册响应对断言仪式)与主体错位都是手势不匹配:
			// 与未知行同一公开答案。
			return errCeremonyConsumed
		}
		if exp := parseSessionTime(row.ExpiresAt); exp.IsZero() || !now.UTC().Before(exp) {
			return errCeremonyConsumed
		}
		dec := json.NewDecoder(bytes.NewReader([]byte(row.SessionData)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&session); err != nil {
			// 本二进制写下的仪式行开封失败是存储完整性事实:typed
			// CREDENTIAL_INVALID(材料面拒绝),不是「已消费」。
			return errs.E(CodeCredentialInvalid,
				fmt.Sprintf("auth: webauthn ceremony %s is unusable: %v", challenge, err))
		}
		n, err := queries.AuthDeleteWebAuthnCeremony(ctx, challenge)
		if err != nil {
			return errs.E(errs.CodeInternal, fmt.Sprintf("auth: consume webauthn ceremony: %v", err))
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: consume webauthn ceremony affected %d rows, want 1", n))
		}
		if _, err := queries.AuthGetWebAuthnCeremony(ctx, challenge); !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return errs.E(errs.CodeInternal, fmt.Sprintf("auth: verify consumed webauthn ceremony: %v", err))
			}
			return errs.E(errs.CodeInternal, "auth: consumed webauthn ceremony remains after read-back; refusing")
		}
		return nil
	})
	if errors.Is(err, errCeremonyConsumed) {
		return nil, errs.E(errs.CodeUnauthorized, "passkey: ceremony unknown, expired or already consumed")
	}
	if err != nil {
		return nil, err
	}
	return &session, nil
}

// ceremonyChallenge 从客户端响应字节提取挑战字符串(begin/finish 的关联
// 键):两种响应形状都携带 response.clientDataJSON,其 challenge 成员是
// 服务端铸造的挑战逐字回显(base64url)。提取失败是形状拒绝(未认领
// 任何仪式行——不知道该烧哪一行)。
func ceremonyChallenge(body []byte) string {
	var wire struct {
		Response struct {
			ClientDataJSON string `json:"clientDataJSON"`
		} `json:"response"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&wire); err != nil || wire.Response.ClientDataJSON == "" {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(wire.Response.ClientDataJSON)
	if err != nil {
		// 外来工具可能带填充;浏览器产的是无填充。
		if raw2, err2 := base64.URLEncoding.DecodeString(wire.Response.ClientDataJSON); err2 == nil {
			raw = raw2
		} else {
			return ""
		}
	}
	var cd struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(raw, &cd); err != nil {
		return ""
	}
	return cd.Challenge
}

// rawJSONRequest 把客户端响应字节包成库解析器要读的 *http.Request
// (库的 Finish* 从请求体读 JSON;api 边界已做过严格形状解码,这里是
// 逐字透传,不改写任何字段)。
func rawJSONRequest(body []byte) *http.Request {
	req, err := http.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	if err != nil { // 常量形状,不可达;保守处理
		panic(fmt.Sprintf("auth: build webauthn parse request: %v", err))
	}
	req.Header.Set("Content-Type", "application/json")
	return req
}

// aaguidText 把库的 AAGUID 字节投影成 canonical uuid 文本(空/零值 =
// uuid.Nil 字符串)。
func aaguidText(b []byte) string {
	if len(b) != 16 {
		return uuid.Nil.String()
	}
	u, err := uuid.FromBytes(b)
	if err != nil {
		return uuid.Nil.String()
	}
	return u.String()
}

// transportTexts 投影传输词表(nil → 空切片)。
func transportTexts(ts []protocol.AuthenticatorTransport) []string {
	if len(ts) == 0 {
		return nil
	}
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, string(t))
	}
	return out
}

// —— identity_passkeys 的 SQL 面(v041 契约;RowsAffected 两段式)———

func passkeyFromValues(credentialID, principalUID, label string, publicKey []byte,
	attestationFormat, aaguid string, signCount int64, transports string,
	backupEligible, backupState int64, createdAt string, lastUsed sql.NullString) (passkeyRow, error) {
	var r passkeyRow
	if signCount < 0 || signCount > int64(^uint32(0)) ||
		(backupEligible != 0 && backupEligible != 1) || (backupState != 0 && backupState != 1) {
		return passkeyRow{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: passkey row %s carries an out-of-range numeric value", credentialID))
	}
	r.CredentialID, r.PrincipalUID, r.Label = credentialID, principalUID, label
	r.PublicKey, r.AttestationFormat, r.AAGUID = append([]byte(nil), publicKey...), attestationFormat, aaguid
	r.SignCount = uint32(signCount)
	if err := json.Unmarshal([]byte(transports), &r.Transports); err != nil {
		return passkeyRow{}, errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: passkey row %s carries unusable transports", r.CredentialID))
	}
	r.BackupEligible, r.BackupState = backupEligible == 1, backupState == 1
	created := parseSessionTime(createdAt)
	if created.IsZero() {
		return passkeyRow{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: passkey row %s has corrupt created_at", r.CredentialID))
	}
	r.CreatedAt = created
	if lastUsed.Valid {
		r.LastUsedAt = parseSessionTime(lastUsed.String)
	}
	return r, nil
}

func passkeyFromListRow(row opdb.IdentityPasskey) (passkeyRow, error) {
	return passkeyFromValues(row.CredentialID, row.PrincipalUid, row.Label, row.PublicKey,
		row.AttestationFormat, row.Aaguid, row.SignCount, row.Transports,
		row.BackupEligible, row.BackupState, row.CreatedAt, row.LastUsedAt)
}

func passkeyFromGetRow(row opdb.IdentityPasskey) (passkeyRow, error) {
	return passkeyFromValues(row.CredentialID, row.PrincipalUid, row.Label, row.PublicKey,
		row.AttestationFormat, row.Aaguid, row.SignCount, row.Transports,
		row.BackupEligible, row.BackupState, row.CreatedAt, row.LastUsedAt)
}

func passkeyRowsEqual(a, b passkeyRow) bool {
	return a.CredentialID == b.CredentialID && a.PrincipalUID == b.PrincipalUID &&
		a.Label == b.Label && bytes.Equal(a.PublicKey, b.PublicKey) &&
		a.AttestationFormat == b.AttestationFormat && a.AAGUID == b.AAGUID &&
		a.SignCount == b.SignCount && equalStrings(a.Transports, b.Transports) &&
		a.BackupEligible == b.BackupEligible && a.BackupState == b.BackupState &&
		a.CreatedAt.Equal(b.CreatedAt) && a.LastUsedAt.Equal(b.LastUsedAt)
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// readPasskeyRows 读回主体的全部凭据行(ORDER BY created_at,
// credential_id 确定序);读失败上抛,绝不静默截断。
func readPasskeyRows(ctx context.Context, db *sqlite.DB, uid string) ([]passkeyRow, error) {
	var out []passkeyRow
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).AuthListPasskeysByPrincipal(ctx, uid)
		if err != nil {
			return fmt.Errorf("auth: list passkey rows: %w", err)
		}
		for _, row := range rows {
			r, err := passkeyFromListRow(row)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// insertPasskeyRow 落凭据行 + 凭据代次推进(同一写事务:绑定与代次提升
// 不可分半;行写失败即整体回滚)。prev 是调用方决策时读到的代次,代次
// 推进是 CAS 写(naslo-mh2j):UPDATE 带期望值,0 行 typed 版本冲突。
// 返回落库的新代次 prev+1。重复 credential id 是主键冲突 → typed
// ALREADY_EXISTS(重复注册同一 authenticator 凭据是冲突,不是成功)。
func insertPasskeyRow(ctx context.Context, db *sqlite.DB, r passkeyRow, prev int64, now time.Time) (int64, error) {
	transports, err := json.Marshal(r.Transports)
	if err != nil {
		return 0, errs.E(errs.CodeInternal, fmt.Sprintf("auth: encode passkey transports: %v", err))
	}
	if transports == nil {
		transports = []byte("[]")
	}
	var epoch int64
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		createdAt := jsonx.FormatTime(r.CreatedAt)
		n, err := queries.AuthInsertPasskey(ctx, opdb.AuthInsertPasskeyParams{
			CredentialID: r.CredentialID, PrincipalUid: r.PrincipalUID, Label: r.Label,
			PublicKey: r.PublicKey, AttestationFormat: r.AttestationFormat, Aaguid: r.AAGUID,
			SignCount: int64(r.SignCount), Transports: string(transports),
			BackupEligible: int64(boolInt(r.BackupEligible)), BackupState: int64(boolInt(r.BackupState)),
			CreatedAt: createdAt,
		})
		if err != nil {
			// 主键冲突 = 同一枚凭据已在册:typed 冲突,确定性失败不重试
			// (MapUnique 纪律:按驱动扩展码判定,绝不 prose 匹配)。
			if mapped := sqlite.MapUnique(err, "passkey: this credential is already registered"); errs.Is(mapped, errs.CodeAlreadyExists) {
				return mapped
			}
			return fmt.Errorf("auth: insert passkey row: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: insert passkey row affected %d rows, want 1", n))
		}
		stored, err := queries.AuthGetPasskeyByCredentialID(ctx, r.CredentialID)
		if err != nil {
			return err
		}
		observed, err := passkeyFromGetRow(stored)
		if err != nil {
			return err
		}
		if !passkeyRowsEqual(observed, r) {
			return errs.E(errs.CodeInternal, "auth: inserted passkey read-back disagrees with accepted values; refusing",
				"credentialId", r.CredentialID)
		}
		epoch, err = bumpCredentialEpoch(ctx, tx, r.PrincipalUID, prev, now)
		if err != nil {
			return err
		}
		// 同一事务落一条 credential.set 审计行(naslo-2ea0:注册完成=建立
		// 第二因子凭据,映射见 audit_tx.go;审计 INSERT 失败即本事务
		// 回滚,凭据行不落。actor=uid:passkey 管理面是纯自助面。details
		// 不携带 label——那是用户可控自由文本,不进审计)。
		return appendCredentialAuditTx(ctx, tx, r.PrincipalUID, auditActionCredentialSet, map[string]string{
			"factor":        "passkey",
			"change":        "register",
			"credential_id": r.CredentialID,
		})
	})
	if err != nil {
		return 0, err
	}
	return epoch, nil
}

// touchPasskeyRow 推进计数水位/备份旗标与最后使用时刻(断言成功路径;
// 0 行不可能是正常态——凭据行刚被验证过存在)。并发移除竞态下 0 行是
// 「凭据已被移除」的诚实事实,不报错(计数推进本就是尽力语义)。
func touchPasskeyRow(ctx context.Context, db *sqlite.DB, credentialID string, signCount uint32, backupState bool, now time.Time) error {
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		lastUsedAt := jsonx.FormatTime(now.UTC())
		n, err := queries.AuthTouchPasskey(ctx, opdb.AuthTouchPasskeyParams{
			SignCount: int64(signCount), BackupState: int64(boolInt(backupState)),
			LastUsedAt: sql.NullString{String: lastUsedAt, Valid: true}, CredentialID: credentialID,
		})
		if err != nil {
			return fmt.Errorf("auth: touch passkey row: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("auth: touch passkey row: credential %s vanished", credentialID)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "auth: passkey touch affected more than one row; refusing", "credentialId", credentialID)
		}
		stored, err := queries.AuthGetPasskeyByCredentialID(ctx, credentialID)
		if err != nil {
			return err
		}
		observed, err := passkeyFromGetRow(stored)
		if err != nil {
			return err
		}
		if observed.SignCount != signCount || observed.BackupState != backupState ||
			!observed.LastUsedAt.Equal(now.UTC()) {
			return errs.E(errs.CodeInternal, "auth: passkey touch read-back disagrees with accepted values; refusing", "credentialId", credentialID)
		}
		return nil
	})
}

// removePasskeyRow 删除凭据行 + 凭据代次推进(同一写事务:移除与吊销
// 语义不可分半)。0 行 = 无此凭据(typed NOT_FOUND——移除不存在的凭据
// 是状态错,不吞)。prev 是调用方决策时读到的代次,代次推进是 CAS 写
// (naslo-mh2j):0 行 typed 版本冲突整支回滚。返回落库的新代次 prev+1。
func removePasskeyRow(ctx context.Context, db *sqlite.DB, uid, credentialID string, prev int64, now time.Time) (int64, error) {
	var epoch int64
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		n, err := queries.AuthDeletePasskey(ctx, opdb.AuthDeletePasskeyParams{CredentialID: credentialID, PrincipalUid: uid})
		if err != nil {
			return fmt.Errorf("auth: remove passkey row: %w", err)
		}
		if n == 0 {
			return errs.E(errs.CodeNotFound,
				"passkey: no such credential for this principal",
				"credentialId", credentialID)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "auth: passkey removal affected more than one row; refusing", "credentialId", credentialID)
		}
		if _, err := queries.AuthGetPasskeyByCredentialID(ctx, credentialID); !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return err
			}
			return errs.E(errs.CodeInternal, "auth: passkey removal read-back found the row; refusing", "credentialId", credentialID)
		}
		epoch, err = bumpCredentialEpoch(ctx, tx, uid, prev, now)
		if err != nil {
			return err
		}
		// 同一事务落一条 credential.remove 审计行(naslo-duik 缺口①:移除
		// passkey=凭据移除事实,见 audit_tx.go;审计 INSERT 失败即本事务
		// 回滚,凭据行不删。actor=uid:passkey 管理面是纯自助面。details
		// 不携带 label——用户可控自由文本不进审计;credential_id 是取证
		// 键,与注册行同键同义)。
		return appendCredentialAuditTx(ctx, tx, uid, auditActionCredentialRemove, map[string]string{
			"factor":        "passkey",
			"change":        "remove",
			"credential_id": credentialID,
		})
	})
	if err != nil {
		return 0, err
	}
	return epoch, nil
}

// bumpCredentialEpoch 在调用方事务内推进凭据代次(绑定确认/移除与代次
// 提升同一事务,promoteTOTP 的对应物)。CAS 写(naslo-mh2j):prev 是调用
// 方决策时读到的代次,UPDATE 带 AND credential_epoch=prev 期望值——
// 「写前==传入值」由 WHERE 钉死,0 行(并发凭据变更先赢)typed 版本冲突
// 上抛,行缺失(门槛保证了行存在)typed INTERNAL。读回复核验「写后==
// 传入值+1」且三枚引用不动。返回落库的新代次 prev+1。
func bumpCredentialEpoch(ctx context.Context, tx *sql.Tx, uid string, prev int64, now time.Time) (int64, error) {
	queries := opdb.New(tx)
	before, found, err := getCredentialRow(ctx, queries, uid)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, errs.E(errs.CodeInternal, "auth: credential row missing before epoch update; refusing", "uid", uid)
	}
	epoch := prev + 1
	updatedAt := jsonx.FormatTime(now)
	n, err := queries.AuthUpdateCredentialEpoch(ctx, opdb.AuthUpdateCredentialEpochParams{
		CredentialEpoch: epoch, UpdatedAt: updatedAt, PrincipalUid: uid, ExpectedEpoch: prev,
	})
	if err != nil {
		return 0, fmt.Errorf("auth: bump credential epoch: %w", err)
	}
	if n == 0 {
		return 0, epochCASConflict(ctx, queries, uid, prev)
	}
	if n != 1 {
		return 0, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: bump credential epoch of %s affected %d rows, want 1", uid, n))
	}
	stored, found, err := getCredentialRow(ctx, queries, uid)
	if err != nil {
		return 0, err
	}
	if !found || stored.Epoch != epoch || stored.PasswordRef != before.PasswordRef ||
		stored.TOTPRef != before.TOTPRef || stored.TOTPPendingRef != before.TOTPPendingRef || stored.UpdatedAt != now.UTC() {
		return 0, errs.E(errs.CodeInternal, "auth: credential epoch read-back disagrees with accepted values; refusing", "uid", uid)
	}
	return epoch, nil
}

// boolInt 布尔 → CHECK(0,1) 列值。
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
