package httpproxy_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/httpproxy"
)

type propRoundTripFunc func(*http.Request) (*http.Response, error)

func (f propRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type failingPrefixReader struct {
	prefix []byte
	offset int
	err    error
}

func (r *failingPrefixReader) Read(p []byte) (int, error) {
	if r.offset < len(r.prefix) {
		n := copy(p, r.prefix[r.offset:])
		r.offset += n
		return n, nil
	}
	return 0, r.err
}

func (r *failingPrefixReader) Close() error {
	return nil
}

func TestPropertyHTTPProxyBodyReadErrorsFailClosed(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	const plainSecret = "sk-prop-upstream-secret-98765"
	sealed, err := sealer.Seal(plainSecret)
	if err != nil {
		t.Fatalf("Seal err = %v", err)
	}

	const seed uint64 = 0x47791003
	rng := rand.New(rand.NewPCG(seed, seed^0x3333))
	methods := []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

	for trial := range 50 {
		prefixLen := rng.IntN(4096)
		prefix := make([]byte, prefixLen)
		for i := range prefix {
			prefix[i] = byte('a' + rng.IntN(26))
		}
		readErr := fmt.Errorf("stream reset at offset %d (trial %d)", prefixLen, trial)
		method := methods[rng.IntN(len(methods))]
		relPath := fmt.Sprintf("/v1/items/%d", rng.IntN(1000))

		exec := httpproxy.NewClientExecutor(&http.Client{
			Transport: propRoundTripFunc(func(_ *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       &failingPrefixReader{prefix: prefix, err: readErr},
				}, nil
			}),
		}, sealer)

		resp, doErr := exec.Do(context.Background(), httpproxy.Request{
			BaseURL:         "https://93.184.216.34",
			Method:          method,
			Path:            relPath,
			Body:            `{"ok":true}`,
			EncryptedSecret: sealed,
		})
		if !errors.Is(doErr, httpproxy.ErrSourceUnavailable) {
			t.Fatalf("trial=%d: Do err = %v, want ErrSourceUnavailable", trial, doErr)
		}
		if resp.StatusCode != 0 || resp.Body != "" {
			t.Fatalf("trial=%d: expected zero Response on error, got %+v", trial, resp)
		}
		if strings.Contains(doErr.Error(), plainSecret) {
			t.Fatalf("trial=%d: error leaked secret: %v", trial, doErr)
		}
	}
}
