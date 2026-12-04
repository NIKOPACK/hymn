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
	ListTeamMembers(ctx context.Context, teamID pgtype.UUID) ([]sqlcdb.ListTeamMembersRow, error)
	ListPermissionNodes(ctx context.Context, teamID pgtype.UUID) ([]sqlcdb.HymnPermissionNode, error)
	ListTeamRoles(ctx context.Context, teamID pgtype.UUID) ([]sqlcdb.ListTeamRolesRow, error)
	ListTeamMemberRoles(ctx context.Context, teamID pgtype.UUID) ([]sqlcdb.HymnTeamMemberRole, error)
	ListACLEntries(ctx context.Context, teamID pgtype.UUID) ([]sqlcdb.HymnAclEntry, error)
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

func (d *sqlcACLDirectory) GetTeamSnapshot(ctx context.Context, teamID string) (acl.TeamSnapshot, error) {
	if d.queries == nil {
		return acl.TeamSnapshot{}, fmt.Errorf("acl store queries unavailable")
	}

	parsedTeamID, err := parseUUID(teamID)
	if err != nil {
		return acl.TeamSnapshot{}, acl.ErrNotFound
	}

	team, err := d.queries.GetTeamSpace(ctx, parsedTeamID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return acl.TeamSnapshot{}, acl.ErrNotFound
		}
		return acl.TeamSnapshot{}, fmt.Errorf("get team space: %w", err)
	}

	membersRows, err := d.queries.ListTeamMembers(ctx, parsedTeamID)
	if err != nil {
		return acl.TeamSnapshot{}, fmt.Errorf("list team members: %w", err)
	}

	nodesRows, err := d.queries.ListPermissionNodes(ctx, parsedTeamID)
	if err != nil {
		return acl.TeamSnapshot{}, fmt.Errorf("list permission nodes: %w", err)
	}

	rolesRows, err := d.queries.ListTeamRoles(ctx, parsedTeamID)
	if err != nil {
		return acl.TeamSnapshot{}, fmt.Errorf("list team roles: %w", err)
	}

	memberRolesRows, err := d.queries.ListTeamMemberRoles(ctx, parsedTeamID)
	if err != nil {
		return acl.TeamSnapshot{}, fmt.Errorf("list team member roles: %w", err)
	}

	entriesRows, err := d.queries.ListACLEntries(ctx, parsedTeamID)
	if err != nil {
		return acl.TeamSnapshot{}, fmt.Errorf("list acl entries: %w", err)
	}

	snap := acl.TeamSnapshot{
		ACLMode:       team.AclMode,
		Members:       make(map[string]acl.Member, len(membersRows)),
		NodesByPath:   make(map[string]acl.PermissionNode, len(nodesRows)),
		RolesByID:     make(map[string]acl.Role, len(rolesRows)),
		MemberRoles:   make(map[string][]string),
		RoleEntries:   make(map[string]acl.Permission),
		MemberEntries: make(map[string]acl.Permission),
	}

	for _, m := range membersRows {
		mid := formatUUID(m.ID)
		snap.Members[mid] = acl.Member{
			ID:         mid,
			TeamID:     formatUUID(m.TeamID),
			MemberType: m.MemberType,
			IsOwner:    m.IsOwner,
		}
	}

	for _, n := range nodesRows {
		snap.NodesByPath[n.Path] = acl.PermissionNode{
			ID:       formatUUID(n.ID),
			ParentID: formatUUID(n.ParentID),
			Path:     n.Path,
			Name:     n.Name,
			NodeKind: n.NodeKind,
			IsSystem: n.IsSystem,
		}
	}

	for _, r := range rolesRows {
		rid := formatUUID(r.ID)
		snap.RolesByID[rid] = acl.Role{
			ID:   rid,
			Name: r.Name,
			Slug: r.Slug,
		}
	}

	for _, mr := range memberRolesRows {
		mid := formatUUID(mr.MemberID)
		rid := formatUUID(mr.RoleID)
		snap.MemberRoles[mid] = append(snap.MemberRoles[mid], rid)
	}

	for _, e := range entriesRows {
		nid := formatUUID(e.NodeID)
		perm := acl.Permission(e.Permission)
		if e.SubjectType == "role" && e.RoleID.Valid {
			snap.RoleEntries[nid+":"+formatUUID(e.RoleID)] = perm
		} else if e.SubjectType == "member" && e.MemberID.Valid {
			snap.MemberEntries[nid+":"+formatUUID(e.MemberID)] = perm
		}
	}

	return snap, nil
}
