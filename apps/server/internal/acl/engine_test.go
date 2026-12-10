package acl_test

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
)

type fakeDirectory struct {
	aclModes  map[string]string
	members   map[string]acl.Member
	snapshots map[string]acl.TeamSnapshot
	err       error
	snapCalls atomic.Int32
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

func (f *fakeDirectory) GetTeamSnapshot(_ context.Context, teamID string) (acl.TeamSnapshot, error) {
	f.snapCalls.Add(1)
	if f.err != nil {
		return acl.TeamSnapshot{}, f.err
	}
	if snap, ok := f.snapshots[teamID]; ok {
		return snap, nil
	}
	mode, ok := f.aclModes[teamID]
	if !ok {
		return acl.TeamSnapshot{}, acl.ErrNotFound
	}
	snap := acl.TeamSnapshot{
		ACLMode:       mode,
		Members:       make(map[string]acl.Member),
		NodesByPath:   make(map[string]acl.PermissionNode),
		RolesByID:     make(map[string]acl.Role),
		MemberRoles:   make(map[string][]string),
		RoleEntries:   make(map[string]acl.Permission),
		MemberEntries: make(map[string]acl.Permission),
	}
	for _, m := range f.members {
		if m.TeamID == teamID {
			snap.Members[m.ID] = m
		}
	}
	return snap, nil
}

func TestEgalitarianEngineCheck(t *testing.T) {
	t.Parallel()

	dirErr := errors.New("postgres timeout")
	baseDir := &fakeDirectory{
		aclModes: map[string]string{
			"team-1": "egalitarian",
			"team-2": "egalitarian",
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
			name:       "bot write prod resource denied in egalitarian mode",
			dir:        baseDir,
			teamID:     "team-1",
			memberID:   "bot-1",
			node:       acl.Node{Path: "/team/resources/prod/prod-orders"},
			action:     acl.ActionWrite,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "bot write non-prod allowed in egalitarian mode",
			dir:        baseDir,
			teamID:     "team-1",
			memberID:   "bot-1",
			node:       acl.Node{Path: "/team/code"},
			action:     acl.ActionWrite,
			wantAllow:  true,
			wantReason: acl.ReasonAllowedEgalitarian,
		},
		{
			name:       "bot write uncleaned traversal prod path denied in egalitarian mode",
			dir:        baseDir,
			teamID:     "team-1",
			memberID:   "bot-1",
			node:       acl.Node{Path: "/team/resources/prod/../prod"},
			action:     acl.ActionWrite,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "bot write relative prod path denied in egalitarian mode",
			dir:        baseDir,
			teamID:     "team-1",
			memberID:   "bot-1",
			node:       acl.Node{Path: "team/resources/prod"},
			action:     acl.ActionWrite,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "non-owner manage uncleaned traversal governance path denied",
			dir:        baseDir,
			teamID:     "team-1",
			memberID:   "member-1",
			node:       acl.Node{Path: "/team/code/../governance"},
			action:     acl.ActionManage,
			wantAllow:  false,
			wantReason: acl.ReasonACLDenied,
		},
		{
			name:       "non-owner manage relative governance path denied",
			dir:        baseDir,
			teamID:     "team-1",
			memberID:   "member-1",
			node:       acl.Node{Path: "team/governance/capabilities"},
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
			} else if err != nil {
				t.Fatalf("Check() unexpected error = %v", err)
			}

			if got.Allowed != tc.wantAllow || got.Reason != tc.wantReason {
				t.Fatalf("Check() = %+v, want Allowed=%v Reason=%s", got, tc.wantAllow, tc.wantReason)
			}
		})
	}
}

