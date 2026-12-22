package smb

import (
	"context"
	"encoding/json"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
)

// provision owns the durable intent window for an explicitly supplied SMB
// password. Every host write is preceded by BeginIntent and followed by an
// independent NSS/pdbedit observation before the ledger can say SUCCEEDED.
func (s *Sync) provision(ctx context.Context, spec AccountSpec, password []byte, recorded AccountState) (AccountReceipt, error) {
	if err := s.precheckAccountActions(ctx); err != nil {
		return AccountReceipt{}, err
	}
	if recorded == AccountPlaceholder {
		st, _, present, err := s.ledger.Lookup(ctx, spec.UID)
		if err != nil {
			return AccountReceipt{}, gateUnreadable(spec, err)
		}
		if AccountBlocksPlaceholder(st, present) {
			return AccountReceipt{}, errs.E(errs.CodeVersionConflict, "smb account: placeholder credentials cannot replace an established or uncertain password", "uid", fmt.Sprint(spec.UID))
		}
	}

	// Resolve an earlier crash window from observed host facts before starting
	// another effect. A reset's password value cannot be inferred from passdb,
	// so an explicit new admin password is required to begin a new generation.
	if prior, present, err := s.ledger.Effect(ctx, spec.UID); err != nil {
		return AccountReceipt{}, gateUnreadable(spec, err)
	} else if present && prior.Outcome == AccountOutcomeUncertain && prior.Operation != "" {
		obs, observeErr := s.observeHost(ctx, spec)
		if observeErr != nil {
			return uncertainReceipt(prior.Generation, nil, "pending "+string(prior.Operation)+" effect remains unresolved: "+safeReason(observeErr), prior.Operation), nil
		}
		if prior.Operation == AccountOperationSupply && obs.user && obs.group && obs.passdb {
			if err := s.ledger.SettleIntent(ctx, spec.UID, prior.Generation, prior.Operation, AccountEstablished, AccountOutcomeSucceeded, "recovered by observing exact Unix binding and passdb entry"); err != nil {
				return uncertainReceipt(prior.Generation, []string{"unix-group", "unix-user", "passdb-entry"}, "observed supply could not be durably settled", prior.Operation), nil
			}
		} else if prior.Operation == AccountOperationSupply && !obs.passdb {
			if err := s.ledger.SettleIntent(ctx, spec.UID, prior.Generation, prior.Operation, prior.PreviousState, AccountOutcomeFailed, "recovery observed no passdb entry; any exact Unix group/user effects remain and were not removed"); err != nil {
				return uncertainReceipt(prior.Generation, observedCompleted(obs), "observed supply failure could not be durably settled", prior.Operation), nil
			}
		} else {
			if err := s.ledger.RetireObservedUncertain(ctx, spec.UID, prior.Generation, prior.Operation,
				fmt.Sprintf("host re-observed before explicit admin credential action: group=%t user=%t passdb=%t; password effect itself cannot be inferred", obs.group, obs.user, obs.passdb)); err != nil {
				return uncertainReceipt(prior.Generation, observedCompleted(obs), "observed prior effect could not be durably retired", prior.Operation), nil
			}
		}
	}

	obs, err := s.observeHost(ctx, spec)
	if err != nil {
		return AccountReceipt{}, err
	}
	if obs.groupConflict != "" || obs.userConflict != "" {
		return AccountReceipt{}, identityConflict(spec, firstNonEmpty(obs.groupConflict, obs.userConflict))
	}
	op := AccountOperationSupply
	if obs.passdb {
		op = AccountOperationReset
	}
	priorState, _, priorPresent, err := s.ledger.Lookup(ctx, spec.UID)
	if err != nil {
		return AccountReceipt{}, gateUnreadable(spec, err)
	}
	if !priorPresent {
		priorState = ""
	}
	gen, err := s.ledger.BeginIntent(ctx, spec.UID, op)
	if err != nil {
		return AccountReceipt{}, err
	}
	completed := make([]string, 0, 3)

	if !obs.group {
		callErr := s.writeGroup(ctx, spec)
		next, readErr := s.observeHost(ctx, spec)
		if readErr != nil || next.groupConflict != "" {
			return s.finishUncertain(ctx, spec, gen, op, completed, "Unix group write was issued but its identity could not be proved", readErr)
		}
		if next.group {
			completed = append(completed, "unix-group")
		}
		if !next.group {
			return s.finishWriteFailure(ctx, spec, gen, op, priorState, completed, callErr, "Unix group was not observed after groupadd")
		}
		obs = next
	}
	if !obs.user {
		callErr := s.writeUser(ctx, spec)
		next, readErr := s.observeHost(ctx, spec)
		if readErr != nil || next.userConflict != "" || next.groupConflict != "" {
			return s.finishUncertain(ctx, spec, gen, op, completed, "Unix user write was issued but its UID/GID binding could not be proved", readErr)
		}
		if next.group && next.user {
			completed = append(completed, "unix-user")
		}
		if !next.user {
			return s.finishWriteFailure(ctx, spec, gen, op, priorState, completed, callErr, "Unix user was not observed after useradd")
		}
		obs = next
	}
	if !obs.group {
		return s.finishUncertain(ctx, spec, gen, op, completed, "primary Unix group is not observed", nil)
	}
	if !obs.user {
		return s.finishUncertain(ctx, spec, gen, op, completed, "Unix account binding is not observed", nil)
	}
	if !contains(completed, "unix-group") {
		completed = append(completed, "unix-group")
	}
	if !contains(completed, "unix-user") {
		completed = append(completed, "unix-user")
	}

	callErr := s.writePassword(ctx, spec, password, op == AccountOperationSupply)
	final, readErr := s.observeHost(ctx, spec)
	if readErr != nil || final.groupConflict != "" || final.userConflict != "" || !final.group || !final.user {
		return s.finishUncertain(ctx, spec, gen, op, completed, "smbpasswd effect was issued but the complete Unix/passdb state is not observable", readErr)
	}
	if final.passdb {
		completed = append(completed, "passdb-entry")
	}
	if callErr != nil {
		if final.passdb {
			return s.finishUncertain(ctx, spec, gen, op, completed, "smbpasswd returned without a success acknowledgement but passdb now contains the account; password result is uncertain", callErr)
		}
		return s.finishWriteFailure(ctx, spec, gen, op, priorState, completed, callErr, "smbpasswd did not create a passdb entry")
	}
	if !final.passdb {
		return s.finishUncertain(ctx, spec, gen, op, completed, "smbpasswd acknowledged but pdbedit did not observe the account", nil)
	}
	if err := s.ledger.SettleIntent(ctx, spec.UID, gen, op, recorded, AccountOutcomeSucceeded, "host Unix binding and Samba passdb entry observed after credential ACK"); err != nil {
		return uncertainReceipt(gen, completed, "host state was observed but effect settlement/readback failed", op), nil
	}
	return AccountReceipt{State: recorded, Acked: true, Generation: gen, Operation: op, Outcome: AccountOutcomeSucceeded,
		Completed: completed, Detail: "Unix group/user and Samba passdb account were observed"}, nil
}

