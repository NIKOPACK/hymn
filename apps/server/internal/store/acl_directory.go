package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type aclQuerySource interface {
	GetTeamSpace(ctx context.Context, id pgtype.UUID) (sqlcdb.HymnTeamSpace, error)
	GetTeamMember(ctx context.Context, arg sqlcdb.GetTeamMemberParams) (sqlcdb.HymnTeamMember, error)
}

type sqlcACLDirectory struct {
	queries aclQuerySource
}

// NewACLDirectory constructs an acl.Directory backed by sqlc PostgreSQL queries.
func NewACLDirectory(queries *sqlcdb.Queries) acl.Directory {
	if queries == nil {
		return &sqlcACLDirectory{queries: nil}
	}
	return &sqlcACLDirectory{queries: queries}
}

func newACLDirectoryWithSource(source aclQuerySource) acl.Directory {
	return &sqlcACLDirectory{queries: source}
}

func (d *sqlcACLDirectory) GetACLMode(ctx context.Context, teamID string) (string, error) {
	if d.queries == nil {
		return "", fmt.Errorf("acl store queries unavailable")
	}

	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return "", acl.ErrNotFound
	}

	team, err := d.queries.GetTeamSpace(ctx, parsedTeamID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", acl.ErrNotFound
		}
		return "", fmt.Errorf("get team space: %w", err)
	}

	return team.AclMode, nil
}

func (d *sqlcACLDirectory) GetMember(ctx context.Context, teamID, memberID string) (acl.Member, error) {
	if d.queries == nil {
		return acl.Member{}, fmt.Errorf("acl store queries unavailable")
	}

	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return acl.Member{}, acl.ErrNotFound
	}

	parsedMemberID, err := parseUUID(memberID)
	if err != nil {
		return acl.Member{}, acl.ErrNotFound
	}

	member, err := d.queries.GetTeamMember(ctx, sqlcdb.GetTeamMemberParams{
		TeamID: parsedTeamID,
		ID:     parsedMemberID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return acl.Member{}, acl.ErrNotFound
		}
		return acl.Member{}, fmt.Errorf("get team member: %w", err)
	}

	return acl.Member{
		ID:         formatUUID(member.ID),
		TeamID:     formatUUID(member.TeamID),
		MemberType: member.MemberType,
		IsOwner:    member.IsOwner,
	}, nil
}
