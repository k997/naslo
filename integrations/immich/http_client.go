package immich

import (
	"net/http"
	"time"
)

// defaultHTTPClient applies the integration's timeout and redirect policy.
func defaultHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
