// Package httpproxy provides an SSRF-safe reverse HTTP proxy that injects sealed upstream auth headers without leaking them.
package httpproxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
)

var (
	// ErrInvalidRequest indicates malformed HTTP proxy inputs.
	ErrInvalidRequest = errors.New("httpproxy: invalid request")
	// ErrPolicyBlocked indicates an SSRF attempt, scheme/host override, or disallowed method.
	ErrPolicyBlocked = errors.New("httpproxy: request blocked by policy")
	// ErrSourceUnavailable indicates the upstream HTTP API is unreachable or master key sealer is unavailable.
	ErrSourceUnavailable = errors.New("httpproxy: upstream API unavailable")
)

const maxResponseBytes = 256 * 1024

// Request describes a proxied upstream HTTP API call.
type Request struct {
	BaseURL         string
	Method          string
	Path            string
	Body            string
	ContentType     string
	EncryptedSecret string
	AuthHeaderName  string
	AuthScheme      string
}

// Response captures sanitized upstream HTTP response metadata and body.
type Response struct {
	StatusCode int32
	Headers    map[string]string
	Body       string
}

// Executor executes validated HTTP proxy calls.
type Executor interface {
	Do(ctx context.Context, req Request) (Response, error)
}

// ValidateTargetAndMethod validates the baseURL, relative path (preventing SSRF/host override), and HTTP method classification.
func ValidateTargetAndMethod(baseURL, method, relPath string) (resolvedURL string, actionClass string, normMethod string, err error) {
	cleanBase, baseErr := modelauth.ValidateSafeHTTPURL(baseURL, true)
	if baseErr != nil || cleanBase == "" {
		return "", "", "", fmt.Errorf("%w: unsafe or missing baseUrl", ErrPolicyBlocked)
	}
	parsedBase, err := url.Parse(cleanBase)
	if err != nil {
		return "", "", "", fmt.Errorf("%w: invalid baseUrl", ErrPolicyBlocked)
	}

	normMethod = strings.ToUpper(strings.TrimSpace(method))
	switch normMethod {
	case http.MethodGet, http.MethodHead:
		actionClass = "read"
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		actionClass = "write"
	default:
		return "", "", "", fmt.Errorf("%w: unsupported HTTP method %q", ErrInvalidRequest, method)
	}

	p := strings.TrimSpace(relPath)
	if p == "" {
		p = "/"
	}
	if strings.ContainsAny(p, "\r\n\x00\\") || strings.Contains(p, "://") || strings.Contains(p, "@") || strings.HasPrefix(p, "//") {
		return "", "", "", fmt.Errorf("%w: path cannot override scheme or host", ErrPolicyBlocked)
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}

	parsedRel, err := url.Parse(p)
	if err != nil {
		return "", "", "", fmt.Errorf("%w: invalid relative path", ErrInvalidRequest)
	}
	if parsedRel.Scheme != "" || parsedRel.Host != "" || parsedRel.User != nil {
		return "", "", "", fmt.Errorf("%w: path cannot override scheme or host", ErrPolicyBlocked)
	}

	target := strings.TrimRight(cleanBase, "/") + p
	if _, safeErr := modelauth.ValidateSafeHTTPURL(target, false); safeErr != nil {
		return "", "", "", fmt.Errorf("%w: %w", ErrPolicyBlocked, safeErr)
	}
	parsedTarget, err := url.Parse(target)
	if err != nil || !strings.EqualFold(parsedTarget.Scheme, parsedBase.Scheme) || !strings.EqualFold(parsedTarget.Host, parsedBase.Host) {
		return "", "", "", fmt.Errorf("%w: target host mismatch", ErrPolicyBlocked)
	}

	return parsedTarget.String(), actionClass, normMethod, nil
}

// ClientExecutor implements Executor with SSRF-guarded redirects and sealed secret injection.
type ClientExecutor struct {
	client *http.Client
	sealer crypto.Sealer
}

// NewClientExecutor constructs a ClientExecutor with bounded timeout and redirect guard.
func NewClientExecutor(client *http.Client, sealer crypto.Sealer) *ClientExecutor {
	client = modelauth.WrapHTTPClient(client, 10*time.Second, true)
	if client.Transport == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		// Validate the address selected by the resolver on the actual socket,
		// including redirects. A forward proxy would perform its own resolution.
		transport.Proxy = nil
		dialer := &net.Dialer{Timeout: 5 * time.Second, ControlContext: guardProxyDestination}
		transport.DialContext = dialer.DialContext
		client.Transport = transport
	}
	return &ClientExecutor{
		client: client,
		sealer: sealer,
	}
}

