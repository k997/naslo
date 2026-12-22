package nvmet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"naslo/internal/domain/blockshare"
	"naslo/internal/domain/blockshare/blocksharetest"
	"naslo/internal/errs"
	"naslo/internal/helper"
)

// helperDouble models only the typed helper action contract. It does not
// simulate nvmetcli stdout, configfs attributes, or a kernel target.
type helperDouble struct {
	mu       sync.Mutex
	targets  map[string]helper.NvmetTargetFacts
	nextErr  error
	lastNQN  string
	lastVerb string
}

func newHelperDouble() *helperDouble {
	return &helperDouble{targets: make(map[string]helper.NvmetTargetFacts)}
}

func (d *helperDouble) Call(_ context.Context, action string, payload any) (json.RawMessage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lastVerb = action
	if d.nextErr != nil {
		err := d.nextErr
		d.nextErr = nil
		return nil, err
	}
	var result any
	switch action {
	case helper.ActionNvmetProbe:
		result = helper.NvmetProbeResult{Available: true, Persistence: "snapshot-only"}
	case helper.ActionNvmetTargetCreate:
		p := payload.(helper.NvmetNQNPayload)
		d.lastNQN = p.NQN
		if _, exists := d.targets[p.NQN]; exists {
			return nil, errs.E(errs.CodeAlreadyExists, "target exists")
		}
		facts := helper.NvmetTargetFacts{NQN: p.NQN, Present: true}
		d.targets[p.NQN] = facts
		result = facts
	case helper.ActionNvmetTargetDestroy:
		p := payload.(helper.NvmetNQNPayload)
		d.lastNQN = p.NQN
		facts, exists := d.targets[p.NQN]
		if !exists {
			return nil, errs.E(errs.CodeNotFound, "target absent")
		}
		if len(facts.LUNs) != 0 || len(facts.ACLs) != 0 {
			return nil, errs.E(errs.CodeDependencyBlocked, "target has children")
		}
		delete(d.targets, p.NQN)
		result = helper.NvmetTargetFacts{NQN: p.NQN}
	case helper.ActionNvmetTargetObserve:
		p := payload.(helper.NvmetNQNPayload)
		d.lastNQN = p.NQN
		facts, exists := d.targets[p.NQN]
		if !exists {
			facts = helper.NvmetTargetFacts{NQN: p.NQN}
		}
		result = facts
	case helper.ActionNvmetNamespaceMap:
		p := payload.(helper.NvmetNamespacePayload)
		d.lastNQN = p.NQN
		facts, exists := d.targets[p.NQN]
		if !exists {
			return nil, errs.E(errs.CodeNotFound, "target absent")
		}
		for _, item := range facts.LUNs {
			if item.NSID == p.NSID {
				return nil, errs.E(errs.CodeAlreadyExists, "namespace id exists")
			}
		}
		for _, target := range d.targets {
			for _, item := range target.LUNs {
				if item.Backing == p.Backing {
					return nil, errs.E(errs.CodeAlreadyExists, "backing occupied", "reason", helper.ReasonNvmetBackingOccupied)
				}
			}
		}
		facts.LUNs = append(facts.LUNs, helper.NvmetLUNFact{NSID: p.NSID, Backing: p.Backing})
		d.targets[p.NQN] = facts
		result = facts
	case helper.ActionNvmetNamespaceUnmap:
		p := payload.(helper.NvmetNamespacePayload)
		d.lastNQN = p.NQN
		facts, exists := d.targets[p.NQN]
		if !exists {
			return nil, errs.E(errs.CodeNotFound, "target absent")
		}
		found := false
		kept := facts.LUNs[:0]
		for _, item := range facts.LUNs {
			if item.NSID == p.NSID {
				found = true
				continue
			}
			kept = append(kept, item)
		}
		if !found {
			return nil, errs.E(errs.CodeNotFound, "namespace absent")
		}
		facts.LUNs = kept
		d.targets[p.NQN] = facts
		result = facts
	case helper.ActionNvmetInitiatorGrant:
		p := payload.(helper.NvmetInitiatorPayload)
		d.lastNQN = p.NQN
		facts, exists := d.targets[p.NQN]
		if !exists {
			return nil, errs.E(errs.CodeNotFound, "target absent")
		}
		for _, host := range facts.ACLs {
			if host == p.HostNQN {
				return nil, errs.E(errs.CodeAlreadyExists, "host already allowed")
			}
		}
		facts.ACLs = append(facts.ACLs, p.HostNQN)
		d.targets[p.NQN] = facts
		result = facts
	case helper.ActionNvmetInitiatorRevoke:
		p := payload.(helper.NvmetInitiatorPayload)
		d.lastNQN = p.NQN
		facts, exists := d.targets[p.NQN]
		if !exists {
			return nil, errs.E(errs.CodeNotFound, "target absent")
		}
		found := false
		kept := facts.ACLs[:0]
		for _, host := range facts.ACLs {
			if host == p.HostNQN {
				found = true
				continue
			}
			kept = append(kept, host)
		}
		if !found {
			return nil, errs.E(errs.CodeNotFound, "host not allowed")
		}
		facts.ACLs = kept
		d.targets[p.NQN] = facts
		result = facts
	default:
		return nil, fmt.Errorf("unexpected helper action %q", action)
	}
	raw, err := json.Marshal(result)
	return raw, err
}

