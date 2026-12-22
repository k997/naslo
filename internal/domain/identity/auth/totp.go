package auth

// TOTP 第二因子(architecture.md §12「认证包括口令、TOTP、满足可信
// secure origin 时的 Passkey…」;02-requirements-summary.md §19 登录
// 安全;naslo-hm4.2;naslo-avp 迁库)。
//
// 形状裁决:
//   - RFC 6238 兼容:HMAC-SHA-1、6 位、30s 步长(认证器 App 的
//     otpauth:// 默认族);验证窗 ±1 步(RFC 6238 §5.2 建议);RFC 4226
//     §5.3 动态截断。纯标准库,不自造密码学原语(HMAC-SHA-1 即 RFC
//     6238 本体)。
//   - 存储:双槽位挂 identity_credentials 行的 totp_ref/totp_pending_ref
//     (migrations/v034),材料本体是整记录 JSON(TOTP 槽 ACTIVE=登录面
//     强制,TOTPPending 槽 PENDING=绑定进行中,永不参与登录判定)经
//     identity.SealSecret 密封落 secret_blobs——确定性 ref
//     auth/totp/<uid> 与 auth/totpPending/<uid>,purpose auth.totp 与
//     auth.totpPending;打开后 validateTOTPRecord 同形校验(与文件店装载
//     纪律一致)。Begin 只写 pending 槽:轮换(已有 ACTIVE 再绑新设备)
//     期间旧因子继续可用,确认成功那一刻才换;弃置一次绑定不触碰在册
//     因子。pending 槽的密封先于行写(pending 永不参与登录判定,行写失败
//     只留一个无害的孤儿/被替换 blob);确认的 ACTIVE 重密封则与槽位翻
//     转、代次提升同一个 Mutate——ACTIVE ref 与既有记录共享,重密封单
//     独提交而行写失败会把未确认的新密钥顶进在册槽(naslo-pwtn 半态),
//     孤儿 blob 的无害性论证在那里不成立。密钥材料不进日志与错误。
//   - 代次/回滚语义与既有凭据面一致:确认绑定与解除绑定都是「凭据
//     变更」——凭据代次 +1(改密吊销旧会话同一语义,确认后既有会话
//     全灭,包括正在绑定的这个会话)并在提交后锁外触发吊销钩子。
//   - 防重放:RFC 6238 §5.2「同一 OTP 不得接受第二次成功验证」——
//     ACTIVE 记录携带最后消费的步号,验证要求匹配步严格大于它。水位
//     推进=同 ref 重密封(version+1);推进失败不吞掉已验证的登录(会话
//     滑动窗同一姿态:失败只能让未来的重放多被接受一次,不伪造任何
//     成功);写前在同一事务内复核密钥一致,并发换钥/解绑不污染新记录。
//   - 登录判定(JudgeTOTPLogin)四值公开答案:None(无第二因子)/
//     Required(有因子、请求没带码)/OK(验证通过)/Invalid(码不对或
//     重放)。Required 与 Invalid 的区分只对「口令已验证通过」的调用
//     方可见(判定严格排在 AuthenticatePassword 之后),不构成账号
//     存在性 oracle;码错误的公开应答与口令错误逐字同形由 api 面保证。
//     读失败没有 error 返回位,折叠为 Invalid——None 是「无因子即口令
//     完整凭据」的放行通道,证据通道失效绝不走它(fail-closed)。
//   - 判定成功后的会话签发仍走 D-20 权威查证;判定与签发之间并发的
//     绑定确认(代次提升)由 Resolve 的每请求代次门兜住——belt and
//     suspenders,竞态只会让会话立刻失效,绝不放过一个未验证因子。
//
// 诚实边界:设备丢失的恢复路径(恢复码/管理员重置)不在本切片——
// 因子在册后口令不再是完整登录凭据,丢设备即登录被锁,恢复面是后续
// 票;绑定的确认码验证失败是 typed UNAUTHORIZED(管理面语义,会话已
// 证明身份,与登录面的反枚举信封是两个语境)。

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strconv"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// 冻结的 TOTP 参数词汇:本二进制只写、只验这一组(与密码 PHC 的
// algorithm 冻结同纪律;超出词汇的存量记录拒绝,绝不静默接受)。
const (
	// TOTPAlgorithmSHA1 是 RFC 6238 默认族(认证器 App 的 otpauth 默认)。
	TOTPAlgorithmSHA1 = "SHA1"
	// TOTPDigits 是验证码位数。
	TOTPDigits = 6
	// TOTPPeriodSeconds 是步长(秒)。
	TOTPPeriodSeconds = 30
	// totpSecretBytes 是新铸密钥的 CSPRNG 字节数(RFC 4226 ≥128bit 建议
	// 之上:160bit)。装载基线:低于 totpMinSecretBytes 的存量密钥拒绝。
	totpSecretBytes = 20
	// totpMinSecretBytes 是存量密钥的装载下限(RFC 4226 §4 R6:≥128bit)。
	totpMinSecretBytes = 16
	// TOTPStepWindow 是验证窗(±步数;RFC 6238 §5.2 的 resync 建议)。
	TOTPStepWindow = 1
	// TOTPIssuer 是 otpauth:// URI 的 issuer 词汇(稳定单行,产品名)。
	TOTPIssuer = "Naslo"
)

