package jellyfin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/integrations/sessionchange"
)

func (s *Service) sessionJournal() sessionchange.Store {
	return sessionchange.Store{DB: s.cfg.DB, Kind: "jellyfin"}
}
func (s *Service) sessionChangeUncertain(c sessionchange.Change, cause error) error {
	return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain, "jellyfin credential change requires observation before recovery", "operationUID", c.OperationUid, "phase", c.Phase, "causeState", mediaState(cause))
}

func sessionChangeWithUnsealedNewCredential(c sessionchange.Change) error {
	details := []string{"operationUID", c.OperationUid, "phase", c.Phase,
		"newCredentialResidual", "POSSIBLY_ISSUED_BUT_UNSEALED"}
	if c.OldRef != "" {
		details = append(details, "oldCredentialRevoked", "true")
	}
	return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
		"jellyfin credential journal was settled; a new backend credential may have been issued before its sealed reference became durable",
		details...)
}

// isDeterministicLoginRejection 判定 journal.Start 之后的一条登录腿错误
// 是否为确定性 typed 拒绝(immich service.go 确定性/瞬态分界的 jellyfin 镜
// 像;码逐个对照 client 层唯一折算咽喉 upstreamError/契约钉死,不凭空发明):
//
//	上游 401 → DEPENDENCY_BLOCKED + backend_auth_invalid(码与
//	         backend_unavailable 同码,词是唯一区分证据)
//	上游 403 → PERMISSION_DENIED(用户禁用/设备限制等明确拒绝)
//	上游 404 → NOT_FOUND(code 缺席/端点不在)
//	请求不可构造/超请求预算 → SCHEMA_INVALID(本地发送前失败,immich 同款)
//
// 这些失败未签发任何凭据(NewRef 从未 Seal);backend_unavailable(传输
// 失败/5xx/400 折算)与 AuthenticateWithQuickConnect 缺字段的结果不明保持
// OPERATION_UNCERTAIN(§7:登录响应丢失时保持 UNCERTAIN 与对账引用)。
func isDeterministicLoginRejection(err error) bool {
	return mediaState(err) == stateBackendAuthInvalid ||
		isCode(err, errs.CodePermissionDenied) ||
		isCode(err, errs.CodeNotFound) ||
		isCode(err, errs.CodeSchemaInvalid)
}

// loginFailureAfterJournalStart 处理 journal.Start 之后的登录腿失败:确定性
// typed 拒绝 → journal.Complete 删除过渡行(未签发凭据,无对账引用需要保
// 留)后原样上抛 typed 错误,重试不再命中 pending 行;瞬态/结果不明失败与
// journal 清除失败保持 OPERATION_UNCERTAIN。
func (s *Service) loginFailureAfterJournalStart(ctx context.Context, change sessionchange.Change, err error) error {
	if !isDeterministicLoginRejection(err) {
		return s.sessionChangeUncertain(change, err)
	}
	if clearErr := s.sessionJournal().Complete(ctx, change); clearErr != nil {
		return s.sessionChangeUncertain(change, clearErr)
	}
	return err
}

func (s *Service) credentialEndpoint(ctx context.Context, c sessionchange.Change, ref string) (endpoint, error) {
	token, err := s.userToken(ctx, ref)
	if err != nil {
		return endpoint{}, err
	}
	return s.credentialEndpointWithToken(ctx, c, ref, token)
}

func (s *Service) credentialEndpointWithToken(ctx context.Context, c sessionchange.Change, ref, token string) (endpoint, error) {
	base, client, err := s.instanceBaseURL(ctx, c.AppInstanceUid)
	if err != nil {
		return endpoint{}, err
	}
	identity := s.cfg.Identity
	if strings.HasPrefix(ref, sessionDeviceRefPrefix) {
		identity = sessionIdentity(identity, c.AppInstanceUid, c.SessionID)
	}
	return userSession(base, client, identity, token), nil
}

func observeCredential(ctx context.Context, e endpoint) (string, error) {
	raw, err := e.callBody(ctx, http.MethodGet, "/Users/Me")
	if err != nil {
		return "", err
	}
	var user struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(raw, &user); err != nil || user.ID == "" {
		return "", mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch, "jellyfin current-user observation lacks its identity")
	}
	return user.ID, nil
}

