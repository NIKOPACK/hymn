package store

import (
	"context"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

var validPathSegmentPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

type canonicalNodeSpec struct {
	Path       string
	ParentPath string
	Name       string
	NodeKind   string
}

var canonicalNodes = []canonicalNodeSpec{
	{Path: "/team", ParentPath: "", Name: "Team Space", NodeKind: "root"},
	{Path: "/team/governance", ParentPath: "/team", Name: "Governance", NodeKind: "folder"},
	{Path: "/team/workspaces", ParentPath: "/team", Name: "Workspaces & Snapshots", NodeKind: "folder"},
	{Path: "/team/resources", ParentPath: "/team", Name: "Resources & Proxies", NodeKind: "folder"},
	{Path: "/team/resources/prod", ParentPath: "/team/resources", Name: "Production Targets", NodeKind: "folder"},
	{Path: "/team/resources/staging", ParentPath: "/team/resources", Name: "Staging & Test Targets", NodeKind: "folder"},
	{Path: "/team/resources/api-gateway", ParentPath: "/team/resources", Name: "API Gateway", NodeKind: "folder"},
	{Path: "/team/code", ParentPath: "/team", Name: "Code, Context & Arena", NodeKind: "folder"},
	{Path: "/team/qa", ParentPath: "/team", Name: "QA & Defects", NodeKind: "folder"},
	{Path: "/team/delivery", ParentPath: "/team", Name: "Delivery & Gates", NodeKind: "folder"},
}

type presetRoleSpec struct {
	Name        string
	Slug        string
	LandingView string
	Grants      map[string]string
}

var presetRoles = []presetRoleSpec{
	{
		Name:        "Admin",
		Slug:        "admin",
		LandingView: "access",
		Grants: map[string]string{
			"/team": "manage",
		},
	},
	{
		Name:        "Lead",
		Slug:        "lead",
		LandingView: "arena",
		Grants: map[string]string{
			"/team":                       "read",
			"/team/governance":            "deny",
			"/team/workspaces":            "use",
			"/team/resources":             "read",
			"/team/resources/prod":        "approve",
			"/team/resources/staging":     "use",
			"/team/resources/api-gateway": "use",
			"/team/code":                  "manage",
			"/team/qa":                    "manage",
			"/team/delivery":              "manage",
		},
	},
	{
		Name:        "Developer",
		Slug:        "developer",
		LandingView: "desk",
		Grants: map[string]string{
			"/team":                       "read",
			"/team/governance":            "deny",
			"/team/workspaces":            "use",
			"/team/resources":             "read",
			"/team/resources/prod":        "deny",
			"/team/resources/staging":     "use",
			"/team/resources/api-gateway": "use",
			"/team/code":                  "use",
			"/team/qa":                    "read",
			"/team/delivery":              "read",
		},
	},
	{
		Name:        "QA",
		Slug:        "qa",
		LandingView: "desk",
		Grants: map[string]string{
			"/team":                       "read",
			"/team/governance":            "deny",
			"/team/workspaces":            "use",
			"/team/resources":             "read",
			"/team/resources/prod":        "deny",
			"/team/resources/staging":     "use",
			"/team/resources/api-gateway": "read",
			"/team/code":                  "read",
			"/team/qa":                    "use",
			"/team/delivery":              "read",
		},
	},
	{
		Name:        "Doc Writer",
		Slug:        "doc_writer",
		LandingView: "desk",
		Grants: map[string]string{
			"/team":            "read",
			"/team/governance": "deny",
			"/team/workspaces": "use",
			"/team/resources":  "deny",
			"/team/code":       "read",
			"/team/qa":         "read",
			"/team/delivery":   "read",
		},
	},
	{
		Name:        "External Reviewer",
		Slug:        "external_reviewer",
		LandingView: "arena",
		Grants: map[string]string{
			"/team":            "deny",
			"/team/governance": "deny",
			"/team/workspaces": "deny",
			"/team/resources":  "deny",
			"/team/code":       "read",
			"/team/qa":         "deny",
			"/team/delivery":   "deny",
		},
	},
}

func seedCanonicalPermissionNodesTx(ctx context.Context, q *sqlcdb.Queries, teamID pgtype.UUID) (map[string]pgtype.UUID, error) {
	nodeIDs := make(map[string]pgtype.UUID, len(canonicalNodes))

	for _, spec := range canonicalNodes {
		var parentID pgtype.UUID
		if spec.ParentPath != "" {
			pid, ok := nodeIDs[spec.ParentPath]
			if ok {
				parentID = pid
			}
		}

		if err := q.InsertPermissionNodeIfAbsent(ctx, sqlcdb.InsertPermissionNodeIfAbsentParams{
			TeamID:   teamID,
			ParentID: parentID,
			Path:     spec.Path,
			Name:     spec.Name,
			NodeKind: spec.NodeKind,
			IsSystem: true,
		}); err != nil {
			return nil, mapDBError(err)
		}

		nodeRow, err := q.GetPermissionNodeByPath(ctx, sqlcdb.GetPermissionNodeByPathParams{
			TeamID: teamID,
			Path:   spec.Path,
		})
		if err != nil {
			return nil, mapDBError(err)
		}
		nodeIDs[spec.Path] = nodeRow.ID
	}

	return nodeIDs, nil
}

func seedTeamACLDefaultsTx(ctx context.Context, q *sqlcdb.Queries, teamID pgtype.UUID) error {
	nodeIDs, err := seedCanonicalPermissionNodesTx(ctx, q, teamID)
	if err != nil {
		return err
	}

	roleCount, err := q.CountTeamRoles(ctx, teamID)
	if err != nil {
		return mapDBError(err)
	}
	if roleCount > 0 {
		return nil
	}

	for _, preset := range presetRoles {
		roleRow, err := q.CreateTeamRole(ctx, sqlcdb.CreateTeamRoleParams{
			TeamID:             teamID,
			Name:               preset.Name,
			Slug:               preset.Slug,
			IsPreset:           true,
			DefaultLandingView: preset.LandingView,
		})
		if err != nil {
			return mapDBError(err)
		}

		for nodePath, perm := range preset.Grants {
			nodeID, ok := nodeIDs[nodePath]
			if !ok {
				continue
			}
			if _, err := q.UpsertRoleACLEntry(ctx, sqlcdb.UpsertRoleACLEntryParams{
				TeamID:     teamID,
				NodeID:     nodeID,
				RoleID:     roleRow.ID,
				Permission: perm,
			}); err != nil {
				return mapDBError(err)
			}
		}
	}

	return nil
}

// ValidateResourceNodePath normalizes and validates that a custom node path sits safely under /team/resources/.
func ValidateResourceNodePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 255 {
		return "", ErrInvalidInput
	}
	if !strings.HasPrefix(trimmed, "/team/resources/") {
		return "", ErrInvalidInput
	}
	if strings.Contains(trimmed, "..") || strings.Contains(trimmed, "//") || strings.ContainsAny(trimmed, " \t\r\n\\") {
		return "", ErrInvalidInput
	}
	cleaned := path.Clean(trimmed)
	if !strings.HasPrefix(cleaned, "/team/resources/") {
		return "", ErrInvalidInput
	}
	rel := strings.TrimPrefix(cleaned, "/team/resources/")
	if rel == "" {
		return "", ErrInvalidInput
	}
	segments := strings.Split(rel, "/")
	for _, seg := range segments {
		if !validPathSegmentPattern.MatchString(seg) {
			return "", ErrInvalidInput
		}
	}
	return cleaned, nil
}

