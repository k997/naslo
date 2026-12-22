// Package nvmet implements the blockshare Backend contract for Linux nvmet.
// Privileged configfs work and persistence are performed only through the
// closed nas-helper action family; this package does not invoke nvmetcli or
// interpret its output.
package nvmet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"naslo/internal/domain/blockshare"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
)

// Caller is the narrow helper request seam used by Provider. helper.Client
// implements it; the seam keeps contract tests at the Provider/helper wire
// boundary without pretending to exercise nvmetcli or kernel configfs.
type Caller interface {
	Call(context.Context, string, any) (json.RawMessage, error)
}

// Provider adapts the helper's read-back facts to blockshare.Backend.
type Provider struct {
	caller Caller
}

var _ blockshare.Backend = (*Provider)(nil)

// New constructs an nvmet Provider over the installed nas-helper client.
func New(caller Caller) *Provider { return &Provider{caller: caller} }

func (p *Provider) Probe(ctx context.Context) (blockshare.ProbeFacts, error) {
	var result helper.NvmetProbeResult
	if err := p.call(ctx, helper.ActionNvmetProbe, helper.NvmetEmptyPayload{}, &result); err != nil {
		return blockshare.ProbeFacts{}, err
	}
	return blockshare.ProbeFacts{Present: result.Available, Detail: result.Detail}, nil
}

func (p *Provider) CreateTarget(ctx context.Context, name string) (blockshare.TargetFacts, error) {
	if err := validateNQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	facts, err := p.targetAction(ctx, helper.ActionNvmetTargetCreate, helper.NvmetNQNPayload{NQN: name}, name,
		func(f blockshare.TargetFacts) bool { return f.Present })
	if err != nil {
		return blockshare.TargetFacts{}, translateError(helper.ActionNvmetTargetCreate, err)
	}
	return facts, nil
}

func (p *Provider) DestroyTarget(ctx context.Context, name string) (blockshare.TargetFacts, error) {
	if err := validateNQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	facts, err := p.targetAction(ctx, helper.ActionNvmetTargetDestroy, helper.NvmetNQNPayload{NQN: name}, name,
		func(f blockshare.TargetFacts) bool { return !f.Present && len(f.LUNs) == 0 && len(f.ACLs) == 0 })
	if err != nil {
		return blockshare.TargetFacts{}, translateError(helper.ActionNvmetTargetDestroy, err)
	}
	return facts, nil
}

