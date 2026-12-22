// Package targetcli implements the blockshare Backend contract for the LIO
// iSCSI target (naslo-ndrn). Privileged configfs work and persistence are
// performed only through the closed nas-helper targetcli action family; this
// package does not invoke targetcli or interpret its output. Kernel word
// forms, conflict shapes and the explicit-save persistence semantics are
// pinned against the real binary on the nas-block golden — see
// testdata/README.md for the evidence index.
package targetcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"naslo/internal/domain/blockshare"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
)

// Caller is the narrow helper request seam used by Provider. helper.Client
// implements it; the seam keeps contract tests at the Provider/helper wire
// boundary without pretending to exercise targetcli or kernel configfs.
type Caller interface {
	Call(context.Context, string, any) (json.RawMessage, error)
}

// Provider adapts the helper's read-back facts to blockshare.Backend.
type Provider struct {
	caller Caller
}

var _ blockshare.Backend = (*Provider)(nil)

// New constructs a targetcli Provider over the installed nas-helper client.
func New(caller Caller) *Provider { return &Provider{caller: caller} }

// maxLUN is the LIO TPG LUN id range (0..16383, rtslib-pinned; iSCSI LUN 0 is
// valid — unlike nvmet, whose nsid space starts at 1).
const maxLUN = 16383

// backstoreName derives the deterministic helper backstore name from the
// resolved volume's storage-side identity: naslo- prefixed safe configfs
// token (helper-validated). Truncation to 64 bytes does NOT by itself
// rule out two distinct UIDs collapsing to one name — the read-back
// verify is the guarantee: a backstore whose recorded backing path
// disagrees with this volume's is a typed refusal, never a silent reuse
// (naslo-cgfb7 注释如实化).
var unsafeToken = regexp.MustCompile(`[^a-z0-9_-]+`)

func backstoreName(uid string) string {
	name := "naslo-" + unsafeToken.ReplaceAllString(strings.ToLower(uid), "-")
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}

func (p *Provider) Probe(ctx context.Context) (blockshare.ProbeFacts, error) {
	var result helper.TargetcliProbeResult
	if err := p.call(ctx, helper.ActionTargetcliProbe, helper.TargetcliEmptyPayload{}, &result); err != nil {
		return blockshare.ProbeFacts{}, err
	}
	return blockshare.ProbeFacts{Present: result.Available, Detail: result.Detail}, nil
}

func (p *Provider) CreateTarget(ctx context.Context, name string) (blockshare.TargetFacts, error) {
	if err := validateIQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	facts, err := p.targetAction(ctx, helper.ActionTargetcliTargetCreate, helper.TargetcliIQNPayload{IQN: name}, name,
		func(f blockshare.TargetFacts) bool { return f.Present })
	if err != nil {
		return blockshare.TargetFacts{}, translateError(helper.ActionTargetcliTargetCreate, err)
	}
	return facts, nil
}

func (p *Provider) DestroyTarget(ctx context.Context, name string) (blockshare.TargetFacts, error) {
	if err := validateIQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	facts, err := p.targetAction(ctx, helper.ActionTargetcliTargetDestroy, helper.TargetcliIQNPayload{IQN: name}, name,
		func(f blockshare.TargetFacts) bool { return !f.Present && len(f.LUNs) == 0 && len(f.ACLs) == 0 })
	if err != nil {
		return blockshare.TargetFacts{}, translateError(helper.ActionTargetcliTargetDestroy, err)
	}
	return facts, nil
}

func (p *Provider) MapLUN(ctx context.Context, name string, lun blockshare.LUNID, backing blockshare.ResolvedVolume) (blockshare.TargetFacts, error) {
	if err := validateIQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	if lun < 0 || uint64(lun) > maxLUN {
		return blockshare.TargetFacts{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("LIO lun id must be between 0 and %d", maxLUN), "lun", fmt.Sprint(lun))
	}
	if !backing.Kind.Valid() || backing.Path == "" {
		return blockshare.TargetFacts{}, errs.E(errs.CodeSchemaInvalid, "targetcli backing kind and path are required", "kind", string(backing.Kind))
	}
	payload := helper.TargetcliLunPayload{
		IQN:     name,
		LUN:     uint32(lun),
		Backing: backing.Path,
		Kind:    string(backing.Kind),
		Name:    backstoreName(backing.UID),
	}
	facts, err := p.targetAction(ctx, helper.ActionTargetcliLunMap, payload, name, func(f blockshare.TargetFacts) bool {
		if !f.Present {
			return false
		}
		for _, item := range f.LUNs {
			if item.LUN == lun && item.Backing == backing.Path {
				return true
			}
		}
		return false
	})
	if err != nil {
		return blockshare.TargetFacts{}, translateError(helper.ActionTargetcliLunMap, err)
	}
	return facts, nil
}

