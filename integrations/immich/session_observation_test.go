package immich

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"naslo/internal/errs"
)

func TestSessionObservationRequiresProtectedUserIdentity(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   errs.Code
	}{
		{"active", 200, `{"id":"user-1"}`, ""},
		{"retired", 401, `{"message":"invalid token"}`, errs.CodeUnauthorized},
		{"malformed-success", 200, `{}`, errs.CodeDependencyBlocked},
		{"forbidden", 403, `{}`, errs.CodePermissionDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/users/me" || r.Header.Get("Authorization") != "Bearer user-token" || r.Header.Get("x-api-key") != "" {
					t.Errorf("wrong credential observation request")
				}
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			id, err := SessionUserID(context.Background(), srv.Client(), srv.URL, "user-token")
			if tc.code == "" {
				if err != nil || id != "user-1" {
					t.Fatalf("identity=%s err=%v", id, err)
				}
			} else if !errs.Is(err, tc.code) {
				t.Fatalf("error=%v want=%s", err, tc.code)
			}
		})
	}
}
