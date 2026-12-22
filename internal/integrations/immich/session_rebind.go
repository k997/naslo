package immich

import (
	"context"
	"net/http"

	backend "naslo/integrations/immich"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/integrations/sessionchange"
)

func (s *Service) sessionJournal() sessionchange.Store {
	return sessionchange.Store{DB: s.cfg.DB, Kind: "immich"}
}
func (s *Service) sessionChangeUncertain(c sessionchange.Change, cause error) error {
	return errs.E(errs.CodeOperationUncertain, "immich credential change requires observation before recovery", photosErrorKey, photosOperationUncertain, "operationUID", c.OperationUid, "phase", c.Phase)
}

func sessionChangeWithUnsealedNewCredential(c sessionchange.Change) error {
	details := []string{"operationUID", c.OperationUid, "phase", c.Phase,
		"newCredentialResidual", "POSSIBLY_ISSUED_BUT_UNSEALED"}
	if c.OldRef != "" {
		details = append(details, "oldCredentialRevoked", "true")
	}
	return errs.E(errs.CodeOperationUncertain,
		"immich credential journal was settled; a new backend credential may have been issued before its sealed reference became durable",
		details...)
}

func (s *Service) changeClient(ctx context.Context, c sessionchange.Change) (string, *http.Client, error) {
	return s.instanceBaseURL(ctx, c.AppInstanceUid)
}

func (s *Service) finishSessionRebind(ctx context.Context, c sessionchange.Change) error {
	if c.Phase == "REVOKING" {
		return s.sessionChangeUncertain(c, nil)
	}
	if err := s.rejectIfAccessRevoked(ctx, c.AppInstanceUid, c.PrincipalUid); err != nil {
		return err
	}
	base, client, err := s.changeClient(ctx, c)
	if err != nil {
		return s.sessionChangeUncertain(c, err)
	}
	next, err := s.userToken(ctx, c.NewRef)
	if err != nil {
		return s.sessionChangeUncertain(c, err)
	}
	user, err := backend.SessionUserID(ctx, client, base, next)
	if err != nil || user != c.BackendUserID {
		return s.sessionChangeUncertain(c, err)
	}
	if c.OldRef != "" {
		old, err := s.userToken(ctx, c.OldRef)
		if err != nil {
			return s.sessionChangeUncertain(c, err)
		}
		previousUser, observeErr := backend.SessionUserID(ctx, client, base, old)
		err = observeErr
		if err == nil && previousUser != c.BackendUserID {
			return s.sessionChangeUncertain(c, nil)
		}
		if !isUnauthorized(err) {
			if err != nil {
				return s.sessionChangeUncertain(c, err)
			}
			logoutErr := backend.Logout(ctx, client, base, old)
			if _, err = backend.SessionUserID(ctx, client, base, old); !isUnauthorized(err) {
				return s.sessionChangeUncertain(c, logoutErr)
			}
		}
	}
	journal := s.sessionJournal()
	if user, err := backend.SessionUserID(ctx, client, base, next); err != nil || user != c.BackendUserID {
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
		c = sessionchange.Change{Kind: "immich", SessionID: session, OperationUid: ids.NewUID("isc-"), AppInstanceUid: b.AppInstanceUID, PrincipalUid: b.PrincipalUID, OldRef: b.BackendSessionRef, Phase: "REVOKING", UpdatedAt: nowStamp(s.now())}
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
	base, client, err := s.changeClient(ctx, c)
	if err != nil {
		return s.sessionChangeUncertain(c, err)
	}
	tokens := map[string]string{}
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
			tokens[ref] = token
		}
	}
	for _, token := range tokens {
		user, err := backend.SessionUserID(ctx, client, base, token)
		if isUnauthorized(err) {
			continue
		}
		if err != nil {
			return s.sessionChangeUncertain(c, err)
		}
		if c.BackendUserID != "" && user != c.BackendUserID {
			return s.sessionChangeUncertain(c, nil)
		}
		logoutErr := backend.Logout(ctx, client, base, token)
		if _, err := backend.SessionUserID(ctx, client, base, token); !isUnauthorized(err) {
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