func (p *Provider) UnmapLUN(ctx context.Context, name string, lun blockshare.LUNID) (blockshare.TargetFacts, error) {
	if err := validateIQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	if lun < 0 || uint64(lun) > maxLUN {
		return blockshare.TargetFacts{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("LIO lun id must be between 0 and %d", maxLUN), "lun", fmt.Sprint(lun))
	}
	payload := helper.TargetcliLunPayload{IQN: name, LUN: uint32(lun)}
	facts, err := p.targetAction(ctx, helper.ActionTargetcliLunUnmap, payload, name, func(f blockshare.TargetFacts) bool {
		if !f.Present {
			return false
		}
		for _, item := range f.LUNs {
			if item.LUN == lun {
				return false
			}
		}
		return true
	})
	if err != nil {
		return blockshare.TargetFacts{}, translateError(helper.ActionTargetcliLunUnmap, err)
	}
	return facts, nil
}

func (p *Provider) GrantInitiator(ctx context.Context, name, initiator string) (blockshare.TargetFacts, error) {
	if err := validateIQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	if err := blockshare.ValidateInitiator(initiator, blockshare.ProtocolISCSI); err != nil {
		return blockshare.TargetFacts{}, err
	}
	payload := helper.TargetcliInitiatorPayload{IQN: name, Initiator: initiator}
	facts, err := p.targetAction(ctx, helper.ActionTargetcliInitiatorGrant, payload, name,
		func(f blockshare.TargetFacts) bool { return f.Present && f.HasInitiator(initiator) })
	if err != nil {
		return blockshare.TargetFacts{}, translateError(helper.ActionTargetcliInitiatorGrant, err)
	}
	return facts, nil
}

func (p *Provider) RevokeInitiator(ctx context.Context, name, initiator string) (blockshare.TargetFacts, error) {
	if err := validateIQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	if err := blockshare.ValidateInitiator(initiator, blockshare.ProtocolISCSI); err != nil {
		return blockshare.TargetFacts{}, err
	}
	payload := helper.TargetcliInitiatorPayload{IQN: name, Initiator: initiator}
	facts, err := p.targetAction(ctx, helper.ActionTargetcliInitiatorRevoke, payload, name,
		func(f blockshare.TargetFacts) bool { return f.Present && !f.HasInitiator(initiator) })
	if err != nil {
		return blockshare.TargetFacts{}, translateError(helper.ActionTargetcliInitiatorRevoke, err)
	}
	return facts, nil
}

func (p *Provider) Observe(ctx context.Context, name string) (blockshare.TargetFacts, error) {
	if err := validateIQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	return p.targetAction(ctx, helper.ActionTargetcliTargetObserve, helper.TargetcliIQNPayload{IQN: name}, name, nil)
}

