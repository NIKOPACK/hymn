// Package api implements Hymn's OpenAPI HTTP handlers.
package api

import (
	"context"

	"github.com/hymn-dev/hymn/apps/server/internal/capability"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Server implements StrictServerInterface for the Hymn control plane API.
type Server struct {
	version string
	pool    *pgxpool.Pool
}

// NewServer constructs an API server backed by an optional PostgreSQL pool.
func NewServer(version string, pool *pgxpool.Pool) *Server {
	return &Server{
		version: version,
		pool:    pool,
	}
}

// GetHealthz reports server liveness and database connectivity status.
func (s *Server) GetHealthz(ctx context.Context, _ GetHealthzRequestObject) (GetHealthzResponseObject, error) {
	dbStatus := HealthDbDisabled
	if s.pool != nil {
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