func (p *Provider) MapLUN(ctx context.Context, name string, lun blockshare.LUNID, backing blockshare.ResolvedVolume) (blockshare.TargetFacts, error) {
	if err := validateNQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	if lun <= 0 || uint64(lun) > uint64(^uint32(0)) {
		return blockshare.TargetFacts{}, errs.E(errs.CodeSchemaInvalid, "nvmet namespace id must be between 1 and 4294967295", "nsid", fmt.Sprint(lun))
	}
	if !backing.Kind.Valid() || backing.Path == "" {
		return blockshare.TargetFacts{}, errs.E(errs.CodeSchemaInvalid, "nvmet backing kind and path are required", "kind", string(backing.Kind))
	}
	payload := helper.NvmetNamespacePayload{NQN: name, NSID: uint32(lun), Backing: backing.Path, Kind: string(backing.Kind)}
	facts, err := p.targetAction(ctx, helper.ActionNvmetNamespaceMap, payload, name, func(f blockshare.TargetFacts) bool {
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
		return blockshare.TargetFacts{}, translateError(helper.ActionNvmetNamespaceMap, err)
	}
	return facts, nil
}

func (p *Provider) UnmapLUN(ctx context.Context, name string, lun blockshare.LUNID) (blockshare.TargetFacts, error) {
	if err := validateNQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	if lun <= 0 || uint64(lun) > uint64(^uint32(0)) {
		return blockshare.TargetFacts{}, errs.E(errs.CodeSchemaInvalid, "nvmet namespace id must be between 1 and 4294967295", "nsid", fmt.Sprint(lun))
	}
	payload := helper.NvmetNamespacePayload{NQN: name, NSID: uint32(lun)}
	facts, err := p.targetAction(ctx, helper.ActionNvmetNamespaceUnmap, payload, name, func(f blockshare.TargetFacts) bool {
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
		return blockshare.TargetFacts{}, translateError(helper.ActionNvmetNamespaceUnmap, err)
	}
	return facts, nil
}

func (p *Provider) GrantInitiator(ctx context.Context, name, initiator string) (blockshare.TargetFacts, error) {
	if err := validateNQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	if err := blockshare.ValidateInitiator(initiator, blockshare.ProtocolNVMeOF); err != nil {
		return blockshare.TargetFacts{}, err
	}
	payload := helper.NvmetInitiatorPayload{NQN: name, HostNQN: initiator}
	facts, err := p.targetAction(ctx, helper.ActionNvmetInitiatorGrant, payload, name,
		func(f blockshare.TargetFacts) bool { return f.Present && f.HasInitiator(initiator) })
	if err != nil {
		return blockshare.TargetFacts{}, translateError(helper.ActionNvmetInitiatorGrant, err)
	}
	return facts, nil
}

func (p *Provider) RevokeInitiator(ctx context.Context, name, initiator string) (blockshare.TargetFacts, error) {
	if err := validateNQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	if err := blockshare.ValidateInitiator(initiator, blockshare.ProtocolNVMeOF); err != nil {
		return blockshare.TargetFacts{}, err
	}
	payload := helper.NvmetInitiatorPayload{NQN: name, HostNQN: initiator}
	facts, err := p.targetAction(ctx, helper.ActionNvmetInitiatorRevoke, payload, name,
		func(f blockshare.TargetFacts) bool { return f.Present && !f.HasInitiator(initiator) })
	if err != nil {
		return blockshare.TargetFacts{}, translateError(helper.ActionNvmetInitiatorRevoke, err)
	}
	return facts, nil
}

func (p *Provider) Observe(ctx context.Context, name string) (blockshare.TargetFacts, error) {
	if err := validateNQN(name); err != nil {
		return blockshare.TargetFacts{}, err
	}
	return p.targetAction(ctx, helper.ActionNvmetTargetObserve, helper.NvmetNQNPayload{NQN: name}, name, nil)
}

func (p *Provider) targetAction(ctx context.Context, action string, payload any, wantNQN string, verify func(blockshare.TargetFacts) bool) (blockshare.TargetFacts, error) {
	var wire helper.NvmetTargetFacts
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
	if wire.NQN != wantNQN {
		return blockshare.TargetFacts{}, fmt.Errorf("%w: nvmet helper read back NQN %q for requested %q", blockshare.ErrUncertain, wire.NQN, wantNQN)
	}
	result := blockshare.TargetFacts{Name: wire.NQN, Present: wire.Present}
	if !wire.Present && (len(wire.LUNs) != 0 || len(wire.ACLs) != 0) {
		return blockshare.TargetFacts{}, fmt.Errorf("%w: absent nvmet subsystem carried child facts", blockshare.ErrUncertain)
	}
	seenNSID := make(map[uint32]struct{}, len(wire.LUNs))
	for _, item := range wire.LUNs {
		if item.NSID == 0 || uint64(item.NSID) > uint64(^uint(0)>>1) {
			return blockshare.TargetFacts{}, fmt.Errorf("%w: nvmet helper returned invalid namespace id %d", blockshare.ErrUncertain, item.NSID)
		}
		if _, duplicate := seenNSID[item.NSID]; duplicate {
			return blockshare.TargetFacts{}, fmt.Errorf("%w: nvmet helper returned duplicate namespace id %d", blockshare.ErrUncertain, item.NSID)
		}
		seenNSID[item.NSID] = struct{}{}
		result.LUNs = append(result.LUNs, blockshare.LUNFact{LUN: blockshare.LUNID(item.NSID), Backing: item.Backing})
	}
	seenACL := make(map[string]struct{}, len(wire.ACLs))
	for _, host := range wire.ACLs {
		if err := blockshare.ValidateInitiator(host, blockshare.ProtocolNVMeOF); err != nil {
			return blockshare.TargetFacts{}, fmt.Errorf("%w: nvmet helper returned invalid host NQN: %v", blockshare.ErrUncertain, err)
		}
		if _, duplicate := seenACL[host]; duplicate {
			return blockshare.TargetFacts{}, fmt.Errorf("%w: nvmet helper returned duplicate host NQN %q", blockshare.ErrUncertain, host)
		}
		seenACL[host] = struct{}{}
		result.ACLs = append(result.ACLs, host)
	}
	if verify != nil && !verify(result) {
		return blockshare.TargetFacts{}, fmt.Errorf("%w: nvmet helper read-back did not prove %s", blockshare.ErrUncertain, action)
	}
	return result, nil
}

func (p *Provider) call(ctx context.Context, action string, payload any, out any) error {
	if p == nil || p.caller == nil {
		return errs.E(errs.CodeDependencyBlocked, "nvmet helper caller is not configured", "reason", "NVMET_HELPER_UNAVAILABLE")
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

func validateNQN(name string) error {
	protocol, err := blockshare.ValidateTargetName(name)
	if err != nil {
		return err
	}
	if protocol != blockshare.ProtocolNVMeOF {
		return errs.E(errs.CodeSchemaInvalid, "nvmet target name must be an NQN", "name", name)
	}
	return nil
}

func translateError(action string, err error) error {
	var typed *errs.Error
	if errors.As(err, &typed) {
		if typed.Code == helper.CodeInvocationUncertain || typed.Code == errs.CodeOperationUncertain {
			return fmt.Errorf("%w: %s", blockshare.ErrUncertain, typed.Error())
		}
		if typed.Details["reason"] == helper.ReasonNvmetPortOccupied {
			return fmt.Errorf("%w: %s", blockshare.ErrConflictPortOccupied, typed.Error())
		}
		if typed.Details["reason"] == helper.ReasonNvmetBackingOccupied {
			return fmt.Errorf("%w: %s", blockshare.ErrConflictBackingOccupied, typed.Error())
		}
		if action == helper.ActionNvmetTargetCreate && typed.Code == errs.CodeAlreadyExists {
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
	return fmt.Sprintf("nvmet helper returned malformed %s result: %v", e.action, e.err)
}

func (e *malformedResultError) Unwrap() error { return e.err }