type hostAccountObservation struct {
	group, user, passdb         bool
	groupConflict, userConflict string
}

func (s *Sync) observeHost(ctx context.Context, spec AccountSpec) (hostAccountObservation, error) {
	var o hostAccountObservation
	groupLookup := s.osGroupBinding
	if groupLookup == nil {
		groupLookup = lookupOSGroupBinding
	}
	userLookup := s.osUserBinding
	if userLookup == nil {
		userLookup = lookupOSUserBinding
	}
	var known bool
	o.group, known, o.groupConflict = groupLookup(spec.Username, spec.GID)
	if !known {
		return o, errs.E(errs.CodeInternal, "smb account: Unix group binding is unreadable; refusing host mutation")
	}
	o.user, known, o.userConflict = userLookup(spec)
	if !known {
		return o, errs.E(errs.CodeInternal, "smb account: Unix user binding is unreadable; refusing host mutation")
	}
	var err error
	o.passdb, known, err = s.lookupPassdbEntry(ctx, spec)
	if err != nil || !known {
		if err == nil {
			err = errs.E(errs.CodeInternal, "smb account: passdb presence is unprovable")
		}
		return o, err
	}
	return o, nil
}

func (s *Sync) lookupPassdbEntry(ctx context.Context, spec AccountSpec) (bool, bool, error) {
	if s.privileged != nil {
		raw, err := s.privileged.Call(ctx, helper.ActionSMBPasswdList, helper.SMBPasswdListPayload{ConfigPath: spec.ConfigPath})
		if err != nil {
			return false, false, err
		}
		var names []string
		if err := json.Unmarshal(raw, &names); err != nil {
			return false, false, errs.E(errs.CodeInternal, "smb account: helper returned malformed pdbedit name list")
		}
		for _, name := range names {
			if name == spec.Username {
				return true, true, nil
			}
		}
		return false, true, nil
	}
	return s.lookupPassdbEntryDirect(ctx, spec)
}

