// Package api implements Hymn's OpenAPI HTTP handlers.
package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/capability"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/harness"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/preview"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/containerproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/httpproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/localllm"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sshproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

const defaultSessionTTL = 7 * 24 * time.Hour

// ServerOptions configures the Hymn control plane API server.
type ServerOptions struct {
	WorkspaceLookup           func(context.Context, string, string) ([]netip.Addr, error)
	Domain                    string
	Version                   string
	Pool                      *pgxpool.Pool
	Repo                      store.Repository
	ACLEngine                 acl.Engine
	GatewayAdapter            modelauth.GatewayAdapter
	Sealer                    crypto.Sealer
	GitAdapter                gitadapter.Adapter
	HarnessAdapter            harness.Adapter
	WorkspaceAdapter          workspace.Adapter
	IDEBridgeDialer           IDEBridgeDialer
	PreviewRuntime            preview.RuntimeAdapter
	SleepManager              *workspace.SleepManager
	SSHExecutor               sshproxy.Executor
	SQLExecutor               sqlproxy.Executor
	ContainerExecutor         containerproxy.Executor
	HTTPProxyExecutor         httpproxy.Executor
	LocalLLMProber            localllm.Prober
	RegistrationMode          config.RegistrationMode
	LiteLLMBaseURL            string
	LiteLLMAllowedURLs        []string
	LiteLLMMasterKey          string
	MasterKey                 string
	CoderAccessURL            string
	CoderSessionToken         string
	CoderTemplateID           string
	CoderTemplateName         string
	ForgejoBaseURL            string
	WorkspaceMaxTotalMemoryMB int32
	SessionTTL                time.Duration
	ArenaAdoptionLease        time.Duration
	TrustedOrigins            []string
	Now                       func() time.Time
}

// Server implements StrictServerInterface for the Hymn control plane API.
type Server struct {
	workspaceLookup    func(context.Context, string, string) ([]netip.Addr, error)
	domain             string
	version            string
	pool               *pgxpool.Pool
	repo               store.Repository
	aclEngine          acl.Engine
	gatewayAdapter     modelauth.GatewayAdapter
	sealer             crypto.Sealer
	gitAdapter         gitadapter.Adapter
	harnessAdapter     harness.Adapter
	workspaceAdapter   workspace.Adapter
	ideBridgeDialer    IDEBridgeDialer
	ideBridgeHub       *IDEBridgeHub
	previewRuntime     preview.RuntimeAdapter
	sleepManager       *workspace.SleepManager
	sshExecutor        sshproxy.Executor
	sqlExecutor        sqlproxy.Executor
	containerExecutor  containerproxy.Executor
	httpProxyExecutor  httpproxy.Executor
	localLLMProber     localllm.Prober
	arenaMu            sync.Mutex
	adoptingTopics     map[string]struct{}
	arenaAdoptionLease time.Duration
	workspaceMu        sync.Mutex
	fileLaneMu         sync.Mutex
	botMu              sync.Mutex
	registrationMode   config.RegistrationMode
	liteLLMBaseURL     string
	allowedLiteLLMURLs []string
	forgejoBaseURL     string
	sessionTTL         time.Duration
	trustedOrigins     []string
	reviewTokenKey     []byte
	shareVerifiers     chan struct{}
	now                func() time.Time
}

