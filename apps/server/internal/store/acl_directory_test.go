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
	teams   map[string]sqlcdb.HymnTeamSpace
	members map[string]sqlcdb.HymnTeamMember
	err     error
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

func TestSQLCACLDirectoryWithEgalitarianEngine(t *testing.T) {
	t.Parallel()

	team1ID := "11111111-1111-1111-1111-111111111111"
	teamTreeID := "22222222-2222-2222-2222-222222222222"
	missingTeamID := "33333333-3333-3333-3333-333333333333"
	ownerID := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	memberID := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	botID := "cccccccc-cccc-cccc-cccc-cccccccccccc"

	pTeam1, _ := parseUUID(team1ID)
	pTeamTree, _ := parseUUID(teamTreeID)
	pOwner, _ := parseUUID(ownerID)
	pMember, _ := parseUUID(memberID)
	pBot, _ := parseUUID(botID)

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
			name:       "tree_acl team rejected in v0.1",
			dir:        newACLDirectoryWithSource(source),
			teamID:     teamTreeID,
			memberID:   ownerID,
			node:       acl.Node{Path: "/team"},
			action:     acl.ActionView,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
			wantErr:    acl.ErrTreeACLNotImplemented,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			engine := acl.NewEgalitarianEngine(tc.dir)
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