func TestTreeACLConflictMatrixAndExplain(t *testing.T) {
	t.Parallel()

	snap := acl.TeamSnapshot{
		ACLMode: "tree_acl",
		Members: map[string]acl.Member{
			"owner":      {ID: "owner", TeamID: "team-tree", MemberType: "human", IsOwner: true},
			"xiao-wang":  {ID: "xiao-wang", TeamID: "team-tree", MemberType: "human", IsOwner: false},
			"xiao-zhang": {ID: "xiao-zhang", TeamID: "team-tree", MemberType: "human", IsOwner: false},
			"xiao-li":    {ID: "xiao-li", TeamID: "team-tree", MemberType: "human", IsOwner: false},
			"unbound":    {ID: "unbound", TeamID: "team-tree", MemberType: "human", IsOwner: false},
			"bot-qa":     {ID: "bot-qa", TeamID: "team-tree", MemberType: "bot", IsOwner: false},
		},
		NodesByPath: map[string]acl.PermissionNode{
			"/team":                         {ID: "n-root", Path: "/team"},
			"/team/resources":               {ID: "n-res", Path: "/team/resources"},
			"/team/resources/prod":          {ID: "n-prod", Path: "/team/resources/prod"},
			"/team/resources/prod/orders":   {ID: "n-prod-orders", Path: "/team/resources/prod/orders"},
			"/team/resources/staging":       {ID: "n-stg", Path: "/team/resources/staging"},
			"/team/resources/staging/mysql": {ID: "n-stg-mysql", Path: "/team/resources/staging/mysql"},
			"/team/code":                    {ID: "n-code", Path: "/team/code"},
			"/team/code/docs":               {ID: "n-docs", Path: "/team/code/docs"},
		},
		RolesByID: map[string]acl.Role{
			"r-dev":        {ID: "r-dev", Name: "Developer", Slug: "developer"},
			"r-core":       {ID: "r-core", Name: "Core Lead", Slug: "core_lead"},
			"r-outsourcer": {ID: "r-outsourcer", Name: "Outsourcer", Slug: "outsourcer"},
			"r-doc":        {ID: "r-doc", Name: "Doc Writer", Slug: "doc_writer"},
			"r-approver":   {ID: "r-approver", Name: "Release Approver", Slug: "release_approver"},
		},
		MemberRoles: map[string][]string{
			"xiao-wang":  {"r-dev"},
			"xiao-zhang": {"r-dev", "r-core"},
			"xiao-li":    {"r-outsourcer", "r-doc"},
			"bot-qa":     {"r-approver"},
		},
		RoleEntries: map[string]acl.Permission{
			// Developer: resources=read, prod=deny, staging=use
			"n-res:r-dev":  acl.PermissionRead,
			"n-prod:r-dev": acl.PermissionDeny,
			"n-stg:r-dev":  acl.PermissionUse,

			// Core Lead: prod/orders=read
			"n-prod-orders:r-core": acl.PermissionRead,

			// Outsourcer: code=read; Doc Writer: docs=use
			"n-code:r-outsourcer": acl.PermissionRead,
			"n-docs:r-doc":        acl.PermissionUse,

			// Release Approver: prod=approve
			"n-prod:r-approver": acl.PermissionApprove,
		},
		MemberEntries: map[string]acl.Permission{
			// TC-ACL-03: Xiao Wang personal override on prod/orders = read (overrides Developer deny)
			"n-prod-orders:xiao-wang": acl.PermissionRead,
		},
	}

	dir := &fakeDirectory{
		snapshots: map[string]acl.TeamSnapshot{
			"team-tree": snap,
		},
	}
	engine := acl.NewEngine(dir)
	ctx := context.Background()

	// TC-ACL-01: Developer staging=use, child stage-mysql inherits use.
	eff1, err := engine.Explain(ctx, "team-tree", "xiao-wang", "/team/resources/staging/mysql")
	if err != nil {
		t.Fatalf("TC-ACL-01 Explain error = %v", err)
	}
	if eff1.Permission != acl.PermissionUse || eff1.SourceType != acl.SourceRoleUnion || eff1.SourceNodePath != "/team/resources/staging" || !eff1.Inherited {
		t.Fatalf("TC-ACL-01 Explain = %+v", eff1)
	}
	if dec, _ := engine.Check(ctx, "team-tree", "xiao-wang", acl.Node{Path: "/team/resources/staging/mysql"}, acl.ActionWrite); !dec.Allowed {
		t.Fatalf("TC-ACL-01 Check write = %+v, want Allowed=true", dec)
	}

	// TC-ACL-02: Developer resources=read, prod=deny (closest folder overrides parent).
	eff2, err := engine.Explain(ctx, "team-tree", "xiao-wang", "/team/resources/prod")
	if err != nil {
		t.Fatalf("TC-ACL-02 Explain error = %v", err)
	}
	if eff2.Permission != acl.PermissionDeny || eff2.SourceType != acl.SourceRoleUnion || eff2.SourceNodePath != "/team/resources/prod" || eff2.Inherited {
		t.Fatalf("TC-ACL-02 Explain = %+v", eff2)
	}
	if dec, _ := engine.Check(ctx, "team-tree", "xiao-wang", acl.Node{Path: "/team/resources/prod"}, acl.ActionView); dec.Allowed || dec.Reason != acl.ReasonACLDenied {
		t.Fatalf("TC-ACL-02 Check view = %+v, want denied", dec)
	}

	// TC-ACL-03: Personal override read on prod/orders beats Developer role deny.
	eff3, err := engine.Explain(ctx, "team-tree", "xiao-wang", "/team/resources/prod/orders")
	if err != nil {
		t.Fatalf("TC-ACL-03 Explain error = %v", err)
	}
	if eff3.Permission != acl.PermissionRead || eff3.SourceType != acl.SourceMemberOverride || eff3.SourceNodePath != "/team/resources/prod/orders" || eff3.Inherited {
		t.Fatalf("TC-ACL-03 Explain = %+v", eff3)
	}
	if dec, _ := engine.Check(ctx, "team-tree", "xiao-wang", acl.Node{Path: "/team/resources/prod/orders"}, acl.ActionView); !dec.Allowed {
		t.Fatalf("TC-ACL-03 Check view = %+v, want Allowed=true", dec)
	}
	if dec, _ := engine.Check(ctx, "team-tree", "xiao-wang", acl.Node{Path: "/team/resources/prod/orders"}, acl.ActionWrite); dec.Allowed {
		t.Fatalf("TC-ACL-03 Check write = %+v, want Allowed=false", dec)
	}

	// TC-ACL-04: Explicit Deny Wins across Developer (deny inherited from prod) + Core Lead (read on prod/orders).
	eff4, err := engine.Explain(ctx, "team-tree", "xiao-zhang", "/team/resources/prod/orders")
	if err != nil {
		t.Fatalf("TC-ACL-04 Explain error = %v", err)
	}
	if eff4.Permission != acl.PermissionDeny || eff4.SourceType != acl.SourceRoleUnion || !slices.Contains(eff4.SourceRoleNames, "Developer") {
		t.Fatalf("TC-ACL-04 Explain = %+v, want Explicit Deny Wins", eff4)
	}
	if dec, _ := engine.Check(ctx, "team-tree", "xiao-zhang", acl.Node{Path: "/team/resources/prod/orders"}, acl.ActionView); dec.Allowed || dec.Reason != acl.ReasonACLDenied {
		t.Fatalf("TC-ACL-04 Check view = %+v, want denied", dec)
	}

	// TC-ACL-05: Multi-role union without deny picks highest allow rank (use > read).
	eff5, err := engine.Explain(ctx, "team-tree", "xiao-li", "/team/code/docs")
	if err != nil {
		t.Fatalf("TC-ACL-05 Explain error = %v", err)
	}
	if eff5.Permission != acl.PermissionUse || eff5.SourceType != acl.SourceRoleUnion || !slices.Equal(eff5.SourceRoleNames, []string{"Doc Writer"}) {
		t.Fatalf("TC-ACL-05 Explain = %+v, want use via Doc Writer", eff5)
	}

	// Team Owner bypasses role rules and always resolves to manage.
	effOwner, err := engine.Explain(ctx, "team-tree", "owner", "/team/resources/prod")
	if err != nil {
		t.Fatalf("owner Explain error = %v", err)
	}
	if effOwner.Permission != acl.PermissionManage || effOwner.SourceType != acl.SourceOwner {
		t.Fatalf("owner Explain = %+v", effOwner)
	}
	if dec, _ := engine.Check(ctx, "team-tree", "owner", acl.Node{Path: "/team/resources/prod"}, acl.ActionManage); !dec.Allowed || dec.Reason != acl.ReasonAllowedOwner {
		t.Fatalf("owner Check = %+v", dec)
	}

	// Unbound member fails closed with default_deny.
	effUnbound, err := engine.Explain(ctx, "team-tree", "unbound", "/team/code")
	if err != nil {
		t.Fatalf("unbound Explain error = %v", err)
	}
	if effUnbound.Permission != acl.PermissionDeny || effUnbound.SourceType != acl.SourceDefaultDeny {
		t.Fatalf("unbound Explain = %+v", effUnbound)
	}

	// Approve-gated level allows ActionView, returns APPROVAL_REQUIRED on ActionUse/ActionWrite/ActionApprove, ACL_DENIED on ActionManage.
	if dec, _ := engine.Check(ctx, "team-tree", "bot-qa", acl.Node{Path: "/team/resources/prod"}, acl.ActionView); !dec.Allowed {
		t.Fatalf("approve level view = %+v, want Allowed=true", dec)
	}
	for _, gatedAction := range []acl.Action{acl.ActionUse, acl.ActionWrite, acl.ActionApprove} {
		dec, checkErr := engine.Check(ctx, "team-tree", "bot-qa", acl.Node{Path: "/team/resources/prod"}, gatedAction)
		if checkErr != nil || dec.Allowed || dec.Reason != acl.ReasonApprovalRequired {
			t.Fatalf("approve level %s = %+v (err=%v), want APPROVAL_REQUIRED", gatedAction, dec, checkErr)
		}
	}
	if dec, _ := engine.Check(ctx, "team-tree", "bot-qa", acl.Node{Path: "/team/resources/prod"}, acl.ActionManage); dec.Allowed || dec.Reason != acl.ReasonACLDenied {
		t.Fatalf("approve level manage = %+v, want ACL_DENIED", dec)
	}

	// Legacy v0.1 paths (/team/arena, /team/tasks, /team/repos) resolve under /team/code.
	if dec, _ := engine.Check(ctx, "team-tree", "xiao-li", acl.Node{Path: "/team/arena"}, acl.ActionView); !dec.Allowed {
		t.Fatalf("legacy /team/arena view = %+v, want Allowed=true via /team/code", dec)
	}
}