// totpRecord 的冻结状态词汇与槽位规则:PENDING 只许出现在 pending 槽,
// ACTIVE 只许出现在在册槽(本二进制写入的每条记录都满足;开封逐条
// fail-closed,错位记录拒绝使用)。
const (
	totpStatePending = "PENDING"
	totpStateActive  = "ACTIVE"
)

// TOTPLoginFactor 是登录面第二因子的四值判定(域判定;api 面有自己的
// 镜像枚举,cmd 适配器逐值映射)。None 之外的三值只可能出现在口令已
// 验证通过的 uid 上。
type TOTPLoginFactor int

const (
	// TOTPFactorNone:该主体没有 ACTIVE 的第二因子,口令即完整凭据。
	TOTPFactorNone TOTPLoginFactor = iota
	// TOTPFactorOK:验证通过(含重放门)。
	TOTPFactorOK
	// TOTPFactorRequired:因子在册但请求未携带验证码。
	TOTPFactorRequired
	// TOTPFactorInvalid:验证码不对,是对已消费步号的重放,或因子状态
	// 不可读(读失败折叠,见方法注)。
	TOTPFactorInvalid
)

// totpRecord 是一条 TOTP 因子记录(密封落 secret_blobs 的整记录 JSON,
// 引用挂在 identity_credentials 的 totp/totpPending 槽)。密钥是
// base32(无填充)的 CSPRNG 材料——与口令 PHC 同级的凭据材料,永不进
// 日志与错误。
type totpRecord struct {
	Secret    string `json:"secret"`
	Algorithm string `json:"algorithm"`
	Digits    int    `json:"digits"`
	Period    int    `json:"period"`
	State     string `json:"state"`
	CreatedAt string `json:"createdAt"`
	// ActivatedAt 是 PENDING→ACTIVE 的确认时刻;ACTIVE 记录必须携带
	// (未盖章的 ACTIVE 不等价于已确认,校验拒绝——mint stamp 同纪律)。
	ActivatedAt string `json:"activatedAt,omitempty"`
	// LastUsedStep 是最后被消费的步号(防重放;0 = 尚未消费过)。缺省
	// 字段在旧记录上为零值,语义恰好正确。
	LastUsedStep int64 `json:"lastUsedStep,omitempty"`
}

