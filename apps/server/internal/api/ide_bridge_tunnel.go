package api

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

const (
	ideBridgeTokenPrefix  = "hymn_ide_"
	ideBridgeUpgradeProto = "hymn-ide-tunnel"
	ideBridgeSSHPort      = 2222
)

// IDEBridgeDialer opens an internal network connection strictly to the target workspace's non-root SSH daemon.
type IDEBridgeDialer interface {
	DialWorkspaceSSH(ctx context.Context, ws store.WorkspaceRecord) (net.Conn, error)
}

type tcpIDEBridgeDialer struct{}

func (tcpIDEBridgeDialer) DialWorkspaceSSH(ctx context.Context, ws store.WorkspaceRecord) (net.Conn, error) {
	wsID := strings.ToLower(strings.TrimSpace(ws.ID))
	if wsID == "" {
		return nil, errors.New("workspace id is empty")
	}
	addr := net.JoinHostPort("hymn-ws-"+wsID, fmt.Sprintf("%d", ideBridgeSSHPort))
	var d net.Dialer
	d.Timeout = 5 * time.Second
	return d.DialContext(ctx, "tcp", addr)
}

type activeIDETunnel struct {
	clientConn   net.Conn
	upstreamConn net.Conn
	timer        *time.Timer
	closeOnce    sync.Once
}

func (t *activeIDETunnel) closeAll() {
	t.closeOnce.Do(func() {
		if t.timer != nil {
			t.timer.Stop()
		}
		if t.clientConn != nil {
			_ = t.clientConn.Close()
		}
		if t.upstreamConn != nil {
			_ = t.upstreamConn.Close()
		}
	})
}

// IDEBridgeHub tracks active workspace-scoped IDE tunnels so session revocation and expiry
// immediately terminate live bridged connections.
type IDEBridgeHub struct {
	mu       sync.Mutex
	nextID   atomic.Uint64
	sessions map[string]map[uint64]*activeIDETunnel
}

// NewIDEBridgeHub constructs an empty IDE tunnel tracker.
func NewIDEBridgeHub() *IDEBridgeHub {
	return &IDEBridgeHub{
		sessions: make(map[string]map[uint64]*activeIDETunnel),
	}
}

// Register binds a hijacked client/upstream connection pair to sessionID until expiresAt or Revoke.
func (h *IDEBridgeHub) Register(sessionID string, expiresAt time.Time, clientConn, upstreamConn net.Conn) func() {
	if h == nil {
		return func() {}
	}
	id := h.nextID.Add(1)
	entry := &activeIDETunnel{
		clientConn:   clientConn,
		upstreamConn: upstreamConn,
	}

	remaining := time.Until(expiresAt)
	if remaining <= 0 {
		entry.closeAll()
		return func() {}
	}

	h.mu.Lock()
	if h.sessions[sessionID] == nil {
		h.sessions[sessionID] = make(map[uint64]*activeIDETunnel)
	}
	h.sessions[sessionID][id] = entry
	entry.timer = time.AfterFunc(remaining, func() {
		h.closeEntry(sessionID, id)
	})
	h.mu.Unlock()

	return func() {
		h.unregister(sessionID, id)
	}
}

func (h *IDEBridgeHub) unregister(sessionID string, id uint64) {
	h.mu.Lock()
	var entry *activeIDETunnel
	if byID, ok := h.sessions[sessionID]; ok {
		entry = byID[id]
		delete(byID, id)
		if len(byID) == 0 {
			delete(h.sessions, sessionID)
		}
	}
	h.mu.Unlock()
	if entry != nil && entry.timer != nil {
		entry.timer.Stop()
	}
}

func (h *IDEBridgeHub) closeEntry(sessionID string, id uint64) {
	h.mu.Lock()
	var entry *activeIDETunnel
	if byID, ok := h.sessions[sessionID]; ok {
		entry = byID[id]
		delete(byID, id)
		if len(byID) == 0 {
			delete(h.sessions, sessionID)
		}
	}
	h.mu.Unlock()
	if entry != nil {
		entry.closeAll()
	}
}