func TestEngineCacheTTLAndInvalidation(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	dir := &fakeDirectory{
		snapshots: map[string]acl.TeamSnapshot{
			"team-cache": {
				ACLMode: "tree_acl",
				Members: map[string]acl.Member{
					"m1": {ID: "m1", TeamID: "team-cache", MemberType: "human", IsOwner: false},
				},
				NodesByPath: map[string]acl.PermissionNode{
					"/team": {ID: "n1", Path: "/team"},
				},
				RolesByID:     map[string]acl.Role{},
				MemberRoles:   map[string][]string{},
				RoleEntries:   map[string]acl.Permission{},
				MemberEntries: map[string]acl.Permission{},
			},
		},
	}

	engine := acl.NewEngineWithClock(dir, 3*time.Second, func() time.Time { return now })
	ctx := context.Background()

	dec, err := engine.Check(ctx, "team-cache", "m1", acl.Node{Path: "/team"}, acl.ActionView)
	if err != nil || dec.Allowed {
		t.Fatalf("initial Check = %+v, err=%v", dec, err)
	}
	if got := dir.snapCalls.Load(); got != 1 {
		t.Fatalf("snapCalls = %d, want 1", got)
	}

	// Within 3s TTL -> cached, no directory call.
	now = now.Add(2 * time.Second)
	_, _ = engine.Check(ctx, "team-cache", "m1", acl.Node{Path: "/team"}, acl.ActionView)
	if got := dir.snapCalls.Load(); got != 1 {
		t.Fatalf("snapCalls within TTL = %d, want 1", got)
	}

	// Update underlying snapshot and call InvalidateTeam -> immediately picks up new grant.
	snap := dir.snapshots["team-cache"]
	snap.MemberEntries["n1:m1"] = acl.PermissionRead
	engine.InvalidateTeam("team-cache")

	dec, err = engine.Check(ctx, "team-cache", "m1", acl.Node{Path: "/team"}, acl.ActionView)
	if err != nil || !dec.Allowed {
		t.Fatalf("post-invalidate Check = %+v, err=%v, want Allowed=true", dec, err)
	}
	if got := dir.snapCalls.Load(); got != 2 {
		t.Fatalf("snapCalls after invalidate = %d, want 2", got)
	}

	// Advance past 3s TTL -> reloads from directory.
	now = now.Add(4 * time.Second)
	_, _ = engine.Check(ctx, "team-cache", "m1", acl.Node{Path: "/team"}, acl.ActionView)
	if got := dir.snapCalls.Load(); got != 3 {
		t.Fatalf("snapCalls after TTL expiry = %d, want 3", got)
	}
}
