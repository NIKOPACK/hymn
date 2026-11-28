package store_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/auth"
	"github.com/hymn-dev/hymn/apps/server/internal/capability"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresRepositoryAndACLIntegration(t *testing.T) {
	dbURL := os.Getenv("HYMN_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("HYMN_TEST_DATABASE_URL not set; skipping PostgreSQL integration test")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("pgxpool.New() error = %v", err)
	}
	defer pool.Close()

	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatalf("store.Migrate() error = %v", err)
	}

	repo := store.NewPostgresRepository(pool)

	if os.Getenv("HYMN_TEST_CLEAN_DB") == "1" {
		if _, execErr := pool.Exec(ctx, "TRUNCATE TABLE hymn.task_cards, hymn.personal_workspaces, hymn.git_sync_events, hymn.git_repositories, hymn.team_model_configs, hymn.team_invites, hymn.team_capabilities, hymn.team_members, hymn.team_spaces, hymn.sessions, hymn.users CASCADE"); execErr != nil {
			t.Fatalf("truncate tables: %v", execErr)
		}

		// Concurrent bootstrap race: 5 simultaneous first-user registrations without invite.
		const workers = 5
		var wg sync.WaitGroup
		results := make(chan error, workers)
		for i := range workers {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				_, regErr := repo.RegisterUser(ctx, store.RegisterUserParams{
					Email:                     fmt.Sprintf("bootstrap-%d@hymn.dev", idx),
					DisplayName:               fmt.Sprintf("Bootstrap %d", idx),
					PasswordHash:              "pbkdf2_sha256$1000$AAAA$BBBB",
					RequireInviteIfUsersExist: true,
				})
				results <- regErr
			}(i)
		}
		wg.Wait()
		close(results)

		var successes, invalidInvites int
		for resErr := range results {
			if resErr == nil {
				successes++
			} else if errors.Is(resErr, store.ErrInvalidInvite) {
				invalidInvites++
			} else {
				t.Fatalf("unexpected concurrent bootstrap error: %v", resErr)
			}
		}
		if successes != 1 || invalidInvites != workers-1 {
			t.Fatalf("concurrent bootstrap results: successes=%d invalidInvites=%d, want 1 and %d", successes, invalidInvites, workers-1)
		}
	}

	suffix := time.Now().UTC().Format("20060102150405.000000")
	owner, err := repo.RegisterUser(ctx, store.RegisterUserParams{
		Email:        "owner-" + suffix + "@hymn.dev",
		DisplayName:  "Integration Owner",
		PasswordHash: "pbkdf2_sha256$1000$AAAA$BBBB",
	})
	if err != nil {
		t.Fatalf("RegisterUser(owner) error = %v", err)
	}

	// Session lifecycle.
	_, tokenHash, err := auth.GenerateSessionToken()
	if err != nil {
		t.Fatalf("GenerateSessionToken() error = %v", err)
	}
	if err := repo.CreateSession(ctx, owner.ID, tokenHash, time.Now().UTC().Add(time.Hour)); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	sessUser, err := repo.GetSessionUser(ctx, tokenHash)
	if err != nil || sessUser.ID != owner.ID {
		t.Fatalf("GetSessionUser() = %+v, err = %v", sessUser, err)
	}
	if err := repo.DeleteSession(ctx, tokenHash); err != nil {
		t.Fatalf("DeleteSession() error = %v", err)
	}
	if _, err := repo.GetSessionUser(ctx, tokenHash); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetSessionUser() after delete err = %v, want ErrNotFound", err)
	}

	// Create team + verify 10 Day-0 capabilities + IsCapabilityEnabled toggle.
	team, err := repo.CreateTeam(ctx, store.CreateTeamParams{
		UserID:              owner.ID,
		Name:                "Integration Team",
		GitProvider:         "github",
		ModelAuthMode:       "byos",
		ByosAccountSharing:  "strict_personal",
		DefaultCapabilities: capability.DefaultEnabled(),
	})
	if err != nil {
		t.Fatalf("CreateTeam() error = %v", err)
	}
	if len(team.EnabledCapabilities) != 10 {
		t.Fatalf("len(EnabledCapabilities) = %d, want 10", len(team.EnabledCapabilities))
	}

	enabled, err := repo.IsCapabilityEnabled(ctx, team.ID, "model_auth_core")
	if err != nil || !enabled {
		t.Fatalf("IsCapabilityEnabled(model_auth_core) = %v, err = %v", enabled, err)
	}
	if _, err := repo.SetTeamCapability(ctx, team.ID, owner.ID, "model_auth_core", false); err != nil {
		t.Fatalf("SetTeamCapability(false) error = %v", err)
	}
	enabled, err = repo.IsCapabilityEnabled(ctx, team.ID, "model_auth_core")
	if err != nil || enabled {
		t.Fatalf("IsCapabilityEnabled(model_auth_core) after disable = %v, err = %v", enabled, err)
	}
	if _, err := repo.SetTeamCapability(ctx, team.ID, owner.ID, "model_auth_core", true); err != nil {
		t.Fatalf("SetTeamCapability(true) error = %v", err)
	}

	// Invite flow: create -> register with invite -> duplicate join conflict -> revoke.
	inviteCode, err := auth.GenerateInviteCode()
	if err != nil {
		t.Fatalf("GenerateInviteCode() error = %v", err)
	}
	invite, err := repo.CreateTeamInvite(ctx, store.CreateInviteParams{
		TeamID:            team.ID,
		CreatedByMemberID: team.CurrentMemberID,
		Code:              inviteCode,
		MaxUses:           3,
		ExpiresAt:         time.Now().UTC().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("CreateTeamInvite() error = %v", err)
	}

	memberUser, err := repo.RegisterUser(ctx, store.RegisterUserParams{
		Email:                     "member-" + suffix + "@hymn.dev",
		DisplayName:               "Integration Member",
		PasswordHash:              "pbkdf2_sha256$1000$AAAA$BBBB",
		InviteCode:                invite.Code,
		RequireInviteIfUsersExist: true,
	})
	if err != nil {
		t.Fatalf("RegisterUser(member with invite) error = %v", err)
	}

	if _, err := repo.JoinTeamByInvite(ctx, memberUser.ID, invite.Code); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("JoinTeamByInvite() duplicate err = %v, want ErrConflict", err)
	}
	invites, err := repo.ListTeamInvites(ctx, team.ID)
	if err != nil || len(invites) != 1 || invites[0].UseCount != 1 {
		t.Fatalf("invites after duplicate join = %+v, err = %v (want UseCount=1)", invites, err)
	}

	if err := repo.RevokeTeamInvite(ctx, team.ID, invite.ID); err != nil {
		t.Fatalf("RevokeTeamInvite() error = %v", err)
	}

	// Model auth update/read.
	updatedAuth, err := repo.UpdateTeamModelAuth(ctx, store.UpdateTeamModelAuthParams{
		TeamID:             team.ID,
		ModelAuthMode:      "litellm_gateway",
		ByosAccountSharing: "strict_personal",
		GatewayBaseURL:     "http://litellm:4000",
		DefaultModel:       "claude-sonnet-4",
		RPMLimit:           60,
		MonthlyBudgetCents: 5000,
	})
	if err != nil || updatedAuth.ModelAuthMode != "litellm_gateway" {
		t.Fatalf("UpdateTeamModelAuth() = %+v, err = %v", updatedAuth, err)
	}
	loadedAuth, err := repo.GetTeamModelAuth(ctx, team.ID)
	if err != nil || loadedAuth.DefaultModel != "claude-sonnet-4" {
		t.Fatalf("GetTeamModelAuth() = %+v, err = %v", loadedAuth, err)
	}

	// Real PostgreSQL acl.Directory + acl.Engine checks.
	memberRec, err := repo.GetTeamMemberByUser(ctx, team.ID, memberUser.ID)
	if err != nil {
		t.Fatalf("GetTeamMemberByUser() error = %v", err)
	}
	otherTeam, err := repo.CreateTeam(ctx, store.CreateTeamParams{
		UserID:              memberUser.ID,
		Name:                "Member Other Team",
		GitProvider:         "gitlab",
		ModelAuthMode:       "byos",
		ByosAccountSharing:  "team_shared",
		DefaultCapabilities: capability.DefaultEnabled(),
	})
	if err != nil {
		t.Fatalf("CreateTeam(other) error = %v", err)
	}

	engine := acl.NewEgalitarianEngine(store.NewACLDirectory(sqlcdb.New(pool)))
	ownerDecision, err := engine.Check(ctx, team.ID, team.CurrentMemberID, acl.Node{Path: "/team/governance"}, acl.ActionManage)
	if err != nil || !ownerDecision.Allowed || ownerDecision.Reason != acl.ReasonAllowedOwner {
		t.Fatalf("owner governance check = %+v, err = %v", ownerDecision, err)
	}

	memberGovDecision, err := engine.Check(ctx, team.ID, memberRec.ID, acl.Node{Path: "/team/governance"}, acl.ActionManage)
	if err != nil || memberGovDecision.Allowed || memberGovDecision.Reason != acl.ReasonACLDenied {
		t.Fatalf("member governance check = %+v, err = %v", memberGovDecision, err)
	}

	crossDecision, err := engine.Check(ctx, team.ID, otherTeam.CurrentMemberID, acl.Node{Path: "/team"}, acl.ActionView)
	if err != nil || crossDecision.Allowed || crossDecision.Reason != acl.ReasonACLDenied {
		t.Fatalf("cross-team check = %+v, err = %v", crossDecision, err)
	}

	// Slice 2: Git repo connect, transactional sync bookmark & deduplication, task sequence, workspace LRU & limits.
	repoRec, err := repo.CreateGitRepository(ctx, store.CreateRepoParams{
		TeamID:               team.ID,
		Provider:             "github",
		Name:                 "acme/web",
		RemoteURL:            "https://github.com/acme/web",
		Owner:                "acme",
		RepoName:             "web",
		DefaultBranch:        "main",
		EncryptedAccessToken: "v1:sealed-token",
	})
	if err != nil {
		t.Fatalf("CreateGitRepository() error = %v", err)
	}
	syncRes, err := repo.ApplyRepoSync(ctx, store.ApplyRepoSyncParams{
		TeamID:       team.ID,
		RepoID:       repoRec.ID,
		MemberID:     team.CurrentMemberID,
		NewCursor:    "2026-11-28T12:00:00Z",
		NewCommitSHA: "abc1234",
		Events: []store.SyncEventInput{
			{
				ExternalEventID: "github:gh-101:2026-11-28T12:00:00Z",
				EventType:       "issue_sync",
				ExternalIssueID: "gh-101",
				Title:           "Sync issue 101",
				Description:     "Synced body",
				Kind:            "bug",
				Status:          "todo",
				PRStatus:        "none",
				CursorValue:     "2026-11-28T12:00:00Z",
				CommitSHA:       "abc1234",
			},
		},
	})
	if err != nil || syncRes.EventsApplied != 1 || syncRes.TasksUpserted != 1 {
		t.Fatalf("ApplyRepoSync() = %+v, err = %v", syncRes, err)
	}
	// Idempotent re-sync of identical event ID does not duplicate event or task.
	reSyncRes, err := repo.ApplyRepoSync(ctx, store.ApplyRepoSyncParams{
		TeamID:       team.ID,
		RepoID:       repoRec.ID,
		MemberID:     team.CurrentMemberID,
		NewCursor:    "2026-11-28T12:00:00Z",
		NewCommitSHA: "abc1234",
		Events: []store.SyncEventInput{
			{
				ExternalEventID: "github:gh-101:2026-11-28T12:00:00Z",
				EventType:       "issue_sync",
				ExternalIssueID: "gh-101",
				Title:           "Sync issue 101",
				Kind:            "bug",
				Status:          "todo",
				PRStatus:        "none",
				CursorValue:     "2026-11-28T12:00:00Z",
				CommitSHA:       "abc1234",
			},
		},
	})
	if err != nil || reSyncRes.EventsApplied != 0 || reSyncRes.TasksUpserted != 0 {
		t.Fatalf("idempotent ApplyRepoSync() = %+v, err = %v", reSyncRes, err)
	}

	// Move synced card gh-101 to in_progress; subsequent open upstream sync preserves in_progress, then closed advances to done.
	tasksList, err := repo.ListTeamTasks(ctx, team.ID)
	if err != nil || len(tasksList) == 0 {
		t.Fatalf("ListTeamTasks() = %+v, err = %v", tasksList, err)
	}
	syncedCard := tasksList[0]
	movedCard, err := repo.UpdateTaskCard(ctx, store.UpdateTaskParams{
		TeamID:   team.ID,
		TaskID:   syncedCard.ID,
		Title:    syncedCard.Title,
		Kind:     syncedCard.Kind,
		Status:   "in_progress",
		Priority: syncedCard.Priority,
	})
	if err != nil || movedCard.Status != "in_progress" {
		t.Fatalf("UpdateTaskCard(in_progress) = %+v, err = %v", movedCard, err)
	}
	if _, err := repo.ApplyRepoSync(ctx, store.ApplyRepoSyncParams{
		TeamID:       team.ID,
		RepoID:       repoRec.ID,
		MemberID:     team.CurrentMemberID,
		NewCursor:    "2026-11-28T12:05:00Z",
		NewCommitSHA: "abc1234",
		Events: []store.SyncEventInput{
			{
				ExternalEventID: "github:gh-101:2026-11-28T12:05:00Z",
				EventType:       "issue_sync",
				ExternalIssueID: "gh-101",
				Title:           "Sync issue 101 edited",
				Kind:            "bug",
				Status:          "todo",
				PRStatus:        "none",
				CursorValue:     "2026-11-28T12:05:00Z",
				CommitSHA:       "abc1234",
			},
		},
	}); err != nil {
		t.Fatalf("ApplyRepoSync(open edit) error = %v", err)
	}
	afterOpenEdit, err := repo.GetTaskCard(ctx, team.ID, syncedCard.ID)
	if err != nil || afterOpenEdit.Status != "in_progress" || afterOpenEdit.Title != "Sync issue 101 edited" {
		t.Fatalf("expected in_progress preserved and title updated, got %+v, err = %v", afterOpenEdit, err)
	}
	if _, err := repo.ApplyRepoSync(ctx, store.ApplyRepoSyncParams{
		TeamID:       team.ID,
		RepoID:       repoRec.ID,
		MemberID:     team.CurrentMemberID,
		NewCursor:    "2026-11-28T12:10:00Z",
		NewCommitSHA: "abc1234",
		Events: []store.SyncEventInput{
			{
				ExternalEventID: "github:gh-101:2026-11-28T12:10:00Z",
				EventType:       "issue_sync",
				ExternalIssueID: "gh-101",
				Title:           "Sync issue 101 edited",
				Kind:            "bug",
				Status:          "done",
				PRStatus:        "none",
				CursorValue:     "2026-11-28T12:10:00Z",
				CommitSHA:       "abc1234",
			},
		},
	}); err != nil {
		t.Fatalf("ApplyRepoSync(closed) error = %v", err)
	}
	afterClosed, err := repo.GetTaskCard(ctx, team.ID, syncedCard.ID)
	if err != nil || afterClosed.Status != "done" {
		t.Fatalf("expected closed upstream event to set done, got %+v, err = %v", afterClosed, err)
	}

	taskRec, err := repo.CreateTaskCard(ctx, store.CreateTaskParams{
		TeamID:            team.ID,
		RepoID:            repoRec.ID,
		Title:             "Manual PG task",
		Kind:              "task",
		Status:            "todo",
		Priority:          "high",
		AssigneeMemberID:  memberRec.ID,
		CreatedByMemberID: team.CurrentMemberID,
	})
	if err != nil || taskRec.SeqNumber != 2 || taskRec.AssigneeDisplayName == "" {
		t.Fatalf("CreateTaskCard() = %+v, err = %v", taskRec, err)
	}

	wsRec, err := repo.CreatePersonalWorkspace(ctx, store.CreateWorkspaceParams{
		TeamID:                team.ID,
		MemberID:              team.CurrentMemberID,
		RepoID:                repoRec.ID,
		Name:                  "desk-1",
		BranchName:            "feat/task-2-manual-pg-task",
		Status:                "running",
		HarnessType:           "t3_code",
		HarnessURL:            "http://coder.local/ws-1",
		ExternalWorkspaceID:   "coder-1",
		CredentialMountPolicy: "gateway_virtual_key_only",
		DirectLoginAllowed:    false,
		CPUMillicores:         2000,
		MemoryMB:              2048,
		IdleTimeoutMinutes:    30,
	})
	if err != nil {
		t.Fatalf("CreatePersonalWorkspace() error = %v", err)
	}
	if _, err := repo.LinkTaskBranchAndWorkspace(ctx, store.LinkTaskBranchWorkspaceParams{
		TeamID:      team.ID,
		TaskID:      taskRec.ID,
		BranchName:  wsRec.BranchName,
		WorkspaceID: wsRec.ID,
		Status:      "in_progress",
	}); err != nil {
		t.Fatalf("LinkTaskBranchAndWorkspace() error = %v", err)
	}
	memUsed, err := repo.SumRunningWorkspaceMemoryMB(ctx)
	if err != nil || memUsed < 2048 {
		t.Fatalf("SumRunningWorkspaceMemoryMB() = %d, err = %v", memUsed, err)
	}
	updatedWS, err := repo.UpdateWorkspaceLimits(ctx, store.UpdateWorkspaceLimitsParams{
		TeamID:             team.ID,
		WorkspaceID:        wsRec.ID,
		CPUMillicores:      4000,
		MemoryMB:           3072,
		IdleTimeoutMinutes: 15,
	})
	if err != nil || updatedWS.MemoryMB != 3072 {
		t.Fatalf("UpdateWorkspaceLimits() = %+v, err = %v", updatedWS, err)
	}
	if _, err := repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
		TeamID:                team.ID,
		WorkspaceID:           wsRec.ID,
		Status:                "sleeping",
		HarnessURL:            updatedWS.HarnessURL,
		ExternalWorkspaceID:   updatedWS.ExternalWorkspaceID,
		CredentialMountPolicy: updatedWS.CredentialMountPolicy,
		DirectLoginAllowed:    updatedWS.DirectLoginAllowed,
	}); err != nil {
		t.Fatalf("UpdateWorkspaceState(sleeping) error = %v", err)
	}
}