func guardProxyDestination(_ context.Context, _, address string, _ syscall.RawConn) error {
	endpoint, err := netip.ParseAddrPort(address)
	if err != nil {
		return ErrPolicyBlocked
	}
	ip := endpoint.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.IsLoopback() ||
		ip == netip.MustParseAddr("100.100.100.200") || ip == netip.MustParseAddr("fd00:ec2::254") ||
		netip.MustParsePrefix("64:ff9b::/96").Contains(ip) || netip.MustParsePrefix("64:ff9b:1::/48").Contains(ip) {
		return ErrPolicyBlocked
	}
	local, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	for _, addr := range local {
		if iface, ok := addr.(*net.IPNet); ok && iface.IP.Equal(net.IP(ip.AsSlice())) {
			return ErrPolicyBlocked
		}
	}
	return nil
}

// Do validates the request, unseals the upstream auth secret right before sending, and strips sensitive headers from the response.
func (e *ClientExecutor) Do(ctx context.Context, req Request) (Response, error) {
	targetURL, _, normMethod, err := ValidateTargetAndMethod(req.BaseURL, req.Method, req.Path)
	if err != nil {
		return Response{}, err
	}

	var bodyReader io.Reader
	if req.Body != "" && normMethod != http.MethodGet && normMethod != http.MethodHead {
		bodyReader = strings.NewReader(req.Body)
	}

	httpReq, err := http.NewRequestWithContext(ctx, normMethod, targetURL, bodyReader)
	if err != nil {
		return Response{}, fmt.Errorf("%w: failed to build outbound request", ErrInvalidRequest)
	}
	if bodyReader != nil {
		ct := strings.TrimSpace(req.ContentType)
		if ct == "" {
			ct = "application/json"
		}
		httpReq.Header.Set("Content-Type", ct)
	}

	if req.EncryptedSecret != "" {
		if e.sealer == nil {
			return Response{}, fmt.Errorf("%w: master key sealer unavailable", ErrSourceUnavailable)
		}
		secret, openErr := e.sealer.Open(req.EncryptedSecret)
		if openErr != nil {
			return Response{}, fmt.Errorf("%w: failed to unseal upstream API secret", ErrSourceUnavailable)
		}
		headerName := strings.TrimSpace(req.AuthHeaderName)
		if headerName == "" {
			headerName = "Authorization"
		}
		scheme := strings.TrimSpace(req.AuthScheme)
		headerVal := secret
		if strings.EqualFold(headerName, "Authorization") {
			if scheme == "" {
				scheme = "Bearer"
			}
			if !strings.EqualFold(scheme, "raw") && !strings.HasPrefix(strings.ToLower(secret), strings.ToLower(scheme)+" ") {
				headerVal = scheme + " " + secret
			}
		} else if scheme != "" && !strings.EqualFold(scheme, "raw") {
			headerVal = scheme + " " + secret
		}
		httpReq.Header.Set(headerName, headerVal)
	}

	resp, err := e.client.Do(httpReq)
	if err != nil {
		if errors.Is(err, ErrPolicyBlocked) {
			return Response{}, ErrPolicyBlocked
		}
		return Response{}, fmt.Errorf("%w: upstream HTTP API request failed", ErrSourceUnavailable)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if readErr != nil {
		return Response{}, fmt.Errorf("%w: failed to read upstream HTTP API response", ErrSourceUnavailable)
	}
	sanitizedHeaders := make(map[string]string)
	for k, vals := range resp.Header {
		if isSensitiveHeader(k) || len(vals) == 0 {
			continue
		}
		sanitizedHeaders[k] = vals[0]
	}

	return Response{
		StatusCode: int32(resp.StatusCode),
		Headers:    sanitizedHeaders,
		Body:       string(rawBody),
	}, nil
}

func isSensitiveHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "authorization", "proxy-authorization", "set-cookie", "cookie", "x-api-key":
		return true
	default:
		return false
	}
}
