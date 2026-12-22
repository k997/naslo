package helper

// mountpoint.ensure 的词形/围栏/注册钉测(naslo-bt4m):payload 词形负例、
// 管理根围栏的封闭判定(严格根内;根本身不算)、有根/无根的注册词形
// (诚实缺席)。效应的 fd 锚定执行与读回在 mountpoint_linux_test.go。

import (
	"errors"
	"testing"

	"naslo/internal/errs"
)

func TestMountpointPayloadValidate(t *testing.T) {
	ok := MountpointPayload{Target: "/srv/spaces/tank", UID: 1000, GID: 1000}
	if err := ok.validate(); err != nil {
		t.Fatalf("valid payload refused: %v", err)
	}
	negative := []struct {
		name   string
		mutate func(*MountpointPayload)
	}{
		{"relative target", func(p *MountpointPayload) { p.Target = "srv/spaces" }},
		{"empty target", func(p *MountpointPayload) { p.Target = "" }},
		{"whitespace in target", func(p *MountpointPayload) { p.Target = "/srv/my spaces" }},
		{"negative uid", func(p *MountpointPayload) { p.UID = -1 }},
		{"negative gid", func(p *MountpointPayload) { p.GID = -1 }},
	}
	for _, c := range negative {
		t.Run(c.name, func(t *testing.T) {
			p := ok
			c.mutate(&p)
			if err := p.validate(); err == nil {
				t.Fatalf("payload accepted")
			}
		})
	}
	t.Run("negative owner is a schema refusal", func(t *testing.T) {
		p := ok
		p.UID = -1
		err := p.validate()
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
			t.Fatalf("err = %v, want %s (a negative id is a protocol shape violation)", err, errs.CodeSchemaInvalid)
		}
	})
}

func TestGateMountpointTargetFence(t *testing.T) {
	roots := []string{"/srv/spaces"}
	t.Run("strictly inside is allowed", func(t *testing.T) {
		for _, target := range []string{"/srv/spaces/tank", "/srv/spaces/a/b", "/srv/spaces/./tank"} {
			if err := gateMountpointTarget(target, roots); err != nil {
				t.Fatalf("target %s refused: %v", target, err)
			}
		}
	})
	t.Run("the root itself and escapes are refused", func(t *testing.T) {
		for _, target := range []string{"/srv/spaces", "/srv/spaces/", "/srv/spaces/../etc", "/mnt/tank", "srv/spaces/x"} {
			err := gateMountpointTarget(target, roots)
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != CodeHelperGateRefused || e.Details["reason"] != ReasonTargetNotManaged {
				t.Fatalf("target %s: err = %v, want %s/%s", target, err, CodeHelperGateRefused, ReasonTargetNotManaged)
			}
		}
	})
}

func TestRegisterMountpointEnsureHonestAbsence(t *testing.T) {
	t.Run("named roots register the ensure", func(t *testing.T) {
		r := NewRegistry()
		registered, err := r.RegisterMountFamily(MountTools{
			MountTool: "/bin/true", UmountTool: "/bin/true",
			ManagedRoots: []string{"/srv/spaces"},
		})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		found := false
		for _, a := range registered {
			if a == ActionMountpointEnsure {
				found = true
			}
		}
		if !found {
			t.Fatalf("registered = %v, want %s among them", registered, ActionMountpointEnsure)
		}
	})
	t.Run("no roots drops the ensure with the fence family", func(t *testing.T) {
		r := NewRegistry()
		registered, err := r.RegisterMountFamily(MountTools{
			MountTool: "/bin/true", UmountTool: "/bin/true",
		})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		for _, a := range registered {
			if a == ActionMountpointEnsure || a == ActionUmount {
				t.Fatalf("rootless deployment must not register %s (got %v)", a, registered)
			}
		}
	})
}