func (s *Sync) lookupPassdbStatus(ctx context.Context, spec AccountSpec) (present, enabled, known bool, err error) {
	if s.privileged == nil {
		present, known, err = s.lookupPassdbEntryDirect(ctx, spec)
		return present, present, known, err
	}
	raw, err := s.privileged.Call(ctx, helper.ActionSMBPasswdList, helper.SMBPasswdListPayload{ConfigPath: spec.ConfigPath})
	if err != nil {
		return false, false, false, err
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return false, false, false, errs.E(errs.CodeInternal, "smb account: helper returned malformed pdbedit account list")
	}
	found := false
	for _, name := range names {
		if name == spec.Username {
			found = true
			break
		}
	}
	if !found {
		return false, false, true, nil
	}
	statusRaw, err := s.privileged.Call(ctx, helper.ActionSMBPasswdStatus,
		helper.SMBPasswdStatusPayload{ConfigPath: spec.ConfigPath, Name: spec.Username})
	if err != nil {
		return false, false, false, err
	}
	var status helper.SMBPasswdStatus
	if err := json.Unmarshal(statusRaw, &status); err != nil || status.Name != spec.Username {
		return false, false, false, errs.E(errs.CodeInternal, "smb account: helper returned malformed or mismatched pdbedit status")
	}
	return true, status.Enabled, true, nil
}

func (s *Sync) lookupPassdbEntryDirect(ctx context.Context, spec AccountSpec) (bool, bool, error) {
	if s.passdbEntry != nil {
		return s.passdbEntry(ctx, spec)
	}
	return false, false, errs.E(errs.CodeInternal, "smb account: passdb observer is not configured")
}

func (s *Sync) precheckAccountActions(ctx context.Context) error {
	if s.privileged != nil {
		if e, ok := s.privileged.(interface {
			Types(context.Context) ([]string, error)
		}); ok {
			types, err := e.Types(ctx)
			if err != nil {
				return err
			}
			for _, action := range []string{helper.ActionSMBUnixGroupAdd, helper.ActionSMBUnixUserAdd, helper.ActionSMBPasswdList, helper.ActionSMBPasswdStatus, helper.ActionSMBPasswdAdd, helper.ActionSMBPasswdReset, helper.ActionSMBPasswdDisable, helper.ActionSMBPasswdEnable, helper.ActionSMBPasswdWithdraw} {
				if !contains(types, action) {
					return errs.E(errs.CodeInternal, "smb account: required privileged helper action is unavailable", "action", action)
				}
			}
		}
		return nil
	}
	for _, class := range []string{ClassGroupAdd, ClassUserAdd, ClassPasswdSet, ClassPasswdList} {
		if s.classRegistered == nil || !s.classRegistered(class) {
			return classAbsent(class)
		}
	}
	return nil
}

