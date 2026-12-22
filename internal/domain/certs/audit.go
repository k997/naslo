package certs

// audit.go — §12 管理审计发射：cert.rotate / cert.import / cert.rollback
// （target 固定 nas:tls，naslo-i7ou.5）。
//
// 持久化边界解读（票面要求按 §12 文本与既有 audit_tx 范式对接，此处把
// 解析写死在代码与测试里，不静默发明语义）：
//
//   证书写动词的全部持久化在文件系统（代际目录 O_EXCL+fsync、指针单步
//   rename、目录 fsync、盘上读回）——不是 SQLite 事务，"审计骑业务事务"
//   的 apps/storage 形状在本面结构上不存在（network.apply 的 assembly
//   审计注释同款结论）。因此每次管理操作按 §12 的授权/完成两阶段取证：
//
//     1. 预检（零副作用，准入门）：导入准入 admitImport / 回滚准入
//        admitRollback* / 先行锚观察。拒绝记 phase=preflight、result=
//        DENIED（带 typed reason），不写授权事件、不派发（apps 的
//        recordAppsPreflight 同形状）。
//     2. phase=authorized、result=OK 的授权事件先于派发持久化（storage.
//        migrate 的 "persist migration authorization before target
//        preparation" 同形状）：授权事件写失败 = 派发被阻止，零宿主效果，
//        操作以错误作答——这是唯一允许审计失败翻转操作结果的阶段。
//     3. 派发域写动词，按实际观察结算 phase=completed 事件：
//          - 读回一致          → OK，details 携带切换前后代际/公开指纹/
//                                来源（应答身份就是盘上读回，§12 表字段
//                                与读回一致）；
//          - 指针切换前失败     → FAILED（typed reason；未产生持久效果，
//                                绝不 UNCERTAIN）；
//          - 指针切换后失败     → UNCERTAIN（switchedError 标记：rename
//                                已成功而 fsync/读回不可证明；details 携
//                                带 switching 所指代际与 reason）；
//        非授权阶段的审计写失败不得伪装成宿主效果失败（§12）：操作按真
//        实观察作答，审计失败经 OnAuditFailure 外溢（装配层 loudly 记
//        日志，network.apply 装配缝同款），不吞、不翻转结果。
//
//   API 会话门（401/403）发生在传输面、先于本发射点，不经本面落账（与
//   既有各面一致）；本面的 DENIED 覆盖域准入与预检拒绝。
//
// details 只写代际词、公开叶子指纹（sha256:<hex>）、来源与公共键；初始
// 代际按 §12 写作 "initial"。绝不写 PEM、私钥、证书材料摘要或请求原文
// （钉测逐字断言）。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 动作词汇与 target（字面量由 audit_test.go 逐字钉回 internal/domain/audit
// 白名单；漂移即红——域间零 import 的既有模式）。
const (
	auditActionCertRotate   = "cert.rotate"
	auditActionCertImport   = "cert.import"
	auditActionCertRollback = "cert.rollback"

	// auditTargetNasTLS 是三个证书管理动作的固定 target（§12）。
	auditTargetNasTLS = "nas:tls"

	// auditSourceCertAPI 是本面发射的来源词汇：证书管理路由只挂 /api/v1
	// 管理面（storage auditSourceHeader 同款固定）。
	auditSourceCertAPI = "API"

	auditResultOKCert        = "OK"
	auditResultDeniedCert    = "DENIED"
	auditResultFailedCert    = "FAILED"
	auditResultUncertainCert = "UNCERTAIN"
)

// certAuditDetailKeys 是本域三个 action 的专属 details 白名单（§12 表；
// 键集由 audit_test.go 钉回 audit 域 managementDetailKeys）。
var certAuditDetailKeys = map[string]map[string]bool{
	auditActionCertRotate: {
		"prior_generation": true, "generation": true, "prior_fingerprint": true, "fingerprint": true, "source": true,
	},
	auditActionCertImport: {
		"prior_generation": true, "generation": true, "prior_fingerprint": true, "fingerprint": true, "source": true,
	},
	auditActionCertRollback: {
		"selected_generation": true, "prior_generation": true, "generation": true, "prior_fingerprint": true, "fingerprint": true, "source": true,
	},
}

