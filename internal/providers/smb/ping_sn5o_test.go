//go:build linux

package smb

import (
	"context"
	"testing"

	"naslo/internal/domain/storage"
)

func TestApplyServingWithoutICMPEvidence(t *testing.T) {
	for _, network := range []L1Outcome{NetworkUnknown, NetworkUnreachable} {
		t.Run(string(network), func(t *testing.T) {
			c := newScriptedControl(newScriptedRun(), func(context.Context, Spec, RenderInput) (Observation, error) {
				obs := positiveObservation()
				obs.Network = L1Result{Outcome: network}
				obs.Availability = FoldAvailability(network, ConfigParsable, RenderedMatch)
				return obs, nil
			})
			r, err := c.Apply(t.Context(), testSpec(t), canonicalInput(), "", nil)
			if err != nil || r.State != StateServing || r.Observation.Availability != storage.AvailabilityAvailable {
				t.Fatalf("SMB with %s ICMP evidence: %+v err=%v, want serving after protocol/access verification", network, r, err)
			}
		})
	}
}
