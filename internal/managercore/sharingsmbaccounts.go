package managercore

// sharingsmbaccounts.go — Manager 侧 SMB 账号服务面(naslo-7i4z):Core
// 侧 PROTOCOL 供给腿的执行端。§6.1 的供给编排被两进程拆分后,passdb 的
// 宿主动作(establish/enable/disable/withdraw,经既有 helper 动作族通道
// ——与 nasd 同一 smb.Sync 管线,秘密卫生与代次门原样)与协议面收敛
// (reconcile)归 Manager;身份事实(PROTOCOL 主体、Unix 绑定、供给事
// 实)与编排权归 Core——本面只信 Core 出射的单账号动作,不做身份裁决
// (§1.1:身份事实归 Core 库,Manager 零身份读)。
//
// 凭据出射安全设计(裁决全文,与提交信息同文):
//   - 最小暴露:出射动词只携带单账号(一个主体的 Unix 绑定 + 本次管理
//     动作的密码);没有列表出射、没有批量动词、没有查询型出射(GET 只
//     有无秘密的 gates 读面)。密码只在两个进程的内存与 loopback HTTP
//     体中瞬时存在(通道信任域与既有服务令牌相同:loopback + 服务令牌
//     门;managerproxy 同款);落到 passdb 后即弃。
//   - 不落日志/错误:本面的任何日志与错误文本不携带请求体字段;密码的
//     字节在 establish 返回前由适配器显式清零;provider 的账本
//     (smb_account_gates)只存状态与代次(sync.go 的账本秘密卫生纪律,
//     既有钉测保持)。
//   - Manager 侧不缓存落盘:密码不进任何 Manager 持久结构;respawn/重启
//     后凭据的唯一宿主事实是 passdb 本身,门账本只回答「上次效果记账到
//     哪一代」。
//   - 审计:管理动作的审计行在 Core 侧 api 层发射(credential.set/reset/
//     remove 三态,材料永不入审计)——Manager 侧不重复记账同一事件。
//
// 三态纪律:宿主动作回执 = smb.AccountReceipt 的三态(SUCCEEDED/FAILED/
// UNCERTAIN)逐字段透传;UNCERTAIN 的收口靠 Manager 侧代次账本 + Sync 的
// 恢复观察(下一次显式动作先观察解决上一窗,永不盲重试——NX-0048 门)。
// disable 的连接终止腿按 share 范围执行(§6.1「SMB 连接终止按 share 范
// 围执行,可能断开同一 share 上其他主体的连接」):Manager 台账上全部
// SMB binding(含 Disabled——段仍在配置里,存量树连接同属终止面)逐一
// close-share,未了结范围如实聚合,不谎称收口。
//
// 授权:每个动词过 admin 角色门(actor 头是服务令牌门核验后的事实;Core
// 侧在出射前已过它自己的会话/admin/reauth 门——两层门各管各自进程的边界)。
//
// ── establish 目标资格门(naslo-u9m6c,裁决全文)────────────────────
//
// establish/reset 的出射目标必须先过两道资格腿,provider 链才可被触碰
// (浏览器可经 /api/v1/manager 代理以 admin 会话直达本面,出射请求自带
// 的 unixName/uid/gid 是调用方转述,不可信——Manager 每个 API 独立鉴权
// 并校验操作目标,§1.1):
//
//  1. 本地先拒(不问 Core):uid 0、保留宿主系统账户名(helper
//     IsReservedSMBAccountName 的单一词表:Debian base-passwd 基础系统
//     账户 + sshd,大小写不敏感)、形状违规(主体 UID 缺席、名字越出钉死
//     字母表、uid/gid 越出正 32 位)一律 typed 拒绝——任何宿主触碰与
//     台账查询都不发生。
//  2. 台账核验(独立核验,不信任调用方转述):凭主体 UID 经 identity
//     协调通道的窄查询读腿(coreIdentityPrincipalBindingPath;对端
//     contentcore/serviceidentity.go)取台账 Unix 绑定,与请求的
//     unixName/uid/gid 逐字比对——无台账行(NOT_FOUND)、绑定不符、
//     查询通道失效(SERVER_BUSY/INTERNAL)一律 typed 拒绝(fail-closed,
//     纪律 5)。资格 = 台账内受管协议主体:已导入宿主主体天然被同一判据
//     覆盖(凡有绑定行的台账主体即合格,本面不按主体类别特判);宿主既
//     有账号必须先经显式导入流程成为台账行才可能铸凭据。Manager 不复制
//     身份台账(§1.1:身份事实归 Core 库)。
//
// helper 的 passdb 动作族保留 uid 0(正 32 位区间门)与保留名
// (SMB_ACCOUNT_NAME_RESERVED)拒绝作纵深:任何一层被绕过,下一层仍拒。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/user"
	"strconv"
	"strings"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
	"naslo/internal/providers/smb"
	"naslo/internal/sqlite"
)