var certAuditPublicDetailKeys = map[string]bool{
	"phase": true, "reason": true, "intent_id": true, "operation_id": true,
	"initiator_id": true, "confirmed_by": true,
}

// CertAuditDB 是审计行的持久化缝（*sqlite.DB 满足）：每个审计事件在其
// 自身事务里插入并读回——证书面没有可骑的业务事务，事件与文件效果天然
// 分期，事件之间不共享事务（§12：授权与实际宿主效果分别取证）。
type CertAuditDB interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
}

// AuditedStore 把 §12 cert.* 审计发射包在 *Store 的三个管理写动词外：
// 发射点在真实持久化边界（预检之后、派发之前落授权；派发之后按盘上读回
// 结算）。读动词（Inspect/Ensure）不记管理审计（§12：读取与普通文件操作
// 不记）。actor 为空 = 无主体（§12/epic：无主体无账）——拒绝派发而不
// 静默发射无主体事件（证书写面没有合法的无主体调用）。
type AuditedStore struct {
	*Store
	db CertAuditDB
	// onAuditFailure 接收授权阶段之后（效果已定）的审计写失败：装配层
	// loudly 记日志（network.apply 缝同款），nil 构造参数是装配错误。
	onAuditFailure func(error)
}

// NewAuditedStore 组装带审计发射的证书存储。store 与 db 必填，nil 是装
// 配错误（fail-open 禁止）；onAuditFailure 必填——效果落地后的审计失败
// 必须有去处，静默吞掉等于丢审计。
func NewAuditedStore(store *Store, db CertAuditDB, onAuditFailure func(error)) (*AuditedStore, error) {
	if store == nil {
		return nil, errs.E(errs.CodeInternal, "certs: audited store requires the certificate store")
	}
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "certs: audited store requires an audit database")
	}
	if onAuditFailure == nil {
		return nil, errs.E(errs.CodeInternal, "certs: audited store requires an audit failure sink")
	}
	return &AuditedStore{Store: store, db: db, onAuditFailure: onAuditFailure}, nil
}

// RotateSelfSigned 铸新自签对并以新代际晋升，审计按 §12 两阶段发射。
func (s *AuditedStore) RotateSelfSigned(ctx context.Context, actor string) (Identity, error) {
	const action = auditActionCertRotate
	prior, perr := s.observePrior()
	if perr != nil {
		return Identity{}, s.settlePreflight(ctx, actor, action, perr)
	}
	if err := s.emitAuthorized(ctx, actor, action, prior, ""); err != nil {
		return Identity{}, fmt.Errorf("certs: persist %s authorization before dispatch: %w", action, err)
	}
	id, err := s.Store.RotateSelfSigned()
	return s.settle(ctx, actor, action, prior, "", id, err)
}

// Import 校验候选材料并以新代际晋升，审计按 §12 两阶段发射。准入先行
// （零副作用）：准入拒绝不写授权事件、不派发。
func (s *AuditedStore) Import(ctx context.Context, actor string, certPEM, keyPEM []byte) (Identity, error) {
	const action = auditActionCertImport
	if err := s.admitImport(certPEM, keyPEM); err != nil {
		return Identity{}, s.settlePreflight(ctx, actor, action, err)
	}
	prior, perr := s.observePrior()
	if perr != nil {
		return Identity{}, s.settlePreflight(ctx, actor, action, perr)
	}
	if err := s.emitAuthorized(ctx, actor, action, prior, ""); err != nil {
		return Identity{}, fmt.Errorf("certs: persist %s authorization before dispatch: %w", action, err)
	}
	id, err := s.Store.Import(certPEM, keyPEM)
	return s.settle(ctx, actor, action, prior, "", id, err)
}