// Revoke immediately closes all active tunneled connections belonging to sessionID.
func (h *IDEBridgeHub) Revoke(sessionID string) int {
	if h == nil || strings.TrimSpace(sessionID) == "" {
		return 0
	}
	h.mu.Lock()
	byID := h.sessions[sessionID]
	delete(h.sessions, sessionID)
	h.mu.Unlock()

	for _, entry := range byID {
		entry.closeAll()
	}
	return len(byID)
}

// ActiveCount reports the number of live tunneled connections currently tracked for sessionID.
func (h *IDEBridgeHub) ActiveCount(sessionID string) int {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sessions[sessionID])
}

func generateIDEBridgeToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return ideBridgeTokenPrefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

var allowedOpenSSHKeyTypes = map[string]struct{}{
	"ssh-ed25519":                        {},
	"ssh-rsa":                            {},
	"ecdsa-sha2-nistp256":                {},
	"ecdsa-sha2-nistp384":                {},
	"ecdsa-sha2-nistp521":                {},
	"sk-ssh-ed25519@openssh.com":         {},
	"sk-ecdsa-sha2-nistp256@openssh.com": {},
}

func validateOpenSSHPublicKey(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > 2048 {
		return "", errors.New("publicKey exceeds maximum length of 2048 characters")
	}
	for _, r := range trimmed {
		if r == '\r' || r == '\n' || r == 0 || r < 0x20 || r == 0x7f {
			return "", errors.New("publicKey must be a single-line OpenSSH public key without control characters")
		}
	}
	fields := strings.Fields(trimmed)
	if len(fields) < 2 || len(fields) > 3 {
		return "", errors.New("publicKey must have format '<key-type> <base64-key> [comment]'")
	}
	keyType := fields[0]
	if _, ok := allowedOpenSSHKeyTypes[keyType]; !ok {
		return "", errors.New("unsupported OpenSSH publicKey type")
	}
	decoded, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil || len(decoded) < 32 {
		return "", errors.New("publicKey contains invalid base64 key material")
	}
	// Strip arbitrary trailing comments so only validated '<keyType> <base64>' enters authorized_keys.
	return keyType + " " + fields[1], nil
}

func parseIDEBridgeTunnelPath(urlPath string) (string, string, bool) {
	const prefix = "/api/v1/teams/"
	const middle = "/workspaces/"
	const suffix = "/ide-bridge/tunnel"
	if !strings.HasPrefix(urlPath, prefix) || !strings.HasSuffix(urlPath, suffix) {
		return "", "", false
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(urlPath, prefix), suffix)
	teamPart, wsPart, ok := strings.Cut(rest, middle)
	if !ok || strings.Contains(teamPart, "/") || strings.Contains(wsPart, "/") {
		return "", "", false
	}
	if _, err := uuid.Parse(teamPart); err != nil {
		return "", "", false
	}
	if _, err := uuid.Parse(wsPart); err != nil {
		return "", "", false
	}
	return teamPart, wsPart, true
}

func extractBearerIDEToken(authHeader string) (string, bool) {
	trimmed := strings.TrimSpace(authHeader)
	if len(trimmed) < len("Bearer ")+len(ideBridgeTokenPrefix)+8 {
		return "", false
	}
	if !strings.EqualFold(trimmed[:7], "Bearer ") {
		return "", false
	}
	tok := strings.TrimSpace(trimmed[7:])
	if !strings.HasPrefix(tok, ideBridgeTokenPrefix) || strings.ContainsAny(tok, " \t\r\n") {
		return "", false
	}
	return tok, true
}

func hasUpgradeToken(headerVal, target string) bool {
	for _, part := range strings.Split(headerVal, ",") {
		if strings.EqualFold(strings.TrimSpace(part), target) {
			return true
		}
	}
	return false
}