// validateTOTPRecord 对开封后的记录做 fail-closed 校验:参数词汇外、
// 密钥不可解、短于 RFC 下限、状态错位(ACTIVE 无确认时刻 / 状态不落在
// 声明的槽位)——一律 CREDENTIAL_INVALID 拒绝(validateCredential 的材料
// 面同姿态:不能验证的凭据材料必须拒绝,绝不静默禁用)。active 槽与
// pending 槽的槽位语义由 state 参数钉住。origin 命名存储位置(拒绝消息
// 里的定位事实,不再有文件路径)。
func validateTOTPRecord(origin, principal string, r *totpRecord, activeSlot bool) error {
	if r == nil {
		return nil
	}
	if r.Algorithm != TOTPAlgorithmSHA1 {
		return errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: %s principal %q carries TOTP algorithm %q; only %q is supported",
				origin, principal, r.Algorithm, TOTPAlgorithmSHA1),
			"principal", principal)
	}
	if r.Digits != TOTPDigits || r.Period != TOTPPeriodSeconds {
		return errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: %s principal %q carries TOTP digits=%d period=%d; only %d/%d is supported",
				origin, principal, r.Digits, r.Period, TOTPDigits, TOTPPeriodSeconds),
			"principal", principal)
	}
	secret, err := decodeTOTPSecret(r.Secret)
	if err != nil {
		return errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: %s principal %q carries an unusable TOTP secret", origin, principal),
			"principal", principal)
	}
	if len(secret) < totpMinSecretBytes {
		return errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: %s principal %q carries a TOTP secret below the %d-byte RFC floor",
				origin, principal, totpMinSecretBytes),
			"principal", principal)
	}
	wantState := totpStatePending
	if activeSlot {
		wantState = totpStateActive
	}
	if r.State != wantState {
		return errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: %s principal %q carries TOTP state %q outside the frozen vocabulary of its slot",
				origin, principal, r.State),
			"principal", principal)
	}
	if activeSlot {
		// 与 mint stamp 同一接受纪律:canonical jsonx 布局优先,外来
		// 工具写的 RFC3339 也接受(parseStoreTime);不可解析即拒绝。
		if t, ok := parseStoreTime(r.ActivatedAt); !ok || t.IsZero() {
			return errs.E(CodeCredentialInvalid,
				fmt.Sprintf("auth: %s principal %q carries an ACTIVE TOTP record without a parsable activation stamp",
					origin, principal),
				"principal", principal)
		}
	}
	return nil
}

// MintTOTPSecret 铸一枚新密钥:totpSecretBytes 字节 CSPRNG → base32
// (无填充,认证器 App 的录入形状)。降级随机源是硬错误——凭据唯一性
// 是正确性要求(ids 包纪律)。
func MintTOTPSecret() (string, error) {
	raw := make([]byte, totpSecretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("auth: crypto/rand TOTP secret: %w", err)
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw), nil
}

// decodeTOTPSecret 解 base32 密钥材料;空串与坏形状都是错误。
func decodeTOTPSecret(s string) ([]byte, error) {
	if s == "" {
		return nil, errs.E(CodeCredentialInvalid, "auth: TOTP secret is empty")
	}
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
	if err != nil {
		return nil, errs.E(CodeCredentialInvalid, "auth: TOTP secret is not base32")
	}
	return raw, nil
}

// hotpCode 是 RFC 4226 §5.3 的动态截断:HMAC-SHA-1 → 低 4 位偏移 →
// 31 位提取 → mod 10^digits → 零填充定宽。RFC 6238 = HOTP(counter=步号)。
func hotpCode(secret []byte, counter int64, digits int) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(counter))
	mac := hmac.New(sha1.New, secret)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset])&0x7f)<<24 |
		uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 |
		uint32(sum[offset+3])
	format := "%0" + strconv.Itoa(digits) + "d"
	return fmt.Sprintf(format, value%uint32(pow10(digits)))
}

// pow10 是小位数的 10 的幂(digits 由冻结词汇钉在个位数,无需大数)。
func pow10(digits int) int {
	v := 1
	for i := 0; i < digits; i++ {
		v *= 10
	}
	return v
}

