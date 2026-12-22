package jellyfin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"naslo/internal/errs"
)

func TestGatewayImageTicketUsesPinnedRouteTagAndBoundedDimensions(t *testing.T) {
	var gotPath string
	var gotQuery url.Values
	var gotAuth string
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotAuth = r.URL.Path, r.URL.Query(), r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = io.WriteString(w, "image-bytes")
	}))
	index := 1
	resourceURL, err := f.g.IssueImageTicket(sessionContext{binding: SessionBinding{
		SessionID: "sess-1", PrincipalUID: "p-1", AppInstanceUID: "app-1", BackendSessionRef: "ref-1",
	}}, ImageTicketRequest{ItemID: "item-1", Type: "Backdrop", Index: &index, Tag: "tag-v2"})
	if err != nil {
		t.Fatalf("IssueImageTicket() error = %v", err)
	}
	parsed, err := url.Parse(resourceURL)
	if err != nil {
		t.Fatalf("parse ticket URL: %v", err)
	}
	if parsed.Path == "" || parsed.Query().Get("tag") != "tag-v2" {
		t.Fatalf("resource URL = %q, want opaque ticket plus ImageTags cache key", resourceURL)
	}
	if parsed.Query().Get("fillWidth") != "" {
		t.Fatalf("ticket issuance fixed a client-dependent width: %s", resourceURL)
	}
	sameURL, err := f.g.IssueImageTicket(sessionContext{binding: SessionBinding{
		SessionID: "sess-1", PrincipalUID: "p-1", AppInstanceUID: "app-1", BackendSessionRef: "ref-1",
	}}, ImageTicketRequest{ItemID: "item-1", Type: "Backdrop", Index: &index, Tag: "tag-v2"})
	if err != nil || sameURL != resourceURL {
		t.Fatalf("unchanged ImageTags value did not keep a stable cache URL: %q %v, first %q", sameURL, err, resourceURL)
	}
	changedURL, err := f.g.IssueImageTicket(sessionContext{binding: SessionBinding{
		SessionID: "sess-1", PrincipalUID: "p-1", AppInstanceUID: "app-1", BackendSessionRef: "ref-1",
	}}, ImageTicketRequest{ItemID: "item-1", Type: "Backdrop", Index: &index, Tag: "tag-v3"})
	if err != nil || changedURL == resourceURL {
		t.Fatalf("changed ImageTags value did not invalidate the cache URL: %q %v", changedURL, err)
	}

	requestURL := resourceURL + "&fillWidth=513&fillHeight=289&quality=96"
	req := httptest.NewRequest(http.MethodGet, requestURL, nil)
	rec := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1"); err != nil {
		t.Fatalf("ServeResource(image) error = %v", err)
	}
	if gotPath != "/Items/item-1/Images/Backdrop" {
		t.Errorf("upstream path = %q", gotPath)
	}
	if gotQuery.Get("tag") != "tag-v2" || gotQuery.Get("imageIndex") != "1" ||
		gotQuery.Get("fillWidth") != "513" || gotQuery.Get("fillHeight") != "289" || gotQuery.Get("quality") != "96" {
		t.Errorf("upstream image query = %v", gotQuery)
	}
	if gotAuth == "" || rec.Body.String() != "image-bytes" || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("image response/auth = %q %q %v", gotAuth, rec.Body.String(), rec.Header())
	}
}

func TestGatewayImageTicketRejectsMissingTagAndArbitraryQuery(t *testing.T) {
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	sc := sessionContext{binding: SessionBinding{SessionID: "sess-1", PrincipalUID: "p-1", AppInstanceUID: "app-1"}}
	if _, err := f.g.IssueImageTicket(sc, ImageTicketRequest{ItemID: "item-1", Type: "Primary"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("tagless image ticket error = %v, want SCHEMA_INVALID", err)
	}
	if _, err := f.g.IssueImageTicket(sc, ImageTicketRequest{ItemID: "item-1/other", Type: "Primary", Tag: "tag"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("non-item route ticket error = %v, want SCHEMA_INVALID", err)
	}
	if _, err := f.g.IssueImageTicket(sc, ImageTicketRequest{ItemID: "item-1", Type: "Download", Tag: "tag"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unknown image type ticket error = %v, want SCHEMA_INVALID", err)
	}

	resourceURL, err := f.g.IssueImageTicket(sc, ImageTicketRequest{ItemID: "item-1", Type: "Primary", Tag: "tag"})
	if err != nil {
		t.Fatalf("IssueImageTicket() error = %v", err)
	}
	for _, suffix := range []string{"&tag=other", "&fillWidth=16385", "&url=https%3A%2F%2Fevil.invalid"} {
		req := httptest.NewRequest(http.MethodGet, resourceURL+suffix, nil)
		err := f.g.ServeResource(context.Background(), httptest.NewRecorder(), req, "sess-1", "p-1")
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("query %q error = %v, want SCHEMA_INVALID", suffix, err)
		}
	}
}