// smbAccountMaxPasswordBytes 与 nasd api 面的口令形状边同值(≤1024 字节
// 无控制字符;形状门先于任何宿主触碰)。
const smbAccountMaxPasswordBytes = 1024

// assembleSMBAccountsFace 构造 SMB 账号服务面。db/w 必填(代次账本与生
// 产面;w.core 是 establish 目标资格的台账核验通道,naslo-u9m6c);nil 是
// 装配 bug,构造期拒绝。
func assembleSMBAccountsFace(db smbAccountsDB, w *sharingWiring, resolver *actorSessionResolver) (*smbAccountsService, error) {
	if db == nil || w == nil || w.smb == nil || w.core == nil || resolver == nil {
		return nil, errs.E(errs.CodeInternal, "nas-manager: smb accounts face requires the control database, the assembled smb face and the core identity channel")
	}
	return &smbAccountsService{db: db, wiring: w}, nil
}

// smbAccountsDB 是账本读面的窄接口(*sqlite.DB 满足;测试可注入)。
type smbAccountsDB interface {
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// smbAccountsService 服务 Core 出射的 SMB 账号动作(Manager 执行端)。
type smbAccountsService struct {
	db     smbAccountsDB
	wiring *sharingWiring
}

// Handler 装配路由(method+path 精确分派;表外形状落 Go mux 的 405/404)。
func (s *smbAccountsService) Handler() http.Handler {
	mux := http.NewServeMux()
	admin := func(next func(w http.ResponseWriter, r *http.Request, actor managerActor)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			actor, err := actorFromContext(r.Context())
			if err != nil {
				writeTypedError(w, "smb accounts", errs.E(errs.CodeUnauthorized, err.Error()))
				return
			}
			if actor.Role != identity.RoleAdmin {
				writeTypedError(w, "smb accounts", errs.E(errs.CodePermissionDenied,
					"smb accounts: this action requires the admin role", "principal", actor.UID))
				return
			}
			next(w, r, actor)
		}
	}
	mux.Handle("POST /api/v1/sharing/smb/accounts/establish", admin(s.handleEstablish))
	mux.Handle("POST /api/v1/sharing/smb/accounts/state", admin(s.handleState))
	mux.Handle("POST /api/v1/sharing/smb/accounts/withdrawal", admin(s.handleWithdrawal))
	mux.Handle("GET /api/v1/sharing/smb/accounts/gates", admin(s.handleGates))
	mux.Handle("POST /api/v1/sharing/smb/reconcile", admin(s.handleReconcile))
	mux.Handle("POST /api/v1/sharing/smb/protocol-id-proof", admin(s.handleProtocolIDProof))
	return mux
}

// smbAccountTarget 是出射动作的单账号寻址体。字段值是调用方转述:establish
// 在触碰任何宿主腿之前先本地先拒(uid 0/保留名/形状违规),再经 identity
// 协调通道对台账独立核验(naslo-u9m6c;文件头「establish 目标资格门」全
// 文)——state/withdrawal 不铸凭据,维持原有形状与宿主冲突裁决。
type smbAccountTarget struct {
	PrincipalUID string `json:"principalUid"`
	UnixName     string `json:"unixName"`
	UnixUID      int64  `json:"unixUid"`
	UnixGID      int64  `json:"unixGid"`
}

func (t smbAccountTarget) spec(configPath string) smb.AccountSpec {
	return smb.AccountSpec{UID: t.UnixUID, GID: t.UnixGID, Username: t.UnixName, ConfigPath: configPath}
}