// VerifyTOTP 按当前时钟在 ±TOTPStepWindow 窗内逐候选步验证 code,返回
// 命中的步号与重放门判定。匹配用常量时间比较;候选顺序固定(now-1 →
// now → now+1)。code 必须逐字匹配位数且全为数字,否则不命中(一个不
// 匹配的码与一个错误的码是同一个公开答案:不命中)。
func VerifyTOTP(secretB32, code string, now time.Time, lastUsedStep int64) (matchedStep int64, ok bool) {
	secret, err := decodeTOTPSecret(secretB32)
	if err != nil || code == "" || len(code) != TOTPDigits {
		return 0, false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return 0, false
		}
	}
	step := now.UTC().Unix() / TOTPPeriodSeconds
	for candidate := step - TOTPStepWindow; candidate <= step+TOTPStepWindow; candidate++ {
		if candidate < 0 {
			continue
		}
		want := hotpCode(secret, candidate, TOTPDigits)
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			// 重放门:命中步必须严格大于最后消费步。
			return candidate, candidate > lastUsedStep
		}
	}
	return 0, false
}

// otpauthURI 铸认证器 App 的配对 URI:otpauth://totp/<Issuer>:<label>?
// secret=..&issuer=..&algorithm=..&digits=..&period=..。label 与 issuer
// 过 url 转义(loginName 是任意用户字符串,不得破坏 URI 形状)。
func otpauthURI(label, secretB32 string) string {
	return fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&algorithm=%s&digits=%d&period=%d",
		url.PathEscape(TOTPIssuer), url.PathEscape(label), secretB32,
		url.QueryEscape(TOTPIssuer), TOTPAlgorithmSHA1, TOTPDigits, TOTPPeriodSeconds)
}

// totpGate 是第二因子操作共同的前置门槛:主体存在(NOT_FOUND)、可用
// (PERMISSION_DENIED)、已有本地口令凭据行(SCHEMA_INVALID——登录链是
// 口令→TOTP,无口令的第二因子不是可登录能力;代次提升也没有宿主)。
// 返回主体行(otpauth 配对 URI 的 label 用 name)与凭据行。
func (s *Store) totpGate(ctx context.Context, uid string) (identity.Principal, credentialRow, error) {
	p, err := requireUsablePrincipal(ctx, s.db, uid)
	if err != nil {
		return identity.Principal{}, credentialRow{}, err
	}
	row, ok, err := readCredentialRow(ctx, s.db, uid)
	if err != nil {
		return identity.Principal{}, credentialRow{}, err
	}
	if !ok {
		return identity.Principal{}, credentialRow{}, errs.E(errs.CodeSchemaInvalid,
			"auth: a second factor requires a local password credential; set the password first",
			"uid", uid)
	}
	return p, row, nil
}

// BeginTOTPEnrollment 开始绑定:铸新密钥并以 PENDING 密封进 pending 槽
// (在册 ACTIVE 不动,轮换期间旧因子继续可用)。返回 base32 密钥与
// otpauth:// 配对 URI。密封先于行写;pending ref 是确定性的,重复开始
// 的新密封直接替换旧 pending 材料(行写失败时:首次绑定留一个真孤儿
// blob,重复绑定则行仍指同一 ref、材料已是最新一次密封)。pending 永不
// 参与登录判定,确认又要求对当前 blob 内容的有效码——失败方向闭死,
// 这两个半态都无害(与 ACTIVE 槽不同:那里按行引用开封即用,naslo-pwtn)。
func (s *Store) BeginTOTPEnrollment(ctx context.Context, uid string, now time.Time) (secret, uri string, err error) {
	// CSPRNG 在门槛检查之前完成(系统调用不进临界区)。
	secret, err = MintTOTPSecret()
	if err != nil {
		return "", "", err
	}
	p, _, err := s.totpGate(ctx, uid)
	if err != nil {
		return "", "", err
	}
	ref := totpPendingRef(uid)
	if err := sealTOTPRecord(ctx, s.db, s.mk, ref, purposeTOTPPending, &totpRecord{
		Secret:    secret,
		Algorithm: TOTPAlgorithmSHA1,
		Digits:    TOTPDigits,
		Period:    TOTPPeriodSeconds,
		State:     totpStatePending,
		CreatedAt: jsonx.FormatTime(now),
	}); err != nil {
		return "", "", err
	}
	if err := setPendingTOTPRef(ctx, s.db, uid, ref, now); err != nil {
		return "", "", err
	}
	return secret, otpauthURI(p.Name, secret), nil
}