// Rollback 把锚显式指回保留材料，审计按 §12 两阶段发射（authorized 携带
// selected_generation：被授权的正是这个选择）。
func (s *AuditedStore) Rollback(ctx context.Context, actor, target string) (Identity, error) {
	const action = auditActionCertRollback
	target, terr := prepareRollbackTarget(target)
	if terr != nil {
		return Identity{}, s.settlePreflight(ctx, actor, action, terr)
	}
	selected := certAuditGeneration(target)
	if target != TargetInitial {
		if _, err := s.admitRollbackGeneration(target); err != nil {
			return Identity{}, s.settlePreflight(ctx, actor, action, err)
		}
	} else if err := s.admitRollbackInitial(); err != nil {
		return Identity{}, s.settlePreflight(ctx, actor, action, err)
	}
	prior, perr := s.observePrior()
	if perr != nil {
		return Identity{}, s.settlePreflight(ctx, actor, action, perr)
	}
	if err := s.emitAuthorized(ctx, actor, action, prior, selected); err != nil {
		return Identity{}, fmt.Errorf("certs: persist %s authorization before dispatch: %w", action, err)
	}
	id, err := s.Store.Rollback(target)
	return s.settle(ctx, actor, action, prior, selected, id, err)
}

// observePrior 是派发前的锚观察：prior_* facts 只记核实过的事实（§12：
// 删除事件记录删除前核实的事实——切换前后的指纹对照同纪律）。锚损坏 =
// typed 拒绝，不派发、不伪造 prior。
func (s *AuditedStore) observePrior() (*Identity, error) {
	st, err := s.Inspect()
	if err != nil {
		return nil, err
	}
	if st.Present && st.Active != nil {
		prior := st.Active
		return prior, nil
	}
	return nil, nil
}

// settlePreflight 记一条 phase=preflight 的 DENIED（拒绝与确定失败分别
// 记录；准入拒绝是零副作用的预检事实）。审计写失败不改变拒绝本身——
// 拒绝是真实观察，经 OnAuditFailure 外溢。
func (s *AuditedStore) settlePreflight(ctx context.Context, actor, action string, cause error) error {
	if err := s.appendAudit(ctx, actor, action, auditResultDeniedCert, map[string]string{
		"phase":  "preflight",
		"reason": auditReasonCert(cause),
	}); err != nil {
		s.auditFailure(fmt.Errorf("certs: %s preflight audit failed: %w", action, err))
	}
	return cause
}

// emitAuthorized 在派发前持久化授权事实（phase=authorized、result=OK）。
// 写失败由调用方阻止派发：此阶段零宿主效果，审计失败翻转操作结果是 §12
// 的唯一合法翻转（授权未持久成立就不动锚）。
func (s *AuditedStore) emitAuthorized(ctx context.Context, actor, action string, prior *Identity, selected string) error {
	details := map[string]string{"phase": "authorized"}
	if prior != nil {
		details["prior_generation"] = certAuditGeneration(prior.Generation)
		details["prior_fingerprint"] = prior.Fingerprint
	}
	if selected != "" {
		details["selected_generation"] = selected
	}
	return s.appendAudit(ctx, actor, action, auditResultOKCert, details)
}

