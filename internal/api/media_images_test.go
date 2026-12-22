package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMediaItemViewIncludesOnlyProductImageTicketURLs(t *testing.T) {
	encoded, err := json.Marshal(MediaItemView{
		ID: "item-1", Name: "Film", Type: "Movie", PosterURL: "/api/media/resources/poster?tag=rev-2",
		BackdropURLs: []string{"/api/media/resources/backdrop?tag=back-1"},
	})
	if err != nil {
		t.Fatalf("Marshal(MediaItemView) error = %v", err)
	}
	wire := string(encoded)
	for _, want := range []string{`"posterUrl":"/api/media/resources/poster?tag=rev-2"`, `"backdropUrls":["/api/media/resources/backdrop?tag=back-1"]`} {
		if !strings.Contains(wire, want) {
			t.Errorf("wire %s does not include %s", wire, want)
		}
	}
	if strings.Contains(wire, "jellyfin") || strings.Contains(wire, "ImageTags") {
		t.Errorf("wire leaks upstream image details: %s", wire)
	}
}
