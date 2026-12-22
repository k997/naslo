// revocation.go — 官方应用「撤销使用权」与「用户禁用传播」的 immich 腿
// (naslo-6xx.9)。规格逐字:README §4.3:150 "取消应用使用权:关闭该主体
// 对该应用的入口,并同步后端策略;不等于删除后端用户";§4.3:153 "后端撤
// 销结果无法确认时维持 naslo 侧隔离并记录 UNCERTAIN";immich.md §6.5
// "Immich 当前契约没有适合代替 Naslo 用户禁用的非删除用户状态。Naslo 用
// 户禁用时先从 Naslo 入口完全隔离,并撤销 Immich sessions;禁止用删除
// Immich 用户实现停用"。
//
// 形态与 jellyfin 同构但代码不共享(README §12:一个官方集成 = 一个目录)。
// immich 的后端腿 = 撤销该映射用户的全部 Immich session(§6.5 没有非删
// 除的用户禁用位),不是禁用用户位,更不是删用户。
//
// 两阶段,隔离先行:先把 naslo 侧事实(撤销事实 + 绑定摘除 + 明文 token
// 缓存驱逐)落地并写后观察,再走后端腿;后端腿任何错误都不回滚隔离,折
// 算成 typed OPERATION_UNCERTAIN。入口门(rejectIfAccessRevoked)把撤销
// 事实钉在既有 sessionContextOf / EstablishSession 入口上;活动流关闭
// 与装配编排是并行腿,不在本包。
package immich

import (
	"context"
	"errors"

	immich "naslo/integrations/immich"
	"naslo/internal/errs"
)

// RevokeAccess 撤销一个主体对一个应用实例的使用权(README §4.3:150):
// 隔离先行——撤销事实落库(幂等,重复撤销覆盖 revoked_at)→ 摘除该主体
// 全部 session 绑定并驱逐明文 token 缓存 → 写后必观察(绑定重查 0 条 +
// 事实命中,原则 1)→ 后端腿(「同步后端策略」的 immich 形态:开封映射
// 口令登录,撤销其全部 Immich session;与绑定无关,没有活绑定也照做——
// 封口令登录是确定性通路)。实例/映射缺席按既有 mapping_missing NOT_FOUND
// 上抛;后端腿任何错误不回滚隔离,折算成 OPERATION_UNCERTAIN(§4.3:153)。
func (s *Service) RevokeAccess(ctx context.Context, appInstanceUID, principalUID string) error {
	if appInstanceUID == "" || principalUID == "" {
		return errs.E(errs.CodeInternal, "immich: access revocation requires an app instance and principal")
	}
	st, err := s.store.GetInstance(ctx, appInstanceUID)
	if err != nil {
		return err
	}
	mapping, err := s.store.GetUserMapping(ctx, st.AppInstanceUID, principalUID)
	if err != nil {
		return err
	}
	if _, err := s.store.PutAccessRevocation(ctx, AccessRevocation{
		AppInstanceUID: st.AppInstanceUID,
		PrincipalUID:   principalUID,
		RevokedAt:      nowStamp(s.now()),
	}); err != nil {
		return err
	}
	if err := s.stripPrincipalSessions(ctx, st.AppInstanceUID, principalUID); err != nil {
		return err
	}
	// 写后必观察(原则 1):撤销事实必须命中(与绑定重查同段复核,缺席
	// 即结果不明)。
	if _, err := s.store.GetAccessRevocation(ctx, st.AppInstanceUID, principalUID); err != nil {
		return errs.E(errs.CodeOperationUncertain,
			"immich access revocation fact is not readable after the write",
			photosErrorKey, photosOperationUncertain)
	}
	return s.revokeAllBackendSessions(ctx, st.AppInstanceUID, mapping)
}

// DisablePrincipal 是 Naslo 用户禁用的 immich 传播腿(README §4.3:148
// "用户禁用:立即在 naslo 入口拒绝该主体的全部新请求并关闭活动流,再撤
// 销已知后端会话;不得删除用户数据代替撤权"):摘除该主体全部 session 绑
// 定 + 撤销其全部 Immich session。与 RevokeAccess 的差异:**不写撤销事实**
// (禁用 ≠ 撤销使用权,两个动词不互相隐含),映射行永不删(immich.md
// §6.5:禁止用删除 Immich 用户实现停用);映射不存在 = 没有已知可撤,空
// nil(Naslo 入口隔离与活动流关闭是身份域/编排腿的事实,不是本包的)。
func (s *Service) DisablePrincipal(ctx context.Context, principalUID string) error {
	if principalUID == "" {
		return errs.E(errs.CodeInternal, "immich: principal disable requires a principal uid")
	}
	st, err := s.resolveInstance(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil // 没有已登记实例 = 没有已知可撤的事实
		}
		return err
	}
	mapping, err := s.store.GetUserMapping(ctx, st.AppInstanceUID, principalUID)
	if err != nil {
		if isNotFound(err) {
			return nil // 映射不存在 = 空 nil(没有已知可撤)
		}
		return err
	}
	if err := s.stripPrincipalSessions(ctx, st.AppInstanceUID, principalUID); err != nil {
		return err
	}
	return s.revokeAllBackendSessions(ctx, st.AppInstanceUID, mapping)
}

