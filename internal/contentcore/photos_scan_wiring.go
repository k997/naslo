package contentcore

import (
	"context"

	"naslo/internal/api"
)

func (a photosBackendAdapter) PhotosScanLibrary(ctx context.Context, auth api.PhotosAuth, libraryID string) (api.PhotosScanState, error) {
	st, err := a.svc.PhotosScanLibrary(ctx, photosSess(auth), libraryID)
	if err != nil {
		return api.PhotosScanState{}, err
	}
	// §6.12:204 = accepted;v3.2.4 无每图库 running/idle 观察,不伪造。
	return api.PhotosScanState{Status: api.PhotosScanStatus(st.Status)}, nil
}