// decodeBody 严格解码并限制请求体(密码只经此路径进出;任何日志/错误都
// 不携带体字节)。raw 携带整个出射体的明文(含口令 token):解码收尾即
// 清零(naslo-b00r9)——口令的落点(smbSecretBytes)持有自己解析出的
// 字节,由各消费点用后自清,raw 不再是驻留副本。
func decodeBody(w http.ResponseWriter, r *http.Request, out any) bool {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeTypedError(w, "smb accounts", errs.E(errs.CodeInternal, "smb accounts: the request body could not be read"))
		return false
	}
	defer clear(raw)
	if err := jsonx.DecodeStrict(raw, out); err != nil {
		writeTypedError(w, "smb accounts", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb accounts: the request body is not the pinned shape: %v", err)))
		return false
	}
	return true
}

// writeJSON 渲染成功应答(CanonicalJSON 纪律与 managercore 其他面同款)。
func (s *smbAccountsService) writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := jsonx.CanonicalJSON(v)
	if err != nil {
		writeTypedError(w, "smb accounts", errs.E(errs.CodeInternal, "smb accounts: response encoding failed"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// handleEstablish 服务凭据建立/重置出射:形状门 → 目标资格门(本地先拒
// + 台账核验,naslo-u9m6c)→ provider 全链(NSS/group/user 腿 + smbpasswd
// stdin + 代次账本 + 观察结算)。口令的落点是 smbSecretBytes(自定义
// UnmarshalJSON 直接从 JSON string token 解码成字节,无 string 中间体,
// naslo-b00r9);本调用返回前立即清零;回执不携带任何材料;资格拒绝词
// 不携带请求体字段(出射安全设计:不落日志/错误)。
func (s *smbAccountsService) handleEstablish(w http.ResponseWriter, r *http.Request, _ managerActor) {
	var req smbEstablishRequest
	if !decodeBody(w, r, &req) {
		return
	}
	password := req.Password
	defer clear(password)
	req.Password = nil
	if err := validateSMBPasswordShape(password); err != nil {
		writeTypedError(w, "smb accounts", asTypedInternal(err))
		return
	}
	if err := refuseReservedSMBAccountTarget(req.smbAccountTarget); err != nil {
		writeTypedError(w, "smb accounts", asTypedInternal(err))
		return
	}
	if err := validateSMBAccountTargetShape(req.smbAccountTarget); err != nil {
		writeTypedError(w, "smb accounts", asTypedInternal(err))
		return
	}
	if err := s.verifyTargetOnLedger(r.Context(), req.smbAccountTarget); err != nil {
		writeTypedError(w, "smb accounts", asTypedInternal(err))
		return
	}
	receipt, err := s.wiring.smb.accounts.Establish(r.Context(), req.spec(s.wiring.smb.spec.ConfigPath), password)
	if err != nil {
		writeTypedError(w, "smb accounts", asTypedInternal(err))
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"receipt": projectAccountReceipt(receipt)})
}

// refuseReservedSMBAccountTarget 是 establish 目标的本地先拒腿(不问 Core,
// naslo-u9m6c):uid 0 与保留宿主系统账户名一律 typed 拒绝——这两类身份
// 永远不该是出射目标,先于形状与台账查询落地。词表是 helper 包的单一源
// (IsReservedSMBAccountName;Debian base-passwd 基础系统账户 + sshd,
// 大小写不敏感),与本进程 helper 纵深腿同一集合,不设第二份词表。拒绝
// 词不回显请求字段。
func refuseReservedSMBAccountTarget(t smbAccountTarget) error {
	if t.UnixUID == 0 {
		return errs.E(errs.CodePermissionDenied,
			"smb accounts: credentials are never minted for unix uid 0 (the host's reserved superuser identity)")
	}
	if helper.IsReservedSMBAccountName(t.UnixName) {
		return errs.E(errs.CodePermissionDenied,
			"smb accounts: credentials are never minted for a reserved host system account name")
	}
	return nil
}

// validateSMBAccountTargetShape 是 establish 目标的形状腿(naslo-u9m6c):
// 主体 UID 必须在场(1-128 字节,协调通道同词),unix 名字必须在钉死字母
// 表内(smb.ValidateAccountName——useradd/smbpasswd argv 政策的同一白名单
// 交集),uid/gid 必须是正 32 位整数。形状不符的宿主写注定失败,先于台账
// 查询拒绝。uid 0 由保留腿先拒(它是保留身份,不只是形状事实)。
func validateSMBAccountTargetShape(t smbAccountTarget) error {
	if t.PrincipalUID == "" || len(t.PrincipalUID) > 128 {
		return errs.E(errs.CodeSchemaInvalid,
			"smb accounts: the target must name its ledger principal (1-128 bytes)")
	}
	if err := smb.ValidateAccountName(t.UnixName); err != nil {
		return errs.E(errs.CodeSchemaInvalid,
			"smb accounts: the target unix name is outside the pinned account alphabet")
	}
	if t.UnixUID <= 0 || t.UnixUID > 1<<31-1 || t.UnixGID <= 0 || t.UnixGID > 1<<31-1 {
		return errs.E(errs.CodeSchemaInvalid,
			"smb accounts: the target unix ids must be positive 32-bit integers")
	}
	return nil
}

// verifyTargetOnLedger 是 establish 目标的台账核验腿(naslo-u9m6c):凭主
// 体 UID 经 identity 协调通道的窄查询读腿取台账 Unix 绑定,与请求转述的
// unixName/uid/gid 逐字比对。无台账行(typed NOT_FOUND 逐字透传)、绑定
// 不符、查询通道失效(SERVER_BUSY/INTERNAL 折算)一律拒绝——资格核验
// 失败就是拒绝,没有「查询不到就当作存在」的路径(fail-closed,纪律 5)。
// 已导入宿主主体与协议主体同判据:凡有绑定行的台账主体即合格(已导入主
// 体天然满足——它们在台账里),宿主既有账号必须先经显式导入流程成为台账
// 行。拒绝词不携带请求体字段。
func (s *smbAccountsService) verifyTargetOnLedger(ctx context.Context, t smbAccountTarget) error {
	binding, err := identityUsersClient{core: s.wiring.core}.principalUnixBinding(ctx, t.PrincipalUID)
	if err != nil {
		return err
	}
	if binding.PrincipalUID != t.PrincipalUID || binding.UnixName != t.UnixName ||
		binding.UnixUID != t.UnixUID || binding.UnixGID != t.UnixGID {
		return errs.E(errs.CodePermissionDenied,
			"smb accounts: the request target does not match the principal's unix binding on the identity ledger; credentials are only minted for ledger-managed protocol principals")
	}
	return nil
}

// handleState 服务 passdb 启停出射:disable 时附连接终止腿(全部 SMB
// share 逐一 close-share;腿缺席 = 诚实 UNCERTAIN,不假称关闭)。
func (s *smbAccountsService) handleState(w http.ResponseWriter, r *http.Request, _ managerActor) {
	var req struct {
		smbAccountTarget
		Enabled bool `json:"enabled"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	receipt, err := s.wiring.smb.accounts.SetEnabled(r.Context(), req.spec(s.wiring.smb.spec.ConfigPath), req.Enabled)
	if err != nil {
		writeTypedError(w, "smb accounts", asTypedInternal(err))
		return
	}
	connection := s.drainConnections(r.Context(), req.Enabled)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"receipt":    projectAccountReceipt(receipt),
		"connection": connection,
	})
}

// handleWithdrawal 服务凭据撤回出射(只撤 passdb 凭据;Unix 身份绑定按
// §6.1 保留为墓碑能力主体)。
func (s *smbAccountsService) handleWithdrawal(w http.ResponseWriter, r *http.Request, _ managerActor) {
	var req smbAccountTarget
	if !decodeBody(w, r, &req) {
		return
	}
	receipt, err := s.wiring.smb.accounts.Withdraw(r.Context(), req.spec(s.wiring.smb.spec.ConfigPath))
	if err != nil {
		writeTypedError(w, "smb accounts", asTypedInternal(err))
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"receipt": projectAccountReceipt(receipt)})
}

// drainConnections 是 disable 的连接终止腿(§6.1 share 范围语义):全部
// SMB binding 逐一 DrainShare,未了结范围聚合;enable 不终止连接。
func (s *smbAccountsService) drainConnections(ctx context.Context, enabling bool) map[string]any {
	if enabling {
		return map[string]any{"outcome": "SUCCEEDED", "detail": "enabling does not terminate existing SMB connections"}
	}
	bindings, err := managerLedgerSMBBindings(ctx, s.wiring.db)
	if err != nil {
		return map[string]any{"outcome": "UNCERTAIN",
			"detail": "the SMB binding ledger could not be enumerated; no share was drained and the reachable scope is unknown: " + err.Error()}
	}
	if len(bindings) == 0 {
		// 台账上没有 NAS 管理的 SMB share:没有可终止的托管连接(不是
		// 「已终止」——托管面零 share 是空态,如实陈述)。
		return map[string]any{"outcome": "SUCCEEDED",
			"detail": "no NAS-managed SMB share is on record; there is no managed connection to terminate"}
	}
	// 域 DrainBindingShares 的语义单点:腿缺席/协议不配/typed 拒绝/词汇外
	// 一律 unknown 回执(带范围与成因)——单条失败不阻断兄弟。
	receipts, derr := sharing.DrainBindingShares(ctx, s.wiring.smbDrain, bindings)
	if derr != nil {
		return map[string]any{"outcome": "UNCERTAIN",
			"detail": "the reachable share drain was refused: " + derr.Error()}
	}
	var unresolved []string
	for _, receipt := range receipts {
		if receipt.State == sharing.DrainDrained {
			continue
		}
		unresolved = append(unresolved, fmt.Sprintf("share %q (binding %s): %s: %s", receipt.Share, receipt.BindingUID, string(receipt.State), receipt.Detail))
	}
	if len(unresolved) > 0 {
		return map[string]any{"outcome": "UNCERTAIN",
			"detail":     fmt.Sprintf("%d share(s) could not be proven drained after the passdb disable", len(unresolved)),
			"unresolved": strings.Join(unresolved, "; ")}
	}
	return map[string]any{"outcome": "SUCCEEDED",
		"detail": "connection termination was observed at share scope; every client tree on each reachable authorized share may be disconnected"}
}

// handleGates 读代次账本全表(Core 统一账户视图的合流源;只读无秘密——
// 账本从不携带凭据材料,providers/smb account_ledger.go 文件头纪律)。
func (s *smbAccountsService) handleGates(w http.ResponseWriter, r *http.Request, _ managerActor) {
	type gateRow struct {
		UID        int64  `json:"uid"`
		State      string `json:"state"`
		Generation int64  `json:"generation"`
		Operation  string `json:"operation,omitempty"`
		Outcome    string `json:"outcome,omitempty"`
		Detail     string `json:"detail,omitempty"`
	}
	var gates []gateRow
	err := s.db.Read(r.Context(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(r.Context(),
			"SELECT uid, state, generation, COALESCE(operation,''), COALESCE(outcome,''), COALESCE(detail,'') FROM smb_account_gates ORDER BY uid")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var g gateRow
			if err := rows.Scan(&g.UID, &g.State, &g.Generation, &g.Operation, &g.Outcome, &g.Detail); err != nil {
				return err
			}
			gates = append(gates, g)
		}
		return rows.Err()
	})
	if err != nil {
		writeTypedError(w, "smb accounts", errs.E(errs.CodeInternal,
			fmt.Sprintf("smb accounts: the generation gate ledger could not be read: %v", err)))
		return
	}
	if gates == nil {
		gates = []gateRow{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"gates": gates})
}

// handleReconcile 服务协议面收敛出射(供给记账之后的显式收敛动词;渲染
// 输入的授权行取自 Core 派生投影——通道失效 typed 上抛,不降级)。
func (s *smbAccountsService) handleReconcile(w http.ResponseWriter, r *http.Request, _ managerActor) {
	in, err := s.wiring.renderInputSMB(r.Context())
	if err != nil {
		writeTypedError(w, "smb accounts", asTypedInternal(err))
		return
	}
	receipt, err := s.wiring.smb.Reconcile(r.Context(), in)
	if err != nil {
		writeTypedError(w, "smb accounts", asTypedInternal(err))
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"reconcile": map[string]any{
		"state":  string(receipt.State),
		"status": string(receipt.Status),
		"detail": receipt.Detail,
	}})
}

// handleProtocolIDProof 服务协议账号数字 ID 的宿主占用证明(naslo-ecg1
// 的 split 形态:分配器归 Core 库,「未被宿主 NSS 占用」的证明是宿主本
// 地事实,归 Manager——NSS 范围门 + 权威数据双查)。三种结局:proved
// (未占用)/ occupied(确定被占用,Core 烧号续配)/ typed 拒绝(NSS 无
// 法证明或查询通道失效——fail-closed,拒绝创建)。
func (s *smbAccountsService) handleProtocolIDProof(w http.ResponseWriter, r *http.Request, _ managerActor) {
	var req struct {
		ID int64 `json:"id"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if req.ID <= 0 || req.ID > 1<<31-1 {
		writeTypedError(w, "smb accounts", errs.E(errs.CodeSchemaInvalid,
			"smb accounts: the protocol unix id must be a positive 32-bit integer", "id", strconv.FormatInt(req.ID, 10)))
		return
	}
	scope, err := helper.ReadNSSScope("/etc/nsswitch.conf")
	if err != nil {
		writeTypedError(w, "smb accounts", errs.E(errs.CodeInternal,
			fmt.Sprintf("smb accounts: the host NSS configuration cannot be observed: %v", err)))
		return
	}
	if !scope.FilesOnly() {
		writeTypedError(w, "smb accounts", errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("smb accounts: the host NSS resolves passwd/group through sources beyond files (%s); an unused Unix ID cannot be proven and allocation is refused",
				strings.Join(scope.BeyondFilesServices(), ",")),
			"reason", helper.ReasonNSSBeyondFiles))
		return
	}
	value := strconv.FormatInt(req.ID, 10)
	if _, err := user.LookupId(value); err == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"proved": false, "reason": "occupied"})
		return
	} else if _, unknown := err.(user.UnknownUserIdError); !unknown {
		writeTypedError(w, "smb accounts", errs.E(errs.CodeInternal,
			fmt.Sprintf("smb accounts: could not verify that unix id %d is unused as a user: %v", req.ID, err)))
		return
	}
	if _, err := user.LookupGroupId(value); err == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"proved": false, "reason": "occupied"})
		return
	} else if _, unknown := err.(user.UnknownGroupIdError); !unknown {
		writeTypedError(w, "smb accounts", errs.E(errs.CodeInternal,
			fmt.Sprintf("smb accounts: could not verify that unix id %d is unused as a group: %v", req.ID, err)))
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"proved": true})
}