// ConfirmTOTPEnrollment 确认绑定:用 pending 槽的密钥验证 code,同一个
// Mutate 里完成 ACTIVE 记录重密封 + 槽位晋升(pending 清空)+ 凭据代次
// +1(改密吊销旧会话同一语义:绑定是凭据变更,确认后既有会话全灭,提交
// 后锁外触发吊销钩子)。轮换场景 totpRef(uid) 与既有 ACTIVE 记录共享
// 确定性 ref,重密封是按 ref 的版本替换——必须与晋升行写同事务(naslo-
// pwtn:拆开时行写失败会让未确认的新密钥顶进在册槽而行保持旧 epoch)。
// 代次是 CAS 写(naslo-mh2j):row.Epoch(门槛与验证码所依据的世界)作
// 期望值传入,并发凭据变更先赢时 typed 版本冲突整支回滚。ACTIVE 记录带
// 激活时刻并把刚消费的步号带进 LastUsedStep(确认码自身不可重放)。
// 无 PENDING 是 typed SCHEMA_INVALID(状态错,不是凭据错);码不验证是
// typed UNAUTHORIZED(管理面语义:会话已证明身份,不需要反枚举信封)。
func (s *Store) ConfirmTOTPEnrollment(ctx context.Context, uid, code string, now time.Time) (int64, error) {
	p, row, err := s.totpGate(ctx, uid)
	if err != nil {
		return 0, err
	}
	if row.TOTPPendingRef == "" {
		return 0, errs.E(errs.CodeSchemaInvalid,
			"auth: no pending TOTP enrollment to confirm; begin enrollment first")
	}
	pending, err := openTOTPRecord(ctx, s.db, s.mk, row.TOTPPendingRef, purposeTOTPPending,
		"identity_credentials.totp_pending_ref", p.Name, false)
	if err != nil {
		return 0, err
	}
	step, ok := VerifyTOTP(pending.Secret, code, now, pending.LastUsedStep)
	if !ok {
		return 0, errs.E(errs.CodeUnauthorized, "totp: code did not verify")
	}
	// ACTIVE 重密封、槽位晋升与代次提升同一个 Mutate(promoteTOTP)。
	epoch, err := promoteTOTP(ctx, s.db, s.mk, uid, row.Epoch, totpRef(uid), now, &totpRecord{
		Secret:       pending.Secret,
		Algorithm:    pending.Algorithm,
		Digits:       pending.Digits,
		Period:       pending.Period,
		State:        totpStateActive,
		CreatedAt:    pending.CreatedAt,
		ActivatedAt:  jsonx.FormatTime(now),
		LastUsedStep: step,
	})
	if err != nil {
		return 0, err
	}
	s.fireCredentialSessionRevoke(uid)
	return epoch, nil
}

// DisableTOTP 解除绑定:用在册 ACTIVE 密钥验证 code(携带重放门),
// 一个 Mutate 里清空两个槽位 + 凭据代次 +1,提交后锁外触发吊销钩子。
// 语义与 ConfirmTOTPEnrollment 逐条同构;代次是 CAS 写(naslo-mh2j:
// row.Epoch 作期望值,0 行 typed 版本冲突);无 ACTIVE 记录是 typed
// SCHEMA_INVALID。
func (s *Store) DisableTOTP(ctx context.Context, uid, code string, now time.Time) (int64, error) {
	p, row, err := s.totpGate(ctx, uid)
	if err != nil {
		return 0, err
	}
	if row.TOTPRef == "" {
		return 0, errs.E(errs.CodeSchemaInvalid,
			"auth: no active TOTP factor to disable")
	}
	active, err := openTOTPRecord(ctx, s.db, s.mk, row.TOTPRef, purposeTOTP,
		"identity_credentials.totp_ref", p.Name, true)
	if err != nil {
		return 0, err
	}
	// 验证含重放门;命中的步号随记录一并移除,无需保留。
	if _, ok := VerifyTOTP(active.Secret, code, now, active.LastUsedStep); !ok {
		return 0, errs.E(errs.CodeUnauthorized, "totp: code did not verify")
	}
	epoch, err := clearTOTP(ctx, s.db, uid, row.Epoch, now)
	if err != nil {
		return 0, err
	}
	s.fireCredentialSessionRevoke(uid)
	return epoch, nil
}

