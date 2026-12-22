package api

// sharing_ftpsftp.go — FTP/SFTP(SFTPGo)Provider 的观察与运行时账号供给
// 面(naslo-gdd;architecture.md §5.2 + §4.1「共享用户/目录映射」):
//
//	GET    /api/v1/sharing/ftpsftp/{instanceUid}/observation
//	    实例三级证据观察(L1 逐 binding 协议门面 / L2 双管理文件结构 /
//	    L3 双文件字节身份;逐轴独立保留,availability 是一次性折叠)。
//	    文件字节身份与渲染输入不可构造时按「证据没赚到」如实 Unknown,
//	    不冒充健康(不可观察≠健康)。
//	GET    /api/v1/sharing/ftpsftp/{instanceUid}/users
//	    账号面读回:users 是已落盘 dump 的规范投影(permface ViewAccess
//	    四态;投协议面在册记录,不是渲染输入);pending 是产品授权行在、
//	    凭据未供给的账号(门是关闭的——供给凭据才打开,smb valid users
//	    关门先例的 ftpsftp 同形)。首次落盘前 users 如实 []。
//	PUT    /api/v1/sharing/ftpsftp/{instanceUid}/users/{username}
//	    运行时账号供给(权限编辑的产品动词):供给/轮换凭据材料(口令或
//	    SSH 公钥,至少一项;口令只过请求体,服务端 argon2id 后即刻只以
//	    哈希形态落库/落盘/进 digest)。成功即驱动一次 Apply(重写配置与
//	    用户 dump,ExpectedDigest 基线),应答携带读回投影与 Apply 回执。
//	DELETE /api/v1/sharing/ftpsftp/{instanceUid}/users/{username}
//	    撤回账号供给(记录退出下一次渲染的 dump,门关闭)。成功同样驱动
//	    Apply 并应答读回投影与回执。
//
// 诚实边界(逐字,不伪装):SFTPGo 无配置热加载(2.7.6 实测钉死)——
// Apply 回执恒携带 restartPending=true:「两个 NAS 管理文件的字节身份已
// 是目标代际(读回复核);运行中实例在宿主监督进程重启前继续服务旧代
// 际」。本面没有进程动词,重启归宿主服务管理域(§5.2)。
//
// 权限：协议账号列表、供给与撤回只允许 NAS Admin，逐请求检查当前角色。
// 整份配置与共享用户 dump 的影响面、身份和条件写安全检查保留在 Provider/装配。
// 观察面是登录会话可读的证据轴。会话认证 → 角色授权 → 形状校验。
//
// 依赖方向(archtest 规则 b):api 不 import providers;视图是本文件的
// 投影类型(wire 标签与观察/回执形状逐字一致),装配适配层逐字段搬运;
// 四态/三态词汇的字面判定单点在 providers/ftpsftp,本面零复制。会话门/
// 严格解码/预算/错误信封与 sharing.go 同姿势。