// projectAccountReceipt 是 smb.AccountReceipt → 出射回执投影:Err 以成因
// 码并入 detail(错误链的文本面不越过进程边界——它可能携带宿主路径与
// 命令片段,不携带材料;Core 侧的编排词只消费三态与 completed)。
func projectAccountReceipt(r smb.AccountReceipt) map[string]any {
	out := map[string]any{
		"state":      string(r.State),
		"acked":      r.Acked,
		"generation": r.Generation,
		"completed":  completedOrEmpty(r.Completed),
		"detail":     r.Detail,
	}
	if r.Operation != "" {
		out["operation"] = string(r.Operation)
	}
	if r.Outcome != "" {
		out["outcome"] = string(r.Outcome)
	}
	return out
}

func completedOrEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// validateSMBPasswordShape 是出射面的口令形状边(nasd api 面同词:非空、
// ≤1024 字节、无控制字符——形状不符的宿主写注定失败,先于任何触碰拒绝)。
func validateSMBPasswordShape(password []byte) error {
	if len(password) == 0 || len(password) > smbAccountMaxPasswordBytes {
		return errs.E(errs.CodeSchemaInvalid,
			"smb accounts: the password must be non-empty and at most 1024 bytes")
	}
	for _, b := range password {
		if b < 0x20 || b == 0x7f {
			return errs.E(errs.CodeSchemaInvalid,
				"smb accounts: the password must not contain control characters")
		}
	}
	return nil
}

// asTypedInternal 把内部错误收口为 typed INTERNAL(已带 typed 码的透传;
// 通道契约与 coreclient 的折算同词)。
func asTypedInternal(err error) *errs.Error {
	var typed *errs.Error
	if errors.As(err, &typed) {
		return typed
	}
	return errs.E(errs.CodeInternal, err.Error())
}
