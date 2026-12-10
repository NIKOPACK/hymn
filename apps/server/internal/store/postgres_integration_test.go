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
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlast"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlproxy"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	"github.com/hymn-dev/hymn/apps/server/internal/store/sqlcdb"
	"github.com/jackc/pgx/v5/pgconn"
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
		if _, execErr := pool.Exec(ctx, "TRUNCATE TABLE hymn.acl_entries, hymn.team_member_roles, hymn.team_roles, hymn.permission_nodes, hymn.arena_votes, hymn.arena_pin_comments, hymn.preview_artifacts, hymn.arena_candidates, hymn.arena_topics, hymn.task_cards, hymn.personal_workspaces, hymn.git_sync_events, hymn.git_repositories, hymn.team_model_configs, hymn.team_invites, hymn.team_capabilities, hymn.team_members, hymn.team_spaces, hymn.sessions, hymn.users CASCADE"); execErr != nil {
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

	// Slice 3: Branch Arena topic, multi-branch candidates, artifacts, route slug, pin, vote, adopt & cleanup.
	topic, err := repo.CreateArenaTopic(ctx, store.CreateArenaTopicParams{
		TeamID:            team.ID,
		RepoID:            repoRec.ID,
		TaskID:            taskRec.ID,
		Title:             "Checkout flow v2",
		Description:       "Compare Web & API variants",
		BaseBranch:        "main",
		BaseCommitSHA:     "deadbeef1234",
		CreatedByMemberID: team.CurrentMemberID,
	})
	if err != nil || topic.Status != "open" {
		t.Fatalf("CreateArenaTopic() = %+v, err = %v", topic, err)
	}
	candA, err := repo.CreateArenaCandidate(ctx, store.CreateArenaCandidateParams{
		TeamID:             team.ID,
		TopicID:            topic.ID,
		MemberID:           team.CurrentMemberID,
		BranchName:         "arena/checkout-clean",
		Label:              "Clean Web Variant",
		WorkspaceID:        wsRec.ID,
		PreviewContainerID: "ctr-cand-a",
		PreviewRouteSlug:   "arena-pg01",
		Status:             "exploring",
	})
	if err != nil {
		t.Fatalf("CreateArenaCandidate(A) error = %v", err)
	}
	candB, err := repo.CreateArenaCandidate(ctx, store.CreateArenaCandidateParams{
		TeamID:             team.ID,
		TopicID:            topic.ID,
		MemberID:           memberRec.ID,
		BranchName:         "arena/checkout-fast",
		Label:              "API Optimized Variant",
		PreviewContainerID: "ctr-cand-b",
		PreviewRouteSlug:   "arena-pg02",
		Status:             "exploring",
	})
	if err != nil {
		t.Fatalf("CreateArenaCandidate(B) error = %v", err)
	}

	artA, err := repo.CreatePreviewArtifact(ctx, store.CreatePreviewArtifactParams{
		TeamID:            team.ID,
		CandidateID:       candA.ID,
		ArtifactType:      "web",
		Status:            "ready",
		PreviewURL:        "https://arena-pg01.preview.localhost",
		CreatedByMemberID: team.CurrentMemberID,
	})
	if err != nil {
		t.Fatalf("CreatePreviewArtifact(A) error = %v", err)
	}
	if _, err := repo.CreatePreviewArtifact(ctx, store.CreatePreviewArtifactParams{
		TeamID:             team.ID,
		CandidateID:        candB.ID,
		ArtifactType:       "api",
		Status:             "ready",
		PerfMetricsJSON:    `{"qps":2400,"p99_ms":14}`,
		OpenAPIDiffJSON:    `{"added":["POST /checkout/v2"],"modified":[],"breaking":[]}`,
		SampleResponseJSON: `{"ok":true}`,
		CreatedByMemberID:  memberRec.ID,
	}); err != nil {
		t.Fatalf("CreatePreviewArtifact(B) error = %v", err)
	}

	resolvedCand, err := repo.GetArenaCandidateByPreviewSlug(ctx, team.ID, "arena-pg01")
	if err != nil || resolvedCand.ID != candA.ID || resolvedCand.Status != "ready" {
		t.Fatalf("GetArenaCandidateByPreviewSlug() = %+v, err = %v", resolvedCand, err)
	}

	pin, err := repo.CreateArenaPinComment(ctx, store.CreateArenaPinParams{
		TeamID:         team.ID,
		TopicID:        topic.ID,
		CandidateID:    candA.ID,
		AuthorMemberID: memberRec.ID,
		ArtifactID:     artA.ID,
		XPct:           42.5,
		YPct:           18.0,
		Body:           "Hero spacing looks crisp",
	})
	if err != nil {
		t.Fatalf("CreateArenaPinComment() error = %v", err)
	}
	if updPin, err := repo.UpdateArenaPinComment(ctx, team.ID, pin.ID, pin.Body, true); err != nil || !updPin.Resolved {
		t.Fatalf("UpdateArenaPinComment() = %+v, err = %v", updPin, err)
	}

	if vCount, err := repo.SetArenaVote(ctx, team.ID, topic.ID, candA.ID, memberRec.ID, true); err != nil || vCount != 1 {
		t.Fatalf("SetArenaVote(true) = %d, err = %v", vCount, err)
	}
	if vCount, err := repo.SetArenaVote(ctx, team.ID, topic.ID, candA.ID, memberRec.ID, true); err != nil || vCount != 1 {
		t.Fatalf("SetArenaVote(idempotent) = %d, err = %v", vCount, err)
	}

	adoptRes, err := repo.AdoptArenaCandidate(ctx, store.AdoptArenaParams{
		TeamID:      team.ID,
		TopicID:     topic.ID,
		CandidateID: candA.ID,
		PRURL:       "https://github.com/acme/web/commit/merged99",
	})
	if err != nil || adoptRes.Topic.Status != "adopted" || adoptRes.AdoptedCandidate.Status != "adopted" || len(adoptRes.EliminatedCandidates) != 1 {
		t.Fatalf("AdoptArenaCandidate() = %+v, err = %v", adoptRes, err)
	}
	destroyedArts, err := repo.ListPreviewArtifactsByCandidate(ctx, team.ID, candB.ID)
	if err != nil || len(destroyedArts) != 1 || destroyedArts[0].Status != "destroyed" {
		t.Fatalf("eliminated artifacts = %+v, err = %v", destroyedArts, err)
	}
	if cleanedCand, err := repo.UpdateArenaCandidateCleanup(ctx, team.ID, candB.ID, "cleaned", ""); err != nil || cleanedCand.CleanupStatus != "cleaned" {
		t.Fatalf("UpdateArenaCandidateCleanup() = %+v, err = %v", cleanedCand, err)
	}
	doneTask, err := repo.GetTaskCard(ctx, team.ID, taskRec.ID)
	if err != nil || doneTask.Status != "done" || doneTask.PRStatus != "pr_merged" {
		t.Fatalf("linked task after adopt = %+v, err = %v", doneTask, err)
	}

	// Concurrent AdoptArenaCandidate: two simultaneous callers on the same open topic -> 1 succeeds, 1 gets ErrConflict.
	raceTopic, err := repo.CreateArenaTopic(ctx, store.CreateArenaTopicParams{
		TeamID:            team.ID,
		Title:             "Concurrent Adopt Race",
		BaseBranch:        "main",
		CreatedByMemberID: team.CurrentMemberID,
	})
	if err != nil {
		t.Fatalf("CreateArenaTopic(race) error = %v", err)
	}
	raceCandA, err := repo.CreateArenaCandidate(ctx, store.CreateArenaCandidateParams{
		TeamID: team.ID, TopicID: raceTopic.ID, MemberID: team.CurrentMemberID, BranchName: "arena/race-a", Label: "Race A", PreviewRouteSlug: "race-pg-a",
	})
	if err != nil {
		t.Fatalf("CreateArenaCandidate(raceA) error = %v", err)
	}
	raceCandB, err := repo.CreateArenaCandidate(ctx, store.CreateArenaCandidateParams{
		TeamID: team.ID, TopicID: raceTopic.ID, MemberID: memberRec.ID, BranchName: "arena/race-b", Label: "Race B", PreviewRouteSlug: "race-pg-b",
	})
	if err != nil {
		t.Fatalf("CreateArenaCandidate(raceB) error = %v", err)
	}

	var adoptWG sync.WaitGroup
	adoptErrs := make(chan error, 2)
	for _, cid := range []string{raceCandA.ID, raceCandB.ID} {
		adoptWG.Add(1)
		go func(candidateID string) {
			defer adoptWG.Done()
			_, aErr := repo.AdoptArenaCandidate(ctx, store.AdoptArenaParams{
				TeamID:      team.ID,
				TopicID:     raceTopic.ID,
				CandidateID: candidateID,
			})
			adoptErrs <- aErr
		}(cid)
	}
	adoptWG.Wait()
	close(adoptErrs)

	var adoptOK, adoptConflict int
	for aErr := range adoptErrs {
		switch {
		case aErr == nil:
			adoptOK++
		case errors.Is(aErr, store.ErrConflict):
			adoptConflict++
		default:
			t.Fatalf("unexpected concurrent adopt error: %v", aErr)
		}
	}
	if adoptOK != 1 || adoptConflict != 1 {
		t.Fatalf("concurrent adopt results: ok=%d conflict=%d, want 1 and 1", adoptOK, adoptConflict)
	}

	// Two-phase BeginArenaAdoption (with concurrent claim race) + AbortArenaAdoption + resume finalize against real PG16.
	twoPhaseTopic, err := repo.CreateArenaTopic(ctx, store.CreateArenaTopicParams{
		TeamID:            team.ID,
		Title:             "Two-Phase Adopting PG",
		BaseBranch:        "main",
		CreatedByMemberID: team.CurrentMemberID,
	})
	if err != nil {
		t.Fatalf("CreateArenaTopic(two-phase) error = %v", err)
	}
	tpCandA, err := repo.CreateArenaCandidate(ctx, store.CreateArenaCandidateParams{
		TeamID: team.ID, TopicID: twoPhaseTopic.ID, MemberID: team.CurrentMemberID, BranchName: "arena/tp-a", Label: "TP A", PreviewRouteSlug: "tp-pg-a",
	})
	if err != nil {
		t.Fatalf("CreateArenaCandidate(tpA) error = %v", err)
	}
	tpCandB, err := repo.CreateArenaCandidate(ctx, store.CreateArenaCandidateParams{
		TeamID: team.ID, TopicID: twoPhaseTopic.ID, MemberID: memberRec.ID, BranchName: "arena/tp-b", Label: "TP B", PreviewRouteSlug: "tp-pg-b",
	})
	if err != nil {
		t.Fatalf("CreateArenaCandidate(tpB) error = %v", err)
	}

	var beginWG sync.WaitGroup
	beginErrs := make(chan error, 2)
	for _, cid := range []string{tpCandA.ID, tpCandB.ID} {
		beginWG.Add(1)
		go func(candidateID string) {
			defer beginWG.Done()
			_, _, bErr := repo.BeginArenaAdoption(ctx, team.ID, twoPhaseTopic.ID, candidateID, 15*time.Second)
			beginErrs <- bErr
		}(cid)
	}
	beginWG.Wait()
	close(beginErrs)

	var beginOK, beginConflict int
	for bErr := range beginErrs {
		switch {
		case bErr == nil:
			beginOK++
		case errors.Is(bErr, store.ErrConflict):
			beginConflict++
		default:
			t.Fatalf("unexpected concurrent BeginArenaAdoption error: %v", bErr)
		}
	}
	if beginOK != 1 || beginConflict != 1 {
		t.Fatalf("concurrent BeginArenaAdoption results: ok=%d conflict=%d, want 1 and 1", beginOK, beginConflict)
	}

	lockedTopic, err := repo.GetArenaTopic(ctx, team.ID, twoPhaseTopic.ID)
	if err != nil || lockedTopic.Status != "adopting" {
		t.Fatalf("twoPhaseTopic status = %+v, err = %v", lockedTopic, err)
	}

	// Abort releases adopting -> open.
	if err := repo.AbortArenaAdoption(ctx, team.ID, twoPhaseTopic.ID, lockedTopic.AdoptedCandidateID); err != nil {
		t.Fatalf("AbortArenaAdoption() error = %v", err)
	}
	if _, _, err := repo.BeginArenaAdoption(ctx, team.ID, twoPhaseTopic.ID, tpCandA.ID, 15*time.Second); err != nil {
		t.Fatalf("BeginArenaAdoption(tpCandA) after abort error = %v", err)
	}
	// Candidate B cannot steal lock or finalize while tpCandA holds 'adopting'.
	if _, err := repo.AdoptArenaCandidate(ctx, store.AdoptArenaParams{
		TeamID: team.ID, TopicID: twoPhaseTopic.ID, CandidateID: tpCandB.ID,
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("AdoptArenaCandidate(tpCandB during adopting tpCandA) err = %v, want ErrConflict", err)
	}
	// Lease zero simulates expired lease resume for tpCandA -> finalizes adopting -> adopted cleanly.
	if _, _, err := repo.BeginArenaAdoption(ctx, team.ID, twoPhaseTopic.ID, tpCandA.ID, 0); err != nil {
		t.Fatalf("BeginArenaAdoption(resume tpCandA with expired lease) error = %v", err)
	}
	tpFinal, err := repo.AdoptArenaCandidate(ctx, store.AdoptArenaParams{
		TeamID: team.ID, TopicID: twoPhaseTopic.ID, CandidateID: tpCandA.ID,
	})
	if err != nil || tpFinal.Topic.Status != "adopted" {
		t.Fatalf("final AdoptArenaCandidate(tpCandA) = %+v, err = %v", tpFinal, err)
	}

	// Slice 4: Tree ACL seeding, custom roles, migration, last-owner guard, custom nodes, and real PG Explain/Check.
	treeTeam, err := repo.SetTeamCapability(ctx, team.ID, owner.ID, "tree_acl", true)
	if err != nil || treeTeam.ACLMode != "tree_acl" {
		t.Fatalf("SetTeamCapability(tree_acl=true) = %+v, err = %v", treeTeam, err)
	}

	nodes, err := repo.ListPermissionNodes(ctx, team.ID)
	if err != nil || len(nodes) != 10 {
		t.Fatalf("ListPermissionNodes() len=%d, err=%v, want 10", len(nodes), err)
	}
	roles, err := repo.ListTeamRoles(ctx, team.ID)
	if err != nil || len(roles) != 6 {
		t.Fatalf("ListTeamRoles() len=%d, err=%v, want 6", len(roles), err)
	}

	roleByName := make(map[string]store.TeamRoleRecord, len(roles))
	for _, r := range roles {
		roleByName[r.Name] = r
	}
	devRole := roleByName["Developer"]
	qaRole := roleByName["QA"]

	clonedRole, err := repo.CloneTeamRole(ctx, store.CloneTeamRoleParams{
		TeamID:       team.ID,
		SourceRoleID: devRole.ID,
		Name:         "Custom Backend",
	})
	if err != nil {
		t.Fatalf("CloneTeamRole() error = %v", err)
	}
	if _, err := repo.SetTeamMemberRoles(ctx, team.ID, memberRec.ID, []string{clonedRole.ID}); err != nil {
		t.Fatalf("SetTeamMemberRoles() error = %v", err)
	}
	if err := repo.DeleteTeamRole(ctx, store.DeleteTeamRoleParams{TeamID: team.ID, RoleID: clonedRole.ID}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("DeleteTeamRole(in use without migration) err = %v, want ErrConflict", err)
	}
	if err := repo.DeleteTeamRole(ctx, store.DeleteTeamRoleParams{
		TeamID:          team.ID,
		RoleID:          clonedRole.ID,
		MigrateToRoleID: qaRole.ID,
	}); err != nil {
		t.Fatalf("DeleteTeamRole(migrate to QA) error = %v", err)
	}

	// Custom resource node + personal override + real PG Explain/Check.
	ordersNode, err := repo.CreatePermissionNode(ctx, store.CreatePermissionNodeParams{
		TeamID:   team.ID,
		Path:     "/team/resources/prod/orders-pg",
		Name:     "Orders PG",
		NodeKind: "resource",
	})
	if err != nil {
		t.Fatalf("CreatePermissionNode() error = %v", err)
	}
	if _, err := repo.UpsertACLEntry(ctx, store.UpsertACLEntryParams{
		TeamID:      team.ID,
		NodeID:      ordersNode.ID,
		SubjectType: "member",
		MemberID:    memberRec.ID,
		Permission:  "read",
	}); err != nil {
		t.Fatalf("UpsertACLEntry(member override) error = %v", err)
	}

	engine.InvalidateTeam(team.ID)
	eff, err := engine.Explain(ctx, team.ID, memberRec.ID, ordersNode.Path)
	if err != nil || eff.Permission != acl.PermissionRead || eff.SourceType != acl.SourceMemberOverride {
		t.Fatalf("Explain(orders-pg) = %+v, err = %v", eff, err)
	}
	dec, err := engine.Check(ctx, team.ID, memberRec.ID, acl.Node{Path: ordersNode.Path}, acl.ActionView)
	if err != nil || !dec.Allowed {
		t.Fatalf("Check(orders-pg view) = %+v, err = %v", dec, err)
	}

	// Last Team Owner protection in PG.
	if _, err := repo.UpdateTeamMemberOwner(ctx, team.ID, team.CurrentMemberID, false); !errors.Is(err, store.ErrLastOwnerProtected) {
		t.Fatalf("UpdateTeamMemberOwner(demote last owner) err = %v, want ErrLastOwnerProtected", err)
	}

	// Toggle tree_acl off -> egalitarian without losing roles.
	egalTeam, err := repo.SetTeamCapability(ctx, team.ID, owner.ID, "tree_acl", false)
	if err != nil || egalTeam.ACLMode != "egalitarian" {
		t.Fatalf("SetTeamCapability(tree_acl=false) = %+v, err = %v", egalTeam, err)
	}
	engine.InvalidateTeam(team.ID)

	// Slice 5 PG roundtrips: managed_resources, proxy_audit_logs, model_usage_ledger, local_llm_providers.
	res, err := repo.CreateManagedResource(ctx, store.CreateManagedResourceParams{
		TeamID:            team.ID,
		ParentNodePath:    "/team/resources/staging",
		Name:              "Staging Postgres",
		Kind:              "sql",
		TargetHost:        "pg-staging.internal",
		TargetPort:        5432,
		TargetUser:        "hymn_ro",
		TargetDatabase:    "app",
		EncryptedSecret:   "v1:pg-sealed-secret",
		PolicyJSON:        `{"maxRows":200,"maskedColumns":["phone"]}`,
		CreatedByMemberID: team.CurrentMemberID,
	})
	if err != nil {
		t.Fatalf("CreateManagedResource() error = %v", err)
	}
	if res.PermissionNodePath != "/team/resources/staging/staging-postgres" {
		t.Fatalf("PermissionNodePath = %q, want /team/resources/staging/staging-postgres", res.PermissionNodePath)
	}

	listedRes, err := repo.ListManagedResources(ctx, team.ID)
	if err != nil || len(listedRes) != 1 || listedRes[0].ID != res.ID {
		t.Fatalf("ListManagedResources() = %+v, err = %v", listedRes, err)
	}

	auditEntry, err := repo.InsertProxyAuditLog(ctx, store.CreateProxyAuditLogParams{
		TeamID:           team.ID,
		ResourceID:       res.ID,
		MemberID:         team.CurrentMemberID,
		Kind:             "sql",
		Action:           "SELECT",
		RequestSummary:   "SELECT * FROM users",
		Decision:         "allowed",
		RewrittenSummary: "SELECT * FROM users LIMIT 200",
		DurationMS:       12,
	})
	if err != nil {
		t.Fatalf("InsertProxyAuditLog() error = %v", err)
	}
	auditLogs, err := repo.ListProxyAuditLogs(ctx, store.ListProxyAuditLogsParams{
		TeamID:     team.ID,
		Kind:       "sql",
		ResourceID: res.ID,
		Limit:      10,
	})
	if err != nil || len(auditLogs) != 1 || auditLogs[0].ID != auditEntry.ID {
		t.Fatalf("ListProxyAuditLogs() = %+v, err = %v", auditLogs, err)
	}

	usageRow, err := repo.InsertModelUsage(ctx, store.CreateModelUsageParams{
		TeamID:       team.ID,
		MemberID:     team.CurrentMemberID,
		ModelName:    "claude-sonnet-4",
		ProviderKind: "litellm_gateway",
		InputTokens:  1200,
		OutputTokens: 300,
		CostCents:    45,
	})
	if err != nil {
		t.Fatalf("InsertModelUsage() error = %v", err)
	}
	monthStart := time.Date(usageRow.CreatedAt.Year(), usageRow.CreatedAt.Month(), 1, 0, 0, 0, 0, time.UTC)
	budgetSum, err := repo.GetModelBudgetSummary(ctx, team.ID, monthStart, usageRow.CreatedAt.Add(-time.Minute))
	if err != nil || budgetSum.UsedCents != 45 || budgetSum.CurrentRPM != 1 {
		t.Fatalf("GetModelBudgetSummary() = %+v, err = %v", budgetSum, err)
	}

	llmProv, err := repo.CreateLocalLLMProvider(ctx, store.CreateLocalLLMProviderParams{
		TeamID:            team.ID,
		Name:              "Local Ollama",
		ProviderType:      "ollama",
		BaseURL:           "http://127.0.0.1:11434",
		ModelIDs:          []string{"qwen2.5-coder:14b"},
		AirGappedFallback: true,
		Enabled:           true,
	})
	if err != nil {
		t.Fatalf("CreateLocalLLMProvider() error = %v", err)
	}
	llmProv, err = repo.UpdateLocalLLMProviderHealth(ctx, store.UpdateLocalLLMProviderHealthParams{
		TeamID:           team.ID,
		ProviderID:       llmProv.ID,
		LastHealthStatus: "ok",
		ModelIDs:         []string{"qwen2.5-coder:14b", "llama3.2:latest"},
	})
	if err != nil || llmProv.LastHealthStatus != "ok" || len(llmProv.ModelIDs) != 2 {
		t.Fatalf("UpdateLocalLLMProviderHealth() = %+v, err = %v", llmProv, err)
	}
	if err := repo.DeleteLocalLLMProvider(ctx, team.ID, llmProv.ID); err != nil {
		t.Fatalf("DeleteLocalLLMProvider() error = %v", err)
	}
	if err := repo.DeleteManagedResource(ctx, team.ID, res.ID); err != nil {
		t.Fatalf("DeleteManagedResource() error = %v", err)
	}

	// Slice 6 PG roundtrips: workspace_blueprints, workspace_snapshots, workspace_ide_sessions, and personal_workspaces linkage.
	bp, err := repo.CreateWorkspaceBlueprint(ctx, store.CreateWorkspaceBlueprintParams{
		TeamID:             team.ID,
		Name:               "PG Dev Blueprint",
		RolePreset:         "dev",
		LanguageStacks:     []string{"go", "ts"},
		ExposedPorts:       []int32{8080, 5173},
		AIToolsJSON:        []byte(`{"t3Code":true,"claudeCode":true}`),
		SharedCachePaths:   []string{"/home/coder/.cache/go-build"},
		CPUMillicores:      3000,
		MemoryMB:           3072,
		IdleTimeoutMinutes: 45,
		CreatedByMemberID:  team.CurrentMemberID,
	})
	if err != nil {
		t.Fatalf("CreateWorkspaceBlueprint() error = %v", err)
	}
	bpUpdated, err := repo.UpdateWorkspaceBlueprint(ctx, store.UpdateWorkspaceBlueprintParams{
		TeamID:             team.ID,
		BlueprintID:        bp.ID,
		Name:               "PG Dev Blueprint v2",
		RolePreset:         "qa",
		LanguageStacks:     []string{"go"},
		ExposedPorts:       []int32{8080},
		AIToolsJSON:        []byte(`{"t3Code":true}`),
		SharedCachePaths:   []string{"/home/coder/.cache/go-build"},
		CPUMillicores:      2000,
		MemoryMB:           2048,
		IdleTimeoutMinutes: 30,
	})
	if err != nil || bpUpdated.Name != "PG Dev Blueprint v2" || bpUpdated.RolePreset != "qa" {
		t.Fatalf("UpdateWorkspaceBlueprint() = %+v, err = %v", bpUpdated, err)
	}

	snap, err := repo.CreateWorkspaceSnapshot(ctx, store.CreateWorkspaceSnapshotParams{
		TeamID:               team.ID,
		SourceWorkspaceID:    wsRec.ID,
		CreatorMemberID:      team.CurrentMemberID,
		BranchName:           wsRec.BranchName,
		CommitSHA:            "abc1234",
		HandoffNote:          "PG handoff",
		DirtyDiffSummary:     "diff --git a/main.go b/main.go",
		UntrackedFiles:       []string{"notes.md"},
		CachePaths:           []string{"/home/coder/.cache/go-build"},
		SanitizedT3StateJSON: []byte(`{"threadId":"t-1"}`),
		StrippedSecretPaths:  []string{"~/.claude"},
		SizeBytes:            1024,
		Status:               "ready",
	})
	if err != nil || snap.Status != "ready" {
		t.Fatalf("CreateWorkspaceSnapshot() = %+v, err = %v", snap, err)
	}
	snapPromoted, err := repo.UpdateWorkspaceSnapshotStatus(ctx, team.ID, snap.ID, "promoted")
	if err != nil || snapPromoted.Status != "promoted" {
		t.Fatalf("UpdateWorkspaceSnapshotStatus() = %+v, err = %v", snapPromoted, err)
	}

	clonedWS, err := repo.CreatePersonalWorkspace(ctx, store.CreateWorkspaceParams{
		TeamID:                team.ID,
		MemberID:              team.CurrentMemberID,
		BlueprintID:           bpUpdated.ID,
		ClonedFromSnapshotID:  snap.ID,
		Name:                  "cloned-pg-ws",
		BranchName:            "feat/cloned-pg",
		Status:                "running",
		HarnessType:           "t3_code",
		CredentialMountPolicy: "per_member_volume",
		DirectLoginAllowed:    true,
		CPUMillicores:         2000,
		MemoryMB:              2048,
		IdleTimeoutMinutes:    30,
	})
	if err != nil || clonedWS.BlueprintID != bpUpdated.ID || clonedWS.ClonedFromSnapshotID != snap.ID {
		t.Fatalf("CreatePersonalWorkspace(blueprint+snapshot) = %+v, err = %v", clonedWS, err)
	}

	ideSess, err := repo.CreateWorkspaceIDESession(ctx, store.CreateWorkspaceIDESessionParams{
		TeamID:      team.ID,
		WorkspaceID: clonedWS.ID,
		MemberID:    team.CurrentMemberID,
		ClientKind:  "vscode",
		TokenHash:   "sha256-test-hash",
		ExpiresAt:   time.Now().UTC().Add(2 * time.Hour),
	})
	if err != nil || ideSess.RevokedAt != nil {
		t.Fatalf("CreateWorkspaceIDESession() = %+v, err = %v", ideSess, err)
	}
	ideRevoked, err := repo.RevokeWorkspaceIDESession(ctx, team.ID, clonedWS.ID, ideSess.ID)
	if err != nil || ideRevoked.RevokedAt == nil {
		t.Fatalf("RevokeWorkspaceIDESession() = %+v, err = %v", ideRevoked, err)
	}
	ideList, err := repo.ListWorkspaceIDESessions(ctx, team.ID, clonedWS.ID)
	if err != nil || len(ideList) != 1 || ideList[0].RevokedAt == nil {
		t.Fatalf("ListWorkspaceIDESessions() = %+v, err = %v", ideList, err)
	}

	if err := repo.DeleteWorkspaceBlueprint(ctx, team.ID, bpUpdated.ID); err != nil {
		t.Fatalf("DeleteWorkspaceBlueprint() error = %v", err)
	}

	// Slice 7 PG roundtrips: encrypted_ci_webhook_secret, mobile/desktop preview_artifacts, ListQAPreviewCandidates, and bug_reports.
	updatedRepo, err := repo.SetGitRepositoryCIWebhookSecret(ctx, team.ID, repoRec.ID, "v1:sealed-ci-secret")
	if err != nil || updatedRepo.EncryptedCIWebhookSecret != "v1:sealed-ci-secret" {
		t.Fatalf("SetGitRepositoryCIWebhookSecret() = %+v, err = %v", updatedRepo, err)
	}
	byIDRepo, err := repo.GetGitRepositoryByID(ctx, repoRec.ID)
	if err != nil || byIDRepo.EncryptedCIWebhookSecret != "v1:sealed-ci-secret" {
		t.Fatalf("GetGitRepositoryByID() = %+v, err = %v", byIDRepo, err)
	}

	qaTopic, err := repo.CreateArenaTopic(ctx, store.CreateArenaTopicParams{
		TeamID:            team.ID,
		RepoID:            repoRec.ID,
		Title:             "Slice 7 Mobile & Desktop PG Topic",
		BaseBranch:        "main",
		CreatedByMemberID: team.CurrentMemberID,
	})
	if err != nil {
		t.Fatalf("CreateArenaTopic(slice7) error = %v", err)
	}
	mobCand, err := repo.CreateArenaCandidate(ctx, store.CreateArenaCandidateParams{
		TeamID:           team.ID,
		TopicID:          qaTopic.ID,
		MemberID:         team.CurrentMemberID,
		BranchName:       "arena/pg-ios",
		Label:            "PG iOS",
		PreviewRouteSlug: "pg-ios-01",
		Status:           "exploring",
	})
	if err != nil {
		t.Fatalf("CreateArenaCandidate(mob) error = %v", err)
	}
	deskCand, err := repo.CreateArenaCandidate(ctx, store.CreateArenaCandidateParams{
		TeamID:           team.ID,
		TopicID:          qaTopic.ID,
		MemberID:         memberRec.ID,
		BranchName:       "arena/pg-macos",
		Label:            "PG macOS",
		PreviewRouteSlug: "pg-mac-01",
		Status:           "exploring",
	})
	if err != nil {
		t.Fatalf("CreateArenaCandidate(desk) error = %v", err)
	}

	if _, err := repo.CreatePreviewArtifact(ctx, store.CreatePreviewArtifactParams{
		TeamID:              team.ID,
		CandidateID:         mobCand.ID,
		ArtifactType:        "mobile",
		Status:              "ready",
		CommitSHA:           "abcd1234",
		Platform:            "ios",
		ScreenshotsJSON:     `["https://cdn.example.com/ios.png"]`,
		PixelDiffHeatmapURL: "https://cdn.example.com/ios-diff.png",
		InstallBinaryURL:    "https://cdn.example.com/app.ipa",
		CreatedByMemberID:   team.CurrentMemberID,
	}); err != nil {
		t.Fatalf("CreatePreviewArtifact(mobile) error = %v", err)
	}
	if _, err := repo.CreatePreviewArtifact(ctx, store.CreatePreviewArtifactParams{
		TeamID:            team.ID,
		CandidateID:       deskCand.ID,
		ArtifactType:      "desktop",
		Status:            "ready",
		CommitSHA:         "efgh5678",
		Platform:          "macos",
		ScreenshotsJSON:   `["https://cdn.example.com/mac-1.png","https://cdn.example.com/mac-2.png"]`,
		RecordingURL:      "https://cdn.example.com/mac.mp4",
		InstallBinaryURL:  "https://cdn.example.com/app.dmg",
		CreatedByMemberID: memberRec.ID,
	}); err != nil {
		t.Fatalf("CreatePreviewArtifact(desktop) error = %v", err)
	}

	branchMatches, err := repo.FindOpenArenaCandidatesByBranch(ctx, team.ID, "arena/pg-ios")
	if err != nil || len(branchMatches) != 1 || branchMatches[0].Candidate.ID != mobCand.ID {
		t.Fatalf("FindOpenArenaCandidatesByBranch() = %+v, err = %v", branchMatches, err)
	}
	byTopicBranch, err := repo.GetArenaCandidateByTopicAndBranch(ctx, team.ID, qaTopic.ID, "arena/pg-macos")
	if err != nil || byTopicBranch.ID != deskCand.ID {
		t.Fatalf("GetArenaCandidateByTopicAndBranch() = %+v, err = %v", byTopicBranch, err)
	}

	bugRec, err := repo.CreateBugReportWithTask(ctx, store.CreateBugReportParams{
		TeamID:            team.ID,
		ReporterMemberID:  team.CurrentMemberID,
		RepoID:            repoRec.ID,
		CandidateID:       mobCand.ID,
		Title:             "PG iOS checkout layout clip",
		Description:       "Clips at 390px",
		Priority:          "high",
		PreviewURL:        "https://pg-ios-01.preview.localhost",
		CommitSHA:         "abcd1234",
		Viewport:          "390x844",
		UserAgent:         "HymnPG/1.0",
		ReproSteps:        "Open checkout",
		ScreenshotDataURL: "data:image/png;base64,iVBORw0KGgo=",
		AnnotationsJSON:   `[{"type":"rect","x":5,"y":5,"w":20,"h":20}]`,
		ConsoleErrorsJSON: `[{"message":"err"}]`,
		NetworkErrorsJSON: `[{"url":"/api/pay","status":500}]`,
	})
	if err != nil || bugRec.TaskSeqNumber == 0 || bugRec.BranchName != "arena/pg-ios" {
		t.Fatalf("CreateBugReportWithTask() = %+v, err = %v", bugRec, err)
	}

	bugsList, err := repo.ListBugReports(ctx, team.ID)
	if err != nil || len(bugsList) != 1 || bugsList[0].ID != bugRec.ID {
		t.Fatalf("ListBugReports() = %+v, err = %v", bugsList, err)
	}
	gotBug, err := repo.GetBugReport(ctx, team.ID, bugRec.ID)
	if err != nil || gotBug.TaskID != bugRec.TaskID {
		t.Fatalf("GetBugReport() = %+v, err = %v", gotBug, err)
	}

	qaPreviews, err := repo.ListQAPreviewCandidates(ctx, team.ID)
	if err != nil || len(qaPreviews) < 2 {
		t.Fatalf("ListQAPreviewCandidates() = %+v, err = %v", qaPreviews, err)
	}
	var foundMobPreview bool
	for _, qp := range qaPreviews {
		if qp.CandidateID == mobCand.ID && qp.OpenBugCount == 1 && len(qp.Artifacts) == 1 && qp.Artifacts[0].ArtifactType == "mobile" {
			foundMobPreview = true
		}
	}
	if !foundMobPreview {
		t.Fatalf("ListQAPreviewCandidates() missing mobile candidate with openBugCount=1: %+v", qaPreviews)
	}

	// Slice 8 PG roundtrips: pipeline_runs, pipeline_stages, stage updates & rollup, dco_check_results.
	runRec, err := repo.CreatePipelineRun(ctx, store.CreatePipelineRunParams{
		TeamID:              team.ID,
		RepoID:              repoRec.ID,
		BranchName:          "feat/pg-pipeline",
		BaseBranch:          "main",
		CommitSHA:           "pgcommit111",
		TriggerSource:       "manual",
		RawConfigYAML:       "steps:\n  - checkout\n  - dco_check\n",
		TriggeredByMemberID: team.CurrentMemberID,
		Stages: []store.CreatePipelineStageParams{
			{StageKey: "checkout", Label: "Checkout", Position: 0, Status: "passed", Summary: "Checked out"},
			{StageKey: "dco_check", Label: "DCO Check", Position: 1, Status: "pending"},
		},
	})
	if err != nil || len(runRec.Stages) != 2 || runRec.Status != "pending" {
		t.Fatalf("CreatePipelineRun() = %+v, err = %v", runRec, err)
	}

	updatedByKey, err := repo.UpdatePipelineStageByKey(ctx, store.UpdatePipelineStageByKeyParams{
		TeamID:       team.ID,
		RunID:        runRec.ID,
		StageKey:     "dco_check",
		Status:       "failed",
		Summary:      "1 commit unsigned",
		RawLog:       "Missing Signed-off-by",
		MetadataJSON: `{"unsignedCommits":[{"sha":"pgcommit111"}]}`,
	})
	if err != nil || updatedByKey.Status != "failed" || updatedByKey.Stages[1].Status != "failed" {
		t.Fatalf("UpdatePipelineStageByKey() = %+v, err = %v", updatedByKey, err)
	}

	dcoRec, err := repo.CreateDCOCheckResult(ctx, store.CreateDCOCheckResultParams{
		TeamID:              team.ID,
		RepoID:              repoRec.ID,
		RunID:               runRec.ID,
		BranchName:          "feat/pg-pipeline",
		BaseBranch:          "main",
		Passed:              false,
		TotalCommits:        1,
		UnsignedCommitsJSON: `[{"sha":"pgcommit111","authorName":"Owner","authorEmail":"owner@hymn.dev","subject":"feat: pg"}]`,
	})
	if err != nil || dcoRec.Passed || dcoRec.TotalCommits != 1 {
		t.Fatalf("CreateDCOCheckResult() = %+v, err = %v", dcoRec, err)
	}

	dcoList, err := repo.ListDCOCheckResults(ctx, team.ID)
	if err != nil || len(dcoList) != 1 || dcoList[0].ID != dcoRec.ID {
		t.Fatalf("ListDCOCheckResults() = %+v, err = %v", dcoList, err)
	}

	// Cross-team isolation: otherTeam cannot read or mutate team's pipeline run.
	if _, err := repo.GetPipelineRun(ctx, otherTeam.ID, runRec.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-team GetPipelineRun() err = %v, want ErrNotFound", err)
	}
	if _, err := repo.UpdatePipelineStage(ctx, store.UpdatePipelineStageParams{
		TeamID:    otherTeam.ID,
		RunID:     runRec.ID,
		StageID:   runRec.Stages[0].ID,
		Status:    "failed",
		HasStatus: true,
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-team UpdatePipelineStage() err = %v, want ErrNotFound", err)
	}

	passedRun, err := repo.UpdatePipelineStage(ctx, store.UpdatePipelineStageParams{
		TeamID:     team.ID,
		RunID:      runRec.ID,
		StageID:    runRec.Stages[1].ID,
		Status:     "passed",
		HasStatus:  true,
		Summary:    "All commits signed",
		HasSummary: true,
	})
	if err != nil || passedRun.Status != "passed" {
		t.Fatalf("UpdatePipelineStage(passed) = %+v, err = %v", passedRun, err)
	}
	listedRuns, err := repo.ListPipelineRuns(ctx, team.ID)
	if err != nil || len(listedRuns) != 1 || listedRuns[0].ID != runRec.ID {
		t.Fatalf("ListPipelineRuns() = %+v, err = %v", listedRuns, err)
	}

	// v0.2 Review Hardening: DeletePermissionNode returns ErrNodeInUse while subtree binds a resource,
	// atomic budget enforcement never exceeds monthlyBudgetCents under concurrency, and concurrent pipeline
	// stage updates serialize cleanly under GetPipelineRunForUpdate.
	guardNode, err := repo.CreatePermissionNode(ctx, store.CreatePermissionNodeParams{
		TeamID:   team.ID,
		Path:     "/team/resources/restrict-guard",
		Name:     "Restrict Guard",
		NodeKind: "folder",
	})
	if err != nil {
		t.Fatalf("CreatePermissionNode(guard) err = %v", err)
	}
	boundRes, err := repo.CreateManagedResource(ctx, store.CreateManagedResourceParams{
		TeamID:            team.ID,
		ParentNodePath:    guardNode.Path,
		Name:              "pg-restrict-db",
		Kind:              "sql",
		TargetHost:        "db.internal",
		TargetPort:        5432,
		TargetUser:        "app",
		TargetDatabase:    "app",
		PolicyJSON:        `{"readOnly":true}`,
		EncryptedSecret:   "sealed",
		CreatedByMemberID: team.CurrentMemberID,
	})
	if err != nil {
		t.Fatalf("CreateManagedResource() err = %v", err)
	}
	if err := repo.DeletePermissionNode(ctx, team.ID, guardNode.ID); !errors.Is(err, store.ErrNodeInUse) {
		t.Fatalf("DeletePermissionNode(in-use) err = %v, want ErrNodeInUse", err)
	}
	if err := repo.DeleteManagedResource(ctx, team.ID, boundRes.ID); err != nil {
		t.Fatalf("DeleteManagedResource() err = %v", err)
	}

	// Concurrent RecordTeamModelUsageAtomic respects monthly budget cap on hymn.team_model_configs.
	if _, err := pool.Exec(ctx, `DELETE FROM hymn.model_usage_ledger WHERE team_id = $1`, team.ID); err != nil {
		t.Fatalf("clear usage ledger: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO hymn.team_model_configs (team_id, monthly_budget_cents, rpm_limit)
		VALUES ($1, 500, 100)
		ON CONFLICT (team_id) DO UPDATE
		SET monthly_budget_cents = EXCLUDED.monthly_budget_cents,
		    rpm_limit = EXCLUDED.rpm_limit
	`, team.ID); err != nil {
		t.Fatalf("update budget cap: %v", err)
	}
	var allowedBudgetCount int
	var exceededBudgetCount int
	var budgetMu sync.Mutex
	var budgetWG sync.WaitGroup
	for range 8 {
		budgetWG.Add(1)
		go func() {
			defer budgetWG.Done()
			res, recErr := repo.RecordTeamModelUsageAtomic(ctx, store.RecordModelUsageAtomicParams{
				TeamID:         team.ID,
				MemberID:       team.CurrentMemberID,
				ModelName:      "claude-sonnet-4",
				ProviderKind:   "litellm_gateway",
				InputTokens:    100,
				OutputTokens:   50,
				CostCents:      200,
				MonthStart:     time.Date(time.Now().UTC().Year(), time.Now().UTC().Month(), 1, 0, 0, 0, 0, time.UTC),
				RPMWindowStart: time.Now().UTC().Add(-1 * time.Minute),
			})
			if recErr != nil {
				t.Errorf("RecordTeamModelUsageAtomic() err = %v", recErr)
				return
			}
			budgetMu.Lock()
			if res.Exceeded {
				exceededBudgetCount++
			} else {
				allowedBudgetCount++
			}
			budgetMu.Unlock()
		}()
	}
	budgetWG.Wait()
	if allowedBudgetCount != 2 || exceededBudgetCount != 6 {
		t.Fatalf("concurrent atomic budget allowed=%d exceeded=%d, want 2/6 (cap=500, step=200)", allowedBudgetCount, exceededBudgetCount)
	}

	// Concurrent UpdatePipelineStage updates serialize cleanly under GetPipelineRunForUpdate (failed wins over passed).
	for round := range 5 {
		raceRun, createErr := repo.CreatePipelineRun(ctx, store.CreatePipelineRunParams{
			TeamID:              team.ID,
			RepoID:              repoRec.ID,
			BranchName:          fmt.Sprintf("feat/pg-race-%d", round),
			BaseBranch:          "main",
			CommitSHA:           fmt.Sprintf("race%04d", round),
			TriggeredByMemberID: team.CurrentMemberID,
			Stages: []store.CreatePipelineStageParams{
				{StageKey: "checkout", Label: "Checkout", Position: 0, Status: "passed"},
				{StageKey: "tests", Label: "Tests", Position: 1, Status: "running"},
				{StageKey: "dco_check", Label: "DCO Check", Position: 2, Status: "running"},
			},
		})
		if createErr != nil {
			t.Fatalf("CreatePipelineRun(race %d) err = %v", round, createErr)
		}
		startCh := make(chan struct{})
		var stageWG sync.WaitGroup
		stageWG.Add(2)
		go func() {
			defer stageWG.Done()
			<-startCh
			if _, upErr := repo.UpdatePipelineStage(ctx, store.UpdatePipelineStageParams{
				TeamID:    team.ID,
				RunID:     raceRun.ID,
				StageID:   raceRun.Stages[1].ID,
				Status:    "passed",
				HasStatus: true,
			}); upErr != nil {
				t.Errorf("concurrent UpdatePipelineStage(passed) err = %v", upErr)
			}
		}()
		go func() {
			defer stageWG.Done()
			<-startCh
			if _, upErr := repo.UpdatePipelineStage(ctx, store.UpdatePipelineStageParams{
				TeamID:    team.ID,
				RunID:     raceRun.ID,
				StageID:   raceRun.Stages[2].ID,
				Status:    "failed",
				HasStatus: true,
			}); upErr != nil {
				t.Errorf("concurrent UpdatePipelineStage(failed) err = %v", upErr)
			}
		}()
		close(startCh)
		stageWG.Wait()

		finalRun, getErr := repo.GetPipelineRun(ctx, team.ID, raceRun.ID)
		if getErr != nil {
			t.Fatalf("GetPipelineRun(race %d) err = %v", round, getErr)
		}
		if finalRun.Status != "failed" || finalRun.Stages[1].Status != "passed" || finalRun.Stages[2].Status != "failed" {
			t.Fatalf("race %d lost stage status rollup: run=%s stages=%+v", round, finalRun.Status, finalRun.Stages)
		}
	}

	// Real PostgreSQL 17 sqlproxy.PgxExecutor read-only transaction enforcement + provenance masking end-to-end.
	if _, err := pool.Exec(ctx, `
		DROP TABLE IF EXISTS public.hymn_sqlproxy_test_users;
		CREATE TABLE public.hymn_sqlproxy_test_users (
			id SERIAL PRIMARY KEY,
			email TEXT NOT NULL,
			password_hash TEXT NOT NULL,
			phone TEXT NOT NULL
		);
		INSERT INTO public.hymn_sqlproxy_test_users (email, password_hash, phone)
		VALUES ('alice@hymn.dev', 'super-secret-hash-1', '+1-555-0199');
	`); err != nil {
		t.Fatalf("create sqlproxy test table: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS public.hymn_sqlproxy_test_users`)
	}()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	sealedDSN, err := sealer.Seal(dbURL)
	if err != nil {
		t.Fatalf("Seal(dbURL) err = %v", err)
	}
	sqlExec := sqlproxy.NewPgxExecutor(sealer)

	for _, writeSQL := range []string{
		`CREATE TABLE public.hymn_should_fail_ro (id INT)`,
		`INSERT INTO public.hymn_sqlproxy_test_users (email, password_hash, phone) VALUES ('evil@hymn.dev', 'x', 'y')`,
		`SELECT setval(pg_get_serial_sequence('public.hymn_sqlproxy_test_users', 'id'), 99)`,
	} {
		if _, roErr := sqlExec.Query(ctx, sqlproxy.QueryRequest{
			EncryptedSecret: sealedDSN,
			SQL:             writeSQL,
			MaxRows:         10,
			ReadOnly:        true,
		}); roErr == nil {
			t.Fatalf("expected ReadOnly PgxExecutor to block %q, got nil error", writeSQL)
		}
	}

	for _, tc := range []struct {
		name           string
		sql            string
		wantMaskedCols []int
		wantPlainCols  map[int]any
	}{
		{
			name:           "renamed column via pg_attribute provenance",
			sql:            `SELECT id, password_hash AS safe_x FROM public.hymn_sqlproxy_test_users`,
			wantMaskedCols: []int{1},
		},
		{
			name:           "CTE positional column alias with computed sensitive expr",
			sql:            `WITH c(a, b) AS (SELECT id, lower(password_hash) FROM public.hymn_sqlproxy_test_users) SELECT a, b FROM c`,
			wantMaskedCols: []int{1},
		},
		{
			name:           "wildcard plus trailing unnamed computed sensitive expr",
			sql:            `SELECT *, lower(password_hash) FROM public.hymn_sqlproxy_test_users`,
			wantMaskedCols: []int{2, 3, 4},
			wantPlainCols:  map[int]any{1: "alice@hymn.dev"},
		},
		{
			name:           "whole-row cast to text",
			sql:            `SELECT u::text AS row_dump FROM public.hymn_sqlproxy_test_users u`,
			wantMaskedCols: []int{0},
		},
		{
			name:           "whole-row json_agg",
			sql:            `SELECT json_agg(u) AS agg FROM public.hymn_sqlproxy_test_users u`,
			wantMaskedCols: []int{0},
		},
	} {
		qr, qErr := sqlExec.Query(ctx, sqlproxy.QueryRequest{
			EncryptedSecret: sealedDSN,
			SQL:             tc.sql,
			MaxRows:         10,
			ReadOnly:        true,
		})
		if qErr != nil {
			t.Fatalf("PgxExecutor.Query(%s) err = %v", tc.name, qErr)
		}
		_, maskedRows, _ := sqlast.MaskRowsWithProvenance(qr.Columns, qr.SourceColumns, qr.Rows, nil, tc.sql)
		if len(maskedRows) != 1 {
			t.Fatalf("%s returned %d rows, want 1", tc.name, len(maskedRows))
		}
		for _, idx := range tc.wantMaskedCols {
			if maskedRows[0][idx] != "***" {
				t.Fatalf("%s col %d = %v, want *** (cols=%v src=%v)", tc.name, idx, maskedRows[0][idx], qr.Columns, qr.SourceColumns)
			}
		}
		for idx, wantVal := range tc.wantPlainCols {
			if maskedRows[0][idx] != wantVal {
				t.Fatalf("%s col %d = %v, want %v", tc.name, idx, maskedRows[0][idx], wantVal)
			}
		}
	}

	// Slice 9 PG roundtrips: approval_requests create, decide, concurrent single-use claim, complete execution, and expiry fail-closed.
	sealedApproval, err := sealer.Seal(`{"command":"test"}`)
	if err != nil {
		t.Fatal(err)
	}
	arNow := time.Now().UTC()
	ar1, err := repo.CreateApprovalRequest(ctx, store.CreateApprovalRequestParams{
		TeamID:             team.ID,
		ResourceName:       "Prod Orders DB",
		PermissionNodePath: "/team/resources/prod/orders-pg",
		Kind:               "sql",
		RequesterMemberID:  memberRec.ID,
		RequesterHarness:   "claude_code",
		ActionSummary:      "UPDATE orders SET status = ? WHERE id = ?",
		RequestPayloadJSON: sealedApproval,
		TimeoutSeconds:     300,
		ExpiresAt:          arNow.Add(5 * time.Minute),
	})
	if err != nil || ar1.Status != "pending" {
		t.Fatalf("CreateApprovalRequest() = %+v, err = %v", ar1, err)
	}
	listedARs, err := repo.ListApprovalRequests(ctx, store.ListApprovalRequestsParams{TeamID: team.ID, Status: "pending"})
	if err != nil || len(listedARs) != 1 || listedARs[0].ID != ar1.ID {
		t.Fatalf("ListApprovalRequests(pending) = %+v, err = %v", listedARs, err)
	}

	decidedAR, err := repo.DecideApprovalRequest(ctx, store.DecideApprovalRequestParams{
		TeamID:            team.ID,
		ApprovalID:        ar1.ID,
		DecidedByMemberID: team.CurrentMemberID,
		Decision:          "approved",
		DecisionNote:      "approved for pg test",
		Now:               arNow,
	})
	if err != nil || decidedAR.Status != "approved" || decidedAR.DecidedByMemberID != team.CurrentMemberID {
		t.Fatalf("DecideApprovalRequest(approved) = %+v, err = %v", decidedAR, err)
	}

	// Concurrent single-use claim: 4 goroutines try to claim ar1 -> exactly 1 succeeds, 3 get ErrConflict.
	claimStart := make(chan struct{})
	var claimWG sync.WaitGroup
	claimErrs := make(chan error, 4)
	for range 4 {
		claimWG.Add(1)
		go func() {
			defer claimWG.Done()
			<-claimStart
			_, cErr := repo.ClaimApprovalRequestForExecution(ctx, store.ClaimApprovalRequestParams{
				TeamID:     team.ID,
				ApprovalID: ar1.ID,
				Now:        arNow.Add(10 * time.Second),
			})
			claimErrs <- cErr
		}()
	}
	close(claimStart)
	claimWG.Wait()
	close(claimErrs)
	claimOK, claimConflict := 0, 0
	for cErr := range claimErrs {
		switch {
		case cErr == nil:
			claimOK++
		case errors.Is(cErr, store.ErrConflict):
			claimConflict++
		default:
			t.Fatalf("unexpected concurrent claim error: %v", cErr)
		}
	}
	if claimOK != 1 || claimConflict != 3 {
		t.Fatalf("concurrent ClaimApprovalRequestForExecution ok=%d conflict=%d, want 1 and 3", claimOK, claimConflict)
	}

	completedAR, err := repo.CompleteApprovalRequestExecution(ctx, store.CompleteApprovalRequestExecutionParams{
		TeamID:              team.ID,
		ApprovalID:          ar1.ID,
		ExecutionStatus:     "succeeded",
		ExecutionResultJSON: `{"rowCount":1}`,
	})
	if err != nil || completedAR.ExecutionStatus != "succeeded" || completedAR.RequestPayloadJSON != "{}" {
		t.Fatalf("CompleteApprovalRequestExecution() = %+v, err = %v", completedAR, err)
	}

	// Expiry fail-closed on pending request in PG.
	arExpired, err := repo.CreateApprovalRequest(ctx, store.CreateApprovalRequestParams{
		TeamID:             team.ID,
		ResourceName:       "Staging SSH",
		PermissionNodePath: "/team/resources/staging/ssh",
		Kind:               "ssh",
		RequesterMemberID:  memberRec.ID,
		ActionSummary:      "systemctl restart nginx",
		RequestPayloadJSON: sealedApproval,
		TimeoutSeconds:     60,
		ExpiresAt:          arNow.Add(1 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateApprovalRequest(expired) err = %v", err)
	}
	if _, err := repo.DecideApprovalRequest(ctx, store.DecideApprovalRequestParams{
		TeamID:            team.ID,
		ApprovalID:        arExpired.ID,
		DecidedByMemberID: team.CurrentMemberID,
		Decision:          "approved",
		Now:               arNow.Add(2 * time.Minute),
	}); !errors.Is(err, store.ErrApprovalExpired) {
		t.Fatalf("DecideApprovalRequest(expired) err = %v, want ErrApprovalExpired", err)
	}
	loadedExp, err := repo.GetApprovalRequest(ctx, team.ID, arExpired.ID)
	if err != nil || loadedExp.Status != "expired" || loadedExp.RequestPayloadJSON != "{}" {
		t.Fatalf("GetApprovalRequest(expired) = %+v, err = %v", loadedExp, err)
	}

	t.Run("expiry sweep clears pending and approved approval payloads once", func(t *testing.T) {
		for _, status := range []string{"pending", "approved"} {
			record, err := repo.CreateApprovalRequest(ctx, store.CreateApprovalRequestParams{
				TeamID: team.ID, ResourceName: "test", PermissionNodePath: "/team/resources",
				Kind: "http", RequesterMemberID: memberRec.ID, ActionSummary: "test request",
				RequestPayloadJSON: sealedApproval, ExpiresAt: arNow.Add(time.Minute),
			})
			if err != nil {
				t.Fatal(err)
			}
			if status == "approved" {
				_, err = repo.DecideApprovalRequest(ctx, store.DecideApprovalRequestParams{
					TeamID: team.ID, ApprovalID: record.ID, DecidedByMemberID: team.CurrentMemberID,
					Decision: "approved", Now: arNow,
				})
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, want := range []int{2, 0} {
			rows, err := repo.ExpireStaleApprovalRequests(ctx, team.ID, arNow.Add(2*time.Minute))
			if err != nil || len(rows) != want {
				t.Fatalf("expiry sweep rows=%d want=%d err=%v", len(rows), want, err)
			}
			for _, row := range rows {
				loaded, err := repo.GetApprovalRequest(ctx, team.ID, row.ID)
				if err != nil || loaded.Status != "expired" || loaded.RequestPayloadJSON != "{}" {
					t.Fatalf("expiry sweep failed to clear terminal payload for %s: %v", row.ID, err)
				}
			}
		}
	})

	// Slice 10 PG roundtrips: skillshare_configs, skillshare_audit_runs, context_freshness_docs, rule_lint_distillations.
	ssCfg, err := repo.UpsertSkillshareConfig(ctx, store.UpsertSkillshareConfigParams{
		TeamID:                team.ID,
		SourceDir:             ".skillshare",
		Targets:               []string{"claude_code", "codex"},
		RulesReadonlyLocked:   true,
		ManifestJSON:          []byte(`{"skills":[{"name":"go-review","path":".skillshare/go-review/SKILL.md","content":"run tests"}]}`),
		LastAuditStatus:       "passed",
		LastAuditFindingsJSON: `[]`,
		UpdatedByMemberID:     team.CurrentMemberID,
	})
	if err != nil || ssCfg.SourceDir != ".skillshare" || len(ssCfg.Targets) != 2 {
		t.Fatalf("UpsertSkillshareConfig() = %+v, err = %v", ssCfg, err)
	}
	ssAudit, err := repo.CreateSkillshareAuditRun(ctx, store.CreateSkillshareAuditRunParams{
		TeamID:            team.ID,
		SourceLabel:       "team_config",
		Status:            "passed",
		FindingsJSON:      `[]`,
		BlockedCount:      0,
		WarningCount:      0,
		ScannedByMemberID: team.CurrentMemberID,
	})
	if err != nil || ssAudit.Status != "passed" {
		t.Fatalf("CreateSkillshareAuditRun() = %+v, err = %v", ssAudit, err)
	}
	ssSynced, err := repo.UpdateSkillshareSyncState(ctx, store.UpdateSkillshareSyncStateParams{
		TeamID:                team.ID,
		LastAuditStatus:       "passed",
		LastAuditFindingsJSON: `[]`,
		LastSyncedCommitSHA:   "deadbeef1234",
		LastSyncedAt:          arNow,
		UpdatedByMemberID:     team.CurrentMemberID,
	})
	if err != nil || ssSynced.LastSyncedCommitSHA != "deadbeef1234" {
		t.Fatalf("UpdateSkillshareSyncState() = %+v, err = %v", ssSynced, err)
	}
	audits, err := repo.ListSkillshareAuditRuns(ctx, team.ID, 10)
	if err != nil || len(audits) != 1 {
		t.Fatalf("ListSkillshareAuditRuns() = %+v, err = %v", audits, err)
	}

	docRec, err := repo.UpsertContextFreshnessDoc(ctx, store.UpsertContextFreshnessDocParams{
		TeamID:              team.ID,
		DocPath:             "CLAUDE.md",
		DocKind:             "rules",
		VerifiedAtCommitSHA: "1111111",
		LatestCommitSHA:     "2222222",
		Status:              "stale",
		LineCount:           82,
		LineBudget:          100,
		WatchedSymbolsJSON:  `[{"kind":"file","ref":"apps/server/internal/api/server.go"}]`,
		DriftReasonsJSON:    `["referenced file changed"]`,
	})
	if err != nil || docRec.Status != "stale" {
		t.Fatalf("UpsertContextFreshnessDoc() = %+v, err = %v", docRec, err)
	}
	syncedDoc, err := repo.UpdateContextFreshnessDocSync(ctx, store.UpdateContextFreshnessDocSyncParams{
		TeamID:              team.ID,
		DocID:               docRec.ID,
		VerifiedAtCommitSHA: "2222222",
		Status:              "fresh",
		DriftReasonsJSON:    `[]`,
		SyncBranchName:      "docs/freshness-0001-claude-md",
	})
	if err != nil || syncedDoc.Status != "fresh" || syncedDoc.VerifiedAtCommitSHA != "2222222" {
		t.Fatalf("UpdateContextFreshnessDocSync() = %+v, err = %v", syncedDoc, err)
	}

	distillRec, err := repo.CreateRuleLintDistillation(ctx, store.CreateRuleLintDistillationParams{
		TeamID:               team.ID,
		DocID:                docRec.ID,
		RuleText:             "Never import net/http in domain packages",
		ViolationCount:       3,
		TargetLinter:         "golangci_lint",
		GeneratedLintSnippet: "linters:\n  enable:\n    - depguard",
		PromptLinesSaved:     2,
		CreatedByMemberID:    team.CurrentMemberID,
	})
	if err != nil || distillRec.Status != "proposed" {
		t.Fatalf("CreateRuleLintDistillation() = %+v, err = %v", distillRec, err)
	}
	appliedDistill, err := repo.UpdateRuleLintDistillationStatus(ctx, team.ID, distillRec.ID, "applied")
	if err != nil || appliedDistill.Status != "applied" {
		t.Fatalf("UpdateRuleLintDistillationStatus() = %+v, err = %v", appliedDistill, err)
	}

	// Slice 11 PG roundtrips: file_lane_claims, file_lane_collisions, arena_syntheses, arena_share_links, arena_guest_pins, arena_guest_votes.
	s11Now := time.Now().UTC()
	claimA, err := repo.UpsertFileLaneClaim(ctx, store.UpsertFileLaneClaimParams{
		TeamID:      team.ID,
		WorkspaceID: wsRec.ID,
		MemberID:    team.CurrentMemberID,
		TaskID:      taskRec.ID,
		BranchName:  "feat/pg-lane-a",
		LaneMode:    "soft",
		Paths:       []string{"src/pay/"},
		HarnessType: "claude_code",
		Now:         s11Now,
		ExpiresAt:   s11Now.Add(10 * time.Minute),
	})
	if err != nil || claimA.LaneMode != "soft" || len(claimA.Paths) != 1 {
		t.Fatalf("UpsertFileLaneClaim(A) = %+v, err = %v", claimA, err)
	}
	claimB, err := repo.AcquireHardFileLaneLock(ctx, store.AcquireHardFileLaneLockParams{
		TeamID:      team.ID,
		MemberID:    memberRec.ID,
		BranchName:  "feat/pg-lane-b",
		Paths:       []string{"src/pay/refund.ts"},
		HarnessType: "codex",
		Now:         s11Now,
		ExpiresAt:   s11Now.Add(30 * time.Minute),
	})
	if err != nil || claimB.LaneMode != "hard" {
		t.Fatalf("UpsertFileLaneClaim(B) = %+v, err = %v", claimB, err)
	}
	colRec, err := repo.UpsertFileLaneCollision(ctx, store.UpsertFileLaneCollisionParams{
		TeamID:            team.ID,
		Path:              "src/pay/refund.ts",
		ActiveClaimID:     claimA.ID,
		CollidingClaimID:  claimB.ID,
		ActiveMemberID:    team.CurrentMemberID,
		CollidingMemberID: memberRec.ID,
		Severity:          "hard_block",
		AvoidanceHint:     "Hard lane held by member",
		Now:               s11Now,
	})
	if err != nil || colRec.Status != "open" {
		t.Fatalf("UpsertFileLaneCollision() = %+v, err = %v", colRec, err)
	}
	resolvedCol, err := repo.ResolveFileLaneCollision(ctx, store.ResolveFileLaneCollisionParams{
		TeamID:             team.ID,
		CollisionID:        colRec.ID,
		Status:             "acknowledged",
		ResolvedByMemberID: team.CurrentMemberID,
		Now:                s11Now,
	})
	if err != nil || resolvedCol.Status != "acknowledged" {
		t.Fatalf("ResolveFileLaneCollision() = %+v, err = %v", resolvedCol, err)
	}
	repeated, err := repo.UpsertFileLaneCollision(ctx, store.UpsertFileLaneCollisionParams{
		TeamID: team.ID, Path: colRec.Path, ActiveClaimID: claimA.ID, CollidingClaimID: claimB.ID,
		ActiveMemberID: team.CurrentMemberID, CollidingMemberID: memberRec.ID, Severity: "hard_block", Now: s11Now,
	})
	if err != nil || repeated.ID != colRec.ID || repeated.Status != "acknowledged" {
		t.Fatalf("acknowledged collision on heartbeat = %+v, err = %v", repeated, err)
	}
	if err := repo.ResolveStaleOpenFileLaneCollisions(ctx, team.ID, claimA.ID, team.CurrentMemberID, nil, s11Now); err != nil {
		t.Fatal(err)
	}
	if resolved, err := repo.GetFileLaneCollision(ctx, team.ID, repeated.ID); err != nil || resolved.Status != "resolved" {
		t.Fatalf("collision after leaving path = %+v, err = %v", resolved, err)
	}
	if err := repo.DeleteFileLaneClaim(ctx, team.ID, claimB.ID, team.CurrentMemberID, s11Now); err != nil {
		t.Fatalf("DeleteFileLaneClaim() err = %v", err)
	}
	if err := repo.DeleteFileLaneClaim(ctx, team.ID, claimA.ID, team.CurrentMemberID, s11Now); err != nil {
		t.Fatalf("DeleteFileLaneClaim(A) err = %v", err)
	}

	candidateParams := store.CreateArenaCandidateParams{
		TeamID:           team.ID,
		TopicID:          qaTopic.ID,
		MemberID:         team.CurrentMemberID,
		BranchName:       "hybrid/pg-final",
		Label:            "PG Hybrid Final",
		PreviewRouteSlug: "pg-hyb-01",
		Status:           "synthesizing",
	}
	if _, _, err := repo.CreateSynthesisCandidate(ctx, candidateParams, store.CreateArenaSynthesisParams{SourcePinIDs: []string{"invalid"}}); err == nil {
		t.Fatal("expected invalid provenance to roll back candidate creation")
	}
	synCand, synRec, err := repo.CreateSynthesisCandidate(ctx, candidateParams, store.CreateArenaSynthesisParams{
		SourcePinIDs:       []string{pin.ID},
		SourceCandidateIDs: []string{mobCand.ID, deskCand.ID},
		SynthesisPrompt:    "Combine iOS & macOS highlights",
		HarnessType:        "claude_code",
		Status:             "synthesizing",
		CreatedByMemberID:  team.CurrentMemberID,
	})
	if err != nil || len(synRec.SourceCandidateIDs) != 2 {
		t.Fatalf("CreateArenaSynthesis() = %+v, err = %v", synRec, err)
	}
	if _, _, err := repo.BeginArenaAdoption(ctx, team.ID, qaTopic.ID, synCand.ID, time.Minute); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("adopting pending synthesis = %v", err)
	}
	for _, status := range []string{"failed", "ready"} {
		if _, err := repo.CreatePreviewArtifact(ctx, store.CreatePreviewArtifactParams{
			TeamID: team.ID, CandidateID: synCand.ID, ArtifactType: "web", Status: status, CreatedByMemberID: team.CurrentMemberID,
		}); err != nil {
			t.Fatal(err)
		}
		candidate, err := repo.GetArenaCandidate(ctx, team.ID, synCand.ID)
		if err != nil || candidate.Status != status {
			t.Fatalf("candidate status = %q, err = %v", candidate.Status, err)
		}
		syntheses, err := repo.ListArenaSynthesesByTopic(ctx, team.ID, qaTopic.ID)
		if err != nil || len(syntheses) != 1 || syntheses[0].Status != status {
			t.Fatalf("synthesis statuses = %+v, err = %v", syntheses, err)
		}
	}

	shareLink, err := repo.CreateArenaShareLink(ctx, store.CreateArenaShareLinkParams{
		TeamID:            team.ID,
		TopicID:           qaTopic.ID,
		TokenHash:         "sha256-pg-share-" + suffix,
		AccessCodeHash:    "pbkdf2_sha256$1000$AAAA$BBBB",
		Label:             "PG External Review",
		AllowPins:         true,
		AllowVotes:        true,
		ExpiresAt:         s11Now.Add(24 * time.Hour),
		CreatedByMemberID: team.CurrentMemberID,
	})
	if err != nil || !shareLink.AllowPins {
		t.Fatalf("CreateArenaShareLink() = %+v, err = %v", shareLink, err)
	}
	failedLink, err := repo.RecordArenaShareLinkFailedAttempt(ctx, shareLink.ID, s11Now, 5, s11Now.Add(15*time.Minute))
	if err != nil || failedLink.FailedAttempts != 1 {
		t.Fatalf("RecordArenaShareLinkFailedAttempt() = %+v, err = %v", failedLink, err)
	}
	resetLink, err := repo.ResetArenaShareLinkAccess(ctx, shareLink.ID, s11Now)
	if err != nil || resetLink.FailedAttempts != failedLink.FailedAttempts || resetLink.LastAccessedAt == nil {
		t.Fatalf("ResetArenaShareLinkAccess() = %+v, err = %v", resetLink, err)
	}
	t.Run("verify share link preserves cumulative budget across cooldown and success", func(t *testing.T) {
		now := s11Now
		params := store.VerifyArenaShareLinkAccessParams{TokenHash: shareLink.TokenHash,
			AccessCodeHash: shareLink.AccessCodeHash, LockThreshold: 5}
		for attempts := int32(2); attempts <= 15; attempts++ {
			params.Now, params.LockUntil, params.CodeMatched = now, now.Add(15*time.Minute), false
			row, matched, err := repo.VerifyArenaShareLinkAccess(ctx, params)
			if err != nil || matched || row.FailedAttempts != attempts {
				t.Fatalf("failure %d: count=%d matched=%t err=%v", attempts, row.FailedAttempts, matched, err)
			}
			if attempts%5 != 0 {
				continue
			}
			params.CodeMatched = true
			if _, _, err = repo.VerifyArenaShareLinkAccess(ctx, params); !errors.Is(err, store.ErrShareLinkLocked) {
				t.Fatalf("verification during lockout: %v", err)
			}
			now = now.Add(16 * time.Minute)
			params.Now = now
			row, matched, err = repo.VerifyArenaShareLinkAccess(ctx, params)
			if attempts == 15 {
				if !errors.Is(err, store.ErrShareLinkLocked) {
					t.Fatalf("lifetime budget expired after cooldown: %v", err)
				}
			} else if err != nil || !matched || row.FailedAttempts != attempts {
				t.Fatalf("verification after cooldown lost failures: %d, %v", row.FailedAttempts, err)
			}
		}
	})
	guestPin, err := repo.CreateArenaGuestPin(ctx, store.CreateArenaGuestPinParams{
		TeamID:      team.ID,
		TopicID:     qaTopic.ID,
		CandidateID: mobCand.ID,
		ShareLinkID: shareLink.ID,
		GuestName:   "PG Reviewer",
		GuestKey:    "pg-guest-1",
		XPct:        33.5,
		YPct:        66.5,
		Body:        "Looks clean on mobile",
	})
	if err != nil || guestPin.GuestName != "PG Reviewer" {
		t.Fatalf("CreateArenaGuestPin() = %+v, err = %v", guestPin, err)
	}
	guestVoteCount, err := repo.SetArenaGuestVote(ctx, store.SetArenaGuestVoteParams{
		TeamID:      team.ID,
		TopicID:     qaTopic.ID,
		CandidateID: mobCand.ID,
		ShareLinkID: shareLink.ID,
		GuestKey:    "pg-guest-1",
		GuestName:   "PG Reviewer",
		Voted:       true,
	})
	if err != nil || guestVoteCount != 1 {
		t.Fatalf("SetArenaGuestVote() = %d, err = %v", guestVoteCount, err)
	}
	if err := repo.RevokeArenaShareLink(ctx, team.ID, qaTopic.ID, shareLink.ID, s11Now); err != nil {
		t.Fatalf("RevokeArenaShareLink() err = %v", err)
	}

	// Slice 12 PG roundtrips: rrweb replay fields, lightweight list vs full get, GetBugReportByTask, UpdateBugReportAIFix FOR UPDATE lock, UpdateBugReportAIFixStatus.
	s12Bug, err := repo.CreateBugReportWithTask(ctx, store.CreateBugReportParams{
		TeamID:           team.ID,
		ReporterMemberID: team.CurrentMemberID,
		RepoID:           repoRec.ID,
		CandidateID:      mobCand.ID,
		Title:            "PG Slice 12 replay bug",
		Description:      "Replay test",
		Priority:         "high",
		PreviewURL:       "https://pg-ios-01.preview.localhost",
		ReplayEventsJSON: `[{"type":"snapshot","timestamp":1000,"url":"/checkout"},{"type":"click","timestamp":2500,"target":"#pay"}]`,
		ReplayDurationMs: 1500,
		ReplayEventCount: 2,
		ReplaySummary:    "[+0.0s] snapshot /checkout\n[+1.5s] click #pay",
	})
	if err != nil || s12Bug.ReplayEventCount != 2 || s12Bug.ReplayDurationMs != 1500 || s12Bug.AIFixStatus != "none" {
		t.Fatalf("CreateBugReportWithTask(s12) = %+v, err = %v", s12Bug, err)
	}
	s12List, err := repo.ListBugReports(ctx, team.ID)
	if err != nil {
		t.Fatalf("ListBugReports(s12) err = %v", err)
	}
	var foundS12List bool
	for _, b := range s12List {
		if b.ID == s12Bug.ID {
			foundS12List = true
			if b.ReplayEventsJSON != "[]" || b.ReplayEventCount != 2 || b.ReplaySummary == "" {
				t.Fatalf("ListBugReports(s12) should omit heavy replay JSON while keeping metadata: %+v", b)
			}
		}
	}
	if !foundS12List {
		t.Fatalf("s12 bug missing from ListBugReports")
	}
	s12ByTask, err := repo.GetBugReportByTask(ctx, team.ID, s12Bug.TaskID)
	if err != nil || s12ByTask.ID != s12Bug.ID || s12ByTask.ReplayEventsJSON == "[]" {
		t.Fatalf("GetBugReportByTask(s12) = %+v, err = %v", s12ByTask, err)
	}
	dispatchID, err := repo.ReserveBugAIFix(ctx, team.ID, s12Bug.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ReserveBugAIFix(ctx, team.ID, s12Bug.ID); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("second dispatch = %v", err)
	}
	if _, err := repo.UpdateBugReportAIFixStatus(ctx, store.UpdateBugReportAIFixStatusParams{TeamID: team.ID, BugID: s12Bug.ID, Status: "failed"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("status update during dispatch = %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE hymn.bug_reports SET ai_fix_dispatch_until=now() WHERE id=$1", s12Bug.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UpdateBugReportAIFix(ctx, store.UpdateBugReportAIFixParams{TeamID: team.ID, BugID: s12Bug.ID, DispatchID: dispatchID, Status: "running"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("expired dispatch committed, err = %v", err)
	}
	dispatchID, err = repo.ReserveBugAIFix(ctx, team.ID, s12Bug.ID)
	if err != nil {
		t.Fatal(err)
	}
	s12Fix, err := repo.UpdateBugReportAIFix(ctx, store.UpdateBugReportAIFixParams{
		DispatchID:          dispatchID,
		TeamID:              team.ID,
		BugID:               s12Bug.ID,
		Status:              "running",
		BranchName:          "fix/bug-pg-replay",
		WorkspaceID:         wsRec.ID,
		Harness:             "claude_code",
		PromptSummary:       "# Bug Fix Context\n[+1.5s] click #pay",
		TriggeredByMemberID: team.CurrentMemberID,
		TriggeredAt:         time.Now().UTC(),
	})
	if err != nil || s12Fix.AIFixStatus != "running" || s12Fix.AIFixWorkspaceID != wsRec.ID {
		t.Fatalf("UpdateBugReportAIFix(s12) = %+v, err = %v", s12Fix, err)
	}
	if _, err := repo.UpdateBugReportAIFix(ctx, store.UpdateBugReportAIFixParams{
		TeamID:              team.ID,
		BugID:               s12Bug.ID,
		Status:              "queued",
		BranchName:          "fix/bug-pg-dup",
		Harness:             "codex",
		PromptSummary:       "dup",
		TriggeredByMemberID: team.CurrentMemberID,
		TriggeredAt:         time.Now().UTC(),
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("UpdateBugReportAIFix while running err = %v, want ErrConflict", err)
	}
	s12Retest, err := repo.UpdateBugReportAIFixStatus(ctx, store.UpdateBugReportAIFixStatusParams{
		TeamID:        team.ID,
		BugID:         s12Bug.ID,
		Status:        "ready_for_retest",
		HasPreviewURL: true,
		PreviewURL:    "https://fix-bug-pg.preview.hymn.test",
	})
	if err != nil || s12Retest.AIFixStatus != "ready_for_retest" || s12Retest.AIFixPreviewURL != "https://fix-bug-pg.preview.hymn.test" {
		t.Fatalf("UpdateBugReportAIFixStatus(s12) = %+v, err = %v", s12Retest, err)
	}

	// Slice 13 PG roundtrips: team_bot_profiles, bot display names in ListTeamMembers/ListTeamTasks,
	// async_agent_jobs lifecycle (queued -> running -> pr_opened & conflict_handoff), and rule_proposals.
	s13Now := time.Now().UTC()
	monthStart = time.Date(s13Now.Year(), s13Now.Month(), 1, 0, 0, 0, 0, time.UTC)
	botProf, err := repo.CreateTeamBot(ctx, store.CreateTeamBotParams{
		TeamID:              team.ID,
		DisplayName:         "PG Maintainer Bot",
		Slug:                "pg-maintainer-bot-" + suffix[:8],
		HarnessType:         "claude_code",
		ModelID:             "claude-sonnet-4",
		MonthlyBudgetCents:  1000,
		EgressAllowlist:     []string{"hymn-control-plane", "proxy.golang.org"},
		RulesReadonlyLocked: true,
		MaxConcurrentJobs:   1,
		CreatedByMemberID:   team.CurrentMemberID,
	})
	if err != nil || botProf.DisplayName != "PG Maintainer Bot" || botProf.Status != "idle" {
		t.Fatalf("CreateTeamBot(s13) = %+v, err = %v", botProf, err)
	}
	if _, err := repo.UpdateTeamMemberOwner(ctx, team.ID, botProf.MemberID, true); !errors.Is(err, store.ErrBotOwnerForbidden) {
		t.Fatalf("UpdateTeamMemberOwner(bot, true) err = %v, want ErrBotOwnerForbidden", err)
	}
	pgMembers, err := repo.ListTeamMembers(ctx, team.ID)
	if err != nil {
		t.Fatalf("ListTeamMembers(s13) err = %v", err)
	}
	var sawBotMember bool
	for _, m := range pgMembers {
		if m.ID == botProf.MemberID && m.MemberType == "bot" && m.DisplayName == "PG Maintainer Bot" {
			sawBotMember = true
		}
	}
	if !sawBotMember {
		t.Fatalf("ListTeamMembers missing bot display name: %+v", pgMembers)
	}

	botTask, err := repo.CreateTaskCard(ctx, store.CreateTaskParams{
		TeamID:            team.ID,
		RepoID:            repoRec.ID,
		Title:             "PG Bot Task",
		Kind:              "task",
		Status:            "todo",
		Priority:          "high",
		CreatedByMemberID: team.CurrentMemberID,
	})
	if err != nil {
		t.Fatalf("CreateTaskCard(botTask) err = %v", err)
	}

	botJob, err := repo.CreateAsyncAgentJob(ctx, store.CreateAsyncAgentJobParams{
		TeamID:          team.ID,
		BotMemberID:     botProf.MemberID,
		SponsorMemberID: team.CurrentMemberID,
		TaskID:          botTask.ID,
		RepoID:          repoRec.ID,
		Title:           "PG Bot Job",
		Instructions:    "Fix issue safely",
		BaseBranch:      "main",
		WorkingBranch:   "bot/pg-job-1",
		Priority:        "urgent",
		QueuePosition:   1,
		TargetPaths:     []string{"apps/server/internal/api/"},
	})
	if err != nil || botJob.Status != "queued" || botJob.BotDisplayName != "PG Maintainer Bot" {
		t.Fatalf("CreateAsyncAgentJob(s13) = %+v, err = %v", botJob, err)
	}

	if _, err := repo.SetTeamCapability(ctx, team.ID, owner.ID, "file_lane_guard", true); err != nil {
		t.Fatal(err)
	}
	hardLock, err := repo.AcquireHardFileLaneLock(ctx, store.AcquireHardFileLaneLockParams{
		TeamID: team.ID, MemberID: memberRec.ID, BranchName: "review/guard", Paths: []string{"apps/server/internal/api/teams.go"}, Now: s13Now, ExpiresAt: s13Now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.StartAsyncAgentJob(ctx, store.StartAsyncAgentJobParams{
		TeamID: team.ID, JobID: botJob.ID, WorkingBranch: botJob.WorkingBranch, Now: s13Now,
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("start on existing hard lock = %v", err)
	}
	if err := repo.DeleteFileLaneClaim(ctx, team.ID, hardLock.ID, memberRec.ID, s13Now); err != nil {
		t.Fatal(err)
	}
	botClaim, err := repo.UpsertFileLaneClaim(ctx, store.UpsertFileLaneClaimParams{
		TeamID:      team.ID,
		MemberID:    botProf.MemberID,
		TaskID:      botTask.ID,
		BranchName:  botJob.WorkingBranch,
		LaneMode:    "soft",
		Paths:       botJob.TargetPaths,
		HarnessType: botProf.HarnessType,
		Now:         s13Now,
		ExpiresAt:   s13Now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("UpsertFileLaneClaim(bot) err = %v", err)
	}
	startedJob, err := repo.StartAsyncAgentJob(ctx, store.StartAsyncAgentJobParams{
		TeamID:          team.ID,
		JobID:           botJob.ID,
		WorkingBranch:   botJob.WorkingBranch,
		FileLaneClaimID: botClaim.ID,
		Now:             s13Now,
	})
	if err != nil || startedJob.Status != "running" {
		t.Fatalf("StartAsyncAgentJob(s13) = %+v, err = %v", startedJob, err)
	}
	if err := repo.DeleteTeamBot(ctx, team.ID, botProf.MemberID); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("DeleteTeamBot while running err = %v, want ErrConflict", err)
	}

	for _, assignee := range []string{memberRec.ID, botProf.MemberID} {
		_, err := pool.Exec(ctx, "UPDATE hymn.task_cards SET assignee_member_id=$3 WHERE team_id=$1 AND id=$2", team.ID, botTask.ID, assignee)
		if err != nil {
			t.Fatal(err)
		}
		if assignee == memberRec.ID {
			if _, err := repo.CompleteAsyncAgentJobPR(ctx, store.CompleteAsyncAgentJobPRParams{TeamID: team.ID, JobID: botJob.ID, PRNumber: 77, TouchedPaths: botJob.TargetPaths, Now: s13Now}); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("complete after reassignment = %v", err)
			}
		}
	}
	completedJob, err := repo.CompleteAsyncAgentJobPR(ctx, store.CompleteAsyncAgentJobPRParams{
		TeamID:       team.ID,
		JobID:        botJob.ID,
		PRNumber:     77,
		PRURL:        "https://github.com/acme/web/pull/77",
		PRCommitSHA:  "abc1234",
		TouchedPaths: []string{"apps/server/internal/api/teams.go"},
		Detail:       "Opened PR #77",
		Now:          s13Now,
	})
	if err != nil || completedJob.Status != "pr_opened" || completedJob.PRNumber != 77 || completedJob.FileLaneClaimID != "" {
		t.Fatalf("CompleteAsyncAgentJobPR(s13) = %+v, err = %v", completedJob, err)
	}
	loadedBotTask, err := repo.GetTaskCard(ctx, team.ID, botTask.ID)
	if err != nil || loadedBotTask.Status != "in_review" || loadedBotTask.AssigneeDisplayName != "PG Maintainer Bot" {
		t.Fatalf("GetTaskCard after bot PR = %+v, err = %v", loadedBotTask, err)
	}

	for _, outcome := range []string{"conflict_handoff", "failed"} {
		t.Run("bot terminal transaction "+outcome, func(t *testing.T) {
			job, err := repo.CreateAsyncAgentJob(ctx, store.CreateAsyncAgentJobParams{
				TeamID: team.ID, BotMemberID: botProf.MemberID, SponsorMemberID: team.CurrentMemberID,
				Title: "Terminal state " + outcome, BaseBranch: "main", WorkingBranch: "bot/" + outcome,
				Priority: "normal", TargetPaths: []string{"src/main.go"},
			})
			if err != nil {
				t.Fatal(err)
			}
			active, err := repo.StartAsyncAgentJob(ctx, store.StartAsyncAgentJobParams{
				TeamID: team.ID, JobID: job.ID, WorkingBranch: job.WorkingBranch, Now: s13Now,
			})
			if err != nil || active.FileLaneClaimID == "" {
				t.Fatalf("active job = %+v, err = %v", active, err)
			}
			finish := func() (store.AsyncAgentJobRecord, error) {
				if outcome == "failed" {
					return repo.MarkAsyncAgentJobRuleViolation(ctx, team.ID, job.ID, "protected rules changed", []string{"AGENTS.md"})
				}
				return repo.CompleteAsyncAgentJobConflict(ctx, store.CompleteAsyncAgentJobConflictParams{
					TeamID: team.ID, JobID: job.ID, SnapshotID: snap.ID, TouchedPaths: []string{"src/main.go"}, Detail: "overlapping changes", Now: s13Now,
				})
			}
			if _, err := finish(); err != nil {
				t.Fatal(err)
			}
			if _, err := finish(); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("repeated terminal transition = %v", err)
			}
			stored, err := repo.GetAsyncAgentJob(ctx, team.ID, job.ID)
			if err != nil || stored.Status != outcome || stored.FinishedAt == nil || stored.FileLaneClaimID != "" || len(stored.TouchedPaths) != 1 {
				t.Fatalf("persisted terminal job = %+v, err = %v", stored, err)
			}
			if outcome == "conflict_handoff" && (stored.SnapshotID != snap.ID || stored.RuleViolationBlocked || stored.TouchedPaths[0] != "src/main.go") {
				t.Fatalf("conflict handoff missing provenance: %+v", stored)
			}
			if outcome == "failed" && (!stored.RuleViolationBlocked || stored.SnapshotID != "" || stored.TouchedPaths[0] != "AGENTS.md") {
				t.Fatalf("rule violation missing evidence: %+v", stored)
			}
			if _, err := repo.GetFileLaneClaim(ctx, team.ID, active.FileLaneClaimID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("terminal job retains lane claim: %v", err)
			}
			profile, err := repo.GetTeamBotProfile(ctx, team.ID, botProf.MemberID, monthStart)
			if err != nil || profile.Status != "idle" || profile.RunningJobCount != 0 {
				t.Fatalf("bot profile = %+v, err = %v", profile, err)
			}
		})
	}

	propRec, err := repo.CreateRuleProposal(ctx, store.CreateRuleProposalParams{
		TeamID:      team.ID,
		BotMemberID: botProf.MemberID,
		JobID:       botJob.ID,
		TargetFile:  "CLAUDE.md",
		Summary:     "Document PG lock order",
		DiffSnippet: "+- Always lock team_spaces before async_agent_jobs",
		Rationale:   "Prevents deadlocks",
	})
	if err != nil || propRec.Status != "pending" {
		t.Fatalf("CreateRuleProposal(s13) = %+v, err = %v", propRec, err)
	}
	decidedProp, err := repo.DecideRuleProposal(ctx, store.DecideRuleProposalParams{
		TeamID:            team.ID,
		ProposalID:        propRec.ID,
		DecidedByMemberID: team.CurrentMemberID,
		Decision:          "accepted",
		DecisionNote:      "Approved",
		Now:               s13Now,
	})
	if err != nil || decidedProp.Status != "accepted" {
		t.Fatalf("DecideRuleProposal(s13) = %+v, err = %v", decidedProp, err)
	}
	if _, err := repo.GetTeamBotProfile(ctx, team.ID, botProf.MemberID, monthStart); err != nil {
		t.Fatalf("GetTeamBotProfile(s13) err = %v", err)
	}

	// Finding 4 & 5 PG regressions: CreateAsyncAgentJob on paused bot returns ErrConflict;
	// DeleteTeamBot with another bot's dependent job returns ErrConflict;
	// StartAsyncAgentJob after monthly budget exhaustion returns ErrBudgetExceeded.
	botProf2, err := repo.CreateTeamBot(ctx, store.CreateTeamBotParams{
		TeamID:              team.ID,
		DisplayName:         "PG Secondary Bot",
		Slug:                "pg-secondary-bot-" + suffix[:8],
		HarnessType:         "claude_code",
		ModelID:             "claude-sonnet-4",
		MonthlyBudgetCents:  50,
		EgressAllowlist:     []string{"hymn-control-plane"},
		RulesReadonlyLocked: true,
		MaxConcurrentJobs:   1,
		CreatedByMemberID:   team.CurrentMemberID,
	})
	if err != nil {
		t.Fatalf("CreateTeamBot(botProf2) err = %v", err)
	}
	idleJobA, err := repo.CreateAsyncAgentJob(ctx, store.CreateAsyncAgentJobParams{
		TeamID: team.ID, BotMemberID: botProf.MemberID, SponsorMemberID: team.CurrentMemberID,
		Title: "PG Idle Job A", BaseBranch: "main", WorkingBranch: "bot/pg-idle-a", Priority: "normal", QueuePosition: 1, Now: s13Now,
	})
	if err != nil {
		t.Fatalf("CreateAsyncAgentJob(idleJobA) err = %v", err)
	}
	depJobB, err := repo.CreateAsyncAgentJob(ctx, store.CreateAsyncAgentJobParams{
		TeamID: team.ID, BotMemberID: botProf2.MemberID, SponsorMemberID: team.CurrentMemberID,
		Title: "PG Dep Job B", BaseBranch: "main", WorkingBranch: "bot/pg-dep-b", Priority: "normal", QueuePosition: 2, DependsOnJobID: idleJobA.ID, Now: s13Now,
	})
	if err != nil {
		t.Fatalf("CreateAsyncAgentJob(depJobB) err = %v", err)
	}
	if err := repo.DeleteTeamBot(ctx, team.ID, botProf.MemberID); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("DeleteTeamBot with cross-bot dependent queued job err = %v, want ErrConflict", err)
	}
	if _, err := repo.StopAsyncAgentJob(ctx, store.StopAsyncAgentJobParams{TeamID: team.ID, JobID: depJobB.ID, Detail: "done", Now: s13Now}); err != nil {
		t.Fatalf("StopAsyncAgentJob(depJobB) err = %v", err)
	}
	queuedBudgetJob, err := repo.CreateAsyncAgentJob(ctx, store.CreateAsyncAgentJobParams{
		TeamID: team.ID, BotMemberID: botProf2.MemberID, SponsorMemberID: team.CurrentMemberID,
		Title: "PG Budget Job", BaseBranch: "main", WorkingBranch: "bot/pg-budget", Priority: "normal", QueuePosition: 1, Now: s13Now,
	})
	if err != nil {
		t.Fatalf("CreateAsyncAgentJob(queuedBudgetJob) err = %v", err)
	}
	if _, err := repo.InsertModelUsage(ctx, store.CreateModelUsageParams{
		TeamID: team.ID, MemberID: botProf2.MemberID, ModelName: "claude-sonnet-4", ProviderKind: "litellm_gateway", CostCents: 50,
	}); err != nil {
		t.Fatalf("InsertModelUsage(botProf2) err = %v", err)
	}
	if _, err := repo.StartAsyncAgentJob(ctx, store.StartAsyncAgentJobParams{
		TeamID: team.ID, JobID: queuedBudgetJob.ID, WorkingBranch: queuedBudgetJob.WorkingBranch, Now: s13Now,
	}); !errors.Is(err, store.ErrBudgetExceeded) {
		t.Fatalf("StartAsyncAgentJob over budget err = %v, want ErrBudgetExceeded", err)
	}
	if _, err := repo.UpdateTeamBot(ctx, store.UpdateTeamBotParams{
		TeamID: team.ID, BotMemberID: botProf2.MemberID, DisplayName: botProf2.DisplayName, HarnessType: botProf2.HarnessType,
		ModelID: botProf2.ModelID, Status: "paused", MonthlyBudgetCents: 500, EgressAllowlist: botProf2.EgressAllowlist,
		RulesReadonlyLocked: true, MaxConcurrentJobs: 1,
	}, monthStart); err != nil {
		t.Fatalf("UpdateTeamBot(paused) err = %v", err)
	}
	if _, err := repo.CreateAsyncAgentJob(ctx, store.CreateAsyncAgentJobParams{
		TeamID: team.ID, BotMemberID: botProf2.MemberID, SponsorMemberID: team.CurrentMemberID,
		Title: "Paused bot job", BaseBranch: "main", WorkingBranch: "bot/pg-paused", Priority: "normal", QueuePosition: 1, Now: s13Now,
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("CreateAsyncAgentJob on paused bot err = %v, want ErrConflict", err)
	}

	if err := repo.DeleteTeamBot(ctx, team.ID, botProf.MemberID); err != nil {
		t.Fatalf("DeleteTeamBot(idle, s13) err = %v", err)
	}

	// Slice 14 PG roundtrips: waiting_approval pipeline status, ReorderPipelineStages,
	// trust_proof_cards, doc_check_rules & doc_check_results, release_records create/decide/rollback.
	s14Now := time.Now().UTC()
	pRun, err := repo.CreatePipelineRun(ctx, store.CreatePipelineRunParams{
		TeamID:              team.ID,
		RepoID:              repoRec.ID,
		BranchName:          "feat/pg-s14",
		BaseBranch:          "main",
		CommitSHA:           "deadbeef1234",
		TriggerSource:       "manual",
		TriggeredByMemberID: team.CurrentMemberID,
		Stages: []store.CreatePipelineStageParams{
			{StageKey: "checkout", Label: "Checkout", Position: 0, Status: "passed"},
			{StageKey: "doc_check", Label: "Doc Check", Position: 1, Status: "passed"},
			{StageKey: "trust_proof", Label: "Trust Proof", Position: 2, Status: "passed"},
			{StageKey: "release_approval", Label: "Release Gate", Position: 3, Status: "pending"},
		},
	})
	if err != nil || len(pRun.Stages) != 4 {
		t.Fatalf("CreatePipelineRun(s14) = %+v, err = %v", pRun, err)
	}
	reorderedRun, err := repo.ReorderPipelineStages(ctx, store.ReorderPipelineStagesParams{
		TeamID: team.ID,
		RunID:  pRun.ID,
		StageIDs: []string{
			pRun.Stages[0].ID,
			pRun.Stages[2].ID,
			pRun.Stages[1].ID,
			pRun.Stages[3].ID,
		},
	})
	if err != nil || reorderedRun.Stages[1].StageKey != "trust_proof" || reorderedRun.Stages[2].StageKey != "doc_check" {
		t.Fatalf("ReorderPipelineStages(s14) = %+v, err = %v", reorderedRun, err)
	}

	docRule, err := repo.CreateDocCheckRule(ctx, store.CreateDocCheckRuleParams{
		TeamID:            team.ID,
		RepoID:            repoRec.ID,
		Name:              "PG API Sync",
		SourceGlob:        "apps/server/internal/api/**",
		RequiredDocGlobs:  []string{"contracts/openapi.yaml"},
		Enforcement:       "block",
		Enabled:           true,
		CreatedByMemberID: team.CurrentMemberID,
	})
	if err != nil || docRule.Enforcement != "block" {
		t.Fatalf("CreateDocCheckRule(s14) = %+v, err = %v", docRule, err)
	}
	docRes, err := repo.CreateDocCheckResult(ctx, store.CreateDocCheckResultParams{
		TeamID:            team.ID,
		RepoID:            repoRec.ID,
		RunID:             pRun.ID,
		BranchName:        "feat/pg-s14",
		CommitSHA:         "deadbeef1234",
		Enforcement:       "block",
		Status:            "passed",
		FreshnessStatus:   "fresh",
		Summary:           "Doc Check passed",
		CheckedByMemberID: team.CurrentMemberID,
	})
	if err != nil || docRes.Status != "passed" {
		t.Fatalf("CreateDocCheckResult(s14) = %+v, err = %v", docRes, err)
	}

	proofCard, err := repo.CreateTrustProofCard(ctx, store.CreateTrustProofCardParams{
		TeamID:                    team.ID,
		RepoID:                    repoRec.ID,
		PipelineRunID:             pRun.ID,
		BranchName:                "feat/pg-s14",
		BaseBranch:                "main",
		CommitSHA:                 "deadbeef1234",
		BuilderEngine:             "claude_code",
		VerifierEngine:            "codex",
		HeterogeneousVerified:     true,
		VerifierReadonly:          true,
		VerifierEgressAllowlisted: true,
		OverallStatus:             "verified",
		AcceptanceCriteriaJSON:    `[{"name":"Tests","status":"passed","detail":"ok"}]`,
		GeneratedByMemberID:       team.CurrentMemberID,
	})
	if err != nil || !proofCard.HeterogeneousVerified || proofCard.OverallStatus != "verified" {
		t.Fatalf("CreateTrustProofCard(s14) = %+v, err = %v", proofCard, err)
	}

	rel1, err := repo.CreateReleaseRecord(ctx, store.CreateReleaseRecordParams{
		TeamID:              team.ID,
		RepoID:              repoRec.ID,
		PipelineRunID:       pRun.ID,
		TargetEnvironment:   "prod",
		VersionTag:          "v1.0.0",
		CommitSHA:           "aaaa1111",
		BranchName:          "main",
		ImageOrArtifactRef:  "ghcr.io/acme/hymn:v1.0.0",
		RequestedByMemberID: team.CurrentMemberID,
	})
	if err != nil || rel1.Status != "waiting_approval" {
		t.Fatalf("CreateReleaseRecord(s14 rel1) = %+v, err = %v", rel1, err)
	}
	loadedRun, err := repo.GetPipelineRun(ctx, team.ID, pRun.ID)
	if err != nil || loadedRun.Status != "waiting_approval" {
		t.Fatalf("GetPipelineRun(waiting_approval) = %+v, err = %v", loadedRun, err)
	}
	decidedRel1, err := repo.DecideReleaseRecord(ctx, store.DecideReleaseRecordParams{
		TeamID:             team.ID,
		ReleaseID:          rel1.ID,
		Decision:           "released",
		ApprovedByMemberID: team.CurrentMemberID,
		DecisionNote:       "Ship PG v1.0.0",
		Now:                s14Now,
	})
	if err != nil || decidedRel1.Status != "released" {
		t.Fatalf("DecideReleaseRecord(s14) = %+v, err = %v", decidedRel1, err)
	}
	rel2, err := repo.CreateReleaseRecord(ctx, store.CreateReleaseRecordParams{
		TeamID:              team.ID,
		RepoID:              repoRec.ID,
		TargetEnvironment:   "prod",
		VersionTag:          "v1.1.0",
		CommitSHA:           "bbbb2222",
		BranchName:          "main",
		ImageOrArtifactRef:  "ghcr.io/acme/hymn:v1.1.0",
		RequestedByMemberID: team.CurrentMemberID,
	})
	if err != nil || rel2.PreviousReleaseID != rel1.ID {
		t.Fatalf("CreateReleaseRecord(s14 rel2) = %+v, err = %v", rel2, err)
	}
	if _, err := repo.DecideReleaseRecord(ctx, store.DecideReleaseRecordParams{
		TeamID:             team.ID,
		ReleaseID:          rel2.ID,
		Decision:           "released",
		ApprovedByMemberID: team.CurrentMemberID,
		Now:                s14Now,
	}); err != nil {
		t.Fatalf("DecideReleaseRecord(s14 rel2) err = %v", err)
	}
	otherRepo, err := repo.CreateGitRepository(ctx, store.CreateRepoParams{
		TeamID: team.ID, Name: "acme/independent", Provider: "github", RemoteURL: "https://github.com/acme/independent",
		Owner: "acme", RepoName: "independent", DefaultBranch: "main",
	})
	if err != nil {
		t.Fatalf("create second release repository: %v", err)
	}
	independent, err := repo.CreateReleaseRecord(ctx, store.CreateReleaseRecordParams{
		TeamID: team.ID, RepoID: otherRepo.ID, TargetEnvironment: "prod", VersionTag: "v2",
		BranchName: "main", CommitSHA: "abcd2222", ImageOrArtifactRef: "acme/independent:v2", RequestedByMemberID: team.CurrentMemberID,
	})
	if err != nil || independent.PreviousReleaseID != "" {
		t.Fatalf("first release in independent repository: %+v, err=%v", independent, err)
	}
	_, err = repo.DecideReleaseRecord(ctx, store.DecideReleaseRecordParams{
		TeamID: team.ID, ReleaseID: independent.ID, Decision: "released", ApprovedByMemberID: team.CurrentMemberID, Now: s14Now.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("release second repository: %v", err)
	}
	active, err := repo.ListReleaseRecords(ctx, store.ListReleaseRecordsParams{TeamID: team.ID, TargetEnvironment: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	activeIDs := map[string]bool{}
	for _, release := range active {
		if release.IsActive {
			activeIDs[release.ID] = true
		}
	}
	if !activeIDs[rel2.ID] || !activeIDs[independent.ID] || activeIDs[rel1.ID] {
		t.Fatalf("incorrect active releases per repository: %+v", activeIDs)
	}
	if _, err := repo.RollbackReleaseRecord(ctx, store.RollbackReleaseRecordParams{
		TeamID: team.ID, ReleaseID: rel2.ID, TargetReleaseID: independent.ID, RolledBackByMemberID: team.CurrentMemberID,
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("cross-repository rollback err=%v", err)
	}
	rbRes, err := repo.RollbackReleaseRecord(ctx, store.RollbackReleaseRecordParams{
		TeamID:               team.ID,
		ReleaseID:            rel2.ID,
		RolledBackByMemberID: team.CurrentMemberID,
		RollbackReason:       "PG rollback test",
		Now:                  s14Now,
	})
	if err != nil || rbRes.RolledBack.Status != "rolled_back" || rbRes.Restored.Status != "released" || rbRes.Restored.VersionTag != "v1.0.0" {
		t.Fatalf("RollbackReleaseRecord(s14) = %+v, err = %v", rbRes, err)
	}
	if err := repo.DeleteDocCheckRule(ctx, team.ID, docRule.ID); err != nil {
		t.Fatalf("DeleteDocCheckRule(s14) err = %v", err)
	}
	t.Run("deleting a team cascades while individual sponsors remain referenced", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SAVEPOINT check_sponsor"); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, "DELETE FROM hymn.team_members WHERE team_id=$1 AND id=$2", team.ID, team.CurrentMemberID)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23503" || pgErr.ConstraintName != "async_agent_jobs_sponsor_member_id_fkey" {
			t.Fatalf("expected retained bot job to protect its sponsor, got %v", err)
		}
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT check_sponsor"); err != nil {
			t.Fatal(err)
		}
		tag, err := tx.Exec(ctx, "DELETE FROM hymn.team_spaces WHERE id=$1", team.ID)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("delete populated team: %v (%v)", tag, err)
		}
	})
}