func ideBridgeTunnelMiddleware(srv *Server) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.URL.Path == "/api/v1/ide-bridge/authorized-keys" {
				allowed, lookupErr := srv.isWorkspaceKeyRequest(r)
				if lookupErr != nil {
					writeAPIError(w, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "workspace address lookup unavailable")
					return
				}
				if !allowed {
					writeAPIError(w, http.StatusForbidden, ACLDENIED, "authorized-keys endpoint is restricted to internal workspace network")
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			if r.Method != http.MethodGet {
				next.ServeHTTP(w, r)
				return
			}
			teamID, workspaceID, ok := parseIDEBridgeTunnelPath(r.URL.Path)
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			srv.handleIDEBridgeTunnel(w, r, teamID, workspaceID)
		})
	}
}

func (s *Server) isWorkspaceKeyRequest(r *http.Request) (bool, error) {
	if strings.TrimSpace(r.Header.Get("X-Forwarded-For")) != "" || strings.TrimSpace(r.Header.Get("Forwarded")) != "" {
		return false, nil
	}
	rawAddr := strings.TrimSpace(r.RemoteAddr)
	if rawAddr == "" {
		return false, nil
	}
	host := rawAddr
	if h, _, err := net.SplitHostPort(rawAddr); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false, nil
	}
	addr = addr.Unmap()
	if !addr.IsPrivate() || addr.IsLoopback() {
		return false, nil
	}
	id, err := uuid.Parse(r.URL.Query().Get("workspaceId"))
	if err != nil {
		return false, nil
	}
	expected, err := s.workspaceLookup(r.Context(), "ip", "hymn-ws-"+id.String())
	if err != nil {
		return false, err
	}
	for _, ip := range expected {
		if ip.Unmap() == addr {
			return true, nil
		}
	}
	return false, nil
}

// checkTunnelAccess uses the same authorization rules before and during a connection.
func (s *Server) checkTunnelAccess(ctx context.Context, sess store.WorkspaceIDESessionRecord) (store.WorkspaceRecord, int, ErrorCode, string) {
	teamID, workspaceID := sess.TeamID, sess.WorkspaceID
	if sess.RevokedAt != nil || !time.Now().UTC().Before(sess.ExpiresAt) {
		return store.WorkspaceRecord{}, http.StatusUnauthorized, UNAUTHENTICATED, "IDE bridge session expired or revoked"
	}

	capStatus, capErr := s.requireTeamCapability(ctx, teamID, "local_ide_bridge")
	if capStatus != http.StatusOK {
		return store.WorkspaceRecord{}, capStatus, capErr.Code, capErr.Message
	}

	dec, aclErr := s.aclEngine.Check(ctx, teamID, sess.MemberID, acl.Node{Path: "/team/workspaces"}, acl.ActionWrite)
	if aclErr != nil || dec.Reason == acl.ReasonSourceUnavailable {
		return store.WorkspaceRecord{}, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "authorization source unavailable"
	}
	if !dec.Allowed {
		return store.WorkspaceRecord{}, http.StatusForbidden, ACLDENIED, "workspace access denied by team ACL"
	}

	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, workspaceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.WorkspaceRecord{}, http.StatusNotFound, NOTFOUND, "workspace not found"
		}
		return store.WorkspaceRecord{}, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "database unavailable"
	}

	members, err := s.repo.ListTeamMembers(ctx, teamID)
	if err != nil {
		return store.WorkspaceRecord{}, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "database unavailable"
	}
	var sessionMember store.TeamMemberRecord
	foundMember := false
	for _, m := range members {
		if m.ID == sess.MemberID {
			sessionMember = m
			foundMember = true
			break
		}
	}
	if !foundMember || !canControlWorkspace(sessionMember, ws) {
		return store.WorkspaceRecord{}, http.StatusForbidden, ACLDENIED, "session owner no longer has access to this workspace"
	}

	if ws.Status != string(WorkspaceStatusRunning) {
		return store.WorkspaceRecord{}, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "workspace is not running"
	}

	return ws, http.StatusOK, "", ""
}