// NewServer constructs an API server with database, ACL, and gateway dependencies.
func NewServer(opts ServerOptions) *Server {
	repo := opts.Repo
	if repo == nil && opts.Pool != nil {
		repo = store.NewPostgresRepository(opts.Pool)
	}

	aclEngine := opts.ACLEngine
	if aclEngine == nil {
		var dir acl.Directory
		if opts.Pool != nil {
			dir = store.NewACLDirectory(sqlcdb.New(opts.Pool))
		}
		aclEngine = acl.NewEngine(dir)
	}

	cleanLiteLLMBase, baseErr := modelauth.ValidateGatewayURL(opts.LiteLLMBaseURL)
	if baseErr != nil {
		cleanLiteLLMBase = ""
	}
	allowedLiteLLMURLs, allowErr := modelauth.BuildAllowedGatewayURLs(cleanLiteLLMBase, opts.LiteLLMAllowedURLs)
	if allowErr != nil {
		allowedLiteLLMURLs = nil
	}

	gatewayAdapter := opts.GatewayAdapter
	if gatewayAdapter == nil {
		gatewayAdapter = modelauth.NewLiteLLMAdapter(nil, opts.LiteLLMMasterKey, allowedLiteLLMURLs...)
	}

	sealer := opts.Sealer
	if sealer == nil && opts.MasterKey != "" {
		if s, err := crypto.NewAESGCMSealer(opts.MasterKey); err == nil {
			sealer = s
		}
	}

	gitAdapter := opts.GitAdapter
	if gitAdapter == nil {
		gitAdapter = gitadapter.NewHTTPAdapter(nil)
	}

	harnessAdapter := opts.HarnessAdapter
	if harnessAdapter == nil {
		harnessAdapter = harness.NewT3CodeAdapter(gatewayAdapter, cleanLiteLLMBase, allowedLiteLLMURLs...)
	}

	workspaceAdapter := opts.WorkspaceAdapter
	if workspaceAdapter == nil {
		workspaceAdapter = workspace.NewCoderAdapter(opts.CoderAccessURL, opts.CoderSessionToken, opts.CoderTemplateID, opts.CoderTemplateName, nil)
	}
	ideBridgeDialer := opts.IDEBridgeDialer
	if ideBridgeDialer == nil {
		ideBridgeDialer = tcpIDEBridgeDialer{}
	}

	previewRuntime := opts.PreviewRuntime
	if previewRuntime == nil {
		previewRuntime = preview.NewCoderRuntimeAdapter(workspaceAdapter)
	}

	domain := opts.Domain
	if domain == "" {
		domain = "localhost"
	}

	sleepManager := opts.SleepManager
	if sleepManager == nil {
		sleepManager = workspace.NewSleepManager(NewRepoSleepStore(repo), workspaceAdapter, opts.WorkspaceMaxTotalMemoryMB)
	}

	sshExecutor := opts.SSHExecutor
	if sshExecutor == nil {
		sshExecutor = sshproxy.NewGolangSSHExecutor(sealer)
	}
	sqlExecutor := opts.SQLExecutor
	if sqlExecutor == nil {
		sqlExecutor = sqlproxy.NewPgxExecutor(sealer)
	}
	containerExecutor := opts.ContainerExecutor
	if containerExecutor == nil {
		containerExecutor = containerproxy.NewHTTPDockerExecutor(nil)
	}
	httpProxyExecutor := opts.HTTPProxyExecutor
	if httpProxyExecutor == nil {
		httpProxyExecutor = httpproxy.NewClientExecutor(nil, sealer)
	}
	localLLMProber := opts.LocalLLMProber
	if localLLMProber == nil {
		localLLMProber = localllm.NewHTTPProber(nil)
	}

	regMode := opts.RegistrationMode
	if regMode == "" {
		regMode = config.RegistrationInviteOnly
	}

	sessionTTL := opts.SessionTTL
	if sessionTTL <= 0 {
		sessionTTL = defaultSessionTTL
	}
	arenaLease := opts.ArenaAdoptionLease
	if arenaLease <= 0 {
		arenaLease = 15 * time.Second
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	if opts.WorkspaceLookup == nil {
		opts.WorkspaceLookup = net.DefaultResolver.LookupNetIP
	}
	reviewTokenKey := derivePublicReviewSigningKey(opts.MasterKey)

	return &Server{
		domain:             domain,
		version:            opts.Version,
		pool:               opts.Pool,
		repo:               repo,
		aclEngine:          aclEngine,
		gatewayAdapter:     gatewayAdapter,
		sealer:             sealer,
		gitAdapter:         gitAdapter,
		harnessAdapter:     harnessAdapter,
		workspaceAdapter:   workspaceAdapter,
		ideBridgeDialer:    ideBridgeDialer,
		ideBridgeHub:       NewIDEBridgeHub(),
		previewRuntime:     previewRuntime,
		sleepManager:       sleepManager,
		sshExecutor:        sshExecutor,
		sqlExecutor:        sqlExecutor,
		containerExecutor:  containerExecutor,
		httpProxyExecutor:  httpProxyExecutor,
		localLLMProber:     localLLMProber,
		adoptingTopics:     make(map[string]struct{}),
		arenaAdoptionLease: arenaLease,
		registrationMode:   regMode,
		liteLLMBaseURL:     cleanLiteLLMBase,
		allowedLiteLLMURLs: allowedLiteLLMURLs,
		forgejoBaseURL:     opts.ForgejoBaseURL,
		sessionTTL:         sessionTTL,
		trustedOrigins:     opts.TrustedOrigins,
		reviewTokenKey:     reviewTokenKey,
		workspaceLookup:    opts.WorkspaceLookup,
		shareVerifiers:     make(chan struct{}, shareLinkLockThreshold),
		now:                nowFn,
	}
}

func derivePublicReviewSigningKey(masterKey string) []byte {
	trimmed := strings.TrimSpace(masterKey)
	if trimmed != "" {
		mac := hmac.New(sha256.New, []byte(trimmed))
		_, _ = mac.Write([]byte("hymn:public-review-token:v1"))
		return mac.Sum(nil)
	}
	ephemeral := make([]byte, 32)
	if _, err := rand.Read(ephemeral); err != nil {
		return nil
	}
	return ephemeral
}

// GetHealthz reports server liveness and database connectivity status.
func (s *Server) GetHealthz(ctx context.Context, _ GetHealthzRequestObject) (GetHealthzResponseObject, error) {
	dbStatus := HealthDbDisabled
	if s.repo != nil {
		if err := s.repo.Ping(ctx); err != nil {
			dbStatus = HealthDbUnavailable
		} else {
			dbStatus = HealthDbOk
		}
	} else if s.pool != nil {
		if err := s.pool.Ping(ctx); err != nil {
			dbStatus = HealthDbUnavailable
		} else {
			dbStatus = HealthDbOk
		}
	}

	return GetHealthz200JSONResponse{
		Status:  HealthStatusOk,
		Version: s.version,
		Db:      dbStatus,
	}, nil
}

// ListCapabilities returns all 35 locked platform capability definitions.
func (s *Server) ListCapabilities(_ context.Context, _ ListCapabilitiesRequestObject) (ListCapabilitiesResponseObject, error) {
	defs := capability.All()
	items := make([]CapabilityDefinition, 0, len(defs))
	for _, d := range defs {
		items = append(items, CapabilityDefinition{
			Key:            CapabilityKey(d.Key),
			FeatureId:      d.FeatureID,
			Release:        CapabilityDefinitionRelease(d.Release),
			DefaultEnabled: d.DefaultEnabled,
			Shipped:        d.Shipped,
		})
	}

	return ListCapabilities200JSONResponse{
		Items: items,
	}, nil
}

func parseOpenAPIUUID(raw string) openapi_types.UUID {
	var id openapi_types.UUID
	_ = id.UnmarshalText([]byte(raw))
	return id
}

func toAPIUser(u store.UserRecord) User {
	return User{
		Id:          parseOpenAPIUUID(u.ID),
		Email:       u.Email,
		DisplayName: u.DisplayName,
		CreatedAt:   u.CreatedAt,
	}
}

func toAPITeam(t store.TeamRecord) Team {
	caps := make([]CapabilityKey, 0, len(t.EnabledCapabilities))
	for _, c := range t.EnabledCapabilities {
		caps = append(caps, CapabilityKey(c))
	}
	return Team{
		Id:                   parseOpenAPIUUID(t.ID),
		Name:                 t.Name,
		GitProvider:          GitProvider(t.GitProvider),
		ModelAuthMode:        ModelAuthMode(t.ModelAuthMode),
		ByosAccountSharing:   ByosAccountSharing(t.ByosAccountSharing),
		AclMode:              AclMode(t.ACLMode),
		EnabledCapabilities:  caps,
		CurrentMemberId:      parseOpenAPIUUID(t.CurrentMemberID),
		CurrentMemberIsOwner: t.CurrentMemberIsOwner,
		CreatedAt:            t.CreatedAt,
	}
}

func toAPITeamList(teams []store.TeamRecord) []Team {
	items := make([]Team, 0, len(teams))
	for _, t := range teams {
		items = append(items, toAPITeam(t))
	}
	return items
}

func toAPITeamMember(m store.TeamMemberRecord) TeamMember {
	return TeamMember{
		Id:          parseOpenAPIUUID(m.ID),
		TeamId:      parseOpenAPIUUID(m.TeamID),
		MemberType:  TeamMemberType(m.MemberType),
		DisplayName: m.DisplayName,
		Email:       m.Email,
		IsOwner:     m.IsOwner,
		CreatedAt:   m.CreatedAt,
	}
}

func toAPITeamInvite(inv store.TeamInviteRecord) TeamInvite {
	return TeamInvite{
		Id:        parseOpenAPIUUID(inv.ID),
		TeamId:    parseOpenAPIUUID(inv.TeamID),
		Code:      inv.Code,
		MaxUses:   inv.MaxUses,
		UseCount:  inv.UseCount,
		ExpiresAt: inv.ExpiresAt,
		Revoked:   inv.Revoked,
		CreatedAt: inv.CreatedAt,
	}
}

func (s *Server) validateTeamGatewayURL(raw string) (string, error) {
	clean, err := modelauth.ValidateGatewayURL(raw)
	if err != nil {
		return "", err
	}
	if clean == "" {
		return "", nil
	}
	allowed, ok := modelauth.IsAllowedGatewayURL(clean, s.allowedLiteLLMURLs)
	if !ok {
		return "", errors.New("gatewayBaseUrl is not permitted by deployment LiteLLM allowlist")
	}
	return allowed, nil
}

func toAPIModelAuthConfig(rec store.TeamModelAuthRecord, fallbackBaseURL string, allowedURLs []string) (TeamModelAuthConfig, error) {
	policy, err := modelauth.ResolveWorkspacePolicy(rec.ModelAuthMode, rec.ByosAccountSharing)
	if err != nil {
		return TeamModelAuthConfig{}, err
	}
	effectiveGateway := rec.GatewayBaseURL
	if effectiveGateway == "" {
		effectiveGateway = fallbackBaseURL
	}
	_, gatewayAllowed := modelauth.IsAllowedGatewayURL(effectiveGateway, allowedURLs)

	return TeamModelAuthConfig{
		TeamId:             parseOpenAPIUUID(rec.TeamID),
		ModelAuthMode:      ModelAuthMode(rec.ModelAuthMode),
		ByosAccountSharing: ByosAccountSharing(rec.ByosAccountSharing),
		GatewayBaseUrl:     rec.GatewayBaseURL,
		DefaultModel:       rec.DefaultModel,
		RpmLimit:           rec.RPMLimit,
		MonthlyBudgetCents: rec.MonthlyBudgetCents,
		GatewayConfigured:  effectiveGateway != "" && gatewayAllowed,
		WorkspacePolicy: WorkspaceModelPolicy{
			CredentialMountPolicy:         CredentialMountPolicy(policy.CredentialMountPolicy),
			DirectLoginAllowed:            policy.DirectLoginAllowed,
			StaticCredentialCopyForbidden: policy.StaticCredentialCopyForbid,
			InjectGatewayEnv:              policy.InjectGatewayEnv,
			UpstreamSecretsInWorkspace:    policy.UpstreamSecretsInWorkspace,
		},
	}, nil
}

func parseOptionalOpenAPIUUID(raw string) *openapi_types.UUID {
	if raw == "" {
		return nil
	}
	id := parseOpenAPIUUID(raw)
	return &id
}

func parseUUIDSlice(ids []string) []openapi_types.UUID {
	out := make([]openapi_types.UUID, 0, len(ids))
	for _, raw := range ids {
		out = append(out, parseOpenAPIUUID(raw))
	}
	return out
}

func toAPIGitRepo(r store.GitRepoRecord) GitRepository {
	return GitRepository{
		Id:                    parseOpenAPIUUID(r.ID),
		TeamId:                parseOpenAPIUUID(r.TeamID),
		Provider:              GitProvider(r.Provider),
		Name:                  r.Name,
		RemoteUrl:             r.RemoteURL,
		Owner:                 r.Owner,
		RepoName:              r.RepoName,
		DefaultBranch:         r.DefaultBranch,
		HasAccessToken:        r.EncryptedAccessToken != "",
		HasCiWebhookSecret:    r.EncryptedCIWebhookSecret != "",
		LastSyncedEventCursor: r.LastSyncedEventCursor,
		LastCommitSha:         r.LastCommitSHA,
		LastSyncedAt:          r.LastSyncedAt,
		CreatedAt:             r.CreatedAt,
	}
}

func toAPITaskCard(t store.TaskCardRecord) TaskCard {
	prStatus := TaskPrStatus(t.PRStatus)
	if prStatus == "" {
		prStatus = TaskPrStatusNone
	}
	return TaskCard{
		Id:                  parseOpenAPIUUID(t.ID),
		TeamId:              parseOpenAPIUUID(t.TeamID),
		RepoId:              parseOptionalOpenAPIUUID(t.RepoID),
		SeqNumber:           t.SeqNumber,
		ExternalIssueId:     t.ExternalIssueID,
		Title:               t.Title,
		Description:         t.Description,
		Kind:                TaskKind(t.Kind),
		Status:              TaskStatus(t.Status),
		Priority:            TaskPriority(t.Priority),
		AssigneeMemberId:    parseOptionalOpenAPIUUID(t.AssigneeMemberID),
		AssigneeDisplayName: t.AssigneeDisplayName,
		BranchName:          t.BranchName,
		PrUrl:               t.PRURL,
		PrStatus:            prStatus,
		WorkspaceId:         parseOptionalOpenAPIUUID(t.WorkspaceID),
		CreatedAt:           t.CreatedAt,
		UpdatedAt:           t.UpdatedAt,
	}
}

func toAPIWorkspace(ws store.WorkspaceRecord) PersonalWorkspace {
	lastActive := ws.UpdatedAt
	if ws.LastActiveAt != nil {
		lastActive = *ws.LastActiveAt
	}
	return PersonalWorkspace{
		Id:                         parseOpenAPIUUID(ws.ID),
		TeamId:                     parseOpenAPIUUID(ws.TeamID),
		MemberId:                   parseOpenAPIUUID(ws.MemberID),
		RepoId:                     parseOptionalOpenAPIUUID(ws.RepoID),
		BlueprintId:                parseOptionalOpenAPIUUID(ws.BlueprintID),
		ClonedFromSnapshotId:       parseOptionalOpenAPIUUID(ws.ClonedFromSnapshotID),
		Name:                       ws.Name,
		BranchName:                 ws.BranchName,
		Status:                     WorkspaceStatus(ws.Status),
		HarnessType:                HarnessType(ws.HarnessType),
		HarnessUrl:                 ws.HarnessURL,
		CredentialMountPolicy:      CredentialMountPolicy(ws.CredentialMountPolicy),
		DirectLoginAllowed:         ws.DirectLoginAllowed,
		UpstreamSecretsInWorkspace: ws.UpstreamSecretsInWorkspace,
		CpuMillicores:              ws.CPUMillicores,
		MemoryMb:                   ws.MemoryMB,
		IdleTimeoutMinutes:         ws.IdleTimeoutMinutes,
		LastActiveAt:               lastActive,
		LastSleptAt:                ws.LastSleptAt,
		CreatedAt:                  ws.CreatedAt,
		UpdatedAt:                  ws.UpdatedAt,
	}
}

// SleepManager returns the server's workspace sleep manager for periodic idle-sleep sweeps.
func (s *Server) SleepManager() *workspace.SleepManager {
	return s.sleepManager
}

// SweepIdleWorkspaces executes idle-workspace sleep sweeps while holding the host workspace budget lock.
func (s *Server) SweepIdleWorkspaces(ctx context.Context, now time.Time) ([]string, error) {
	s.workspaceMu.Lock()
	defer s.workspaceMu.Unlock()
	return s.sleepManager.SleepIdleWorkspaces(ctx, now)
}

func isSourceUnavailable(err error) bool {
	return errors.Is(err, store.ErrDatabaseUnavailable)
}

func strictServerHandlerOptions() StrictHTTPServerOptions {
	return StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  JSONRequestErrorHandler,
		ResponseErrorHandlerFunc: JSONResponseErrorHandler,
	}
}