func (p *Provider) targetAction(ctx context.Context, action string, payload any, wantIQN string, verify func(blockshare.TargetFacts) bool) (blockshare.TargetFacts, error) {
	var wire helper.TargetcliTargetFacts
	if err := p.call(ctx, action, payload, &wire); err != nil {
		var malformed *malformedResultError
		if verify != nil && errors.As(err, &malformed) {
			return blockshare.TargetFacts{}, fmt.Errorf("%w: %s", blockshare.ErrUncertain, err)
		}
		err = translateError(action, err)
		if verify != nil && !isKnownOutcome(err) && !isTypedRefusal(err) {
			return blockshare.TargetFacts{}, fmt.Errorf("%w: helper call for %s did not return a typed outcome: %v", blockshare.ErrUncertain, action, err)
		}
		return blockshare.TargetFacts{}, err
	}
	if wire.IQN != wantIQN {
		return blockshare.TargetFacts{}, fmt.Errorf("%w: targetcli helper read back IQN %q for requested %q", blockshare.ErrUncertain, wire.IQN, wantIQN)
	}
	result := blockshare.TargetFacts{Name: wire.IQN, Present: wire.Present}
	if !wire.Present && (len(wire.LUNs) != 0 || len(wire.ACLs) != 0) {
		return blockshare.TargetFacts{}, fmt.Errorf("%w: absent LIO target carried child facts", blockshare.ErrUncertain)
	}
	seenLUN := make(map[uint32]struct{}, len(wire.LUNs))
	for _, item := range wire.LUNs {
		if item.LUN > maxLUN {
			return blockshare.TargetFacts{}, fmt.Errorf("%w: targetcli helper returned out-of-range lun id %d", blockshare.ErrUncertain, item.LUN)
		}
		if _, duplicate := seenLUN[item.LUN]; duplicate {
			return blockshare.TargetFacts{}, fmt.Errorf("%w: targetcli helper returned duplicate lun id %d", blockshare.ErrUncertain, item.LUN)
		}
		seenLUN[item.LUN] = struct{}{}
		result.LUNs = append(result.LUNs, blockshare.LUNFact{LUN: blockshare.LUNID(item.LUN), Backing: item.Backing})
	}
	seenACL := make(map[string]struct{}, len(wire.ACLs))
	for _, initiator := range wire.ACLs {
		if err := blockshare.ValidateInitiator(initiator, blockshare.ProtocolISCSI); err != nil {
			return blockshare.TargetFacts{}, fmt.Errorf("%w: targetcli helper returned invalid initiator IQN: %v", blockshare.ErrUncertain, err)
		}
		if _, duplicate := seenACL[initiator]; duplicate {
			return blockshare.TargetFacts{}, fmt.Errorf("%w: targetcli helper returned duplicate initiator IQN %q", blockshare.ErrUncertain, initiator)
		}
		seenACL[initiator] = struct{}{}
		result.ACLs = append(result.ACLs, initiator)
	}
	if verify != nil && !verify(result) {
		return blockshare.TargetFacts{}, fmt.Errorf("%w: targetcli helper read-back did not prove %s", blockshare.ErrUncertain, action)
	}
	return result, nil
}

func (p *Provider) call(ctx context.Context, action string, payload any, out any) error {
	if p == nil || p.caller == nil {
		return errs.E(errs.CodeDependencyBlocked, "targetcli helper caller is not configured", "reason", "TARGETCLI_HELPER_UNAVAILABLE")
	}
	raw, err := p.caller.Call(ctx, action, payload)
	if err != nil {
		return err
	}
	if err := jsonx.DecodeStrict(raw, out); err != nil {
		return &malformedResultError{action: action, err: err}
	}
	return nil
}

func validateIQN(name string) error {
	protocol, err := blockshare.ValidateTargetName(name)
	if err != nil {
		return err
	}
	if protocol != blockshare.ProtocolISCSI {
		return errs.E(errs.CodeSchemaInvalid, "targetcli target name must be an IQN", "name", name)
	}
	return nil
}

func translateError(action string, err error) error {
	var typed *errs.Error
	if errors.As(err, &typed) {
		if typed.Code == helper.CodeInvocationUncertain || typed.Code == errs.CodeOperationUncertain {
			return fmt.Errorf("%w: %s", blockshare.ErrUncertain, typed.Error())
		}
		if typed.Details["reason"] == helper.ReasonTargetcliPortOccupied {
			return fmt.Errorf("%w: %s", blockshare.ErrConflictPortOccupied, typed.Error())
		}
		if typed.Details["reason"] == helper.ReasonTargetcliBackingOccupied {
			return fmt.Errorf("%w: %s", blockshare.ErrConflictBackingOccupied, typed.Error())
		}
		if action == helper.ActionTargetcliTargetCreate && typed.Code == errs.CodeAlreadyExists {
			return fmt.Errorf("%w: %s", blockshare.ErrConflictTargetExists, typed.Error())
		}
	}
	return err
}

func isTypedRefusal(err error) bool {
	var typed *errs.Error
	return errors.As(err, &typed)
}

func isKnownOutcome(err error) bool {
	return errors.Is(err, blockshare.ErrUncertain) ||
		errors.Is(err, blockshare.ErrConflictTargetExists) ||
		errors.Is(err, blockshare.ErrConflictPortOccupied) ||
		errors.Is(err, blockshare.ErrConflictBackingOccupied)
}

type malformedResultError struct {
	action string
	err    error
}

func (e *malformedResultError) Error() string {
	return fmt.Sprintf("targetcli helper returned malformed %s result: %v", e.action, e.err)
}

func (e *malformedResultError) Unwrap() error { return e.err }
