//go:build linux

package smb

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Run in a VM with a PATH containing Samba tools but no ping. This uses
// real daemon/reload/testparm/NEGOTIATE; only the authorization ledger is
// the same fixture as the existing Control tests.
func TestVerticalApplyWithoutPing(t *testing.T) {
	if _, err := exec.LookPath("ping"); err == nil {
		t.Skip("requires a no-ping environment; use tests/vm/scenarios/smb-no-ping.sh")
	}
	for _, class := range []string{ClassTestparm, ClassDaemon, ClassReload, ClassShutdown} {
		requireClass(t, class)
	}
	v := newIsolatedSmbd(t)
	share := filepath.Join(v.root, "share")
	if err := os.MkdirAll(share, 0o755); err != nil {
		t.Fatal(err)
	}
	in := verticalInput("no-ping", share, v.spec.Port, v.root)
	art := v.write(t, in)
	c := NewControl()
	c.ProofWindow = 15 * time.Second
	start, err := c.Start(t.Context(), v.spec)
	if err != nil || start.State != StateServing {
		t.Fatalf("start=%+v err=%v", start, err)
	}
	t.Cleanup(func() { _, _ = c.Stop(t.Context(), v.spec) })
	r, err := c.Apply(t.Context(), v.spec, in, digestOf(v.plumbing+art.Body), nil)
	if err != nil || r.State != StateServing || r.Status != ApplyStatusServiceNormal || r.Observation.Network.Outcome != NetworkUnknown || r.Protocol.Outcome != ProtocolServed {
		t.Fatalf("real Apply without ping: %+v err=%v", r, err)
	}
	got, err := os.ReadFile(v.spec.ConfigPath)
	if err != nil || string(got) != art.Body {
		t.Fatalf("readback mismatch: err=%v", err)
	}
}