// JudgeTOTPLogin 是登录面的第二因子判定,严格排在口令验证成功之后
// (api 顺序裁决 (4.5)):四值公开答案见 TOTPLoginFactor。
//
//   - 未知 uid 与无 ACTIVE 因子都答 None:未知 uid 的登录会在会话签发
//     的 D-20 权威查证处被拒(None 不是放行通道);判定本身不做生命
//     周期裁决,保持与口令面等价的单一公开答案形状。
//   - 读失败(凭据行/密封记录不可读)折叠为 Invalid:None =「口令即完
//     整凭据」的放行通道,证据通道失效绝不走它(fail-closed;四值答案
//     没有 error 位,Invalid 是拒绝值)。
//   - 只读在册槽;PENDING 永不参与登录判定(绑定未确认前旧凭据形状
//     继续有效)。
//   - 验证通过施加重放门:命中的步号必须严格大于 LastUsedStep(判定
//     在 VerifyTOTP 内);步号推进=同 ref 重密封(见 advanceTOTPWatermark),
//     失败只记日志——重放门是纵深防御,持久化失败不吞掉已验证的登录,
//     与 session 滑动窗同一姿态。
func (s *Store) JudgeTOTPLogin(ctx context.Context, uid, code string, now time.Time) TOTPLoginFactor {
	row, ok, err := readCredentialRow(ctx, s.db, uid)
	if err != nil {
		return TOTPFactorInvalid
	}
	if !ok || row.TOTPRef == "" {
		return TOTPFactorNone
	}
	if code == "" {
		return TOTPFactorRequired
	}
	active, err := openTOTPRecord(ctx, s.db, s.mk, row.TOTPRef, purposeTOTP,
		"identity_credentials.totp_ref", uid, true)
	if err != nil {
		return TOTPFactorInvalid
	}
	step, ok := VerifyTOTP(active.Secret, code, now, active.LastUsedStep)
	if !ok {
		return TOTPFactorInvalid
	}
	// 并发重放门(naslo-si38s):同码并发消费时,判定面读的是先行提交前
	// 的快照水位——推进事务在写事务内复核 rec.LastUsedStep >= step,已
	// 被先行者消费的步折为 superseded,判定面据此拒绝第二次验证
	// (RFC 6238 §5.2:同一 OTP 不得接受第二次成功验证,含并发形态)。
	// 回写时刻是动词注入的时钟(包纪律:每个动词携带 now——naslo-ju8xx②)。
	if !s.advanceTOTPWatermark(ctx, uid, row.TOTPRef, active.Secret, step, now) {
		return TOTPFactorInvalid
	}
	return TOTPFactorOK
}

