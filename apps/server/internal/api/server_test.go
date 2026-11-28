package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/capability"
)

func TestHealthzAndCapabilitiesEndpoints(t *testing.T) {
	t.Parallel()

	srv := api.NewServer("0.1.0-test", nil)
	handler := api.Handler(api.NewStrictHandler(srv, nil))

	t.Run("GET /api/v1/healthz returns ok and db disabled", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/healthz", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}

		var body api.Health
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("decode healthz: %v", err)
		}

		if body.Status != api.HealthStatusOk || body.Db != api.HealthDbDisabled || body.Version != "0.1.0-test" {
			t.Fatalf("unexpected healthz payload: %+v", body)
		}
	})

	t.Run("GET /api/v1/capabilities returns 35 valid capability keys", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}

		var body api.CapabilityListResponse
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("decode capabilities: %v", err)
		}

		if len(body.Items) != 35 {
			t.Fatalf("len(items) = %d, want 35", len(body.Items))
		}

		for _, def := range capability.All() {
			if !api.CapabilityKey(def.Key).Valid() {
				t.Fatalf("capability key %q is not valid in generated OpenAPI enum", def.Key)
			}
		}
	})
}
