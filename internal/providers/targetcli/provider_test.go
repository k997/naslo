package targetcli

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
// simulate targetcli stdout, configfs attributes, or a kernel target — the
// kernel word forms are pinned in internal/helper (fake configfs) and on the
// VM golden (testdata/); this double pins the Provider's wire behavior.
type helperDouble struct {
	mu       sync.Mutex
	targets  map[string]helper.TargetcliTargetFacts
	nextErr  error
	lastIQN  string
	lastVerb string
}

func newHelperDouble() *helperDouble {
	return &helperDouble{targets: make(map[string]helper.TargetcliTargetFacts)}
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
	case helper.ActionTargetcliProbe:
		result = helper.TargetcliProbeResult{Available: true, Persistence: "snapshot-only"}
	case helper.ActionTargetcliTargetCreate:
		p := payload.(helper.TargetcliIQNPayload)
		d.lastIQN = p.IQN
		if _, exists := d.targets[p.IQN]; exists {
			return nil, errs.E(errs.CodeAlreadyExists, "target exists")
		}
		facts := helper.TargetcliTargetFacts{IQN: p.IQN, Present: true}
		d.targets[p.IQN] = facts
		result = facts
	case helper.ActionTargetcliTargetDestroy:
		p := payload.(helper.TargetcliIQNPayload)
		d.lastIQN = p.IQN
		facts, exists := d.targets[p.IQN]
		if !exists {
			return nil, errs.E(errs.CodeNotFound, "target absent")
		}
		if len(facts.LUNs) != 0 || len(facts.ACLs) != 0 {
			return nil, errs.E(errs.CodeDependencyBlocked, "target has children")
		}
		delete(d.targets, p.IQN)
		result = helper.TargetcliTargetFacts{IQN: p.IQN}
	case helper.ActionTargetcliTargetObserve:
		p := payload.(helper.TargetcliIQNPayload)
		d.lastIQN = p.IQN
		facts, exists := d.targets[p.IQN]
		if !exists {
			facts = helper.TargetcliTargetFacts{IQN: p.IQN}
		}
		result = facts
	case helper.ActionTargetcliLunMap:
		p := payload.(helper.TargetcliLunPayload)
		d.lastIQN = p.IQN
		facts, exists := d.targets[p.IQN]
		if !exists {
			return nil, errs.E(errs.CodeNotFound, "target absent")
		}
		for _, item := range facts.LUNs {
			if item.LUN == p.LUN {
				return nil, errs.E(errs.CodeAlreadyExists, "lun id exists")
			}
		}
		for _, target := range d.targets {
			for _, item := range target.LUNs {
				if item.Backing == p.Backing {
					return nil, errs.E(errs.CodeAlreadyExists, "backing occupied", "reason", helper.ReasonTargetcliBackingOccupied)
				}
			}
		}
		facts.LUNs = append(facts.LUNs, helper.TargetcliLUNFact{LUN: p.LUN, Backing: p.Backing})
		d.targets[p.IQN] = facts
		result = facts
	case helper.ActionTargetcliLunUnmap:
		p := payload.(helper.TargetcliLunPayload)
		d.lastIQN = p.IQN
		facts, exists := d.targets[p.IQN]
		if !exists {
			return nil, errs.E(errs.CodeNotFound, "target absent")
		}
		found := false
		kept := facts.LUNs[:0]
		for _, item := range facts.LUNs {
			if item.LUN == p.LUN {
				found = true
				continue
			}
			kept = append(kept, item)
		}
		if !found {
			return nil, errs.E(errs.CodeNotFound, "lun absent")
		}
		facts.LUNs = kept
		d.targets[p.IQN] = facts
		result = facts
	case helper.ActionTargetcliInitiatorGrant:
		p := payload.(helper.TargetcliInitiatorPayload)
		d.lastIQN = p.IQN
		facts, exists := d.targets[p.IQN]
		if !exists {
			return nil, errs.E(errs.CodeNotFound, "target absent")
		}
		for _, host := range facts.ACLs {
			if host == p.Initiator {
				return nil, errs.E(errs.CodeAlreadyExists, "initiator already granted")
			}
		}
		facts.ACLs = append(facts.ACLs, p.Initiator)
		d.targets[p.IQN] = facts
		result = facts
	case helper.ActionTargetcliInitiatorRevoke:
		p := payload.(helper.TargetcliInitiatorPayload)
		d.lastIQN = p.IQN
		facts, exists := d.targets[p.IQN]
		if !exists {
			return nil, errs.E(errs.CodeNotFound, "target absent")
		}
		found := false
		kept := facts.ACLs[:0]
		for _, host := range facts.ACLs {
			if host == p.Initiator {
				found = true
				continue
			}
			kept = append(kept, host)
		}
		if !found {
			return nil, errs.E(errs.CodeNotFound, "initiator not granted")
		}
		facts.ACLs = kept
		d.targets[p.IQN] = facts
		result = facts
	default:
		return nil, fmt.Errorf("unexpected helper action %q", action)
	}
	raw, err := json.Marshal(result)
	return raw, err
}

