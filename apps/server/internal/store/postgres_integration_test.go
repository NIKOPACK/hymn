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

	if _, err := repo.InsertModelUsage(ctx, store.CreateModelUsageParams{
		TeamID:       team.ID,
		MemberID:     team.CurrentMemberID,
		ModelName:    "claude-sonnet-4",
		ProviderKind: "litellm_gateway",
		InputTokens:  1200,
		OutputTokens: 300,
		CostCents:    45,
	}); err != nil {
		t.Fatalf("InsertModelUsage() error = %v", err)
	}
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	budgetSum, err := repo.GetModelBudgetSummary(ctx, team.ID, monthStart, now.Add(-1*time.Minute))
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
}
