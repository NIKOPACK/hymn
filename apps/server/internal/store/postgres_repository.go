package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresRepository implements Repository using pgxpool and sqlc queries.
type PostgresRepository struct {
	pool    *pgxpool.Pool
	queries *sqlcdb.Queries
}

// NewPostgresRepository constructs a PostgresRepository backed by the given pool.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	if pool == nil {
		return &PostgresRepository{}
	}
	return &PostgresRepository{
		pool:    pool,
		queries: sqlcdb.New(pool),
	}
}

// Ping checks PostgreSQL connectivity.
func (r *PostgresRepository) Ping(ctx context.Context) error {
	if r.pool == nil {
		return ErrDatabaseUnavailable
	}
	if err := r.pool.Ping(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrDatabaseUnavailable, err)
	}
	return nil
}

// CountUsers returns the number of registered user accounts.
func (r *PostgresRepository) CountUsers(ctx context.Context) (int64, error) {
	if r.queries == nil {
		return 0, ErrDatabaseUnavailable
	}
	count, err := r.queries.CountUsers(ctx)
	if err != nil {
		return 0, mapDBError(err)
	}
	return count, nil
}

// RegisterUser creates a user and atomically redeems any required/optional invite code.
func (r *PostgresRepository) RegisterUser(ctx context.Context, params RegisterUserParams) (UserRecord, error) {
	if r.pool == nil {
		return UserRecord{}, ErrDatabaseUnavailable
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return UserRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	var invite sqlcdb.HymnTeamInvite
	hasInvite := params.InviteCode != ""
	if params.RequireInviteIfUsersExist {
		if lockErr := qtx.AcquireRegistrationBootstrapLock(ctx); lockErr != nil {
			return UserRecord{}, mapDBError(lockErr)
		}
		userCount, countErr := qtx.CountUsers(ctx)
		if countErr != nil {
			return UserRecord{}, mapDBError(countErr)
		}
		if userCount > 0 && !hasInvite {
			return UserRecord{}, ErrInvalidInvite
		}
	}

	if hasInvite {
		loadedInvite, inviteErr := lockAndValidateInvite(ctx, qtx, params.InviteCode)
		if inviteErr != nil {
			return UserRecord{}, inviteErr
		}
		invite = loadedInvite
	}

	createdUser, err := qtx.CreateUser(ctx, sqlcdb.CreateUserParams{
		Email:        params.Email,
		DisplayName:  params.DisplayName,
		PasswordHash: params.PasswordHash,
	})
	if err != nil {
		return UserRecord{}, mapDBError(err)
	}

	if hasInvite {
		if _, err := qtx.AddTeamMember(ctx, sqlcdb.AddTeamMemberParams{
			TeamID:     invite.TeamID,
			MemberType: "human",
			UserID:     createdUser.ID,
			IsOwner:    false,
		}); err != nil {
			return UserRecord{}, mapDBError(err)
		}
		if _, err := qtx.IncrementTeamInviteUseCount(ctx, invite.ID); err != nil {
			return UserRecord{}, mapDBError(err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return UserRecord{}, mapDBError(err)
	}

	return UserRecord{
		ID:           formatUUID(createdUser.ID),
		Email:        createdUser.Email,
		DisplayName:  createdUser.DisplayName,
		PasswordHash: createdUser.PasswordHash,
		CreatedAt:    createdUser.CreatedAt.Time,
	}, nil
}

// GetUserByEmail fetches a user record by normalized email.
func (r *PostgresRepository) GetUserByEmail(ctx context.Context, email string) (UserRecord, error) {
	if r.queries == nil {
		return UserRecord{}, ErrDatabaseUnavailable
	}
	row, err := r.queries.GetUserByEmail(ctx, email)
	if err != nil {
		return UserRecord{}, mapDBError(err)
	}
	return UserRecord{
		ID:           formatUUID(row.ID),
		Email:        row.Email,
		DisplayName:  row.DisplayName,
		PasswordHash: row.PasswordHash,
		CreatedAt:    row.CreatedAt.Time,
	}, nil
}

// CreateSession persists a hashed user session token.
func (r *PostgresRepository) CreateSession(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error {
	if r.queries == nil {
		return ErrDatabaseUnavailable
	}
	parsedUserID, err := parseUUID(userID)
	if err != nil {
		return ErrNotFound
	}
	_, err = r.queries.CreateSession(ctx, sqlcdb.CreateSessionParams{
		UserID:    parsedUserID,
		TokenHash: tokenHash,
		ExpiresAt: pgtype.Timestamptz{Time: expiresAt.UTC(), Valid: true},
	})
	if err != nil {
		return mapDBError(err)
	}
	return nil
}

// GetSessionUser resolves an active session hash to its user.
func (r *PostgresRepository) GetSessionUser(ctx context.Context, tokenHash string) (UserRecord, error) {
	if r.queries == nil {
		return UserRecord{}, ErrDatabaseUnavailable
	}
	row, err := r.queries.GetSessionWithUser(ctx, tokenHash)
	if err != nil {
		return UserRecord{}, mapDBError(err)
	}
	return UserRecord{
		ID:          formatUUID(row.UserID),
		Email:       row.Email,
		DisplayName: row.DisplayName,
		CreatedAt:   row.UserCreatedAt.Time,
	}, nil
}

// DeleteSession revokes a session token hash.
func (r *PostgresRepository) DeleteSession(ctx context.Context, tokenHash string) error {
	if r.queries == nil {
		return ErrDatabaseUnavailable
	}
	if err := r.queries.DeleteSessionByTokenHash(ctx, tokenHash); err != nil {
		return mapDBError(err)
	}
	return nil
}

// ListTeamsForUser returns every team space the user belongs to.
func (r *PostgresRepository) ListTeamsForUser(ctx context.Context, userID string) ([]TeamRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedUserID, err := parseUUID(userID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListTeamsForUser(ctx, parsedUserID)
	if err != nil {
		return nil, mapDBError(err)
	}

	teams := make([]TeamRecord, 0, len(rows))
	for _, row := range rows {
		caps, capErr := listCapabilityKeys(ctx, r.queries, row.ID)
		if capErr != nil {
			return nil, capErr
		}
		teams = append(teams, TeamRecord{
			ID:                   formatUUID(row.ID),
			Name:                 row.Name,
			GitProvider:          row.GitProvider,
			ModelAuthMode:        row.ModelAuthMode,
			ByosAccountSharing:   row.ByosAccountSharing,
			ACLMode:              row.AclMode,
			EnabledCapabilities:  caps,
			CurrentMemberID:      formatUUID(row.CurrentMemberID),
			CurrentMemberIsOwner: row.CurrentMemberIsOwner,
			CreatedAt:            row.CreatedAt.Time,
		})
	}
	return teams, nil
}

// CreateTeam creates an isolated team space, owner membership, Day-0 capabilities, and model config.
func (r *PostgresRepository) CreateTeam(ctx context.Context, params CreateTeamParams) (TeamRecord, error) {
	if r.pool == nil {
		return TeamRecord{}, ErrDatabaseUnavailable
	}
	parsedUserID, err := parseUUID(params.UserID)
	if err != nil {
		return TeamRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return TeamRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	teamRow, err := qtx.CreateTeamSpace(ctx, sqlcdb.CreateTeamSpaceParams{
		Name:               params.Name,
		GitProvider:        params.GitProvider,
		ModelAuthMode:      params.ModelAuthMode,
		ByosAccountSharing: params.ByosAccountSharing,
		AclMode:            "egalitarian",
	})
	if err != nil {
		return TeamRecord{}, mapDBError(err)
	}

	ownerRow, err := qtx.AddTeamMember(ctx, sqlcdb.AddTeamMemberParams{
		TeamID:     teamRow.ID,
		MemberType: "human",
		UserID:     parsedUserID,
		IsOwner:    true,
	})
	if err != nil {
		return TeamRecord{}, mapDBError(err)
	}

	for _, capKey := range params.DefaultCapabilities {
		if capErr := qtx.EnableCapability(ctx, sqlcdb.EnableCapabilityParams{
			TeamID:        teamRow.ID,
			CapabilityKey: capKey,
		}); capErr != nil {
			return TeamRecord{}, mapDBError(capErr)
		}
	}

	if _, err := qtx.UpsertTeamModelConfig(ctx, sqlcdb.UpsertTeamModelConfigParams{
		TeamID:             teamRow.ID,
		GatewayBaseUrl:     params.GatewayBaseURL,
		DefaultModel:       params.DefaultModel,
		RpmLimit:           0,
		MonthlyBudgetCents: 0,
	}); err != nil {
		return TeamRecord{}, mapDBError(err)
	}

	caps, err := listCapabilityKeys(ctx, qtx, teamRow.ID)
	if err != nil {
		return TeamRecord{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return TeamRecord{}, mapDBError(err)
	}

	return TeamRecord{
		ID:                   formatUUID(teamRow.ID),
		Name:                 teamRow.Name,
		GitProvider:          teamRow.GitProvider,
		ModelAuthMode:        teamRow.ModelAuthMode,
		ByosAccountSharing:   teamRow.ByosAccountSharing,
		ACLMode:              teamRow.AclMode,
		EnabledCapabilities:  caps,
		CurrentMemberID:      formatUUID(ownerRow.ID),
		CurrentMemberIsOwner: true,
		CreatedAt:            teamRow.CreatedAt.Time,
	}, nil
}

// JoinTeamByInvite adds an authenticated user to a team space using an invite code.
func (r *PostgresRepository) JoinTeamByInvite(ctx context.Context, userID, inviteCode string) (TeamRecord, error) {
	if r.pool == nil {
		return TeamRecord{}, ErrDatabaseUnavailable
	}
	parsedUserID, err := parseUUID(userID)
	if err != nil {
		return TeamRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return TeamRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	invite, err := lockAndValidateInvite(ctx, qtx, inviteCode)
	if err != nil {
		return TeamRecord{}, err
	}

	_, err = qtx.GetTeamMemberByUser(ctx, sqlcdb.GetTeamMemberByUserParams{
		TeamID: invite.TeamID,
		UserID: parsedUserID,
	})
	if err == nil {
		return TeamRecord{}, ErrConflict
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return TeamRecord{}, mapDBError(err)
	}

	memberRow, err := qtx.AddTeamMember(ctx, sqlcdb.AddTeamMemberParams{
		TeamID:     invite.TeamID,
		MemberType: "human",
		UserID:     parsedUserID,
		IsOwner:    false,
	})
	if err != nil {
		return TeamRecord{}, mapDBError(err)
	}

	if _, err := qtx.IncrementTeamInviteUseCount(ctx, invite.ID); err != nil {
		return TeamRecord{}, mapDBError(err)
	}

	teamRow, err := qtx.GetTeamSpace(ctx, invite.TeamID)
	if err != nil {
		return TeamRecord{}, mapDBError(err)
	}
	caps, err := listCapabilityKeys(ctx, qtx, invite.TeamID)
	if err != nil {
		return TeamRecord{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return TeamRecord{}, mapDBError(err)
	}

	return TeamRecord{
		ID:                   formatUUID(teamRow.ID),
		Name:                 teamRow.Name,
		GitProvider:          teamRow.GitProvider,
		ModelAuthMode:        teamRow.ModelAuthMode,
		ByosAccountSharing:   teamRow.ByosAccountSharing,
		ACLMode:              teamRow.AclMode,
		EnabledCapabilities:  caps,
		CurrentMemberID:      formatUUID(memberRow.ID),
		CurrentMemberIsOwner: memberRow.IsOwner,
		CreatedAt:            teamRow.CreatedAt.Time,
	}, nil
}

// GetTeamForUser loads a team space along with the user's membership metadata.
func (r *PostgresRepository) GetTeamForUser(ctx context.Context, teamID, userID string) (TeamRecord, error) {
	if r.queries == nil {
		return TeamRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return TeamRecord{}, ErrNotFound
	}
	parsedUserID, err := parseUUID(userID)
	if err != nil {
		return TeamRecord{}, ErrNotFound
	}

	teamRow, err := r.queries.GetTeamSpace(ctx, parsedTeamID)
	if err != nil {
		return TeamRecord{}, mapDBError(err)
	}
	memberRow, err := r.queries.GetTeamMemberByUser(ctx, sqlcdb.GetTeamMemberByUserParams{
		TeamID: parsedTeamID,
		UserID: parsedUserID,
	})
	if err != nil {
		return TeamRecord{}, mapDBError(err)
	}
	caps, err := listCapabilityKeys(ctx, r.queries, parsedTeamID)
	if err != nil {
		return TeamRecord{}, err
	}

	return TeamRecord{
		ID:                   formatUUID(teamRow.ID),
		Name:                 teamRow.Name,
		GitProvider:          teamRow.GitProvider,
		ModelAuthMode:        teamRow.ModelAuthMode,
		ByosAccountSharing:   teamRow.ByosAccountSharing,
		ACLMode:              teamRow.AclMode,
		EnabledCapabilities:  caps,
		CurrentMemberID:      formatUUID(memberRow.ID),
		CurrentMemberIsOwner: memberRow.IsOwner,
		CreatedAt:            teamRow.CreatedAt.Time,
	}, nil
}

// GetTeamMemberByUser looks up a user's membership record inside a team space.
func (r *PostgresRepository) GetTeamMemberByUser(ctx context.Context, teamID, userID string) (TeamMemberRecord, error) {
	if r.queries == nil {
		return TeamMemberRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return TeamMemberRecord{}, ErrNotFound
	}
	parsedUserID, err := parseUUID(userID)
	if err != nil {
		return TeamMemberRecord{}, ErrNotFound
	}

	row, err := r.queries.GetTeamMemberByUser(ctx, sqlcdb.GetTeamMemberByUserParams{
		TeamID: parsedTeamID,
		UserID: parsedUserID,
	})
	if err != nil {
		return TeamMemberRecord{}, mapDBError(err)
	}

	return TeamMemberRecord{
		ID:         formatUUID(row.ID),
		TeamID:     formatUUID(row.TeamID),
		MemberType: row.MemberType,
		IsOwner:    row.IsOwner,
		CreatedAt:  row.CreatedAt.Time,
	}, nil
}

// ListTeamMembers returns all members of a team space.
func (r *PostgresRepository) ListTeamMembers(ctx context.Context, teamID string) ([]TeamMemberRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListTeamMembers(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}

	members := make([]TeamMemberRecord, 0, len(rows))
	for _, row := range rows {
		members = append(members, TeamMemberRecord{
			ID:          formatUUID(row.ID),
			TeamID:      formatUUID(row.TeamID),
			MemberType:  row.MemberType,
			DisplayName: row.DisplayName,
			Email:       row.Email,
			IsOwner:     row.IsOwner,
			CreatedAt:   row.CreatedAt.Time,
		})
	}
	return members, nil
}

// ListTeamInvites returns all invite records for a team space.
func (r *PostgresRepository) ListTeamInvites(ctx context.Context, teamID string) ([]TeamInviteRecord, error) {
	if r.queries == nil {
		return nil, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.queries.ListTeamInvites(ctx, parsedTeamID)
	if err != nil {
		return nil, mapDBError(err)
	}

	invites := make([]TeamInviteRecord, 0, len(rows))
	for _, row := range rows {
		invites = append(invites, toTeamInviteRecord(row))
	}
	return invites, nil
}

// CreateTeamInvite stores a new team space invite code.
func (r *PostgresRepository) CreateTeamInvite(ctx context.Context, params CreateInviteParams) (TeamInviteRecord, error) {
	if r.queries == nil {
		return TeamInviteRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return TeamInviteRecord{}, ErrNotFound
	}
	parsedMemberID, err := parseUUID(params.CreatedByMemberID)
	if err != nil {
		return TeamInviteRecord{}, ErrNotFound
	}

	row, err := r.queries.CreateTeamInvite(ctx, sqlcdb.CreateTeamInviteParams{
		TeamID:            parsedTeamID,
		Code:              params.Code,
		CreatedByMemberID: parsedMemberID,
		MaxUses:           params.MaxUses,
		ExpiresAt:         pgtype.Timestamptz{Time: params.ExpiresAt.UTC(), Valid: true},
	})
	if err != nil {
		return TeamInviteRecord{}, mapDBError(err)
	}
	return toTeamInviteRecord(row), nil
}

// RevokeTeamInvite marks an active team invite as revoked.
func (r *PostgresRepository) RevokeTeamInvite(ctx context.Context, teamID, inviteID string) error {
	if r.queries == nil {
		return ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return ErrNotFound
	}
	parsedInviteID, err := parseUUID(inviteID)
	if err != nil {
		return ErrNotFound
	}

	affected, err := r.queries.RevokeTeamInvite(ctx, sqlcdb.RevokeTeamInviteParams{
		TeamID: parsedTeamID,
		ID:     parsedInviteID,
	})
	if err != nil {
		return mapDBError(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// SetTeamCapability enables or disables a capability key for a team space.
// Toggling tree_acl atomically updates team_spaces.acl_mode and idempotently seeds canonical nodes and preset roles.
func (r *PostgresRepository) SetTeamCapability(ctx context.Context, teamID, userID, capabilityKey string, enabled bool) (TeamRecord, error) {
	if r.pool == nil {
		return TeamRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return TeamRecord{}, ErrNotFound
	}
	parsedUserID, err := parseUUID(userID)
	if err != nil {
		return TeamRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return TeamRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	if enabled {
		if err := qtx.EnableCapability(ctx, sqlcdb.EnableCapabilityParams{
			TeamID:        parsedTeamID,
			CapabilityKey: capabilityKey,
		}); err != nil {
			return TeamRecord{}, mapDBError(err)
		}
	} else {
		if err := qtx.DisableCapability(ctx, sqlcdb.DisableCapabilityParams{
			TeamID:        parsedTeamID,
			CapabilityKey: capabilityKey,
		}); err != nil {
			return TeamRecord{}, mapDBError(err)
		}
	}

	if capabilityKey == "tree_acl" {
		aclMode := "egalitarian"
		if enabled {
			aclMode = "tree_acl"
		}
		if _, err := qtx.UpdateTeamACLMode(ctx, sqlcdb.UpdateTeamACLModeParams{
			ID:      parsedTeamID,
			AclMode: aclMode,
		}); err != nil {
			return TeamRecord{}, mapDBError(err)
		}
		if enabled {
			if err := seedTeamACLDefaultsTx(ctx, qtx, parsedTeamID); err != nil {
				return TeamRecord{}, err
			}
		}
	} else if capabilityKey == "access_resource_map" && enabled {
		if _, err := seedCanonicalPermissionNodesTx(ctx, qtx, parsedTeamID); err != nil {
			return TeamRecord{}, err
		}
	}

	teamRow, err := qtx.GetTeamSpace(ctx, parsedTeamID)
	if err != nil {
		return TeamRecord{}, mapDBError(err)
	}
	memberRow, err := qtx.GetTeamMemberByUser(ctx, sqlcdb.GetTeamMemberByUserParams{
		TeamID: parsedTeamID,
		UserID: parsedUserID,
	})
	if err != nil {
		return TeamRecord{}, mapDBError(err)
	}
	caps, err := listCapabilityKeys(ctx, qtx, parsedTeamID)
	if err != nil {
		return TeamRecord{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return TeamRecord{}, mapDBError(err)
	}

	return TeamRecord{
		ID:                   formatUUID(teamRow.ID),
		Name:                 teamRow.Name,
		GitProvider:          teamRow.GitProvider,
		ModelAuthMode:        teamRow.ModelAuthMode,
		ByosAccountSharing:   teamRow.ByosAccountSharing,
		ACLMode:              teamRow.AclMode,
		EnabledCapabilities:  caps,
		CurrentMemberID:      formatUUID(memberRow.ID),
		CurrentMemberIsOwner: memberRow.IsOwner,
		CreatedAt:            teamRow.CreatedAt.Time,
	}, nil
}

// IsCapabilityEnabled checks whether a capability key is enabled for a team space.
func (r *PostgresRepository) IsCapabilityEnabled(ctx context.Context, teamID, capabilityKey string) (bool, error) {
	if r.queries == nil {
		return false, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return false, nil
	}
	enabled, err := r.queries.IsCapabilityEnabled(ctx, sqlcdb.IsCapabilityEnabledParams{
		TeamID:        parsedTeamID,
		CapabilityKey: capabilityKey,
	})
	if err != nil {
		return false, mapDBError(err)
	}
	return enabled, nil
}

// GetTeamModelAuth returns a team's model authentication mode and gateway settings.
func (r *PostgresRepository) GetTeamModelAuth(ctx context.Context, teamID string) (TeamModelAuthRecord, error) {
	if r.queries == nil {
		return TeamModelAuthRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return TeamModelAuthRecord{}, ErrNotFound
	}

	teamRow, err := r.queries.GetTeamSpace(ctx, parsedTeamID)
	if err != nil {
		return TeamModelAuthRecord{}, mapDBError(err)
	}

	record := TeamModelAuthRecord{
		TeamID:             formatUUID(teamRow.ID),
		ModelAuthMode:      teamRow.ModelAuthMode,
		ByosAccountSharing: teamRow.ByosAccountSharing,
	}

	cfgRow, err := r.queries.GetTeamModelConfig(ctx, parsedTeamID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return record, nil
		}
		return TeamModelAuthRecord{}, mapDBError(err)
	}

	record.GatewayBaseURL = cfgRow.GatewayBaseUrl
	record.DefaultModel = cfgRow.DefaultModel
	record.RPMLimit = cfgRow.RpmLimit
	record.MonthlyBudgetCents = cfgRow.MonthlyBudgetCents
	return record, nil
}

// UpdateTeamModelAuth atomically updates team model auth mode and gateway settings.
func (r *PostgresRepository) UpdateTeamModelAuth(ctx context.Context, params UpdateTeamModelAuthParams) (TeamModelAuthRecord, error) {
	if r.pool == nil {
		return TeamModelAuthRecord{}, ErrDatabaseUnavailable
	}
	parsedTeamID, err := parseUUID(params.TeamID)
	if err != nil {
		return TeamModelAuthRecord{}, ErrNotFound
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return TeamModelAuthRecord{}, mapDBError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := r.queries.WithTx(tx)

	teamRow, err := qtx.UpdateTeamModelAuthMode(ctx, sqlcdb.UpdateTeamModelAuthModeParams{
		ID:                 parsedTeamID,
		ModelAuthMode:      params.ModelAuthMode,
		ByosAccountSharing: params.ByosAccountSharing,
	})
	if err != nil {
		return TeamModelAuthRecord{}, mapDBError(err)
	}

	cfgRow, err := qtx.UpsertTeamModelConfig(ctx, sqlcdb.UpsertTeamModelConfigParams{
		TeamID:             parsedTeamID,
		GatewayBaseUrl:     params.GatewayBaseURL,
		DefaultModel:       params.DefaultModel,
		RpmLimit:           params.RPMLimit,
		MonthlyBudgetCents: params.MonthlyBudgetCents,
	})
	if err != nil {
		return TeamModelAuthRecord{}, mapDBError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TeamModelAuthRecord{}, mapDBError(err)
	}

	return TeamModelAuthRecord{
		TeamID:             formatUUID(teamRow.ID),
		ModelAuthMode:      teamRow.ModelAuthMode,
		ByosAccountSharing: teamRow.ByosAccountSharing,
		GatewayBaseURL:     cfgRow.GatewayBaseUrl,
		DefaultModel:       cfgRow.DefaultModel,
		RPMLimit:           cfgRow.RpmLimit,
		MonthlyBudgetCents: cfgRow.MonthlyBudgetCents,
	}, nil
}

func lockAndValidateInvite(ctx context.Context, q *sqlcdb.Queries, code string) (sqlcdb.HymnTeamInvite, error) {
	invite, err := q.GetTeamInviteByCodeForUpdate(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlcdb.HymnTeamInvite{}, ErrNotFound
		}
		return sqlcdb.HymnTeamInvite{}, mapDBError(err)
	}
	if invite.RevokedAt.Valid {
		return sqlcdb.HymnTeamInvite{}, ErrInvalidInvite
	}
	if !invite.ExpiresAt.Valid || !invite.ExpiresAt.Time.After(time.Now().UTC()) {
		return sqlcdb.HymnTeamInvite{}, ErrInvalidInvite
	}
	if invite.UseCount >= invite.MaxUses {
		return sqlcdb.HymnTeamInvite{}, ErrInvalidInvite
	}
	return invite, nil
}

func listCapabilityKeys(ctx context.Context, q *sqlcdb.Queries, teamID pgtype.UUID) ([]string, error) {
	rows, err := q.ListEnabledCapabilities(ctx, teamID)
	if err != nil {
		return nil, mapDBError(err)
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, row.CapabilityKey)
	}
	return keys, nil
}

func toTeamInviteRecord(row sqlcdb.HymnTeamInvite) TeamInviteRecord {
	return TeamInviteRecord{
		ID:                formatUUID(row.ID),
		TeamID:            formatUUID(row.TeamID),
		Code:              row.Code,
		CreatedByMemberID: formatUUID(row.CreatedByMemberID),
		MaxUses:           row.MaxUses,
		UseCount:          row.UseCount,
		ExpiresAt:         row.ExpiresAt.Time,
		Revoked:           row.RevokedAt.Valid,
		CreatedAt:         row.CreatedAt.Time,
	}
}

func mapDBError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "bot_reserved_role" {
		return ErrBotOwnerForbidden
	}
	if errors.As(err, &pgErr) && (pgErr.Code == "23505" || pgErr.Code == "23503") {
		return ErrConflict
	}
	return fmt.Errorf("%w: %w", ErrDatabaseUnavailable, err)
}