// settle 按实际观察结算完成阶段事件并原样返回操作结果。审计写失败在此
// 阶段（效果已定）绝不翻转结果（§12：宿主效果发生后的审计写失败不得伪
// 装成效果失败；审计写失败不构成 UNCERTAIN）。
func (s *AuditedStore) settle(ctx context.Context, actor, action string, prior *Identity, selected string, id Identity, opErr error) (Identity, error) {
	details := map[string]string{}
	result := ""
	switch {
	case opErr == nil:
		result = auditResultOKCert
		if prior != nil {
			details["prior_generation"] = certAuditGeneration(prior.Generation)
			details["prior_fingerprint"] = prior.Fingerprint
		}
		details["generation"] = certAuditGeneration(id.Generation)
		details["fingerprint"] = id.Fingerprint
		details["source"] = string(id.Source)
		if selected != "" {
			details["selected_generation"] = selected
		}
	case isSwitched(opErr):
		// 指针切换已发生而持久性/一致性不可证明：UNCERTAIN。generation
		// 是切换动作所指的代际词——切换本身可证明，指向哪个身份是已发生
		// 的事实；指纹不写（读回失败，盘上指纹不可证明）。prior facts 是
		// 派发前核实过的事实，照记（与授权事件一致）。
		result = auditResultUncertainCert
		if prior != nil {
			details["prior_generation"] = certAuditGeneration(prior.Generation)
			details["prior_fingerprint"] = prior.Fingerprint
		}
		details["reason"] = auditReasonCert(opErr)
		if gen := switchedGeneration(opErr); gen != "" {
			details["generation"] = gen
		}
		if selected != "" {
			details["selected_generation"] = selected
		}
	case isAdmission(opErr):
		// 派发后仍在准入门被拒（并发下指针/代际在授权后变动的罕见竞态，
		// 或窗口边界翻转）：零效果拒绝，按 preflight 记 DENIED。
		result = auditResultDeniedCert
		details["phase"] = "preflight"
		details["reason"] = auditReasonCert(opErr)
	default:
		// 切换前的执行失败（铸造、写文件、暂存指针等）：确定失败，指针
		// 未动（fail-closed 内核），绝不 UNCERTAIN。
		result = auditResultFailedCert
		details["reason"] = auditReasonCert(opErr)
	}
	if _, hasPhase := details["phase"]; !hasPhase {
		details["phase"] = "completed"
	}
	if err := s.appendAudit(ctx, actor, action, result, details); err != nil {
		s.auditFailure(fmt.Errorf("certs: %s settlement audit (result %s) failed: %w", action, result, err))
	}
	return id, opErr
}

// isAdmission 报告该失败是零副作用的准入/语义拒绝（材料无效、目标未知、
// 请求形态非法）。
func isAdmission(err error) bool {
	return errs.Is(err, CodeCertMaterialInvalid) ||
		errs.Is(err, errs.CodeSchemaInvalid) ||
		errs.Is(err, errs.CodeNotFound)
}

// auditFailure 外溢效果已定之后的审计写失败。永不翻转操作结果。
func (s *AuditedStore) auditFailure(cause error) {
	if s.onAuditFailure != nil {
		s.onAuditFailure(cause)
	}
}

// appendAudit 在独立事务里落一条 cert.* 事件（插入 + 读回核验）。
func (s *AuditedStore) appendAudit(ctx context.Context, actor, action, result string, details map[string]string) error {
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		return appendCertAuditTx(ctx, tx, actor, action, result, auditTargetNasTLS, details)
	})
}

// certAuditGeneration 把内部代际词规范为审计词汇：空代际 = 初始对，§12
// 写作 "initial"。
func certAuditGeneration(gen string) string {
	if gen == "" {
		return TargetInitial
	}
	return gen
}