// SetEnabled toggles Samba authentication while preserving the Unix identity
// binding. It is intentionally helper-only because the supported production
// path must run with the same SO_PEERCRED authorization as credential supply.
func (s *Sync) SetEnabled(ctx context.Context, spec AccountSpec, enabled bool) (AccountReceipt, error) {
	if err := spec.Validate(); err != nil {
		return AccountReceipt{}, err
	}
	if s.privileged == nil {
		return AccountReceipt{}, errs.E(errs.CodeUnsupported, "smb account: lifecycle actions require the privileged helper")
	}
	unlock := s.locks.lock(spec.UID)
	defer unlock()
	if err := s.precheckAccountActions(ctx); err != nil {
		return AccountReceipt{}, err
	}
	obs, err := s.observeHost(ctx, spec)
	if err != nil {
		return AccountReceipt{}, err
	}
	if obs.groupConflict != "" || obs.userConflict != "" {
		return AccountReceipt{}, identityConflict(spec, firstNonEmpty(obs.groupConflict, obs.userConflict))
	}
	present, observedEnabled, known, err := s.lookupPassdbStatus(ctx, spec)
	if err != nil || !known {
		return AccountReceipt{}, errs.E(errs.CodeInternal, "smb account: Samba passdb state cannot be observed")
	}
	effect, effectPresent, err := s.ledger.Effect(ctx, spec.UID)
	if err != nil {
		return AccountReceipt{}, gateUnreadable(spec, err)
	}
	if effectPresent && effect.Outcome == AccountOutcomeUncertain && effect.Operation != "" {
		wantDisabled := effect.Operation == AccountOperationDisable
		if effect.Operation == AccountOperationDisable || effect.Operation == AccountOperationEnable {
			if present && observedEnabled == !wantDisabled {
				state := AccountEstablished
				if wantDisabled {
					state = AccountDisabled
				}
				if settleErr := s.ledger.SettleIntent(ctx, spec.UID, effect.Generation, effect.Operation, state, AccountOutcomeSucceeded,
					"recovered by observing Samba account enabled state"); settleErr != nil {
					return uncertainReceipt(effect.Generation, []string{"passdb-state"}, "observed lifecycle effect could not be settled"), nil
				}
				return AccountReceipt{State: state, Generation: effect.Generation, Outcome: AccountOutcomeSucceeded,
					Completed: []string{"passdb-state"}, Detail: "previous lifecycle effect recovered by observation"}, nil
			}
		}
		return uncertainReceipt(effect.Generation, observedCompleted(obs), "prior "+string(effect.Operation)+" effect remains unresolved; observed current passdb state and refused a blind retry"), nil
	}
	if !obs.user || !obs.group || !present {
		return AccountReceipt{}, errs.E(errs.CodePreconditionRequired, "smb account: exact Unix identity and Samba account must be observed before toggling authentication")
	}
	want := AccountEstablished
	operation := AccountOperationEnable
	if !enabled {
		want = AccountDisabled
		operation = AccountOperationDisable
	}
	if observedEnabled == enabled {
		return AccountReceipt{State: want, Generation: effect.Generation, Outcome: AccountOutcomeSucceeded,
			Completed: []string{"passdb-state"}, Detail: "requested Samba account state was already observed"}, nil
	}
	gen, err := s.ledger.BeginIntent(ctx, spec.UID, operation)
	if err != nil {
		return AccountReceipt{}, err
	}
	action := helper.ActionSMBPasswdDisable
	if enabled {
		action = helper.ActionSMBPasswdEnable
	}
	_, callErr := s.privileged.Call(ctx, action, helper.SMBPasswdPayload{ConfigPath: spec.ConfigPath, Name: spec.Username})
	finalPresent, finalEnabled, finalKnown, observeErr := s.lookupPassdbStatus(ctx, spec)
	if observeErr != nil || !finalKnown {
		return s.finishUncertain(ctx, spec, gen, operation, []string{"unix-group", "unix-user"}, "Samba enable/disable was issued but passdb state could not be observed", observeErr)
	}
	if finalPresent && finalEnabled == enabled {
		if err := s.ledger.SettleIntent(ctx, spec.UID, gen, operation, want, AccountOutcomeSucceeded, "Samba enabled state observed after helper ACK"); err != nil {
			return uncertainReceipt(gen, []string{"unix-group", "unix-user", "passdb-state"}, "observed Samba state could not be settled"), nil
		}
		return AccountReceipt{State: want, Acked: callErr == nil, Generation: gen, Outcome: AccountOutcomeSucceeded,
			Completed: []string{"unix-group", "unix-user", "passdb-state"}, Detail: "Samba account state observed after helper action"}, nil
	}
	if callErr != nil && !finalPresent {
		return s.finishWriteFailure(ctx, spec, gen, operation, effect.State, []string{"unix-group", "unix-user"}, callErr, "Samba account disappeared during enable/disable")
	}
	return s.finishUncertain(ctx, spec, gen, operation, []string{"unix-group", "unix-user"}, "Samba account did not reach the requested enabled state", callErr)
}

