package sshproxy

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"golang.org/x/crypto/ssh"
)

// ErrSourceUnavailable indicates the target SSH host is unreachable, misconfigured, or failed verification.
var ErrSourceUnavailable = errors.New("sshproxy: target SSH host unavailable")

const maxOutputBytes = 64 * 1024

// ExecRequest describes a verified SSH command execution request.
type ExecRequest struct {
	Host               string
	Port               int32
	Username           string
	EncryptedSecret    string
	HostKeyFingerprint string
	Command            string
	Timeout            time.Duration
}

// ExecResult captures command exit code and bounded output streams.
type ExecResult struct {
	ExitCode int32
	Stdout   string
	Stderr   string
}

// Executor abstracts SSH command execution so handlers can be tested cleanly.
type Executor interface {
	Exec(ctx context.Context, req ExecRequest) (ExecResult, error)
}

// GolangSSHExecutor implements Executor using golang.org/x/crypto/ssh with mandatory SHA256 host key pinning.
type GolangSSHExecutor struct {
	sealer crypto.Sealer
}

// NewGolangSSHExecutor constructs a GolangSSHExecutor backed by an AES-256-GCM sealer.
func NewGolangSSHExecutor(sealer crypto.Sealer) *GolangSSHExecutor {
	return &GolangSSHExecutor{sealer: sealer}
}

// VerifyHostKeyFingerprint verifies a server's SSH public key against the expected SHA256 fingerprint (fail-closed).
func VerifyHostKeyFingerprint(expectedFingerprint string) ssh.HostKeyCallback {
	expected := normalizeFingerprint(expectedFingerprint)
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if expected == "" {
			return fmt.Errorf("%w: host_key_fingerprint is required", ErrSourceUnavailable)
		}
		actual := normalizeFingerprint(ssh.FingerprintSHA256(key))
		if len(actual) != len(expected) || subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) != 1 {
			return fmt.Errorf("%w: host key fingerprint mismatch", ErrSourceUnavailable)
		}
		return nil
	}
}

func normalizeFingerprint(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(trimmed, "SHA256:")
	return strings.TrimRight(trimmed, "=")
}

// Exec unseals credentials right before dialing, pins the SSH host key, and runs the command with bounded output.
func (e *GolangSSHExecutor) Exec(ctx context.Context, req ExecRequest) (ExecResult, error) {
	host := strings.TrimSpace(req.Host)
	user := strings.TrimSpace(req.Username)
	if host == "" || user == "" {
		return ExecResult{}, fmt.Errorf("%w: target host and user are required", ErrSourceUnavailable)
	}
	if strings.TrimSpace(req.Command) == "" {
		return ExecResult{}, fmt.Errorf("%w: command is required", ErrInvalidCommand)
	}
	if strings.TrimSpace(req.HostKeyFingerprint) == "" {
		return ExecResult{}, fmt.Errorf("%w: host key fingerprint is required", ErrSourceUnavailable)
	}
	if e.sealer == nil || req.EncryptedSecret == "" {
		return ExecResult{}, fmt.Errorf("%w: sealed SSH credential unavailable", ErrSourceUnavailable)
	}

	secret, err := e.sealer.Open(req.EncryptedSecret)
	if err != nil {
		return ExecResult{}, fmt.Errorf("%w: failed to unseal SSH credential", ErrSourceUnavailable)
	}

	authMethod, err := buildAuthMethod(secret)
	if err != nil {
		return ExecResult{}, fmt.Errorf("%w: invalid SSH credential format", ErrSourceUnavailable)
	}

	port := req.Port
	if port <= 0 || port > 65535 {
		port = 22
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{authMethod},
		HostKeyCallback: VerifyHostKeyFingerprint(req.HostKeyFingerprint),
		Timeout:         timeout,
	}

	addr := net.JoinHostPort(host, strconv.Itoa(int(port)))
	dialer := &net.Dialer{Timeout: timeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return ExecResult{}, fmt.Errorf("%w: ssh dial failed", ErrSourceUnavailable)
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(rawConn, addr, cfg)
	if err != nil {
		_ = rawConn.Close()
		return ExecResult{}, fmt.Errorf("%w: ssh handshake failed: %w", ErrSourceUnavailable, err)
	}
	client := ssh.NewClient(sshConn, chans, reqs)
	defer func() {
		_ = client.Close()
	}()

	session, err := client.NewSession()
	if err != nil {
		return ExecResult{}, fmt.Errorf("%w: failed to open ssh session", ErrSourceUnavailable)
	}
	defer func() {
		_ = session.Close()
	}()

	var stdoutBuf, stderrBuf limitedBuffer
	session.Stdout = &stdoutBuf
	session.Stderr = &stderrBuf

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- session.Run(req.Command)
	}()

	select {
	case <-runCtx.Done():
		_ = session.Signal(ssh.SIGKILL)
		return ExecResult{}, fmt.Errorf("%w: ssh command timed out", ErrSourceUnavailable)
	case runErr := <-done:
		if runErr != nil {
			var exitErr *ssh.ExitError
			if errors.As(runErr, &exitErr) {
				return ExecResult{
					ExitCode: int32(exitErr.ExitStatus()),
					Stdout:   stdoutBuf.String(),
					Stderr:   stderrBuf.String(),
				}, nil
			}
			return ExecResult{}, fmt.Errorf("%w: ssh command execution failed", ErrSourceUnavailable)
		}
	}

	return ExecResult{
		ExitCode: 0,
		Stdout:   stdoutBuf.String(),
		Stderr:   stderrBuf.String(),
	}, nil
}

func buildAuthMethod(secret string) (ssh.AuthMethod, error) {
	if strings.Contains(secret, "BEGIN ") {
		signer, err := ssh.ParsePrivateKey([]byte(secret))
		if err != nil {
			return nil, err
		}
		return ssh.PublicKeys(signer), nil
	}
	return ssh.Password(secret), nil
}

type limitedBuffer struct {
	buf bytes.Buffer
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := maxOutputBytes - b.buf.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = b.buf.Write(p[:remaining])
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) String() string {
	return b.buf.String()
}

var _ io.Writer = (*limitedBuffer)(nil)
