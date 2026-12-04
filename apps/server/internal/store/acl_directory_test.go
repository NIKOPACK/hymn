package store

import (
	"context"
	"errors"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeACLQuerySource struct {
	teams       map[string]sqlcdb.HymnTeamSpace
	members     map[string]sqlcdb.HymnTeamMember
	nodes       map[string][]sqlcdb.HymnPermissionNode
	roles       map[string][]sqlcdb.ListTeamRolesRow
	memberRoles map[string][]sqlcdb.HymnTeamMemberRole
	entries     map[string][]sqlcdb.HymnAclEntry
	err         error
}

func (f *fakeACLQuerySource) GetTeamSpace(_ context.Context, id pgtype.UUID) (sqlcdb.HymnTeamSpace, error) {
	if f.err != nil {
		return sqlcdb.HymnTeamSpace{}, f.err
	}
	team, ok := f.teams[formatUUID(id)]
	if !ok {
		return sqlcdb.HymnTeamSpace{}, pgx.ErrNoRows
	}
	return team, nil
}

func (f *fakeACLQuerySource) GetTeamMember(_ context.Context, arg sqlcdb.GetTeamMemberParams) (sqlcdb.HymnTeamMember, error) {
	if f.err != nil {
		return sqlcdb.HymnTeamMember{}, f.err
	}
	key := formatUUID(arg.TeamID) + ":" + formatUUID(arg.ID)
	member, ok := f.members[key]
	if !ok {
		return sqlcdb.HymnTeamMember{}, pgx.ErrNoRows
	}
	return member, nil
}

func (f *fakeACLQuerySource) ListTeamMembers(_ context.Context, teamID pgtype.UUID) ([]sqlcdb.ListTeamMembersRow, error) {
	if f.err != nil {
		return nil, f.err
	}
	tid := formatUUID(teamID)
	var out []sqlcdb.ListTeamMembersRow
	for _, m := range f.members {
		if formatUUID(m.TeamID) == tid {
			out = append(out, sqlcdb.ListTeamMembersRow{
				ID:         m.ID,
				TeamID:     m.TeamID,
				MemberType: m.MemberType,
				UserID:     m.UserID,
				IsOwner:    m.IsOwner,
				CreatedAt:  m.CreatedAt,
			})
		}
	}
	return out, nil
}

func (f *fakeACLQuerySource) ListPermissionNodes(_ context.Context, teamID pgtype.UUID) ([]sqlcdb.HymnPermissionNode, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.nodes[formatUUID(teamID)], nil
}

func (f *fakeACLQuerySource) ListTeamRoles(_ context.Context, teamID pgtype.UUID) ([]sqlcdb.ListTeamRolesRow, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.roles[formatUUID(teamID)], nil
}

func (f *fakeACLQuerySource) ListTeamMemberRoles(_ context.Context, teamID pgtype.UUID) ([]sqlcdb.HymnTeamMemberRole, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.memberRoles[formatUUID(teamID)], nil
}

func (f *fakeACLQuerySource) ListACLEntries(_ context.Context, teamID pgtype.UUID) ([]sqlcdb.HymnAclEntry, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.entries[formatUUID(teamID)], nil
}

func TestSQLCACLDirectoryWithEngine(t *testing.T) {
	t.Parallel()

	team1ID := "11111111-1111-1111-1111-111111111111"
	teamTreeID := "22222222-2222-2222-2222-222222222222"
	missingTeamID := "33333333-3333-3333-3333-333333333333"
	ownerID := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	memberID := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	botID := "cccccccc-cccc-cccc-cccc-cccccccccccc"
	nodeRootID := "dddddddd-0000-0000-0000-000000000001"
	nodeProdID := "dddddddd-0000-0000-0000-000000000002"
	roleDevID := "eeeeeeee-0000-0000-0000-000000000001"

	pTeam1, _ := parseUUID(team1ID)
	pTeamTree, _ := parseUUID(teamTreeID)
	pOwner, _ := parseUUID(ownerID)
	pMember, _ := parseUUID(memberID)
	pBot, _ := parseUUID(botID)
	pNodeRoot, _ := parseUUID(nodeRootID)
	pNodeProd, _ := parseUUID(nodeProdID)
	pRoleDev, _ := parseUUID(roleDevID)

	source := &fakeACLQuerySource{
		teams: map[string]sqlcdb.HymnTeamSpace{
			team1ID:    {ID: pTeam1, AclMode: "egalitarian"},
			teamTreeID: {ID: pTeamTree, AclMode: "tree_acl"},
		},
		members: map[string]sqlcdb.HymnTeamMember{
			team1ID + ":" + ownerID: {
				ID:         pOwner,
				TeamID:     pTeam1,
				MemberType: "human",
				IsOwner:    true,
			},
			team1ID + ":" + memberID: {
				ID:         pMember,
				TeamID:     pTeam1,
				MemberType: "human",
				IsOwner:    false,
			},
			team1ID + ":" + botID: {
				ID:         pBot,
				TeamID:     pTeam1,
				MemberType: "bot",
				IsOwner:    false,
			},
			teamTreeID + ":" + ownerID: {
				ID:         pOwner,
				TeamID:     pTeamTree,
				MemberType: "human",
				IsOwner:    true,
			},
			teamTreeID + ":" + memberID: {
				ID:         pMember,
				TeamID:     pTeamTree,
				MemberType: "human",
				IsOwner:    false,
			},
		},
		nodes: map[string][]sqlcdb.HymnPermissionNode{
			teamTreeID: {
				{ID: pNodeRoot, TeamID: pTeamTree, Path: "/team", Name: "Team Space", NodeKind: "root", IsSystem: true},
				{ID: pNodeProd, TeamID: pTeamTree, ParentID: pNodeRoot, Path: "/team/resources/prod", Name: "Prod", NodeKind: "folder", IsSystem: true},
			},
		},
		roles: map[string][]sqlcdb.ListTeamRolesRow{
			teamTreeID: {
				{ID: pRoleDev, TeamID: pTeamTree, Name: "Developer", Slug: "developer", IsPreset: true, DefaultLandingView: "desk"},
			},
		},
		memberRoles: map[string][]sqlcdb.HymnTeamMemberRole{
			teamTreeID: {
				{TeamID: pTeamTree, MemberID: pMember, RoleID: pRoleDev},
			},
		},
		entries: map[string][]sqlcdb.HymnAclEntry{
			teamTreeID: {
				{TeamID: pTeamTree, NodeID: pNodeRoot, SubjectType: "role", RoleID: pRoleDev, Permission: "read"},
				{TeamID: pTeamTree, NodeID: pNodeProd, SubjectType: "role", RoleID: pRoleDev, Permission: "deny"},
			},
		},
	}

	dbErr := errors.New("connection refused")

	tests := []struct {
		name       string
		dir        acl.Directory
		teamID     string
		memberID   string
		node       acl.Node
		action     acl.Action
		wantAllow  bool
		wantReason acl.ReasonCode
		wantErr    error
	}{
		{
			name:       "regular human member allowed on team resource",
			dir:        newACLDirectoryWithSource(source),
			teamID:     team1ID,
			memberID:   memberID,
			node:       acl.Node{Path: "/team/invites"},
			action:     acl.ActionWrite,
			wantAllow:  true,
			wantReason: acl.ReasonAllowedEgalitarian,
		},
		{
			name:       "owner allowed on governance node",
			dir:        newACLDirectoryWithSource(source),
			teamID:     team1ID,
			memberID:   ownerID,
			node:       acl.Node{Path: "/team/governance/model-auth"},
			action:     acl.ActionManage,
			wantAllow:  true,
			wantReason: acl.ReasonAllowedOwner,
		},
		{
			name:       "non-owner denied on governance manage",
			dir:        newACLDirectoryWithSource(source),
			teamID:     team1ID,
			memberID:   memberID,
			node:       acl.Node{Path: "/team/governance/capabilities"},
			action:     acl.ActionManage,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "bot denied on governance manage",
			dir:        newACLDirectoryWithSource(source),
			teamID:     team1ID,
			memberID:   botID,
			node:       acl.Node{Path: "/team/governance"},
			action:     acl.ActionManage,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "unknown member denied",
			dir:        newACLDirectoryWithSource(source),
			teamID:     team1ID,
			memberID:   "dddddddd-dddd-dddd-dddd-dddddddddddd",
			node:       acl.Node{Path: "/team"},
			action:     acl.ActionView,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "unknown team denied",
			dir:        newACLDirectoryWithSource(source),
			teamID:     missingTeamID,
			memberID:   ownerID,
			node:       acl.Node{Path: "/team"},
			action:     acl.ActionView,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "malformed uuid fails closed with acl denied",
			dir:        newACLDirectoryWithSource(source),
			teamID:     "not-a-uuid",
			memberID:   ownerID,
			node:       acl.Node{Path: "/team"},
			action:     acl.ActionView,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "db error returns source unavailable",
			dir:        newACLDirectoryWithSource(&fakeACLQuerySource{err: dbErr}),
			teamID:     team1ID,
			memberID:   ownerID,
			node:       acl.Node{Path: "/team"},
			action:     acl.ActionView,
			wantAllow:  false,
			wantReason: acl.ReasonSourceUnavailable,
			wantErr:    dbErr,
		},
		{
			name:       "nil queries fails closed with source unavailable",
			dir:        NewACLDirectory(nil),
			teamID:     team1ID,
			memberID:   ownerID,
			node:       acl.Node{Path: "/team"},
			action:     acl.ActionView,
			wantAllow:  false,
			wantReason: acl.ReasonSourceUnavailable,
		},
		{
			name:       "tree_acl owner allowed on prod",
			dir:        newACLDirectoryWithSource(source),
			teamID:     teamTreeID,
			memberID:   ownerID,
			node:       acl.Node{Path: "/team/resources/prod"},
			action:     acl.ActionManage,
			wantAllow:  true,
			wantReason: acl.ReasonAllowedOwner,
		},
		{
			name:       "tree_acl developer inherits read on /team/code",
			dir:        newACLDirectoryWithSource(source),
			teamID:     teamTreeID,
			memberID:   memberID,
			node:       acl.Node{Path: "/team/code"},
			action:     acl.ActionView,
			wantAllow:  true,
			wantReason: acl.ReasonAllowedTree,
		},
		{
			name:       "tree_acl developer denied on /team/resources/prod",
			dir:        newACLDirectoryWithSource(source),
			teamID:     teamTreeID,
			memberID:   memberID,
			node:       acl.Node{Path: "/team/resources/prod"},
			action:     acl.ActionView,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			engine := acl.NewEngine(tc.dir)
			got, err := engine.Check(context.Background(), tc.teamID, tc.memberID, tc.node, tc.action)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Check() error = %v, want %v", err, tc.wantErr)
				}
			} else if tc.wantReason != acl.ReasonSourceUnavailable && err != nil {
				t.Fatalf("Check() unexpected error = %v", err)
			}

			if got.Allowed != tc.wantAllow || got.Reason != tc.wantReason {
				t.Fatalf("Check() = %+v, want Allowed=%v Reason=%s", got, tc.wantAllow, tc.wantReason)
			}
		})
	}
}