// Withdraw removes only the Samba passdb credential. The Unix identity and
// its numeric binding remain as a tombstone-capable subject for later recovery.
func (s *Sync) Withdraw(ctx context.Context, spec AccountSpec) (AccountReceipt, error) {
	if err := spec.Validate(); err != nil {
		return AccountReceipt{}, err
	}
	if s.privileged == nil {
		return AccountReceipt{}, errs.E(errs.CodeUnsupported, "smb account: lifecycle actions require the privileged helper")
	}
	unlock := s.locks.lock(spec.UID)
	defer unlock()
	if err := s.precheckAccountActions(ctx); err != nil {
		return AccountReceipt{}, err
	}
	obs, err := s.observeHost(ctx, spec)
	if err != nil {
		return AccountReceipt{}, err
	}
	if obs.groupConflict != "" || obs.userConflict != "" {
		return AccountReceipt{}, identityConflict(spec, firstNonEmpty(obs.groupConflict, obs.userConflict))
	}
	present, _, known, err := s.lookupPassdbStatus(ctx, spec)
	if err != nil || !known {
		return AccountReceipt{}, errs.E(errs.CodeInternal, "smb account: Samba passdb state cannot be observed")
	}
	effect, effectPresent, err := s.ledger.Effect(ctx, spec.UID)
	if err != nil {
		return AccountReceipt{}, gateUnreadable(spec, err)
	}
	if effectPresent && effect.Outcome == AccountOutcomeUncertain && effect.Operation != "" {
		if effect.Operation == AccountOperationWithdraw && !present {
			if err := s.ledger.SettleIntent(ctx, spec.UID, effect.Generation, effect.Operation, AccountWithdrawn,
				AccountOutcomeSucceeded, "recovered by observing passdb account absence"); err != nil {
				return uncertainReceipt(effect.Generation, []string{"passdb-absent"}, "withdrawal was observed but could not be settled"), nil
			}
			return AccountReceipt{State: AccountWithdrawn, Generation: effect.Generation, Outcome: AccountOutcomeSucceeded,
				Completed: []string{"passdb-absent"}, Detail: "previous withdrawal recovered by observation"}, nil
		}
		return uncertainReceipt(effect.Generation, observedCompleted(obs), "prior "+string(effect.Operation)+" effect remains unresolved; observed host state and refused a blind retry"), nil
	}
	if !present {
		gen, err := s.ledger.BeginIntent(ctx, spec.UID, AccountOperationWithdraw)
		if err != nil {
			return AccountReceipt{}, err
		}
		if err := s.ledger.SettleIntent(ctx, spec.UID, gen, AccountOperationWithdraw, AccountWithdrawn,
			AccountOutcomeSucceeded, "Samba passdb account absence observed before withdrawal"); err != nil {
			return uncertainReceipt(gen, []string{"passdb-absent"}, "observed absence could not be durably settled"), nil
		}
		return AccountReceipt{State: AccountWithdrawn, Generation: gen, Outcome: AccountOutcomeSucceeded,
			Completed: []string{"passdb-absent"}, Detail: "Samba passdb account absence observed"}, nil
	}
	gen, err := s.ledger.BeginIntent(ctx, spec.UID, AccountOperationWithdraw)
	if err != nil {
		return AccountReceipt{}, err
	}
	_, callErr := s.privileged.Call(ctx, helper.ActionSMBPasswdWithdraw,
		helper.SMBPasswdPayload{ConfigPath: spec.ConfigPath, Name: spec.Username})
	finalPresent, _, finalKnown, observeErr := s.lookupPassdbStatus(ctx, spec)
	if observeErr != nil || !finalKnown {
		return s.finishUncertain(ctx, spec, gen, AccountOperationWithdraw, []string{"unix-group", "unix-user"}, "Samba withdrawal was issued but passdb could not be read back", observeErr)
	}
	if !finalPresent {
		if err := s.ledger.SettleIntent(ctx, spec.UID, gen, AccountOperationWithdraw, AccountWithdrawn,
			AccountOutcomeSucceeded, "Samba passdb account absence observed after withdrawal"); err != nil {
			return uncertainReceipt(gen, []string{"unix-group", "unix-user", "passdb-absent"}, "observed withdrawal could not be settled"), nil
		}
		return AccountReceipt{State: AccountWithdrawn, Acked: callErr == nil, Generation: gen, Outcome: AccountOutcomeSucceeded,
			Completed: []string{"unix-group", "unix-user", "passdb-absent"}, Detail: "SMB credential withdrawn; Unix identity binding retained"}, nil
	}
	if callErr != nil {
		return s.finishWriteFailure(ctx, spec, gen, AccountOperationWithdraw, effect.State,
			[]string{"unix-group", "unix-user", "passdb-entry"}, callErr, "Samba passdb withdrawal failed")
	}
	return s.finishUncertain(ctx, spec, gen, AccountOperationWithdraw, []string{"unix-group", "unix-user", "passdb-entry"}, "smbpasswd acknowledged but passdb entry remains", nil)
}

