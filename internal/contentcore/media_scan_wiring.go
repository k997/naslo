package contentcore

import (
	"context"

	"naslo/internal/api"
)

// MediaScanStatus is the read-only projection for Jellyfin's instance-wide
// scan task; it never submits another refresh request.
func (a mediaBackendAdapter) MediaScanStatus(ctx context.Context, auth api.MediaAuth) (api.MediaScanState, error) {
	st, err := a.jf.MediaScanStatus(ctx, jfSess(auth))
	if err != nil {
		return api.MediaScanState{}, err
	}
	return api.MediaScanState{Running: st.Running, ProgressPercentage: st.ProgressPercentage}, nil
}
