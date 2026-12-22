package immich

import (
	"errors"
	"testing"

	upstream "naslo/integrations/immich"
	"naslo/internal/errs"
)

func TestAlbumUnmappedMembersDiagnostic(t *testing.T) {
	a := upstream.AlbumRecord{ID: "album", AlbumUsers: []upstream.AlbumUser{
		{ID: "owner", Role: "owner"},
		{ID: "external-1", Role: "viewer"},
		{ID: "external-2", Role: "editor"},
	}}
	view, err := projectPhotosAlbum(a, []UserMapping{{BackendUserID: "owner", PrincipalUID: "prn-owner"}}, "owner")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeNotFound || e.Details["reason"] != "album_unmapped_members" || e.Details["unmappedMemberCount"] != "2" {
		t.Fatalf("album diagnostic = %v, want NOT_FOUND + album_unmapped_members + count=2", err)
	}
	if e.Details[photosErrorKey] != photosMappingMissing || view.ID != "" || len(view.Members) != 0 {
		t.Fatalf("must refuse whole album without changing the nine-state word: view=%+v err=%v", view, err)
	}
}