func (s *Sync) writeGroup(ctx context.Context, spec AccountSpec) error {
	if s.privileged != nil {
		_, err := s.privileged.Call(ctx, helper.ActionSMBUnixGroupAdd, helper.SMBUnixGroupPayload{Name: spec.Username, GID: spec.GID})
		return err
	}
	res, err := s.run(ctx, ClassGroupAdd, GroupaddArgs(spec.Username, spec.GID), nil)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return legDefiniteFailure(ClassGroupAdd, res, nil)
	}
	return nil
}

func (s *Sync) writeUser(ctx context.Context, spec AccountSpec) error {
	if s.privileged != nil {
		_, err := s.privileged.Call(ctx, helper.ActionSMBUnixUserAdd, helper.SMBUnixUserPayload{Name: spec.Username, UID: spec.UID, GID: spec.GID})
		return err
	}
	res, err := s.run(ctx, ClassUserAdd, UseraddArgs(spec.Username, spec.UID, spec.GID), nil)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return legDefiniteFailure(ClassUserAdd, res, nil)
	}
	return nil
}

func (s *Sync) writePassword(ctx context.Context, spec AccountSpec, password []byte, add bool) error {
	if s.privileged != nil {
		action := helper.ActionSMBPasswdReset
		if add {
			action = helper.ActionSMBPasswdAdd
		}
		payload := helper.SMBPasswdPayload{ConfigPath: spec.ConfigPath, Name: spec.Username, Password: bytesClone(password)}
		defer clear(payload.Password)
		_, err := s.privileged.Call(ctx, action, payload)
		return err
	}
	stdin := append(append(bytesClone(password), '\n'), password...)
	stdin = append(stdin, '\n')
	defer clear(stdin)
	args := SmbpasswdSetArgs(spec.ConfigPath, spec.Username, add)
	res, err := s.runStdin(ctx, ClassPasswdSet, args, nil, stdin)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return legDefiniteFailure(ClassPasswdSet, res, nil)
	}
	if !res.StdinComplete {
		return errs.E(executil.CodeUncertain, "smb account: smbpasswd exited 0 without confirmed full stdin delivery")
	}
	return nil
}