// stripPrincipalSessions 摘除主体在一个实例下的全部 session 绑定并驱逐
// 明文 token 缓存(逐 ref 走 forgetCachedUserToken,与 RevokeSession 同一
// 防线:裸 delete 不升 tokenEpoch,Sealer.Open 在途的回填会把已失效 ref
// 重新灌回缓存,naslo-l60k 在途回填钉测),写后必观察:绑定重查 0 条,
// 否则 UNCERTAIN(原则 1)。
func (s *Service) stripPrincipalSessions(ctx context.Context, appInstanceUID, principalUID string) error {
	bindings, err := s.store.ListSessionBindingsOfPrincipal(ctx, appInstanceUID, principalUID)
	if err != nil {
		return err
	}
	if _, err := s.store.DeletePrincipalSessionBindings(ctx, appInstanceUID, principalUID); err != nil {
		return err
	}
	for _, b := range bindings {
		s.forgetCachedUserToken(b.BackendSessionRef)
	}
	remaining, err := s.store.ListSessionBindingsOfPrincipal(ctx, appInstanceUID, principalUID)
	if err != nil {
		return err
	}
	if len(remaining) != 0 {
		return errs.E(errs.CodeOperationUncertain,
			"immich session bindings remain after principal-wide removal",
			photosErrorKey, photosOperationUncertain)
	}
	return nil
}

// revokeAllBackendSessions 是「同步后端策略」的 immich 形态(README
// §4.3:150):开封映射口令(PurposeUserPassword)→ 以映射用户身份登录 →
// 撤销其全部 Immich session(撤其他设备 + 登出当前;上游 deleteAll 保留
// 发起调用的当前 session 是实机钉死的形态,故策展包两步走)。与绑定无
// 关——没有活绑定也照做(封口令登录是确定性通路)。任何错误都不回滚
// naslo 侧隔离,折算成 typed OPERATION_UNCERTAIN + operation_uncertain
// (§4.3:153 三态结果是该腿的契约,不走 photos_error.go 的通用分类);
// details 只带上游错误码词,不带上游消息(响应体不进 wire 细节,§12)。
func (s *Service) revokeAllBackendSessions(ctx context.Context, appInstanceUID string, mapping UserMapping) error {
	err := s.revokeAllBackendSessionsOnce(ctx, appInstanceUID, mapping)
	if err == nil {
		return nil
	}
	return errs.E(errs.CodeOperationUncertain,
		"immich backend session revocation could not be confirmed; naslo-side isolation remains",
		photosErrorKey, photosOperationUncertain, "backendCode", backendCodeWord(err))
}

func (s *Service) revokeAllBackendSessionsOnce(ctx context.Context, appInstanceUID string, mapping UserMapping) error {
	baseURL, client, err := s.instanceBaseURL(ctx, appInstanceUID)
	if err != nil {
		return err
	}
	pwRaw, err := s.cfg.Sealer.Open(ctx, mapping.PasswordSecretRef, PurposeUserPassword)
	if err != nil {
		return err
	}
	sess, err := immich.Login(ctx, client, baseURL, mapping.BackendEmail, string(pwRaw))
	if err != nil {
		return err
	}
	return immich.RevokeAllSessions(ctx, client, baseURL, sess.AccessToken)
}

// backendCodeWord 提取 typed 码词做诊断细节(只码词不消息)。
func backendCodeWord(err error) string {
	var e *errs.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return "UNKNOWN"
}

// rejectIfAccessRevoked 是三处既有入口共用的撤销使用权门(§4.3:150
// "关闭该主体对该应用的入口"):撤销事实命中即 typed PERMISSION_DENIED
// (§9 状态词 permission_denied,photos_error.go 词表)。未撤销是正常路
// 径,只判命中;恢复授权是未定义产品面,不做。
func (s *Service) rejectIfAccessRevoked(ctx context.Context, appInstanceUID, principalUID string) error {
	_, err := s.store.GetAccessRevocation(ctx, appInstanceUID, principalUID)
	switch {
	case err == nil:
		return errs.E(errs.CodePermissionDenied,
			"access to immich has been revoked for this principal",
			photosErrorKey, photosPermissionDenied)
	case isNotFound(err):
		return nil
	default:
		return err
	}
}