func (s *Server) handleIDEBridgeTunnel(w http.ResponseWriter, r *http.Request, teamID, workspaceID string) {
	ctx := r.Context()
	if s.repo == nil || s.aclEngine == nil {
		writeAPIError(w, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "database unavailable")
		return
	}

	rawToken, ok := extractBearerIDEToken(r.Header.Get("Authorization"))
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, UNAUTHENTICATED, "Bearer hymn_ide_ token is required")
		return
	}
	sum := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(sum[:])

	sess, err := s.repo.GetWorkspaceIDESessionByTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeAPIError(w, http.StatusUnauthorized, UNAUTHENTICATED, "invalid IDE bridge session token")
			return
		}
		writeAPIError(w, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "database unavailable")
		return
	}

	// Strictly enforce workspace and team scope: a token for workspace A can never tunnel to workspace B or another team.
	if sess.TeamID != teamID || sess.WorkspaceID != workspaceID {
		writeAPIError(w, http.StatusForbidden, ACLDENIED, "IDE bridge token is not scoped to this workspace")
		return
	}

	ws, status, code, message := s.checkTunnelAccess(ctx, sess)
	if status != http.StatusOK {
		writeAPIError(w, status, code, message)
		return
	}

	if !hasUpgradeToken(r.Header.Get("Upgrade"), ideBridgeUpgradeProto) {
		writeAPIError(w, http.StatusBadRequest, INVALIDARGUMENT, "Upgrade: hymn-ide-tunnel header is required")
		return
	}

	dialer := s.ideBridgeDialer
	if dialer == nil {
		dialer = tcpIDEBridgeDialer{}
	}
	upstreamConn, dialErr := dialer.DialWorkspaceSSH(ctx, ws)
	if dialErr != nil {
		slog.WarnContext(ctx, "ide bridge workspace dial failed", "workspace_id", ws.ID, "error", dialErr)
		writeAPIError(w, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "workspace SSH bridge endpoint unavailable")
		return
	}

	rc := http.NewResponseController(w)
	clientConn, rw, hijackErr := rc.Hijack()
	if hijackErr != nil {
		_ = upstreamConn.Close()
		if errors.Is(hijackErr, http.ErrNotSupported) {
			writeAPIError(w, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "HTTP connection hijacking is not supported")
			return
		}
		slog.WarnContext(ctx, "ide bridge hijack failed", "workspace_id", ws.ID, "error", hijackErr)
		return
	}

	if _, writeErr := rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + ideBridgeUpgradeProto + "\r\n\r\n"); writeErr != nil {
		_ = clientConn.Close()
		_ = upstreamConn.Close()
		return
	}
	if flushErr := rw.Flush(); flushErr != nil {
		_ = clientConn.Close()
		_ = upstreamConn.Close()
		return
	}

	unregister := s.ideBridgeHub.Register(sess.ID, sess.ExpiresAt, clientConn, upstreamConn)
	defer unregister()
	defer func() {
		_ = clientConn.Close()
		_ = upstreamConn.Close()
	}()

	// The HTTP read timeout bounds the handshake, not the upgraded SSH stream.
	if err := clientConn.SetDeadline(time.Time{}); err != nil {
		return
	}
	recheck := func(ctx context.Context) bool {
		latest, err := s.repo.GetWorkspaceIDESession(ctx, teamID, workspaceID, sess.ID)
		if err != nil {
			return false
		}
		_, status, _, _ := s.checkTunnelAccess(ctx, latest)
		return status == http.StatusOK
	}
	if !recheck(ctx) {
		return
	}
	watchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				checkCtx, done := context.WithTimeout(watchCtx, 2*time.Second)
				allowed := recheck(checkCtx)
				done()
				if !allowed {
					_ = clientConn.Close()
					_ = upstreamConn.Close()
					return
				}
			}
		}
	}()

	if buffered := rw.Reader.Buffered(); buffered > 0 {
		if _, copyErr := io.CopyN(upstreamConn, rw.Reader, int64(buffered)); copyErr != nil {
			return
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(upstreamConn, clientConn)
		_ = upstreamConn.Close()
		_ = clientConn.Close()
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(clientConn, upstreamConn)
		_ = clientConn.Close()
		_ = upstreamConn.Close()
	}()
	wg.Wait()
}