// appendCertAuditTx 在调用方事务内插入一条 §12 证书管理事件并在提交前读
// 回核验（写后必观察；RowsAffected 两段式）。机制与 apps/storage 的
// audit_tx 同形（域间零 import，字面量钉测回 audit 域白名单）。
func appendCertAuditTx(ctx context.Context, tx *sql.Tx, actor, action, result, target string, details map[string]string) error {
	allowed, ok := certAuditDetailKeys[action]
	if !ok {
		return errs.E(errs.CodeSchemaInvalid, "certs: audit action is outside the certs vocabulary", "action", action)
	}
	if actor == "" {
		return errs.E(errs.CodeSchemaInvalid, "certs: API audit events require the authenticated actor")
	}
	if len(actor) > 128 || strings.ContainsAny(actor, "\x00\r\n\t\x7f") {
		return errs.E(errs.CodeSchemaInvalid, "certs: invalid audit actor id")
	}
	if result != auditResultOKCert && result != auditResultDeniedCert && result != auditResultFailedCert && result != auditResultUncertainCert {
		return errs.E(errs.CodeSchemaInvalid, "certs: invalid audit result", "result", result)
	}
	if result != auditResultOKCert && strings.TrimSpace(details["reason"]) == "" {
		return errs.E(errs.CodeSchemaInvalid, "certs: non-OK audit event requires a typed reason")
	}
	if phase := details["phase"]; phase != "" && phase != "authorized" && phase != "completed" && phase != "preflight" {
		return errs.E(errs.CodeSchemaInvalid, "certs: invalid management audit phase", "phase", phase)
	}
	if strings.TrimSpace(target) == "" || len(target) > 512 || strings.ContainsAny(target, "\x00\r\n\t\x7f") {
		return errs.E(errs.CodeSchemaInvalid, "certs: invalid audit target")
	}
	if len(details) > 16 {
		return errs.E(errs.CodeSchemaInvalid, "certs: audit details exceed the 16-key limit")
	}
	for key, value := range details {
		if !allowed[key] && !certAuditPublicDetailKeys[key] {
			return errs.E(errs.CodeSchemaInvalid, "certs: audit detail key is not allowed for this action", "key", key)
		}
		if key == "" || len(key) > 32 || len(value) > 512 || strings.ContainsAny(value, "\x00\r\n\t\x7f") {
			return errs.E(errs.CodeSchemaInvalid, "certs: invalid audit detail")
		}
		for i, r := range key {
			lower := r >= 'a' && r <= 'z'
			if (i == 0 && !lower) || (i > 0 && !lower && !(r >= '0' && r <= '9') && r != '_') {
				return errs.E(errs.CodeSchemaInvalid, "certs: audit detail keys must be lowercase snake case", "key", key)
			}
		}
		for _, secret := range []string{"password", "passwd", "token", "secret", "credential", "authorization", "cookie", "apikey", "api_key", "otp", "totp", "seed", "private_key", "pem", "key_material"} {
			if strings.Contains(key, secret) {
				return errs.E(errs.CodeSchemaInvalid, "certs: secret-shaped audit detail key is forbidden", "key", key)
			}
		}
	}
	encoded, err := jsonx.CanonicalJSON(details)
	if err != nil {
		return fmt.Errorf("certs: encode audit details: %w", err)
	}
	now := jsonx.FormatTime(time.Now().UTC())
	id := ids.NewUID("ae-")
	n, err := opdb.New(tx).InsertAuditEvent(ctx, opdb.InsertAuditEventParams{
		ID: id, At: now, Source: auditSourceCertAPI, ActorID: sql.NullString{String: actor, Valid: true},
		Action: action, Result: result, Target: target,
		DetailsJson: string(encoded), CreatedAt: now,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errs.E(errs.CodeInternal, fmt.Sprintf("certs: audit insert affected %d rows, want 1", n))
	}
	stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetStorageAuditEvent(ctx, id)
	if err != nil {
		return fmt.Errorf("certs: observe audit event %s: %w", id, err)
	}
	if stored.ID != id || stored.At != now || stored.Source != auditSourceCertAPI || stored.Actor != actor ||
		stored.Action != action || stored.Result != result || stored.Target != target ||
		stored.DetailsJson != string(encoded) || stored.CreatedAt != now {
		return errs.E(errs.CodeInternal, "certs: audit event differs from its transactional read-back", "id", id)
	}
	return nil
}

// auditReasonCert 把 typed 拒绝折算成审计 reason 词汇（typed 码；无类型
// 错误折 INTERNAL，不造假码）。
func auditReasonCert(err error) string {
	var typed *errs.Error
	if errors.As(err, &typed) {
		return string(typed.Code)
	}
	return "INTERNAL"
}