func (s *Sync) finishWriteFailure(ctx context.Context, spec AccountSpec, gen int64, op AccountOperation, prior AccountState, completed []string, cause error, detail string) (AccountReceipt, error) {
	obs, observeErr := s.observeHost(ctx, spec)
	if observeErr != nil {
		return s.finishUncertain(ctx, spec, gen, op, completed, detail+"; post-failure observation failed", observeErr)
	}
	if obs.groupConflict != "" || obs.userConflict != "" {
		return s.finishUncertain(ctx, spec, gen, op, completed, detail+"; host identity binding conflicts", nil)
	}
	if obs.group {
		completed = appendUnique(completed, "unix-group")
	}
	if obs.user {
		completed = appendUnique(completed, "unix-user")
	}
	if obs.passdb {
		completed = appendUnique(completed, "passdb-entry")
	}
	if unobservableLeg(cause) {
		return s.finishUncertain(ctx, spec, gen, op, completed, detail+"; host effect was unobservable", cause)
	}
	if err := s.ledger.SettleIntent(ctx, spec.UID, gen, op, prior, AccountOutcomeFailed, detail+": "+causeCode(cause)); err != nil {
		return uncertainReceipt(gen, completed, "failure observed but effect settlement failed"), nil
	}
	if cause == nil {
		cause = errs.E(errs.CodeInternal, "smb account: "+detail)
	}
	return AccountReceipt{State: prior, Generation: gen, Operation: op, Outcome: AccountOutcomeFailed, Completed: completed, Detail: detail, Err: cause}, cause
}

func (s *Sync) finishUncertain(ctx context.Context, spec AccountSpec, gen int64, op AccountOperation, completed []string, detail string, cause error) (AccountReceipt, error) {
	if cause != nil {
		detail += ": " + causeCode(cause)
	}
	if err := s.ledger.SettleIntent(ctx, spec.UID, gen, op, AccountUncertain, AccountOutcomeUncertain, detail); err != nil {
		detail += "; durable uncertainty settlement failed"
	}
	return uncertainReceipt(gen, completed, detail, op), nil
}

func uncertainReceipt(gen int64, completed []string, detail string, operation ...AccountOperation) AccountReceipt {
	receipt := AccountReceipt{State: AccountUncertain, Generation: gen, Outcome: AccountOutcomeUncertain, Completed: completed, Detail: detail}
	if len(operation) > 0 {
		receipt.Operation = operation[0]
	}
	return receipt
}

func observedCompleted(o hostAccountObservation) []string {
	var out []string
	if o.group {
		out = append(out, "unix-group")
	}
	if o.user {
		out = append(out, "unix-user")
	}
	if o.passdb {
		out = append(out, "passdb-entry")
	}
	return out
}

func appendUnique(values []string, v string) []string {
	if contains(values, v) {
		return values
	}
	return append(values, v)
}
func contains(values []string, v string) bool {
	for _, value := range values {
		if value == v {
			return true
		}
	}
	return false
}
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
func identityConflict(spec AccountSpec, why string) error {
	return errs.E(errs.CodeVersionConflict, "smb account: refusing conflicting host identity binding: "+why, "username", spec.Username)
}
func safeReason(err error) string {
	if err == nil {
		return "unknown"
	}
	return causeCode(err)
}

func bytesClone(b []byte) []byte { return append([]byte(nil), b...) }