// IDEBridgeHub returns the server's live IDE bridge tunnel hub.
func (s *Server) IDEBridgeHub() *IDEBridgeHub {
	return s.ideBridgeHub
}

func (s *Server) previewSlugBelongsToTeam(ctx context.Context, teamID, slug string) (bool, error) {
	if s.repo == nil {
		return false, store.ErrDatabaseUnavailable
	}
	return s.repo.ExistsPreviewSlugInTeam(ctx, teamID, slug)
}

// NewHTTPHandler builds the configured OpenAPI HTTP handler with session, IDE tunnel, CI HMAC, and CSRF middleware.
func NewHTTPHandler(srv *Server) http.Handler {
	strictHandler := NewStrictHandlerWithOptions(
		srv,
		[]StrictMiddlewareFunc{SessionMiddleware()},
		strictServerHandlerOptions(),
	)
	baseHandler := HandlerWithOptions(strictHandler, StdHTTPServerOptions{
		ErrorHandlerFunc: JSONStdErrorHandler,
	})
	return PreviewBugCORSMiddlewareWithChecker(srv.domain, srv.trustedOrigins, srv.previewSlugBelongsToTeam)(
		CSRFMiddlewareWithPreviewChecker(srv.trustedOrigins, srv.domain, srv.previewSlugBelongsToTeam)(
			limitRequestBodies(ideBridgeTunnelMiddleware(srv)(
				ciWebhookAuthMiddleware(srv)(baseHandler),
			)),
		),
	)
}

func limitRequestBodies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const maxBody = 8 << 20
		if r.ContentLength > maxBody {
			writeAPIError(w, http.StatusRequestEntityTooLarge, INVALIDARGUMENT, "request body too large")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}