// advanceTOTPWatermark re-seals the ACTIVE record under its deterministic
// ref with the consumed step (version+1). 复核在同一写事务内:先开封
// 当前行,密钥与判定所用不一致(并发换钥/解绑已赢)就放弃推进——绝不
// 把旧记录写回去污染新因子。GCM 密封在写事务内完成是有意的(secret_store
// 同款裁决:版本号必须与 AD 绑定在同一事务内一致,且是微秒级操作)。
// 任何失败只记日志:重放门是纵深防御,持久化失败不吞掉已验证的登录。
// blob 行 updated_at 取动词注入的 now,不直呼 time.Now(naslo-ju8xx②)。
func (s *Store) advanceTOTPWatermark(ctx context.Context, uid, ref, verifiedSecret string, step int64, now time.Time) bool {
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		row, err := queries.GetSecret(ctx, ref)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("auth: sealed TOTP record vanished under %s", ref)
		}
		if err != nil {
			return fmt.Errorf("auth: read sealed TOTP record: %w", err)
		}
		if row.KeyGeneration != s.mk.Generation() || row.Purpose != purposeTOTP {
			return fmt.Errorf("auth: sealed TOTP record %s is not openable in this process", ref)
		}
		plain, err := s.mk.Open(row.Envelope, ref, row.Version, row.Purpose)
		if err != nil {
			return err
		}
		dec := json.NewDecoder(bytes.NewReader(plain))
		dec.DisallowUnknownFields()
		var rec totpRecord
		if err := dec.Decode(&rec); err != nil {
			return fmt.Errorf("auth: decode sealed TOTP record: %w", err)
		}
		if rec.Secret != verifiedSecret {
			// 并发换钥/解绑已换掉这条记录:放弃推进,不污染新记录。
			return errWatermarkSuperseded
		}
		if rec.LastUsedStep >= step {
			// 并发同码:先行者已在本事务读到的新鲜水位上消费了该步
			//(BEGIN IMMEDIATE 写事务串行化后的第二读);本次验证是
			// 第二次成功验证同一 OTP,按已消费拒——水位保持先行者的值。
			return errWatermarkSuperseded
		}
		rec.LastUsedStep = step
		buf := &bytes.Buffer{}
		if err := json.NewEncoder(buf).Encode(&rec); err != nil {
			return fmt.Errorf("auth: encode TOTP record: %w", err)
		}
		next := row.Version + 1
		env2, err := s.mk.Seal(buf.Bytes(), ref, next, purposeTOTP)
		if err != nil {
			return err
		}
		updatedAt := jsonx.FormatTime(now.UTC())
		n, err := queries.ReplaceSecretEnvelopeIfVersion(ctx, opdb.ReplaceSecretEnvelopeIfVersionParams{
			Version: next, KeyGeneration: s.mk.Generation(), Envelope: env2,
			UpdatedAt: updatedAt, SecretUid: ref, ExpectedVersion: row.Version,
		})
		if err != nil {
			return fmt.Errorf("auth: re-seal TOTP record: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: re-seal TOTP record affected %d rows, want 1", n))
		}
		stored, err := queries.GetSecret(ctx, ref)
		if err != nil {
			return err
		}
		if stored.SecretUid != ref || stored.Purpose != purposeTOTP || stored.Version != next ||
			stored.KeyGeneration != s.mk.Generation() || string(stored.Envelope) != string(env2) ||
			stored.UpdatedAt != updatedAt {
			return errs.E(errs.CodeInternal, "auth: re-sealed TOTP secret read-back disagrees with accepted values; refusing",
				"uid", uid)
		}
		return nil
	})
	// 持久化失败不吞掉已验证的登录(重放门是纵深防御):只有确定性
	// superseded(换钥已赢/步已消费)拒绝;机制失败仍放行判定。
	if err == nil {
		return true
	}
	if errors.Is(err, errWatermarkSuperseded) {
		return false
	}
	log.Printf("auth: TOTP replay watermark not persisted for %s: %v", uid, err)
	return true
}

// errWatermarkSuperseded 是水位推进的「并发换钥已赢」哨兵:放弃推进是
// 正确行为,不进日志告警。
var errWatermarkSuperseded = errors.New("auth: TOTP record superseded; watermark skipped")

// HasActiveTOTP 报告主体是否在册 ACTIVE 第二因子(装配/管理面的只读
// 查询;未知主体答 false——与判定面的 None 同语义)。读失败答 false:
// bool 返回位没有第三态,该查询不承载安全判定(登录判定走
// JudgeTOTPLogin,fail-closed 在那边)。
func (s *Store) HasActiveTOTP(ctx context.Context, uid string) bool {
	row, ok, err := readCredentialRow(ctx, s.db, uid)
	return err == nil && ok && row.TOTPRef != ""
}