import (
	"context"
	"net/http"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// MaxSharingFTPSFTPUserBodyBytes 是账号供给请求体预算(小定形:口令输入
// 由口令策略另裁,公钥行集是小定形数组;bundle 源档 16 KiB 同款)。
const MaxSharingFTPSFTPUserBodyBytes = 16 << 10

// SharingFTPSFTPUserView 是账号面读回的一条投影(permface 规范投影的
// wire 形状)。Display 是四态 RW/RO/DENY/NONE;Mappable=false 时 Display
// 为空串——宿主调优过的权限集按「自定义」呈现,不冒充产品词(§6.1)。
type SharingFTPSFTPUserView struct {
	Username string `json:"username"`
	Status   string `json:"status"`  // enabled / disabled(与 dump 源字节同源)
	Display  string `json:"display"` // RW/RO/DENY/NONE;mappable=false 时为空
	Mappable bool   `json:"mappable"`
}

// SharingFTPSFTPApplyView 是一次 Apply 的回执投影(文件面三态词:applied /
// unknown)。restartPending 恒 true(无热加载,实测钉死):运行中实例在宿
// 主监督进程重启前继续服务旧代际——本面逐字携带,不把它折进 state。
type SharingFTPSFTPApplyView struct {
	State          string `json:"state"`
	ConfigDigest   string `json:"configDigest"`
	UsersDigest    string `json:"usersDigest"`
	RestartPending bool   `json:"restartPending"`
	Detail         string `json:"detail,omitempty"`
}

// SharingFTPSFTPUserEditView 是账号供给/撤回后的应答:user 是写后必观察
// 的读回投影(重读落盘 dump 投影,不是回显);apply 是驱动这次落盘的回执。
type SharingFTPSFTPUserEditView struct {
	User  SharingFTPSFTPUserView  `json:"user"`
	Apply SharingFTPSFTPApplyView `json:"apply"`
}

// SharingFTPSFTPUserSet 是账号供给请求体:Password 与 PublicKeys 至少一项
// (两者皆空 = 记录永远无法认证,typed 422)。Password 只过请求体,服务端
// 哈希后即刻只以哈希形态存续;PublicKeys 是 SSH 公钥行集(每行一条)。
//
// Reauth 是 split 部署的步升证据位(naslo-ipkw7.1):Core→Manager 代理剥
// 净一切 X-Naslo-* 头,票只能经请求体单向携带;本地形态用
// X-Naslo-Reauth 头,本位必须缺席(静默忽略的证据位会让客户端误以为守卫
// 已被满足——与 identity import 的同名裁决一致)。
type SharingFTPSFTPUserSet struct {
	Password   *string                    `json:"password"`
	PublicKeys []string                   `json:"publicKeys"`
	Reauth     *CoordinatedReauthEvidence `json:"reauth,omitempty"`
}

// FTPSFTPUserSetIntent is the step-up intent projection for a credential
// supply: the canonical JSON of exactly the fields the verb executes, with
// FIXED keys (absent password = "", absent keys = []) so the browser can
// reproduce it byte-for-byte without knowing Go's encoding rules. The ticket
// is minted for this projection; the reserve leg recomputes it from the verb's
// own decoded fields, so a client-claimed intent is never trusted.
func FTPSFTPUserSetIntent(username string, in SharingFTPSFTPUserSet) ([]byte, error) {
	password := ""
	if in.Password != nil {
		password = *in.Password
	}
	keys := in.PublicKeys
	if keys == nil {
		keys = []string{}
	}
	return jsonx.CanonicalJSON(map[string]any{
		"instanceOperation": "credential_supply",
		"username":          username,
		"password":          password,
		"publicKeys":        keys,
	})
}

// FTPSFTPUserClearIntent is the withdrawal's intent projection: the verb has
// no inputs beyond the target path, so the projection is the fixed object the
// browser signs.
func FTPSFTPUserClearIntent() []byte { return []byte(`{"instanceOperation":"credential_withdraw"}`) }

// SharingFTPSFTPUsersView 是账号面列表:users 来自落盘 dump 的读回投影;
// pending 是已授权(RW/RO)但未供给凭据的账号——它们不在 dump 里,门是
// 关闭的(供给凭据是打开它的动作)。
type SharingFTPSFTPUsersView struct {
	InstanceUID string                   `json:"instanceUid"`
	Users       []SharingFTPSFTPUserView `json:"users"`
	Pending     []string                 `json:"pending"`
}

// SharingFTPSFTPBindingProbeView 是一个 binding 的 L1 门面证据(词形与
// Provider 观察形状逐字一致)。
type SharingFTPSFTPBindingProbeView struct {
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	Outcome  string `json:"outcome"` // Served / NotServed / Unknown
	Detail   string `json:"detail,omitempty"`
}

// SharingFTPSFTPL2View 是一个管理文件的结构证据轴。
type SharingFTPSFTPL2View struct {
	Outcome string `json:"outcome"` // Valid / Invalid / Unknown
	Detail  string `json:"detail,omitempty"`
}

// SharingFTPSFTPL3View 是一个管理文件的字节身份证据轴(L3;Diagnosis 是
// 呈现素材,不改写 Outcome)。
type SharingFTPSFTPL3View struct {
	Outcome        string `json:"outcome"` // Match / Drift / Unknown
	Diagnosis      string `json:"diagnosis,omitempty"`
	ExpectedDigest string `json:"expectedDigest,omitempty"`
	ObservedDigest string `json:"observedDigest,omitempty"`
}

// SharingFTPSFTPObservationView 是实例三级证据观察(逐轴独立保留,
// availability 是一次性折叠——Unknown 优先,其次确证负,全正才
// available;折叠永不改写轴)。
type SharingFTPSFTPObservationView struct {
	InstanceUID    string                           `json:"instanceUid"`
	Availability   string                           `json:"availability"`
	Bindings       []SharingFTPSFTPBindingProbeView `json:"bindings"`
	Config         SharingFTPSFTPL2View             `json:"config"`
	Users          SharingFTPSFTPL2View             `json:"users"`
	RenderedConfig SharingFTPSFTPL3View             `json:"renderedConfig"`
	RenderedUsers  SharingFTPSFTPL3View             `json:"renderedUsers"`
}

// SharingFTPSFTPSurface 是 FTP/SFTP 观察与账号供给面的消费者侧小接口
// (装配在 cmd/nasd 的 SFTPGo Provider 生产装配之上实现;typed 拒绝逐字
// 透传)。实例存在性单点在登记面(unknown UID → typed NOT_FOUND),本面
// 不吞、不发明枚举。
type SharingFTPSFTPSurface interface {
	Observation(ctx context.Context, instanceUID string) (SharingFTPSFTPObservationView, error)
	Users(ctx context.Context, instanceUID string) (SharingFTPSFTPUsersView, error)
	SetUser(ctx context.Context, instanceUID, username string, in SharingFTPSFTPUserSet) (SharingFTPSFTPUserEditView, error)
	ClearUser(ctx context.Context, instanceUID, username string) (SharingFTPSFTPUserEditView, error)
}

// SharingFTPSFTPAuthorizer 是 FTP/SFTP 协议账号面(users 读回 + 供给/撤
// 回)的管理角色门(naslo-89e3,§6.1「共享协议管理只归 NAS Admin」)。
// 装配接 RBAC 事实,返回 typed 拒绝逐字透传。FTPSFTP 注入时的 nil 构造
// 参数是装配错误——没有角色门的协议账号面不允许存在(fail-open 禁止,
// 其他管理写入同裁决)。
type SharingFTPSFTPAuthorizer func(principal SessionPrincipal) error

// handleFTPSFTPObservation 实例三级证据观察(只读,无副作用)。
func (s *SharingService) handleFTPSFTPObservation(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.ftsftp.Observation(r.Context(), r.PathValue("instanceUid"))
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	if view.Bindings == nil {
		view.Bindings = []SharingFTPSFTPBindingProbeView{}
	}
	writeJSON(w, http.StatusOK, view)
}

// handleFTPSFTPUsersList 账号面读回(users 读落盘 dump,pending 读控制库
// 授权行;两个事实源在应答里分开列,互不冒充)。协议账号名是账号管理面
// 的事实,admin 门(naslo-89e3)。
func (s *SharingService) handleFTPSFTPUsersList(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.ftsftp.Users(r.Context(), r.PathValue("instanceUid"))
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	if view.Users == nil {
		view.Users = []SharingFTPSFTPUserView{}
	}
	if view.Pending == nil {
		view.Pending = []string{}
	}
	writeJSON(w, http.StatusOK, view)
}

// handleFTPSFTPUserSet 运行时账号供给(权限编辑的产品动词)。协议账号面
// 管理角色门(naslo-89e3)先于形状门;写面再经 5 分钟单次步升
// (naslo-ipkw7.1,§4.1「凭据变更」清单):角色门裁「谁」,步升证明「此刻
// 本人授权了这次具体供给」。成功应答读回投影 + Apply 回执(restartPending
// 逐字)。
func (s *SharingService) handleFTPSFTPUserSet(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	var in SharingFTPSFTPUserSet
	if !decodeJSON(w, r, "sharing", &in, MaxSharingFTPSFTPUserBodyBytes) {
		return
	}
	instanceUID := r.PathValue("instanceUid")
	username := r.PathValue("username")
	if !supplyFTPSFTPIntentWithin(in) {
		writeError(w, "sharing", errs.E(errs.CodeSchemaInvalid,
			"sharing: a credential supply requires a password or at least one SSH public key", "field", "password"))
		return
	}
	// split 形态:票随请求体到达,attach 进请求上下文后由 protector 消费。
	if in.Reauth != nil {
		r = WithBodyReauthTicket(r, in.Reauth.Ticket)
	}
	projection, err := FTPSFTPUserSetIntent(username, in)
	if err != nil {
		writeError(w, "sharing", errs.E(errs.CodeSchemaInvalid, "sharing: supply intent could not be canonicalized"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.ftpsftpReauth, actor,
		ReauthOpFTPSFTPCredentialSupply, ftpsftpReauthTarget(instanceUID, username), projection)
	if !ok {
		return
	}
	in.Reauth = nil // 证据位不进入 surface(它是守卫的输入,不是账号事实)
	view, err := s.ftsftp.SetUser(r.Context(), instanceUID, username, in)
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "sharing", s.ftpsftpReauth, reservation, err)
		return
	}
	// Apply 回执的词表是文件面三态(applied / unknown),与 SMB 供给的
	// SUCCEEDED/FAILED/UNCERTAIN 不同源——显式映射,不做字面巧合。
	if !settleFTPSFTPApply(r.Context(), w, s.ftpsftpReauth, reservation, view.Apply.State) {
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// settleFTPSFTPApply 把文件面 Apply 的结局翻成票的归宿:
//   - applied:两个受管文件已落盘并读回复核 → 消费票。
//   - unknown:结局不可观察(读回失败/半代际) → 挂起等观察。运行中实例
//     是否已服务新代际本来就由宿主重启后的观察结算,票跟它走。
//   - 其他任何词(含空串):词表外不猜,按不确定处置(fail-closed)。
func settleFTPSFTPApply(ctx context.Context, w http.ResponseWriter, protector ReauthProtector, reservation ReauthReservation, state string) bool {
	if state == "applied" {
		return settleSensitiveSuccess(ctx, w, protector, reservation)
	}
	return markSensitiveUncertain(ctx, w, protector, reservation)
}

// handleFTPSFTPUserClear 撤回账号供给(无请求体;撤回不存在供给的账号是
// 幂等事实,落盘结局由 Apply 回执如实携带)。议题与供给同族;撤回让一个
// 账号失去协议面登录能力,与供给同一敏感级,不做豁免。split 形态的票
// 经请求体携带(带体 DELETE 与 identity import 的同款形状)。
func (s *SharingService) handleFTPSFTPUserClear(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	instanceUID := r.PathValue("instanceUid")
	username := r.PathValue("username")
	var in struct {
		Reauth *CoordinatedReauthEvidence `json:"reauth,omitempty"`
	}
	if r.ContentLength > 0 {
		if !decodeJSON(w, r, "sharing", &in, MaxSharingFTPSFTPUserBodyBytes) {
			return
		}
		if in.Reauth != nil {
			r = WithBodyReauthTicket(r, in.Reauth.Ticket)
		}
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.ftpsftpReauth, actor,
		ReauthOpFTPSFTPCredentialWithdraw, ftpsftpReauthTarget(instanceUID, username), FTPSFTPUserClearIntent())
	if !ok {
		return
	}
	view, err := s.ftsftp.ClearUser(r.Context(), instanceUID, username)
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "sharing", s.ftpsftpReauth, reservation, err)
		return
	}
	if !settleFTPSFTPApply(r.Context(), w, s.ftpsftpReauth, reservation, view.Apply.State) {
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// ftpsftpReauthTarget 是票的目标键:一个实例上的一个协议账号。实例 UID
// 与账号名都是运营方可见事实,不含秘密;分隔符用 "/" 与路径语义同形(不
// 参与路由解析,只是稳定字符串)。
func ftpsftpReauthTarget(instanceUID, username string) string {
	return instanceUID + "/" + username
}

// supplyFTPSFTPIntentWithin 是供给请求体的语义边:Password 与 PublicKeys
// 至少一项(两者皆空 = 记录永远无法认证;provider 侧同词拒绝,此处提前
// 答形状错误,免得为一个必然失败的写面取票)。
func supplyFTPSFTPIntentWithin(in SharingFTPSFTPUserSet) bool {
	if in.Password != nil && *in.Password != "" {
		return true
	}
	for _, key := range in.PublicKeys {
		if strings.TrimSpace(key) != "" {
			return true
		}
	}
	return false
}