func (s *Service) finishSessionRebind(ctx context.Context, c sessionchange.Change) error {
	if c.Phase == "REVOKING" {
		return s.sessionChangeUncertain(c, nil)
	}
	if err := s.revokedAccessGate(ctx, c.AppInstanceUid, c.PrincipalUid); err != nil {
		return err
	}
	next, err := s.credentialEndpoint(ctx, c, c.NewRef)
	if err != nil {
		return s.sessionChangeUncertain(c, err)
	}
	user, err := observeCredential(ctx, next)
	if err != nil || user != c.BackendUserID {
		return s.sessionChangeUncertain(c, err)
	}
	if c.OldRef != "" {
		previous, err := s.credentialEndpoint(ctx, c, c.OldRef)
		if err != nil {
			return s.sessionChangeUncertain(c, err)
		}
		previousUser, observeErr := observeCredential(ctx, previous)
		err = observeErr
		if err == nil && previousUser != c.BackendUserID {
			return s.sessionChangeUncertain(c, nil)
		}
		if mediaState(err) != stateBackendAuthInvalid {
			// Only legacy installation identity differs from the new session identity.
			// A scoped device's unexpected live old token cannot safely be logged out.
			if err != nil || strings.HasPrefix(c.OldRef, sessionDeviceRefPrefix) {
				return s.sessionChangeUncertain(c, err)
			}
			logoutErr := previous.Logout(ctx)
			if _, err = observeCredential(ctx, previous); mediaState(err) != stateBackendAuthInvalid {
				return s.sessionChangeUncertain(c, logoutErr)
			}
		}
	}
	journal := s.sessionJournal()
	if user, err := observeCredential(ctx, next); err != nil || user != c.BackendUserID {
		return s.sessionChangeUncertain(c, err)
	}
	c, err = journal.Phase(ctx, c, "READY")
	if err != nil {
		return s.sessionChangeUncertain(c, err)
	}
	if err := journal.Publish(ctx, c); err != nil {
		return s.sessionChangeUncertain(c, err)
	}
	if err := journal.Complete(ctx, c); err != nil {
		return s.sessionChangeUncertain(c, err)
	}
	s.forgetCachedUserToken(c.OldRef)
	return nil
}

func (s *Service) revokeSessionChange(ctx context.Context, session string) error {
	journal := s.sessionJournal()
	c, err := journal.Get(ctx, session)
	phaseAtStart := c.Phase
	if err != nil && !isNotFound(err) {
		return err
	}
	if isNotFound(err) {
		b, err := s.store.GetSessionBinding(ctx, session)
		if isNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		c = sessionchange.Change{Kind: "jellyfin", SessionID: session, OperationUid: ids.NewUID("jsc-"), AppInstanceUid: b.AppInstanceUID, PrincipalUid: b.PrincipalUID, OldRef: b.BackendSessionRef, Phase: "REVOKING", UpdatedAt: nowStamp(s.now())}
		if err := journal.Start(ctx, c); err != nil {
			return s.sessionChangeUncertain(c, err)
		}
		phaseAtStart = c.Phase
	} else {
		c, err = journal.Phase(ctx, c, "REVOKING")
		if err != nil {
			return s.sessionChangeUncertain(c, err)
		}
	}
	currentBinding, bindingErr := s.store.GetSessionBinding(ctx, session)
	if bindingErr != nil && !isNotFound(bindingErr) {
		return s.sessionChangeUncertain(c, bindingErr)
	}
	bindingMissing := isNotFound(bindingErr)
	allowMissingNewRef := c.NewRef != "" &&
		(phaseAtStart == "LOGIN_STARTED" || phaseAtStart == "REVOKING") &&
		(bindingMissing || currentBinding.BackendSessionRef == c.OldRef)
	// Probe all references first. Missing sealed credentials leave the journal
	// intact except for an absent NewRef: crash-before-Seal can never tell us
	// whether the upstream issued a token. Revoke the known OldRef, settle local
	// state, and report that possible orphan explicitly.
	endpoints := map[string]endpoint{}
	unsealedNewCredential := false
	for _, ref := range []string{c.NewRef, c.OldRef} {
		if ref != "" {
			token, err := s.userToken(ctx, ref)
			if err != nil {
				if ref == c.NewRef && allowMissingNewRef && errs.Is(err, errs.CodeNotFound) {
					unsealedNewCredential = true
					continue
				}
				return s.sessionChangeUncertain(c, err)
			}
			e, err := s.credentialEndpointWithToken(ctx, c, ref, token)
			if err != nil {
				return s.sessionChangeUncertain(c, err)
			}
			endpoints[ref] = e
		}
	}
	for _, e := range endpoints {
		user, err := observeCredential(ctx, e)
		if mediaState(err) == stateBackendAuthInvalid {
			continue
		}
		if err != nil {
			return s.sessionChangeUncertain(c, err)
		}
		if c.BackendUserID != "" && user != c.BackendUserID {
			return s.sessionChangeUncertain(c, nil)
		}
		logoutErr := e.Logout(ctx)
		if _, err := observeCredential(ctx, e); mediaState(err) != stateBackendAuthInvalid {
			return s.sessionChangeUncertain(c, logoutErr)
		}
	}
	binding, err := s.store.GetSessionBinding(ctx, session)
	if err != nil && !isNotFound(err) {
		return s.sessionChangeUncertain(c, err)
	}
	if err == nil {
		if binding.BackendSessionRef != c.OldRef && binding.BackendSessionRef != c.NewRef {
			return s.sessionChangeUncertain(c, nil)
		}
		if err := journal.DeleteBinding(ctx, session, binding.BackendSessionRef); err != nil {
			return s.sessionChangeUncertain(c, err)
		}
	}
	if err := journal.Complete(ctx, c); err != nil {
		return s.sessionChangeUncertain(c, err)
	}
	s.forgetCachedUserToken(c.OldRef)
	s.forgetCachedUserToken(c.NewRef)
	if unsealedNewCredential {
		return sessionChangeWithUnsealedNewCredential(c)
	}
	return nil
}