func TestBlockshareBackendContractAtHelperBoundary(t *testing.T) {
	blocksharetest.RunNVMeOFProviderContract(t, func() blockshare.Backend {
		return New(newHelperDouble())
	})
}

func TestProviderPassesNQNThroughUnchanged(t *testing.T) {
	double := newHelperDouble()
	provider := New(double)
	want := "nqn.2014-08.org.naslo.contract:disk"
	if _, err := provider.CreateTarget(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	if double.lastVerb != helper.ActionNvmetTargetCreate || double.lastNQN != want {
		t.Fatalf("helper request = (%q, %q), want (%q, %q)", double.lastVerb, double.lastNQN, helper.ActionNvmetTargetCreate, want)
	}
}

func TestProviderMapsHelperConflictAndUncertainCodes(t *testing.T) {
	name := "nqn.2014-08.org.naslo.contract:disk"
	t.Run("port occupied", func(t *testing.T) {
		double := newHelperDouble()
		double.nextErr = errs.E(errs.CodeDependencyBlocked, "port is occupied", "reason", helper.ReasonNvmetPortOccupied)
		_, err := New(double).CreateTarget(context.Background(), name)
		if !errors.Is(err, blockshare.ErrConflictPortOccupied) {
			t.Fatalf("CreateTarget error = %v, want ErrConflictPortOccupied", err)
		}
	})
	t.Run("backing occupied", func(t *testing.T) {
		double := newHelperDouble()
		double.nextErr = errs.E(errs.CodeAlreadyExists, "backing is occupied", "reason", helper.ReasonNvmetBackingOccupied)
		_, err := New(double).MapLUN(context.Background(), name, 1, blockshare.ResolvedVolume{Kind: blockshare.BackingFile, Path: "/srv/image"})
		if !errors.Is(err, blockshare.ErrConflictBackingOccupied) {
			t.Fatalf("MapLUN error = %v, want ErrConflictBackingOccupied", err)
		}
	})
	t.Run("uncertain outcome", func(t *testing.T) {
		double := newHelperDouble()
		double.nextErr = errs.E(helper.CodeInvocationUncertain, "save/read-back did not prove completion")
		_, err := New(double).CreateTarget(context.Background(), name)
		if !errors.Is(err, blockshare.ErrUncertain) {
			t.Fatalf("CreateTarget error = %v, want ErrUncertain", err)
		}
	})
}

func TestProviderRejectsReservedNamespaceIDBeforeHelperCall(t *testing.T) {
	double := newHelperDouble()
	_, err := New(double).MapLUN(context.Background(), "nqn.2014-08.org.naslo.contract:disk", 0,
		blockshare.ResolvedVolume{Kind: blockshare.BackingFile, Path: "/srv/image"})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("MapLUN(ns id 0) error = %v, want SCHEMA_INVALID", err)
	}
	if double.lastVerb != "" {
		t.Fatalf("invalid namespace id reached helper action %q", double.lastVerb)
	}
}

func TestProviderRejectsMalformedSuccessfulMutationAsUncertain(t *testing.T) {
	caller := rawCaller{raw: json.RawMessage(`{"nqn":"nqn.2014-08.org.naslo.contract:disk","present":true,"unexpected":true}`)}
	_, err := New(caller).CreateTarget(context.Background(), "nqn.2014-08.org.naslo.contract:disk")
	if !errors.Is(err, blockshare.ErrUncertain) {
		t.Fatalf("malformed mutation result = %v, want ErrUncertain", err)
	}
}

func TestProviderRequiresMutationReadbackToProveRequestedFacts(t *testing.T) {
	name := "nqn.2014-08.org.naslo.contract:disk"
	t.Run("create absent", func(t *testing.T) {
		caller := rawCaller{raw: json.RawMessage(`{"nqn":"nqn.2014-08.org.naslo.contract:disk","present":false}`)}
		_, err := New(caller).CreateTarget(context.Background(), name)
		if !errors.Is(err, blockshare.ErrUncertain) {
			t.Fatalf("CreateTarget false read-back = %v, want ErrUncertain", err)
		}
	})
	t.Run("map different backing", func(t *testing.T) {
		caller := rawCaller{raw: json.RawMessage(`{"nqn":"nqn.2014-08.org.naslo.contract:disk","present":true,"luns":[{"nsid":1,"backing":"/srv/other.img"}]}`)}
		_, err := New(caller).MapLUN(context.Background(), name, 1,
			blockshare.ResolvedVolume{Kind: blockshare.BackingFile, Path: "/srv/requested.img"})
		if !errors.Is(err, blockshare.ErrUncertain) {
			t.Fatalf("MapLUN wrong backing read-back = %v, want ErrUncertain", err)
		}
	})
}

type rawCaller struct{ raw json.RawMessage }

func (c rawCaller) Call(context.Context, string, any) (json.RawMessage, error) { return c.raw, nil }
