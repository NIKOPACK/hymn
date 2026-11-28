package acl_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
)

type fakeDirectory struct {
	aclModes map[string]string
	members  map[string]acl.Member
	err      error
}

func (f *fakeDirectory) GetACLMode(_ context.Context, teamID string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	mode, ok := f.aclModes[teamID]
	if !ok {
		return "", acl.ErrNotFound
	}
	return mode, nil
}

func (f *fakeDirectory) GetMember(_ context.Context, teamID, memberID string) (acl.Member, error) {
	if f.err != nil {
		return acl.Member{}, f.err
	}
	m, ok := f.members[teamID+":"+memberID]
	if !ok {
		return acl.Member{}, acl.ErrNotFound
	}
	return m, nil
}

func TestEgalitarianEngineCheck(t *testing.T) {
	t.Parallel()

	dirErr := errors.New("postgres timeout")
	baseDir := &fakeDirectory{
		aclModes: map[string]string{
			"team-1": "egalitarian",
			"team-2": "egalitarian",
			"team-3": "tree_acl",
		},
		members: map[string]acl.Member{
			"team-1:owner-1":  {ID: "owner-1", TeamID: "team-1", MemberType: "human", IsOwner: true},
			"team-1:member-1": {ID: "member-1", TeamID: "team-1", MemberType: "human", IsOwner: false},
			"team-1:bot-1":    {ID: "bot-1", TeamID: "team-1", MemberType: "bot", IsOwner: false},
			"team-2:other-1":  {ID: "other-1", TeamID: "team-2", MemberType: "human", IsOwner: true},
		},
	}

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
			name:       "cross-team member denied",
			dir:        baseDir,
			teamID:     "team-1",
			memberID:   "other-1",
			node:       acl.Node{Path: "/workspaces/ws-1"},
			action:     acl.ActionWrite,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "regular human member write allowed",
			dir:        baseDir,
			teamID:     "team-1",
			memberID:   "member-1",
			node:       acl.Node{Path: "/workspaces/ws-1"},
			action:     acl.ActionWrite,
			wantAllow:  true,
			wantReason: acl.ReasonAllowedEgalitarian,
		},
		{
			name:       "non-owner manage governance denied",
			dir:        baseDir,
			teamID:     "team-1",
			memberID:   "member-1",
			node:       acl.Node{Path: "/team/governance"},
			action:     acl.ActionManage,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "owner manage governance allowed",
			dir:        baseDir,
			teamID:     "team-1",
			memberID:   "owner-1",
			node:       acl.Node{Path: "/team/governance/capabilities"},
			action:     acl.ActionManage,
			wantAllow:  true,
			wantReason: acl.ReasonAllowedOwner,
		},
		{
			name:       "bot manage governance denied",
			dir:        baseDir,
			teamID:     "team-1",
			memberID:   "bot-1",
			node:       acl.Node{Path: "/team/governance"},
			action:     acl.ActionManage,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "directory error returns source unavailable",
			dir:        &fakeDirectory{err: dirErr},
			teamID:     "team-1",
			memberID:   "owner-1",
			node:       acl.Node{Path: "/workspaces/ws-1"},
			action:     acl.ActionView,
			wantAllow:  false,
			wantReason: acl.ReasonSourceUnavailable,
			wantErr:    dirErr,
		},
		{
			name:       "tree_acl mode rejected in v0.1",
			dir:        baseDir,
			teamID:     "team-3",
			memberID:   "owner-1",
			node:       acl.Node{Path: "/workspaces/ws-1"},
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
			} else if err != nil {
				t.Fatalf("Check() unexpected error = %v", err)
			}

			if got.Allowed != tc.wantAllow || got.Reason != tc.wantReason {
				t.Fatalf("Check() = %+v, want Allowed=%v Reason=%s", got, tc.wantAllow, tc.wantReason)
			}
		})
	}
}