func TestBlockshareBackendContractAtHelperBoundary(t *testing.T) {
	blocksharetest.RunISCSIProviderContract(t, func() blockshare.Backend {
		return New(newHelperDouble())
	})
}

func TestProviderPassesIQNThroughUnchanged(t *testing.T) {
	double := newHelperDouble()
	provider := New(double)
	want := "iqn.2026-01.org.naslo.contract:disk"
	if _, err := provider.CreateTarget(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	if double.lastVerb != helper.ActionTargetcliTargetCreate || double.lastIQN != want {
		t.Fatalf("helper request = (%q, %q), want (%q, %q)", double.lastVerb, double.lastIQN, helper.ActionTargetcliTargetCreate, want)
	}
}

func TestProviderMapsHelperConflictAndUncertainCodes(t *testing.T) {
	name := "iqn.2026-01.org.naslo.contract:disk"
	t.Run("port occupied", func(t *testing.T) {
		double := newHelperDouble()
		double.nextErr = errs.E(errs.CodeDependencyBlocked, "port is occupied", "reason", helper.ReasonTargetcliPortOccupied)
		_, err := New(double).CreateTarget(context.Background(), name)
		if !errors.Is(err, blockshare.ErrConflictPortOccupied) {
			t.Fatalf("CreateTarget error = %v, want ErrConflictPortOccupied", err)
		}
	})
	t.Run("backing occupied", func(t *testing.T) {
		double := newHelperDouble()
		double.nextErr = errs.E(errs.CodeAlreadyExists, "backing is occupied", "reason", helper.ReasonTargetcliBackingOccupied)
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

func TestProviderRejectsNQNNamesAndOutOfRangeLUNsBeforeHelperCall(t *testing.T) {
	double := newHelperDouble()
	provider := New(double)
	if _, err := provider.CreateTarget(context.Background(), "nqn.2014-08.org.naslo.contract:disk"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("CreateTarget(nqn) error = %v, want SCHEMA_INVALID", err)
	}
	if _, err := provider.MapLUN(context.Background(), "iqn.2026-01.org.naslo.contract:disk", 16384,
		blockshare.ResolvedVolume{Kind: blockshare.BackingBlockDevice, Path: "/dev/naslo-test"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("MapLUN(lun 16384) error = %v, want SCHEMA_INVALID", err)
	}
	if double.lastVerb != "" {
		t.Fatalf("invalid request reached helper action %q", double.lastVerb)
	}
}

func TestProviderAcceptsLUNZero(t *testing.T) {
	// iSCSI LUN 0 合法（nvmet 的 nsid 0 保留——协议范围归各 Provider 钉死）。
	double := newHelperDouble()
	provider := New(double)
	if _, err := provider.CreateTarget(context.Background(), "iqn.2026-01.org.naslo.contract:disk"); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.MapLUN(context.Background(), "iqn.2026-01.org.naslo.contract:disk", 0,
		blockshare.ResolvedVolume{UID: "vol-1", Kind: blockshare.BackingBlockDevice, Path: "/dev/naslo-test"}); err != nil {
		t.Fatalf("MapLUN(lun 0) = %v, want accepted", err)
	}
}

func TestProviderRejectsMalformedSuccessfulMutationAsUncertain(t *testing.T) {
	caller := rawCaller{raw: json.RawMessage(`{"iqn":"iqn.2026-01.org.naslo.contract:disk","present":true,"unexpected":true}`)}
	_, err := New(caller).CreateTarget(context.Background(), "iqn.2026-01.org.naslo.contract:disk")
	if !errors.Is(err, blockshare.ErrUncertain) {
		t.Fatalf("malformed mutation result = %v, want ErrUncertain", err)
	}
}

func TestProviderRequiresMutationReadbackToProveRequestedFacts(t *testing.T) {
	name := "iqn.2026-01.org.naslo.contract:disk"
	t.Run("create absent", func(t *testing.T) {
		caller := rawCaller{raw: json.RawMessage(`{"iqn":"iqn.2026-01.org.naslo.contract:disk","present":false}`)}
		_, err := New(caller).CreateTarget(context.Background(), name)
		if !errors.Is(err, blockshare.ErrUncertain) {
			t.Fatalf("CreateTarget false read-back = %v, want ErrUncertain", err)
		}
	})
	t.Run("map different backing", func(t *testing.T) {
		caller := rawCaller{raw: json.RawMessage(`{"iqn":"iqn.2026-01.org.naslo.contract:disk","present":true,"luns":[{"lun":1,"backing":"/srv/other.img"}]}`)}
		_, err := New(caller).MapLUN(context.Background(), name, 1,
			blockshare.ResolvedVolume{Kind: blockshare.BackingFile, Path: "/srv/requested.img"})
		if !errors.Is(err, blockshare.ErrUncertain) {
			t.Fatalf("MapLUN wrong backing read-back = %v, want ErrUncertain", err)
		}
	})
	t.Run("wrong iqn echoed", func(t *testing.T) {
		caller := rawCaller{raw: json.RawMessage(`{"iqn":"iqn.2026-01.org.naslo.contract:other","present":true}`)}
		_, err := New(caller).CreateTarget(context.Background(), name)
		if !errors.Is(err, blockshare.ErrUncertain) {
			t.Fatalf("wrong-IQN read-back = %v, want ErrUncertain", err)
		}
	})
}

func TestProviderDerivesDeterministicBackstoreNames(t *testing.T) {
	double := newHelperDouble()
	provider := New(double)
	if _, err := provider.CreateTarget(context.Background(), "iqn.2026-01.org.naslo.contract:disk"); err != nil {
		t.Fatal(err)
	}
	volume := blockshare.ResolvedVolume{UID: "Vol_Contract 01", Kind: blockshare.BackingFile, Path: "/srv/image"}
	if _, err := provider.MapLUN(context.Background(), "iqn.2026-01.org.naslo.contract:disk", 1, volume); err != nil {
		t.Fatal(err)
	}
	// 名字必须落在 helper 的 naslo- 安全 token 词表内（含 UID 里的空格/大写
	// 被规范化），且同一卷身份派生同一名字。
	p := helper.TargetcliLunPayload{IQN: "iqn.2026-01.org.naslo.contract:disk", LUN: 2, Backing: "/srv/other", Kind: "file", Name: backstoreName("Vol_Contract 01")}
	if _, err := provider.targetAction(context.Background(), helper.ActionTargetcliLunMap, p, p.IQN, func(f blockshare.TargetFacts) bool { return true }); err != nil {
		t.Fatalf("second map with derived name = %v", err)
	}
}

type rawCaller struct{ raw json.RawMessage }

func (c rawCaller) Call(context.Context, string, any) (json.RawMessage, error) { return c.raw, nil }
