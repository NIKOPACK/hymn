package localllm_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/localllm"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestValidateEndpointURL(t *testing.T) {
	t.Parallel()

	allowed := []string{
		"http://localhost:11434",
		"http://127.0.0.1:8000",
		"http://192.168.1.50:11434",
		"http://host.docker.internal:11434",
		"https://vllm.internal.lan",
	}
	for _, raw := range allowed {
		if _, err := localllm.ValidateEndpointURL(raw); err != nil {
			t.Fatalf("ValidateEndpointURL(%q) err = %v", raw, err)
		}
	}

	blocked := []string{
		"http://169.254.169.254",
		"http://[fd00:ec2::254]:80",
		"http://metadata.google.internal",
		"ftp://192.168.1.10:21",
		"http://user:pass@localhost:11434",
	}
	for _, raw := range blocked {
		if _, err := localllm.ValidateEndpointURL(raw); !errors.Is(err, localllm.ErrInvalidEndpoint) {
			t.Fatalf("ValidateEndpointURL(%q) err = %v, want ErrInvalidEndpoint", raw, err)
		}
	}
}

func TestHTTPProberOllamaAndVLLM(t *testing.T) {
	t.Parallel()

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/api/tags":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"models":[{"name":"qwen2.5-coder:14b"},{"name":"llama3.2:latest"}]}`)),
				}, nil
			case "/v1/models":
				if r.Header.Get("Authorization") != "Bearer local-key" {
					return &http.Response{
						StatusCode: http.StatusUnauthorized,
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader("")),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"data":[{"id":"Qwen/Qwen2.5-Coder-32B-Instruct"}]}`)),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			}
		}),
	}

	prober := localllm.NewHTTPProber(client)
	ollamaModels, err := prober.CheckHealth(context.Background(), "ollama", "http://192.168.1.50:11434", "")
	if err != nil {
		t.Fatalf("CheckHealth(ollama) err = %v", err)
	}
	if !slices.Equal(ollamaModels, []string{"qwen2.5-coder:14b", "llama3.2:latest"}) {
		t.Fatalf("ollamaModels = %v", ollamaModels)
	}

	vllmModels, err := prober.CheckHealth(context.Background(), "vllm", "http://localhost:8000", "local-key")
	if err != nil {
		t.Fatalf("CheckHealth(vllm) err = %v", err)
	}
	if !slices.Equal(vllmModels, []string{"Qwen/Qwen2.5-Coder-32B-Instruct"}) {
		t.Fatalf("vllmModels = %v", vllmModels)
	}

	if _, err := prober.CheckHealth(context.Background(), "vllm", "http://localhost:8000", "wrong-key"); !errors.Is(err, localllm.ErrSourceUnavailable) {
		t.Fatalf("unauthorized probe err = %v, want ErrSourceUnavailable", err)
	}
}

func TestHTTPProberRejects200HTMLOrMalformedJSON(t *testing.T) {
	t.Parallel()

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/api/tags":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("<html><body>Nginx welcome page</body></html>")),
				}, nil
			case "/v1/models":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"status":"ok"}`)),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			}
		}),
	}

	prober := localllm.NewHTTPProber(client)
	if _, err := prober.CheckHealth(context.Background(), "ollama", "http://localhost:11434", ""); !errors.Is(err, localllm.ErrSourceUnavailable) {
		t.Fatalf("ollama 200 HTML err = %v, want ErrSourceUnavailable", err)
	}
	if _, err := prober.CheckHealth(context.Background(), "vllm", "http://localhost:8000", ""); !errors.Is(err, localllm.ErrSourceUnavailable) {
		t.Fatalf("vllm missing data array err = %v, want ErrSourceUnavailable", err)
	}
}
