package system

import (
	"os"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/platform/smart"
)

func TestSelftestCapturedUnsupportedTriggerFails(t *testing.T) {
	raw, err := os.ReadFile("../../platform/smart/testdata/smartctl-selftest-trigger-unsupported.txt")
	if err != nil {
		t.Fatal(err)
	}
	r := &stRunner{triggerOut: raw, triggerCode: 4}
	run, err := newSelftestFacade(r).Trigger(t.Context(), "/dev/sda", smart.SelftestShort)
	if run.State != SelftestFailed || !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("captured unsupported trigger: state=%s error=%v, want FAILED + UNSUPPORTED", run.State, err)
	}
	if run.TriggerOutput != string(raw) || run.ExitCode != 4 || run.Readback != nil || len(r.calls) != 1 {
		t.Fatalf("unsupported trigger must retain evidence without retry or readback: %+v calls=%d", run, len(r.calls))
	}
}