// OpenWorkspaceIDEBridgeTunnel satisfies StrictServerInterface when the endpoint is invoked
// without the HTTP upgrade middleware.
func (s *Server) OpenWorkspaceIDEBridgeTunnel(_ context.Context, _ OpenWorkspaceIDEBridgeTunnelRequestObject) (OpenWorkspaceIDEBridgeTunnelResponseObject, error) {
	return OpenWorkspaceIDEBridgeTunnel400JSONResponse{
		Code:    INVALIDARGUMENT,
		Message: "Upgrade: hymn-ide-tunnel over raw HTTP connection is required",
	}, nil
}

// GetIDEBridgeAuthorizedKeys returns active non-expired, non-revoked SSH public keys for a workspace's
// non-root sshd AuthorizedKeysCommand. Public keys only; zero private keys or credentials.
func (s *Server) GetIDEBridgeAuthorizedKeys(ctx context.Context, request GetIDEBridgeAuthorizedKeysRequestObject) (GetIDEBridgeAuthorizedKeysResponseObject, error) {
	if s.repo == nil || s.aclEngine == nil {
		return GetIDEBridgeAuthorizedKeys503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	wsID := request.Params.WorkspaceId.String()
	ws, err := s.repo.GetPersonalWorkspaceByID(ctx, wsID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return GetIDEBridgeAuthorizedKeys200TextResponse(""), nil
		}
		return GetIDEBridgeAuthorizedKeys503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if ws.Status != string(WorkspaceStatusRunning) {
		return GetIDEBridgeAuthorizedKeys200TextResponse(""), nil
	}
	enabled, err := s.repo.IsCapabilityEnabled(ctx, ws.TeamID, "local_ide_bridge")
	if err != nil {
		return GetIDEBridgeAuthorizedKeys503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !enabled {
		return GetIDEBridgeAuthorizedKeys200TextResponse(""), nil
	}

	members, err := s.repo.ListTeamMembers(ctx, ws.TeamID)
	if err != nil {
		return GetIDEBridgeAuthorizedKeys503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	membersByID := make(map[string]store.TeamMemberRecord, len(members))
	for _, m := range members {
		membersByID[m.ID] = m
	}

	entries, err := s.repo.ListActiveWorkspaceIDEPublicKeys(ctx, ws.ID)
	if err != nil {
		return GetIDEBridgeAuthorizedKeys503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	var out []string
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		member, ok := membersByID[entry.MemberID]
		if !ok || !canControlWorkspace(member, ws) {
			continue
		}
		dec, aclErr := s.aclEngine.Check(ctx, ws.TeamID, entry.MemberID, acl.Node{Path: "/team/workspaces"}, acl.ActionWrite)
		if aclErr != nil || dec.Reason == acl.ReasonSourceUnavailable {
			return GetIDEBridgeAuthorizedKeys503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "authorization source unavailable"}, nil
		}
		if !dec.Allowed {
			continue
		}
		clean, vErr := validateOpenSSHPublicKey(entry.SSHPublicKey)
		if vErr != nil || clean == "" {
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	if len(out) == 0 {
		return GetIDEBridgeAuthorizedKeys200TextResponse(""), nil
	}
	return GetIDEBridgeAuthorizedKeys200TextResponse(strings.Join(out, "\n") + "\n"), nil
}

// RunIDEBridgeTunnelClient connects to a Hymn workspace-scoped IDE tunnel endpoint using HTTP/1.1 Upgrade
// and streams stdin/stdout bidirectionally after 101 Switching Protocols. Suitable for OpenSSH ProxyCommand.
func RunIDEBridgeTunnelClient(ctx context.Context, tunnelURL, token string, stdin io.Reader, stdout io.Writer) error {
	cleanURL := strings.TrimSpace(tunnelURL)
	cleanToken := strings.TrimSpace(token)
	if cleanURL == "" {
		return errors.New("tunnel URL is required")
	}
	if !strings.HasPrefix(cleanToken, ideBridgeTokenPrefix) || strings.ContainsAny(cleanToken, " \t\r\n") {
		return errors.New("valid hymn_ide_ token is required")
	}
	parsed, err := url.Parse(cleanURL)
	if err != nil || parsed.Host == "" {
		return errors.New("invalid tunnel URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported tunnel scheme %q", parsed.Scheme)
	}
	dialAddr := parsed.Host
	if _, _, splitErr := net.SplitHostPort(dialAddr); splitErr != nil {
		if scheme == "https" {
			dialAddr = net.JoinHostPort(parsed.Hostname(), "443")
		} else {
			dialAddr = net.JoinHostPort(parsed.Hostname(), "80")
		}
	}

	netDialer := &net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	if scheme == "https" {
		tlsDialer := &tls.Dialer{
			NetDialer: netDialer,
			Config: &tls.Config{
				MinVersion: tls.VersionTLS12,
				ServerName: parsed.Hostname(),
			},
		}
		conn, err = tlsDialer.DialContext(ctx, "tcp", dialAddr)
	} else {
		conn, err = netDialer.DialContext(ctx, "tcp", dialAddr)
	}
	if err != nil {
		return fmt.Errorf("dial tunnel endpoint: %w", err)
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	defer func() { _ = conn.Close() }()

	reqURI := parsed.RequestURI()
	if reqURI == "" {
		reqURI = "/"
	}
	reqText := fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\n",
		reqURI,
		parsed.Host,
		cleanToken,
		ideBridgeUpgradeProto,
	)
	if _, err := io.WriteString(conn, reqText); err != nil {
		return fmt.Errorf("write upgrade request: %w", err)
	}

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		return fmt.Errorf("read tunnel response status: %w", err)
	}
	statusLine = strings.TrimSpace(statusLine)
	upgradeOK := false
	for {
		line, hErr := br.ReadString('\n')
		if hErr != nil {
			return fmt.Errorf("read tunnel response header: %w", hErr)
		}
		if line == "\r\n" || line == "\n" {
			break
		}
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "Upgrade") && hasUpgradeToken(v, ideBridgeUpgradeProto) {
			upgradeOK = true
		}
	}
	if !strings.Contains(statusLine, " 101 ") || !upgradeOK {
		return fmt.Errorf("tunnel upgrade rejected: %s", statusLine)
	}

	if buffered := br.Buffered(); buffered > 0 {
		if _, err := io.CopyN(stdout, br, int64(buffered)); err != nil {
			return err
		}
	}

	inDone := make(chan struct{})
	go func() {
		defer close(inDone)
		if stdin != nil {
			_, _ = io.Copy(conn, stdin)
		}
		if halfCloser, ok := conn.(interface{ CloseWrite() error }); ok {
			_ = halfCloser.CloseWrite()
		}
	}()

	_, copyErr := io.Copy(stdout, conn)
	_ = conn.Close()
	if closer, ok := stdin.(io.Closer); ok {
		_ = closer.Close()
		<-inDone
	} else {
		select {
		case <-inDone:
		default:
		}
	}
	if copyErr != nil && ctx.Err() != nil {
		return nil
	}
	if errors.Is(copyErr, net.ErrClosed) {
		return nil
	}
	return copyErr
}

func controlPlaneOriginURL(domain string) string {
	d := strings.TrimSpace(domain)
	if d == "" {
		return "http://localhost:8080"
	}
	if strings.HasPrefix(d, "http://") || strings.HasPrefix(d, "https://") {
		return strings.TrimRight(d, "/")
	}
	lower := strings.ToLower(d)
	if strings.HasPrefix(lower, "localhost") || strings.HasPrefix(lower, "127.0.0.1") || strings.HasSuffix(lower, ".local") || strings.Contains(lower, ".local:") {
		return "http://" + d
	}
	return "https://" + d
}
