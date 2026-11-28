// Package api implements Hymn's OpenAPI HTTP handlers.
package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/capability"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

const defaultSessionTTL = 7 * 24 * time.Hour

// ServerOptions configures the Hymn control plane API server.
type ServerOptions struct {
	Version          string
	Pool             *pgxpool.Pool
	Repo             store.Repository
	ACLEngine        acl.Engine
	GatewayAdapter   modelauth.GatewayAdapter
	RegistrationMode config.RegistrationMode
	LiteLLMBaseURL   string
	LiteLLMMasterKey string
	SessionTTL       time.Duration
	TrustedOrigins   []string
}

// Server implements StrictServerInterface for the Hymn control plane API.
type Server struct {
	version          string
	pool             *pgxpool.Pool
	repo             store.Repository
	aclEngine        acl.Engine
	gatewayAdapter   modelauth.GatewayAdapter
	registrationMode config.RegistrationMode
	liteLLMBaseURL   string
	sessionTTL       time.Duration
	trustedOrigins   []string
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
		aclEngine = acl.NewEgalitarianEngine(dir)
	}

	gatewayAdapter := opts.GatewayAdapter
	if gatewayAdapter == nil {
		gatewayAdapter = modelauth.NewLiteLLMAdapter(nil, opts.LiteLLMMasterKey)
	}

	regMode := opts.RegistrationMode
	if regMode == "" {
		regMode = config.RegistrationInviteOnly
	}

	sessionTTL := opts.SessionTTL
	if sessionTTL <= 0 {
		sessionTTL = defaultSessionTTL
	}

	return &Server{
		version:          opts.Version,
		pool:             opts.Pool,
		repo:             repo,
		aclEngine:        aclEngine,
		gatewayAdapter:   gatewayAdapter,
		registrationMode: regMode,
		liteLLMBaseURL:   opts.LiteLLMBaseURL,
		sessionTTL:       sessionTTL,
		trustedOrigins:   opts.TrustedOrigins,
	}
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

func toAPIModelAuthConfig(rec store.TeamModelAuthRecord, fallbackBaseURL string) (TeamModelAuthConfig, error) {
	policy, err := modelauth.ResolveWorkspacePolicy(rec.ModelAuthMode, rec.ByosAccountSharing)
	if err != nil {
		return TeamModelAuthConfig{}, err
	}
	effectiveGateway := rec.GatewayBaseURL
	if effectiveGateway == "" {
		effectiveGateway = fallbackBaseURL
	}

	return TeamModelAuthConfig{
		TeamId:             parseOpenAPIUUID(rec.TeamID),
		ModelAuthMode:      ModelAuthMode(rec.ModelAuthMode),
		ByosAccountSharing: ByosAccountSharing(rec.ByosAccountSharing),
		GatewayBaseUrl:     rec.GatewayBaseURL,
		DefaultModel:       rec.DefaultModel,
		RpmLimit:           rec.RPMLimit,
		MonthlyBudgetCents: rec.MonthlyBudgetCents,
		GatewayConfigured:  effectiveGateway != "",
		WorkspacePolicy: WorkspaceModelPolicy{
			CredentialMountPolicy:         CredentialMountPolicy(policy.CredentialMountPolicy),
			DirectLoginAllowed:            policy.DirectLoginAllowed,
			StaticCredentialCopyForbidden: policy.StaticCredentialCopyForbid,
			InjectGatewayEnv:              policy.InjectGatewayEnv,
			UpstreamSecretsInWorkspace:    policy.UpstreamSecretsInWorkspace,
		},
	}, nil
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

// NewHTTPHandler builds the configured OpenAPI HTTP handler with session and CSRF middleware.
func NewHTTPHandler(srv *Server) http.Handler {
	strictHandler := NewStrictHandlerWithOptions(
		srv,
		[]StrictMiddlewareFunc{SessionMiddleware()},
		strictServerHandlerOptions(),
	)
	baseHandler := HandlerWithOptions(strictHandler, StdHTTPServerOptions{
		ErrorHandlerFunc: JSONStdErrorHandler,
	})
	return CSRFMiddleware(srv.trustedOrigins)(baseHandler)
}