// ListPermissionNodes lists all permission tree nodes for a team space.
func (r *PostgresRepository) ListPermissionNodes(ctx context.Context, teamID string) ([]PermissionNodeRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListPermissionNodes(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]PermissionNodeRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPermissionNodeRecord(row))
	}
	return out, nil
}

// CreatePermissionNode creates a custom resource folder or target under /team/resources/.
func (r *PostgresRepository) CreatePermissionNode(ctx context.Context, params CreatePermissionNodeParams) (PermissionNodeRecord, error) {
	if r.pool == nil {
		return PermissionNodeRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return PermissionNodeRecord{}, ErrNotFound
	}
	cleanPath, err := ValidateResourceNodePath(params.Path)
	if err != nil {
		return PermissionNodeRecord{}, err
	}
	name := strings.TrimSpace(params.Name)
	if name == "" || len(name) > 80 {
		return PermissionNodeRecord{}, ErrInvalidInput
	}
	nodeKind := params.NodeKind
	if nodeKind == "" {
		nodeKind = "folder"
	}
	if nodeKind != "folder" && nodeKind != "resource" {
		return PermissionNodeRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return PermissionNodeRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := seedCanonicalPermissionNodesTx(ctx, qtx, parsedTeamID); err != nil {
		return PermissionNodeRecord{}, err
	}

	parentPath := path.Dir(cleanPath)
	parentRow, err := qtx.GetPermissionNodeByPath(ctx, sqlcdb.GetPermissionNodeByPathParams{
		TeamID: parsedTeamID,
		Path:   parentPath,
	})
	if err != nil {
		return PermissionNodeRecord{}, mapDBError(err)
	}

	row, err := qtx.CreatePermissionNode(ctx, sqlcdb.CreatePermissionNodeParams{
		TeamID:   parsedTeamID,
		ParentID: parentRow.ID,
		Path:     cleanPath,
		Name:     name,
		NodeKind: nodeKind,
		IsSystem: false,
	})
	if err != nil {
		return PermissionNodeRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return PermissionNodeRecord{}, mapDBError(err)
	}

	return toPermissionNodeRecord(row), nil
}

// DeletePermissionNode deletes a custom (non-system) permission node when no managed resources remain bound to it or its subtree.
func (r *PostgresRepository) DeletePermissionNode(ctx context.Context, teamID, nodeID string) error {
	if r.pool == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}
	parsedNodeID, err := parseUUID(nodeID)
	if err != nil {
		return ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	nodeRow, err := qtx.GetPermissionNode(ctx, sqlcdb.GetPermissionNodeParams{
		TeamID: parsedTeamID,
		ID:     parsedNodeID,
	})
	if err != nil {
		return mapDBError(err)
	}
	if nodeRow.IsSystem {
		return ErrSystemNodeProtected
	}

	boundCount, err := qtx.CountManagedResourcesUnderNodePath(ctx, sqlcdb.CountManagedResourcesUnderNodePathParams{
		TeamID:  parsedTeamID,
		Column2: nodeRow.Path,
	})
	if err != nil {
		return mapDBError(err)
	}
	if boundCount > 0 {
		return ErrNodeInUse
	}

	affected, err := qtx.DeletePermissionNode(ctx, sqlcdb.DeletePermissionNodeParams{
		TeamID: parsedTeamID,
		ID:     parsedNodeID,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return ErrNodeInUse
		}
		return mapDBError(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

// ListTeamRoles returns all ACL roles for a team space with bound member counts.
func (r *PostgresRepository) ListTeamRoles(ctx context.Context, teamID string) ([]TeamRoleRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListTeamRoles(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]TeamRoleRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, TeamRoleRecord{
			ID:                 formatUUID(row.ID),
			TeamID:             formatUUID(row.TeamID),
			Name:               row.Name,
			Slug:               row.Slug,
			IsPreset:           row.IsPreset,
			DefaultLandingView: row.DefaultLandingView,
			MemberCount:        row.MemberCount,
			CreatedAt:          row.CreatedAt.Time,
			UpdatedAt:          row.UpdatedAt.Time,
		})
	}
	return out, nil
}

// CreateTeamRole creates a new custom ACL role in a team space.
func (r *PostgresRepository) CreateTeamRole(ctx context.Context, params CreateTeamRoleParams) (TeamRoleRecord, error) {
	if r.queries == nil {
		return TeamRoleRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return TeamRoleRecord{}, ErrNotFound
	}

	name := strings.TrimSpace(params.Name)
	slug := normalizeRoleSlug(params.Slug, name)
	landing := normalizeLandingView(params.DefaultLandingView)
	if name == "" || len(name) > 64 || slug == "" || landing == "" {
		return TeamRoleRecord{}, ErrInvalidInput
	}

	row, err := r.queries.CreateTeamRole(ctx, sqlcdb.CreateTeamRoleParams{
		TeamID:             parsedTeamID,
		Name:               name,
		Slug:               slug,
		IsPreset:           false,
		DefaultLandingView: landing,
	})
	if err != nil {
		return TeamRoleRecord{}, mapDBError(err)
	}
	return toTeamRoleRecord(row, 0), nil
}

// UpdateTeamRole updates a team ACL role's name, slug, or default landing view.
func (r *PostgresRepository) UpdateTeamRole(ctx context.Context, params UpdateTeamRoleParams) (TeamRoleRecord, error) {
	if r.pool == nil {
		return TeamRoleRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return TeamRoleRecord{}, ErrNotFound
	}
	parsedRoleID, err := parseUUID(params.RoleID)
	if err != nil {
		return TeamRoleRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return TeamRoleRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	existing, err := qtx.GetTeamRoleForUpdate(ctx, sqlcdb.GetTeamRoleForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedRoleID,
	})
	if err != nil {
		return TeamRoleRecord{}, mapDBError(err)
	}

	name := existing.Name
	slug := existing.Slug
	if strings.TrimSpace(params.Name) != "" {
		name = strings.TrimSpace(params.Name)
		if len(name) > 64 {
			return TeamRoleRecord{}, ErrInvalidInput
		}
		if strings.TrimSpace(params.Slug) != "" {
			slug = normalizeRoleSlug(params.Slug, name)
		}
	}

	landing := existing.DefaultLandingView
	if strings.TrimSpace(params.DefaultLandingView) != "" {
		landing = normalizeLandingView(params.DefaultLandingView)
		if landing == "" {
			return TeamRoleRecord{}, ErrInvalidInput
		}
	}

	updated, err := qtx.UpdateTeamRole(ctx, sqlcdb.UpdateTeamRoleParams{
		TeamID:             parsedTeamID,
		ID:                 parsedRoleID,
		Name:               name,
		Slug:               slug,
		DefaultLandingView: landing,
	})
	if err != nil {
		return TeamRoleRecord{}, mapDBError(err)
	}

	cnt, err := qtx.CountRoleMembers(ctx, sqlcdb.CountRoleMembersParams{
		TeamID: parsedTeamID,
		RoleID: parsedRoleID,
	})
	if err != nil {
		return TeamRoleRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TeamRoleRecord{}, mapDBError(err)
	}

	return toTeamRoleRecord(updated, int32(cnt)), nil
}

// CloneTeamRole duplicates an existing role and all its explicit ACL entries.
func (r *PostgresRepository) CloneTeamRole(ctx context.Context, params CloneTeamRoleParams) (TeamRoleRecord, error) {
	if r.pool == nil {
		return TeamRoleRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return TeamRoleRecord{}, ErrNotFound
	}
	parsedSourceID, err := parseUUID(params.SourceRoleID)
	if err != nil {
		return TeamRoleRecord{}, ErrNotFound
	}

	name := strings.TrimSpace(params.Name)
	slug := normalizeRoleSlug(params.Slug, name)
	if name == "" || len(name) > 64 || slug == "" {
		return TeamRoleRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return TeamRoleRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	src, err := qtx.GetTeamRole(ctx, sqlcdb.GetTeamRoleParams{
		TeamID: parsedTeamID,
		ID:     parsedSourceID,
	})
	if err != nil {
		return TeamRoleRecord{}, mapDBError(err)
	}

	created, err := qtx.CreateTeamRole(ctx, sqlcdb.CreateTeamRoleParams{
		TeamID:             parsedTeamID,
		Name:               name,
		Slug:               slug,
		IsPreset:           false,
		DefaultLandingView: src.DefaultLandingView,
	})
	if err != nil {
		return TeamRoleRecord{}, mapDBError(err)
	}

	if err := qtx.CloneRoleACLEntries(ctx, sqlcdb.CloneRoleACLEntriesParams{
		TeamID:   parsedTeamID,
		RoleID:   src.ID,
		RoleID_2: created.ID,
	}); err != nil {
		return TeamRoleRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TeamRoleRecord{}, mapDBError(err)
	}

	return toTeamRoleRecord(created, 0), nil
}

// DeleteTeamRole deletes a role, migrating or stripping bound members when requested.
func (r *PostgresRepository) DeleteTeamRole(ctx context.Context, params DeleteTeamRoleParams) error {
	if r.pool == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ErrNotFound
	}
	parsedRoleID, err := parseUUID(params.RoleID)
	if err != nil {
		return ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.GetTeamRoleForUpdate(ctx, sqlcdb.GetTeamRoleForUpdateParams{
		TeamID: parsedTeamID,
		ID:     parsedRoleID,
	}); err != nil {
		return mapDBError(err)
	}

	boundCount, err := qtx.CountRoleMembers(ctx, sqlcdb.CountRoleMembersParams{
		TeamID: parsedTeamID,
		RoleID: parsedRoleID,
	})
	if err != nil {
		return mapDBError(err)
	}

	if boundCount > 0 {
		switch {
		case params.MigrateToRoleID != "":
			if params.MigrateToRoleID == params.RoleID {
				return ErrInvalidInput
			}
			parsedTargetID, parseErr := parseUUID(params.MigrateToRoleID)
			if parseErr != nil {
				return ErrNotFound
			}
			if _, getErr := qtx.GetTeamRole(ctx, sqlcdb.GetTeamRoleParams{
				TeamID: parsedTeamID,
				ID:     parsedTargetID,
			}); getErr != nil {
				return mapDBError(getErr)
			}
			if err := qtx.MigrateRoleMembers(ctx, sqlcdb.MigrateRoleMembersParams{
				TeamID:   parsedTeamID,
				RoleID:   parsedRoleID,
				RoleID_2: parsedTargetID,
			}); err != nil {
				return mapDBError(err)
			}
			if err := qtx.DeleteRoleMembersByRole(ctx, sqlcdb.DeleteRoleMembersByRoleParams{
				TeamID: parsedTeamID,
				RoleID: parsedRoleID,
			}); err != nil {
				return mapDBError(err)
			}
		case params.StripRole:
			if err := qtx.DeleteRoleMembersByRole(ctx, sqlcdb.DeleteRoleMembersByRoleParams{
				TeamID: parsedTeamID,
				RoleID: parsedRoleID,
			}); err != nil {
				return mapDBError(err)
			}
		default:
			return ErrConflict
		}
	}

	affected, err := qtx.DeleteTeamRole(ctx, sqlcdb.DeleteTeamRoleParams{
		TeamID: parsedTeamID,
		ID:     parsedRoleID,
	})
	if err != nil {
		return mapDBError(err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	if err := tx.Commit(ctx); err != nil {
		return mapDBError(err)
	}
	return nil
}

// ListTeamMemberRoles lists all member-to-role bindings inside a team space.
func (r *PostgresRepository) ListTeamMemberRoles(ctx context.Context, teamID string) ([]TeamMemberRoleRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListTeamMemberRoles(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]TeamMemberRoleRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, TeamMemberRoleRecord{
			TeamID:    formatUUID(row.TeamID),
			MemberID:  formatUUID(row.MemberID),
			RoleID:    formatUUID(row.RoleID),
			CreatedAt: row.CreatedAt.Time,
		})
	}
	return out, nil
}

// SetTeamMemberRoles replaces a team member's bound roles inside a single transaction.
func (r *PostgresRepository) SetTeamMemberRoles(ctx context.Context, teamID, memberID string, roleIDs []string) ([]string, error) {
	if r.pool == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	parsedMemberID, err := parseUUID(memberID)
	if err != nil {
		return nil, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.GetTeamMember(ctx, sqlcdb.GetTeamMemberParams{
		TeamID: parsedTeamID,
		ID:     parsedMemberID,
	}); err != nil {
		return nil, mapDBError(err)
	}

	if err := qtx.DeleteMemberRolesByMember(ctx, sqlcdb.DeleteMemberRolesByMemberParams{
		TeamID:   parsedTeamID,
		MemberID: parsedMemberID,
	}); err != nil {
		return nil, mapDBError(err)
	}

	seen := make(map[string]struct{}, len(roleIDs))
	deduped := make([]string, 0, len(roleIDs))
	for _, rawRoleID := range roleIDs {
		if _, dup := seen[rawRoleID]; dup {
			continue
		}
		seen[rawRoleID] = struct{}{}
		parsedRoleID, parseErr := parseUUID(rawRoleID)
		if parseErr != nil {
			return nil, ErrNotFound
		}
		if _, getErr := qtx.GetTeamRole(ctx, sqlcdb.GetTeamRoleParams{
			TeamID: parsedTeamID,
			ID:     parsedRoleID,
		}); getErr != nil {
			return nil, mapDBError(getErr)
		}
		if err := qtx.InsertMemberRole(ctx, sqlcdb.InsertMemberRoleParams{
			TeamID:   parsedTeamID,
			MemberID: parsedMemberID,
			RoleID:   parsedRoleID,
		}); err != nil {
			return nil, mapDBError(err)
		}
		deduped = append(deduped, rawRoleID)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, mapDBError(err)
	}
	slices.Sort(deduped)
	return deduped, nil
}

// UpdateTeamMemberOwner promotes or demotes a human team member's Team Owner status, guarding against demoting the last owner.
func (r *PostgresRepository) UpdateTeamMemberOwner(ctx context.Context, teamID, memberID string, isOwner bool) (TeamMemberRecord, error) {
	if r.pool == nil {
		return TeamMemberRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return TeamMemberRecord{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(memberID)
	if err != nil {
		return TeamMemberRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return TeamMemberRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	members, err := qtx.ListTeamMembersForUpdate(ctx, parsedTeamID)
	if err != nil {
		return TeamMemberRecord{}, mapDBError(err)
	}

	var target *sqlcdb.HymnTeamMember
	var ownerCount int
	for i := range members {
		if members[i].IsOwner {
			ownerCount++
		}
		if formatUUID(members[i].ID) == memberID {
			target = &members[i]
		}
	}

	if target == nil {
		return TeamMemberRecord{}, ErrNotFound
	}
	if target.MemberType == "bot" && isOwner {
		return TeamMemberRecord{}, ErrBotOwnerForbidden
	}
	if !isOwner && target.IsOwner && ownerCount <= 1 {
		return TeamMemberRecord{}, ErrLastOwnerProtected
	}

	if _, err := qtx.UpdateTeamMemberOwner(ctx, sqlcdb.UpdateTeamMemberOwnerParams{
		TeamID:  parsedTeamID,
		ID:      parsedMemberID,
		IsOwner: isOwner,
	}); err != nil {
		return TeamMemberRecord{}, mapDBError(err)
	}

	fullRow, err := qtx.GetTeamMemberWithUser(ctx, sqlcdb.GetTeamMemberWithUserParams{
		TeamID: parsedTeamID,
		ID:     parsedMemberID,
	})
	if err != nil {
		return TeamMemberRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TeamMemberRecord{}, mapDBError(err)
	}

	return TeamMemberRecord{
		ID:          formatUUID(fullRow.ID),
		TeamID:      formatUUID(fullRow.TeamID),
		MemberType:  fullRow.MemberType,
		DisplayName: fullRow.DisplayName,
		Email:       fullRow.Email,
		IsOwner:     fullRow.IsOwner,
		CreatedAt:   fullRow.CreatedAt.Time,
	}, nil
}

// ListACLEntries returns all explicit ACL entries for a team space.
func (r *PostgresRepository) ListACLEntries(ctx context.Context, teamID string) ([]ACLEntryRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListACLEntries(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]ACLEntryRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toACLEntryRecord(row))
	}
	return out, nil
}

// UpsertACLEntry creates or updates an explicit role or member ACL entry on a permission node.
func (r *PostgresRepository) UpsertACLEntry(ctx context.Context, params UpsertACLEntryParams) (ACLEntryRecord, error) {
	if r.pool == nil {
		return ACLEntryRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ACLEntryRecord{}, ErrNotFound
	}
	parsedNodeID, err := parseUUID(params.NodeID)
	if err != nil {
		return ACLEntryRecord{}, ErrNotFound
	}
	if !isValidPermission(params.Permission) {
		return ACLEntryRecord{}, ErrInvalidInput
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ACLEntryRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if _, err := qtx.GetPermissionNode(ctx, sqlcdb.GetPermissionNodeParams{
		TeamID: parsedTeamID,
		ID:     parsedNodeID,
	}); err != nil {
		return ACLEntryRecord{}, mapDBError(err)
	}

	var row sqlcdb.HymnAclEntry
	switch params.SubjectType {
	case "role":
		if params.RoleID == "" || params.MemberID != "" {
			return ACLEntryRecord{}, ErrInvalidInput
		}
		parsedRoleID, parseErr := parseUUID(params.RoleID)
		if parseErr != nil {
			return ACLEntryRecord{}, ErrNotFound
		}
		if _, getErr := qtx.GetTeamRole(ctx, sqlcdb.GetTeamRoleParams{
			TeamID: parsedTeamID,
			ID:     parsedRoleID,
		}); getErr != nil {
			return ACLEntryRecord{}, mapDBError(getErr)
		}
		row, err = qtx.UpsertRoleACLEntry(ctx, sqlcdb.UpsertRoleACLEntryParams{
			TeamID:     parsedTeamID,
			NodeID:     parsedNodeID,
			RoleID:     parsedRoleID,
			Permission: params.Permission,
		})
	case "member":
		if params.MemberID == "" || params.RoleID != "" {
			return ACLEntryRecord{}, ErrInvalidInput
		}
		parsedMemberID, parseErr := parseUUID(params.MemberID)
		if parseErr != nil {
			return ACLEntryRecord{}, ErrNotFound
		}
		if _, getErr := qtx.GetTeamMember(ctx, sqlcdb.GetTeamMemberParams{
			TeamID: parsedTeamID,
			ID:     parsedMemberID,
		}); getErr != nil {
			return ACLEntryRecord{}, mapDBError(getErr)
		}
		row, err = qtx.UpsertMemberACLEntry(ctx, sqlcdb.UpsertMemberACLEntryParams{
			TeamID:     parsedTeamID,
			NodeID:     parsedNodeID,
			MemberID:   parsedMemberID,
			Permission: params.Permission,
		})
	default:
		return ACLEntryRecord{}, ErrInvalidInput
	}

	if err != nil {
		return ACLEntryRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return ACLEntryRecord{}, mapDBError(err)
	}
	return toACLEntryRecord(row), nil
}

// DeleteACLEntry removes an explicit ACL entry to restore inheritance.
func (r *PostgresRepository) DeleteACLEntry(ctx context.Context, params DeleteACLEntryParams) error {
	if r.queries == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return ErrNotFound
	}
	parsedNodeID, err := parseUUID(params.NodeID)
	if err != nil {
		return ErrNotFound
	}

	switch params.SubjectType {
	case "role":
		parsedRoleID, parseErr := parseUUID(params.RoleID)
		if parseErr != nil {
			return ErrNotFound
		}
		if _, err := r.queries.DeleteRoleACLEntry(ctx, sqlcdb.DeleteRoleACLEntryParams{
			TeamID: parsedTeamID,
			NodeID: parsedNodeID,
			RoleID: parsedRoleID,
		}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return mapDBError(err)
		}
		return nil
	case "member":
		parsedMemberID, parseErr := parseUUID(params.MemberID)
		if parseErr != nil {
			return ErrNotFound
		}
		if _, err := r.queries.DeleteMemberACLEntry(ctx, sqlcdb.DeleteMemberACLEntryParams{
			TeamID:   parsedTeamID,
			NodeID:   parsedNodeID,
			MemberID: parsedMemberID,
		}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return mapDBError(err)
		}
		return nil
	default:
		return ErrInvalidInput
	}
}

func toPermissionNodeRecord(row sqlcdb.HymnPermissionNode) PermissionNodeRecord {
	return PermissionNodeRecord{
		ID:        formatUUID(row.ID),
		TeamID:    formatUUID(row.TeamID),
		ParentID:  formatUUID(row.ParentID),
		Path:      row.Path,
		Name:      row.Name,
		NodeKind:  row.NodeKind,
		IsSystem:  row.IsSystem,
		CreatedAt: row.CreatedAt.Time,
	}
}

func toTeamRoleRecord(row sqlcdb.HymnTeamRole, memberCount int32) TeamRoleRecord {
	return TeamRoleRecord{
		ID:                 formatUUID(row.ID),
		TeamID:             formatUUID(row.TeamID),
		Name:               row.Name,
		Slug:               row.Slug,
		IsPreset:           row.IsPreset,
		DefaultLandingView: row.DefaultLandingView,
		MemberCount:        memberCount,
		CreatedAt:          row.CreatedAt.Time,
		UpdatedAt:          row.UpdatedAt.Time,
	}
}

func toACLEntryRecord(row sqlcdb.HymnAclEntry) ACLEntryRecord {
	return ACLEntryRecord{
		ID:          formatUUID(row.ID),
		TeamID:      formatUUID(row.TeamID),
		NodeID:      formatUUID(row.NodeID),
		SubjectType: row.SubjectType,
		RoleID:      formatUUID(row.RoleID),
		MemberID:    formatUUID(row.MemberID),
		Permission:  row.Permission,
		CreatedAt:   row.CreatedAt.Time,
		UpdatedAt:   row.UpdatedAt.Time,
	}
}

func normalizeRoleSlug(rawSlug, fallbackName string) string {
	src := strings.TrimSpace(rawSlug)
	if src == "" {
		src = strings.TrimSpace(fallbackName)
	}
	src = strings.ToLower(src)
	var b strings.Builder
	lastUnderscore := false
	for _, r := range src {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastUnderscore = false
		case r == '-' || r == '_' || r == ' ':
			if b.Len() > 0 && !lastUnderscore {
				b.WriteRune('_')
				lastUnderscore = true
			}
		}
	}
	out := strings.Trim(b.String(), "_")
	if len(out) > 48 {
		out = strings.Trim(out[:48], "_")
	}
	return out
}

func normalizeLandingView(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "desk"
	}
	switch trimmed {
	case "desk", "arena", "access", "pipelines":
		return trimmed
	default:
		return ""
	}
}

func isValidPermission(p string) bool {
	switch p {
	case "deny", "read", "use", "approve", "manage":
		return true
	default:
		return false
	}
}
