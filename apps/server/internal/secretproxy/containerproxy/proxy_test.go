package containerproxy_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/containerproxy"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestValidateActionScopingAndClassification(t *testing.T) {
	t.Parallel()

	allowed := []string{"web-staging", "worker-1"}

	for _, act := range []containerproxy.Action{containerproxy.ActionLogs, containerproxy.ActionInspectHealth} {
		v, err := containerproxy.ValidateAction("web-staging", act, allowed)
		if err != nil {
			t.Fatalf("ValidateAction(%s) err = %v", act, err)
		}
		if v.ActionClass != "read" {
			t.Fatalf("ActionClass(%s) = %q, want read", act, v.ActionClass)
		}
	}

	for _, act := range []containerproxy.Action{containerproxy.ActionRestart, containerproxy.ActionRollingUpdate} {
		v, err := containerproxy.ValidateAction("worker-1", act, allowed)
		if err != nil {
			t.Fatalf("ValidateAction(%s) err = %v", act, err)
		}
		if v.ActionClass != "write" {
			t.Fatalf("ActionClass(%s) = %q, want write", act, v.ActionClass)
		}
	}

	if _, err := containerproxy.ValidateAction("prod-db", containerproxy.ActionRestart, allowed); !errors.Is(err, containerproxy.ErrPolicyBlocked) {
		t.Fatalf("unlisted container err = %v, want ErrPolicyBlocked", err)
	}
	if _, err := containerproxy.ValidateAction("../etc/passwd", containerproxy.ActionLogs, allowed); !errors.Is(err, containerproxy.ErrInvalidRequest) {
		t.Fatalf("path traversal container err = %v, want ErrInvalidRequest", err)
	}
	if _, err := containerproxy.ValidateAction("web-staging", containerproxy.Action("exec"), allowed); !errors.Is(err, containerproxy.ErrInvalidRequest) {
		t.Fatalf("unsupported action err = %v, want ErrInvalidRequest", err)
	}
}

func TestHTTPDockerExecutor(t *testing.T) {
	t.Parallel()

	execNoURL := containerproxy.NewHTTPDockerExecutor(nil)
	if _, err := execNoURL.Execute(context.Background(), containerproxy.ActionRequest{
		ContainerName: "web-staging",
		Action:        containerproxy.ActionLogs,
	}); !errors.Is(err, containerproxy.ErrSourceUnavailable) {
		t.Fatalf("missing BaseURL err = %v, want ErrSourceUnavailable", err)
	}

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/containers/web-staging/logs" {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("line1\nline2\n")),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		}),
	}
	exec := containerproxy.NewHTTPDockerExecutor(client)

	res, err := exec.Execute(context.Background(), containerproxy.ActionRequest{
		BaseURL:       "http://docker-proxy.internal:2375",
		ContainerName: "web-staging",
		Action:        containerproxy.ActionLogs,
		TailLines:     20,
	})
	if err != nil {
		t.Fatalf("Execute(logs) err = %v", err)
	}
	if res.Status != "ok" || res.Output != "line1\nline2\n" {
		t.Fatalf("unexpected Execute result: %+v", res)
	}
}
