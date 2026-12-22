package api

import (
	"context"
	"naslo/internal/errs"
	"testing"
)

// Existing route and wire tests isolate event persistence behind a test auditor.
func discardLifecycleRejection(context.Context, string, string, string, error) {}

func TestLifecycleRequiresRejectionAuditor(t *testing.T) {
	if _, err := NewNativeServicesService(NativeServicesDeps{Surface: &fakeNativeSurface{}, Sessions: nativeStubSessions{}, Authorize: func(SessionPrincipal) error { return nil }}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("native missing auditor: %v", err)
	}
	if _, err := NewGerberaService(GerberaDeps{Surface: &fakeGerberaSurface{}, Sessions: fakeGerberaSessions{}, Authorize: func(SessionPrincipal) error { return nil }}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("gerbera missing auditor: %v", err)
	}
}
