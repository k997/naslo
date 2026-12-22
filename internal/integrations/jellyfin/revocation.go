// revocation.go — 官方应用「撤销使用权」与「用户禁用传播」的 jellyfin
// 腿(naslo-6xx.9)。规格逐字(docs/integrated-apps/README.md):
//
//	§4.3:150「取消应用使用权:关闭该主体对该应用的入口,并同步后端
//	策略;不等于删除后端用户。」
//	§4.3:149「用户禁用:立即在 naslo 入口拒绝该主体的全部新请求并关闭
//	活动流,再撤销已知后端会话;不得删除用户数据代替撤权。」
//	§4.3:153「后端撤销结果无法确认时维持 naslo 侧隔离并记录 UNCERTAIN。」
//	§11.2:308「用户权限被撤销后,新请求立即失败,已有流按设计关闭。」
//
// 两阶段、隔离先行:先落 naslo 侧事实与摘绑(入口立即关闭),后同步
// 后端策略;后端腿失败不回滚已提交的隔离(§4.3:153 逐字语义)。
// 活动流关闭(events ClosePrincipalStreams)与装配编排(cmd)不在本包。
package jellyfin

import (
	"context"
	"fmt"

	"naslo/internal/errs"
)

// revokedAccessGate 是入口门的公共半边(§4.3:150"关闭该主体对该应用的
// 入口";§9 permission_denied =「Naslo 或后端明确拒绝访问」):该
// (instance, principal) 已登记撤权事实 → typed PERMISSION_DENIED;缺席
// (NOT_FOUND)= 未撤销,正常路径;读取错误如实上抛(诚实降级,不
// fail-open)。恢复授权是未定义产品面,无解除门。
func (s *Service) revokedAccessGate(ctx context.Context, appInstanceUID, principalUID string) error {
	_, err := s.store.GetAccessRevocation(ctx, appInstanceUID, principalUID)
	switch {
	case err == nil:
		return mediaErr(errs.CodePermissionDenied, statePermissionDenied,
			"access to jellyfin has been revoked for this principal")
	case isNotFound(err):
		return nil
	default:
		return err
	}
}

// evictPrincipalTokens 把留存引用从进程内 token 缓存批量驱逐:逐 ref 走
// forgetCachedUserToken(与 RevokeSession 同一防线)——裸 delete 不升
// tokenEpoch,Sealer.Open 在途的回填会把已失效 ref 重新灌回缓存(naslo-
// l60k 在途回填钉测);升 epoch + 清 LRU 后缓存失效即重新开封,密封面仍
// 在库。
func (s *Service) evictPrincipalTokens(refs []SessionBinding) {
	for _, b := range refs {
		s.forgetCachedUserToken(b.BackendSessionRef)
	}
}

// syncDisabled 是后端策略同步腿(§4.3:150"并同步后端策略"):写
// IsDisabled=true(users.go:159,内部写+读回;矩阵腿 B 实机钉死——禁用后
// 该用户已发放 token 立即 401)。任何错误 = 不回滚已提交的 naslo 侧隔离,
// UNCERTAIN 上抛并包装原因(§4.3:153 逐字;九态词 operation_uncertain,
// naslo-6xx.10)。
func (s *Service) syncDisabled(ctx context.Context, st InstanceState, backendUserID, what string) error {
	e, err := s.controlEndpoint(ctx, st)
	if err != nil {
		return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin: backend policy sync failed after naslo-side %s (isolation kept): %v", what, err))
	}
	if err := e.SetUserDisabled(ctx, backendUserID, true); err != nil {
		return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin: backend policy sync failed after naslo-side %s (isolation kept): %v", what, err))
	}
	return nil
}

// RevokeAccess 取消主体对一个应用实例的使用权(§4.3:150)。撤销是对既
// 有关系的陈述:实例/映射缺席照旧 typed NOT_FOUND 上抛。映射行与后端用
// 户不动(§4.3:150 逐字"不等于删除后端用户");重复撤销幂等。
func (s *Service) RevokeAccess(ctx context.Context, appInstanceUID, principalUID string) error {
	st, err := s.store.GetInstance(ctx, appInstanceUID)
	if err != nil {
		return err
	}
	mapping, err := s.store.GetUserMapping(ctx, appInstanceUID, principalUID)
	if err != nil {
		return err
	}
	// 隔离先行:留存引用 → 落撤权事实(幂等)→ 摘全部绑定 → 驱逐缓存。
	refs, err := s.store.ListSessionBindingsOfPrincipal(ctx, appInstanceUID, principalUID)
	if err != nil {
		return err
	}
	if _, err := s.store.PutAccessRevocation(ctx, AccessRevocation{
		AppInstanceUID: appInstanceUID,
		PrincipalUID:   principalUID,
		RevokedAt:      nowStamp(s.now()),
	}); err != nil {
		return err
	}
	if _, err := s.store.DeletePrincipalSessionBindings(ctx, appInstanceUID, principalUID); err != nil {
		return err
	}
	s.evictPrincipalTokens(refs)
	// 写后必观察(原则 1):绑定必须 0 条 + 撤权事实必须命中,否则
	// OPERATION_UNCERTAIN。
	remaining, err := s.store.ListSessionBindingsOfPrincipal(ctx, appInstanceUID, principalUID)
	if err != nil {
		return err
	}
	if len(remaining) != 0 {
		return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin: %d session bindings still readable after access revocation", len(remaining)))
	}
	if _, err := s.store.GetAccessRevocation(ctx, appInstanceUID, principalUID); err != nil {
		if isNotFound(err) {
			return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
				"jellyfin: access revocation fact is not readable after the write")
		}
		return err
	}
	// 后端策略同步腿(隔离已提交,失败不回滚)。
	return s.syncDisabled(ctx, st, mapping.BackendUserID, "access revocation")
}

// DisablePrincipal 用户禁用传播的后端腿(§4.3:149)。禁用 ≠ 撤销使用权:
// 这里**不写**撤权事实(§1:四种独立操作,不互相隐含);映射行与后端用
// 户也不删(§4.3:149 逐字"不得删除用户数据代替撤权")。没有已登记实例
// 或映射 = 没有已知可撤,空成功。
func (s *Service) DisablePrincipal(ctx context.Context, principalUID string) error {
	st, err := s.resolveInstance(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}
	mapping, err := s.store.GetUserMapping(ctx, st.AppInstanceUID, principalUID)
	if err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}
	// naslo 侧隔离先行(§4.3:149"立即在 naslo 入口拒绝……再撤销已知后
	// 端会话"):绑定缺席即解析失败,入口立即关闭;再逐个驱逐缓存。
	refs, err := s.store.ListSessionBindingsOfPrincipal(ctx, st.AppInstanceUID, principalUID)
	if err != nil {
		return err
	}
	if _, err := s.store.DeletePrincipalSessionBindings(ctx, st.AppInstanceUID, principalUID); err != nil {
		return err
	}
	s.evictPrincipalTokens(refs)
	// 写后必观察:绑定必须 0 条。
	remaining, err := s.store.ListSessionBindingsOfPrincipal(ctx, st.AppInstanceUID, principalUID)
	if err != nil {
		return err
	}
	if len(remaining) != 0 {
		return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin: %d session bindings still readable after principal disable", len(remaining)))
	}
	// 后端策略同步腿(隔离已提交,失败不回滚)。
	return s.syncDisabled(ctx, st, mapping.BackendUserID, "principal disable")
}
