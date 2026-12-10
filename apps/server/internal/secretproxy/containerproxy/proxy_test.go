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

func TestInspectHealthProjectionAndRollingUpdate(t *testing.T) {
	t.Parallel()

	var updateBody string
	var updateQuery string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/containers/web-staging/json":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body: io.NopCloser(strings.NewReader(`{
						"Id": "cid-1",
						"Name": "/web-staging",
						"RestartCount": 2,
						"Config": {"Env": ["DATABASE_URL=postgres://secret:pass@db/app", "API_KEY=sk-top-secret"], "Labels": {"secret": "leak"}},
						"Mounts": [{"Source": "/var/run/docker.sock", "Destination": "/var/run/docker.sock"}],
						"State": {
							"Status": "running",
							"Running": true,
							"Paused": false,
							"Restarting": false,
							"OOMKilled": false,
							"Dead": false,
							"ExitCode": 0,
							"Error": "",
							"StartedAt": "2026-12-04T00:00:00Z",
							"FinishedAt": "",
							"Health": {
								"Status": "healthy",
								"FailingStreak": 0,
								"Log": [
									{"Start":"t1","End":"t1","ExitCode":0,"Output":"old"},
									{"Start":"t2","End":"t2","ExitCode":0,"Output":"l2"},
									{"Start":"t3","End":"t3","ExitCode":0,"Output":"l3"},
									{"Start":"t4","End":"t4","ExitCode":0,"Output":"` + strings.Repeat("x", 300) + `"}
								]
							}
						}
					}`)),
				}, nil
			case r.Method == http.MethodGet && r.URL.Path == "/services/worker-1":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body: io.NopCloser(strings.NewReader(`{
						"Version": {"Index": 42},
						"Spec": {"Name": "worker-1", "TaskTemplate": {"ContainerSpec": {"Image": "ghcr.io/acme/worker:1.0.0"}}}
					}`)),
				}, nil
			case r.Method == http.MethodPost && r.URL.Path == "/services/worker-1/update":
				updateQuery = r.URL.RawQuery
				raw, _ := io.ReadAll(r.Body)
				updateBody = string(raw)
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"Warnings":null}`)),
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

	exec := containerproxy.NewHTTPDockerExecutor(client)

	healthRes, err := exec.Execute(context.Background(), containerproxy.ActionRequest{
		BaseURL:       "http://docker-proxy.internal:2375",
		ContainerName: "web-staging",
		Action:        containerproxy.ActionInspectHealth,
	})
	if err != nil {
		t.Fatalf("InspectHealth err = %v", err)
	}
	for _, secret := range []string{"DATABASE_URL", "sk-top-secret", "docker.sock", "Mounts"} {
		if strings.Contains(healthRes.Output, secret) {
			t.Fatalf("InspectHealth leaked %q in %s", secret, healthRes.Output)
		}
	}
	if !strings.Contains(healthRes.Output, `"Status":"healthy"`) || !strings.Contains(healthRes.Output, `"RestartCount":2`) {
		t.Fatalf("InspectHealth missing expected fields: %s", healthRes.Output)
	}

	updRes, err := exec.Execute(context.Background(), containerproxy.ActionRequest{
		BaseURL:       "http://docker-proxy.internal:2375",
		ContainerName: "worker-1",
		Action:        containerproxy.ActionRollingUpdate,
		ImageTag:      "1.2.3",
	})
	if err != nil {
		t.Fatalf("RollingUpdate err = %v", err)
	}
	if updRes.Status != "ok" || updateQuery != "version=42" || !strings.Contains(updateBody, `"ghcr.io/acme/worker:1.2.3"`) {
		t.Fatalf("unexpected RollingUpdate result=%+v query=%q body=%s", updRes, updateQuery, updateBody)
	}

	if _, err := exec.Execute(context.Background(), containerproxy.ActionRequest{
		BaseURL:       "http://docker-proxy.internal:2375",
		ContainerName: "worker-1",
		Action:        containerproxy.ActionRollingUpdate,
		ImageTag:      "bad tag with spaces",
	}); !errors.Is(err, containerproxy.ErrInvalidRequest) {
		t.Fatalf("invalid imageTag err = %v, want ErrInvalidRequest", err)
	}
}
