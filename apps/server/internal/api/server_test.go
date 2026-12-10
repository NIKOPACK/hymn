package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/capability"
	"github.com/hymn-dev/hymn/apps/server/internal/harness"
	"github.com/hymn-dev/hymn/apps/server/internal/modelauth"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

type fakeRepo struct {
	aiFixDispatch      map[string]string
	mu                 sync.Mutex
	seq                int
	failDB             bool
	usersByID          map[string]store.UserRecord
	usersByMail        map[string]string
	sessions           map[string]string
	teams              map[string]store.TeamRecord
	members            map[string]store.TeamMemberRecord
	caps               map[string]map[string]bool
	invites            map[string]store.TeamInviteRecord
	inviteCodes        map[string]string
	modelAuth          map[string]store.TeamModelAuthRecord
	repos              map[string]store.GitRepoRecord
	syncEvents         map[string]map[string]bool
	tasks              map[string]store.TaskCardRecord
	taskSeq            map[string]int32
	workspaces         map[string]store.WorkspaceRecord
	arenaTopics        map[string]store.ArenaTopicRecord
	arenaCands         map[string]store.ArenaCandidateRecord
	arenaArts          map[string]store.PreviewArtifactRecord
	arenaPins          map[string]store.ArenaPinCommentRecord
	arenaVotes         map[string]store.ArenaVoteRecord
	aclNodes           map[string]store.PermissionNodeRecord
	aclRoles           map[string]store.TeamRoleRecord
	memberRoles        map[string][]string
	aclEntries         map[string]store.ACLEntryRecord
	resources          map[string]store.ManagedResourceRecord
	auditLogs          []store.ProxyAuditLogRecord
	modelUsage         []store.ModelUsageRecord
	localLLMs          map[string]store.LocalLLMProviderRecord
	blueprints         map[string]store.WorkspaceBlueprintRecord
	snapshots          map[string]store.WorkspaceSnapshotRecord
	ideSessions        map[string]store.WorkspaceIDESessionRecord
	bugReports         map[string]store.BugReportRecord
	pipelineRuns       map[string]store.PipelineRunRecord
	dcoChecks          map[string]store.DCOCheckResultRecord
	approvals          map[string]store.ApprovalRequestRecord
	skillshareConfigs  map[string]store.SkillshareConfigRecord
	skillshareAudits   map[string]store.SkillshareAuditRunRecord
	freshnessDocs      map[string]store.ContextFreshnessDocRecord
	ruleDistillations  map[string]store.RuleLintDistillationRecord
	fileLaneClaims     map[string]store.FileLaneClaimRecord
	fileLaneCollisions map[string]store.FileLaneCollisionRecord
	arenaSyntheses     map[string]store.ArenaSynthesisRecord
	arenaShareLinks    map[string]store.ArenaShareLinkRecord
	arenaGuestPins     map[string]store.ArenaGuestPinRecord
	arenaGuestVotes    map[string]store.ArenaGuestVoteRecord
	teamBots           map[string]store.TeamBotProfileRecord
	botJobs            map[string]store.AsyncAgentJobRecord
	ruleProposals      map[string]store.RuleProposalRecord
	trustProofCards    map[string]store.TrustProofCardRecord
	docCheckRules      map[string]store.DocCheckRuleRecord
	docCheckResults    map[string]store.DocCheckResultRecord
	releaseRecords     map[string]store.ReleaseRecord
	skillshareGets     int
	docCheckQueries    int
	lastArtTime        time.Time
	failAdoptDB        bool
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		usersByID:          make(map[string]store.UserRecord),
		usersByMail:        make(map[string]string),
		sessions:           make(map[string]string),
		teams:              make(map[string]store.TeamRecord),
		members:            make(map[string]store.TeamMemberRecord),
		caps:               make(map[string]map[string]bool),
		invites:            make(map[string]store.TeamInviteRecord),
		inviteCodes:        make(map[string]string),
		modelAuth:          make(map[string]store.TeamModelAuthRecord),
		repos:              make(map[string]store.GitRepoRecord),
		syncEvents:         make(map[string]map[string]bool),
		tasks:              make(map[string]store.TaskCardRecord),
		taskSeq:            make(map[string]int32),
		workspaces:         make(map[string]store.WorkspaceRecord),
		arenaTopics:        make(map[string]store.ArenaTopicRecord),
		arenaCands:         make(map[string]store.ArenaCandidateRecord),
		arenaArts:          make(map[string]store.PreviewArtifactRecord),
		arenaPins:          make(map[string]store.ArenaPinCommentRecord),
		arenaVotes:         make(map[string]store.ArenaVoteRecord),
		aclNodes:           make(map[string]store.PermissionNodeRecord),
		aclRoles:           make(map[string]store.TeamRoleRecord),
		memberRoles:        make(map[string][]string),
		aclEntries:         make(map[string]store.ACLEntryRecord),
		resources:          make(map[string]store.ManagedResourceRecord),
		localLLMs:          make(map[string]store.LocalLLMProviderRecord),
		blueprints:         make(map[string]store.WorkspaceBlueprintRecord),
		snapshots:          make(map[string]store.WorkspaceSnapshotRecord),
		ideSessions:        make(map[string]store.WorkspaceIDESessionRecord),
		bugReports:         make(map[string]store.BugReportRecord),
		pipelineRuns:       make(map[string]store.PipelineRunRecord),
		dcoChecks:          make(map[string]store.DCOCheckResultRecord),
		approvals:          make(map[string]store.ApprovalRequestRecord),
		skillshareConfigs:  make(map[string]store.SkillshareConfigRecord),
		skillshareAudits:   make(map[string]store.SkillshareAuditRunRecord),
		freshnessDocs:      make(map[string]store.ContextFreshnessDocRecord),
		ruleDistillations:  make(map[string]store.RuleLintDistillationRecord),
		fileLaneClaims:     make(map[string]store.FileLaneClaimRecord),
		fileLaneCollisions: make(map[string]store.FileLaneCollisionRecord),
		arenaSyntheses:     make(map[string]store.ArenaSynthesisRecord),
		arenaShareLinks:    make(map[string]store.ArenaShareLinkRecord),
		arenaGuestPins:     make(map[string]store.ArenaGuestPinRecord),
		arenaGuestVotes:    make(map[string]store.ArenaGuestVoteRecord),
		teamBots:           make(map[string]store.TeamBotProfileRecord),
		botJobs:            make(map[string]store.AsyncAgentJobRecord),
		ruleProposals:      make(map[string]store.RuleProposalRecord),
		trustProofCards:    make(map[string]store.TrustProofCardRecord),
		docCheckRules:      make(map[string]store.DocCheckRuleRecord),
		docCheckResults:    make(map[string]store.DocCheckResultRecord),
		releaseRecords:     make(map[string]store.ReleaseRecord),
	}
}

func (f *fakeRepo) nextUUID() string {
	f.seq++
	return fmt.Sprintf("00000000-0000-4000-8000-%012x", f.seq)
}

func (f *fakeRepo) Ping(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	return nil
}

func (f *fakeRepo) CountUsers(_ context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return 0, store.ErrDatabaseUnavailable
	}
	return int64(len(f.usersByID)), nil
}

func (f *fakeRepo) RegisterUser(_ context.Context, params store.RegisterUserParams) (store.UserRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.UserRecord{}, store.ErrDatabaseUnavailable
	}
	if _, exists := f.usersByMail[params.Email]; exists {
		return store.UserRecord{}, store.ErrConflict
	}
	if params.RequireInviteIfUsersExist && len(f.usersByID) > 0 && params.InviteCode == "" {
		return store.UserRecord{}, store.ErrInvalidInvite
	}

	var inv store.TeamInviteRecord
	if params.InviteCode != "" {
		invID, ok := f.inviteCodes[params.InviteCode]
		if !ok {
			return store.UserRecord{}, store.ErrNotFound
		}
		inv = f.invites[invID]
		if inv.Revoked || !inv.ExpiresAt.After(time.Now().UTC()) || inv.UseCount >= inv.MaxUses {
			return store.UserRecord{}, store.ErrInvalidInvite
		}
	}

	user := store.UserRecord{
		ID:           f.nextUUID(),
		Email:        params.Email,
		DisplayName:  params.DisplayName,
		PasswordHash: params.PasswordHash,
		CreatedAt:    time.Now().UTC(),
	}
	f.usersByID[user.ID] = user
	f.usersByMail[user.Email] = user.ID

	if params.InviteCode != "" {
		memberID := f.nextUUID()
		f.members[inv.TeamID+":"+user.ID] = store.TeamMemberRecord{
			ID:          memberID,
			TeamID:      inv.TeamID,
			MemberType:  "human",
			DisplayName: user.DisplayName,
			Email:       user.Email,
			IsOwner:     false,
			CreatedAt:   time.Now().UTC(),
		}
		inv.UseCount++
		f.invites[inv.ID] = inv
	}

	return user, nil
}

func (f *fakeRepo) GetUserByEmail(_ context.Context, email string) (store.UserRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.UserRecord{}, store.ErrDatabaseUnavailable
	}
	id, ok := f.usersByMail[email]
	if !ok {
		return store.UserRecord{}, store.ErrNotFound
	}
	return f.usersByID[id], nil
}

func (f *fakeRepo) CreateSession(_ context.Context, userID, tokenHash string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	f.sessions[tokenHash] = userID
	return nil
}

func (f *fakeRepo) GetSessionUser(_ context.Context, tokenHash string) (store.UserRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.UserRecord{}, store.ErrDatabaseUnavailable
	}
	userID, ok := f.sessions[tokenHash]
	if !ok {
		return store.UserRecord{}, store.ErrNotFound
	}
	user, ok := f.usersByID[userID]
	if !ok {
		return store.UserRecord{}, store.ErrNotFound
	}
	return user, nil
}

func (f *fakeRepo) DeleteSession(_ context.Context, tokenHash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	delete(f.sessions, tokenHash)
	return nil
}

func (f *fakeRepo) ListTeamsForUser(_ context.Context, userID string) ([]store.TeamRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.TeamRecord
	for _, m := range f.members {
		if strings.HasSuffix(m.TeamID+":"+userID, ":"+userID) {
			if stored, ok := f.members[m.TeamID+":"+userID]; ok && stored.ID == m.ID {
				out = append(out, f.hydrateTeam(m.TeamID, stored))
			}
		}
	}
	slices.SortFunc(out, func(a, b store.TeamRecord) int {
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) CreateTeam(_ context.Context, params store.CreateTeamParams) (store.TeamRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamRecord{}, store.ErrDatabaseUnavailable
	}
	user := f.usersByID[params.UserID]
	teamID := f.nextUUID()
	memberID := f.nextUUID()
	now := time.Now().UTC()

	f.teams[teamID] = store.TeamRecord{
		ID:                 teamID,
		Name:               params.Name,
		GitProvider:        params.GitProvider,
		ModelAuthMode:      params.ModelAuthMode,
		ByosAccountSharing: params.ByosAccountSharing,
		ACLMode:            "egalitarian",
		CreatedAt:          now,
	}
	member := store.TeamMemberRecord{
		ID:          memberID,
		TeamID:      teamID,
		MemberType:  "human",
		DisplayName: user.DisplayName,
		Email:       user.Email,
		IsOwner:     true,
		CreatedAt:   now,
	}
	f.members[teamID+":"+params.UserID] = member

	capMap := make(map[string]bool)
	for _, k := range params.DefaultCapabilities {
		capMap[k] = true
	}
	f.caps[teamID] = capMap

	f.modelAuth[teamID] = store.TeamModelAuthRecord{
		TeamID:             teamID,
		ModelAuthMode:      params.ModelAuthMode,
		ByosAccountSharing: params.ByosAccountSharing,
		GatewayBaseURL:     params.GatewayBaseURL,
		DefaultModel:       params.DefaultModel,
	}

	return f.hydrateTeam(teamID, member), nil
}

func (f *fakeRepo) JoinTeamByInvite(_ context.Context, userID, inviteCode string) (store.TeamRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamRecord{}, store.ErrDatabaseUnavailable
	}
	invID, ok := f.inviteCodes[inviteCode]
	if !ok {
		return store.TeamRecord{}, store.ErrNotFound
	}
	inv := f.invites[invID]
	if inv.Revoked || !inv.ExpiresAt.After(time.Now().UTC()) || inv.UseCount >= inv.MaxUses {
		return store.TeamRecord{}, store.ErrInvalidInvite
	}
	if _, exists := f.members[inv.TeamID+":"+userID]; exists {
		return store.TeamRecord{}, store.ErrConflict
	}

	user := f.usersByID[userID]
	member := store.TeamMemberRecord{
		ID:          f.nextUUID(),
		TeamID:      inv.TeamID,
		MemberType:  "human",
		DisplayName: user.DisplayName,
		Email:       user.Email,
		IsOwner:     false,
		CreatedAt:   time.Now().UTC(),
	}
	f.members[inv.TeamID+":"+userID] = member
	inv.UseCount++
	f.invites[inv.ID] = inv

	return f.hydrateTeam(inv.TeamID, member), nil
}

func (f *fakeRepo) GetTeamForUser(_ context.Context, teamID, userID string) (store.TeamRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamRecord{}, store.ErrDatabaseUnavailable
	}
	member, ok := f.members[teamID+":"+userID]
	if !ok {
		return store.TeamRecord{}, store.ErrNotFound
	}
	return f.hydrateTeam(teamID, member), nil
}

func (f *fakeRepo) GetTeamMemberByUser(_ context.Context, teamID, userID string) (store.TeamMemberRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamMemberRecord{}, store.ErrDatabaseUnavailable
	}
	member, ok := f.members[teamID+":"+userID]
	if !ok {
		return store.TeamMemberRecord{}, store.ErrNotFound
	}
	return member, nil
}

func (f *fakeRepo) ListTeamMembers(_ context.Context, teamID string) ([]store.TeamMemberRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.TeamMemberRecord
	for _, m := range f.members {
		if m.TeamID == teamID {
			if bot, ok := f.teamBots[m.ID]; ok && bot.DisplayName != "" {
				m.DisplayName = bot.DisplayName
			}
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b store.TeamMemberRecord) int {
		if a.IsOwner != b.IsOwner {
			if a.IsOwner {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) ListTeamInvites(_ context.Context, teamID string) ([]store.TeamInviteRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.TeamInviteRecord
	for _, inv := range f.invites {
		if inv.TeamID == teamID {
			out = append(out, inv)
		}
	}
	return out, nil
}

func (f *fakeRepo) CreateTeamInvite(_ context.Context, params store.CreateInviteParams) (store.TeamInviteRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamInviteRecord{}, store.ErrDatabaseUnavailable
	}
	inv := store.TeamInviteRecord{
		ID:                f.nextUUID(),
		TeamID:            params.TeamID,
		Code:              params.Code,
		CreatedByMemberID: params.CreatedByMemberID,
		MaxUses:           params.MaxUses,
		UseCount:          0,
		ExpiresAt:         params.ExpiresAt,
		Revoked:           false,
		CreatedAt:         time.Now().UTC(),
	}
	f.invites[inv.ID] = inv
	f.inviteCodes[inv.Code] = inv.ID
	return inv, nil
}

func (f *fakeRepo) RevokeTeamInvite(_ context.Context, teamID, inviteID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	inv, ok := f.invites[inviteID]
	if !ok || inv.TeamID != teamID || inv.Revoked {
		return store.ErrNotFound
	}
	inv.Revoked = true
	f.invites[inviteID] = inv
	return nil
}

func (f *fakeRepo) SetTeamCapability(_ context.Context, teamID, userID, capabilityKey string, enabled bool) (store.TeamRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamRecord{}, store.ErrDatabaseUnavailable
	}
	capMap := f.caps[teamID]
	if capMap == nil {
		capMap = make(map[string]bool)
		f.caps[teamID] = capMap
	}
	if enabled {
		capMap[capabilityKey] = true
	} else {
		delete(capMap, capabilityKey)
	}
	if capabilityKey == "tree_acl" {
		t := f.teams[teamID]
		if enabled {
			t.ACLMode = "tree_acl"
			f.seedACLDefaultsLocked(teamID)
		} else {
			t.ACLMode = "egalitarian"
		}
		f.teams[teamID] = t
	} else if capabilityKey == "access_resource_map" && enabled {
		f.seedCanonicalNodesLocked(teamID)
	}
	member := f.members[teamID+":"+userID]
	return f.hydrateTeam(teamID, member), nil
}

func (f *fakeRepo) IsCapabilityEnabled(_ context.Context, teamID, capabilityKey string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return false, store.ErrDatabaseUnavailable
	}
	capMap := f.caps[teamID]
	if capMap == nil {
		return false, nil
	}
	return capMap[capabilityKey], nil
}

func (f *fakeRepo) GetTeamModelAuth(_ context.Context, teamID string) (store.TeamModelAuthRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamModelAuthRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.modelAuth[teamID]
	if !ok {
		return store.TeamModelAuthRecord{}, store.ErrNotFound
	}
	return rec, nil
}

func (f *fakeRepo) UpdateTeamModelAuth(_ context.Context, params store.UpdateTeamModelAuthParams) (store.TeamModelAuthRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamModelAuthRecord{}, store.ErrDatabaseUnavailable
	}
	team := f.teams[params.TeamID]
	team.ModelAuthMode = params.ModelAuthMode
	team.ByosAccountSharing = params.ByosAccountSharing
	f.teams[params.TeamID] = team

	rec := store.TeamModelAuthRecord(params)
	f.modelAuth[params.TeamID] = rec
	return rec, nil
}

func (f *fakeRepo) hydrateTeam(teamID string, member store.TeamMemberRecord) store.TeamRecord {
	t := f.teams[teamID]
	var keys []string
	for k, on := range f.caps[teamID] {
		if on {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	t.EnabledCapabilities = keys
	t.CurrentMemberID = member.ID
	t.CurrentMemberIsOwner = member.IsOwner
	return t
}

func (f *fakeRepo) ListTeamRepos(_ context.Context, teamID string) ([]store.GitRepoRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.GitRepoRecord
	for _, r := range f.repos {
		if r.TeamID == teamID {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b store.GitRepoRecord) int {
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) CreateGitRepository(_ context.Context, params store.CreateRepoParams) (store.GitRepoRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.GitRepoRecord{}, store.ErrDatabaseUnavailable
	}
	for _, existing := range f.repos {
		if existing.TeamID == params.TeamID && existing.Owner == params.Owner && existing.RepoName == params.RepoName {
			return store.GitRepoRecord{}, store.ErrConflict
		}
	}
	rec := store.GitRepoRecord{
		ID:                   f.nextUUID(),
		TeamID:               params.TeamID,
		Provider:             params.Provider,
		Name:                 params.Name,
		RemoteURL:            params.RemoteURL,
		Owner:                params.Owner,
		RepoName:             params.RepoName,
		DefaultBranch:        params.DefaultBranch,
		EncryptedAccessToken: params.EncryptedAccessToken,
		CreatedAt:            time.Now().UTC(),
	}
	f.repos[rec.ID] = rec
	return rec, nil
}

func (f *fakeRepo) GetGitRepository(_ context.Context, teamID, repoID string) (store.GitRepoRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.GitRepoRecord{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.repos[repoID]
	if !ok || rec.TeamID != teamID {
		return store.GitRepoRecord{}, store.ErrNotFound
	}
	return rec, nil
}

func (f *fakeRepo) ApplyRepoSync(_ context.Context, params store.ApplyRepoSyncParams) (store.ApplyRepoSyncResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ApplyRepoSyncResult{}, store.ErrDatabaseUnavailable
	}
	rec, ok := f.repos[params.RepoID]
	if !ok || rec.TeamID != params.TeamID {
		return store.ApplyRepoSyncResult{}, store.ErrNotFound
	}
	seen := f.syncEvents[params.RepoID]
	if seen == nil {
		seen = make(map[string]bool)
		f.syncEvents[params.RepoID] = seen
	}

	var eventsApplied int32
	var tasksUpserted int32
	now := time.Now().UTC()

	for _, ev := range params.Events {
		inserted := false
		if !seen[ev.ExternalEventID] {
			seen[ev.ExternalEventID] = true
			inserted = true
			eventsApplied++
		}
		if ev.ExternalIssueID == "" {
			continue
		}
		var foundID string
		for id, task := range f.tasks {
			if task.RepoID == params.RepoID && task.ExternalIssueID == ev.ExternalIssueID {
				foundID = id
				break
			}
		}
		if foundID == "" {
			f.taskSeq[params.TeamID]++
			seq := f.taskSeq[params.TeamID]
			kind := ev.Kind
			if kind == "" {
				kind = "task"
			}
			status := ev.Status
			if status == "" {
				status = "todo"
			}
			prStatus := ev.PRStatus
			if prStatus == "" {
				prStatus = "none"
			}
			card := store.TaskCardRecord{
				ID:                f.nextUUID(),
				TeamID:            params.TeamID,
				RepoID:            params.RepoID,
				SeqNumber:         seq,
				ExternalIssueID:   ev.ExternalIssueID,
				Title:             ev.Title,
				Description:       ev.Description,
				Kind:              kind,
				Status:            status,
				Priority:          "medium",
				PRURL:             ev.PRURL,
				PRStatus:          prStatus,
				CreatedByMemberID: params.MemberID,
				CreatedAt:         now,
				UpdatedAt:         now,
			}
			f.tasks[card.ID] = card
			tasksUpserted++
			continue
		}
		if !inserted {
			continue
		}
		existing := f.tasks[foundID]
		if ev.Title != "" {
			existing.Title = ev.Title
		}
		existing.Description = ev.Description
		if ev.Kind != "" {
			existing.Kind = ev.Kind
		}
		if ev.Status != "" {
			existing.Status = store.MergeSyncedTaskStatus(existing.Status, ev.Status)
		}
		if ev.PRURL != "" {
			existing.PRURL = ev.PRURL
		}
		if ev.PRStatus != "" && ev.PRStatus != "none" {
			existing.PRStatus = ev.PRStatus
		}
		existing.UpdatedAt = now
		f.tasks[foundID] = existing
		tasksUpserted++
	}

	rec.LastSyncedEventCursor = params.NewCursor
	rec.LastCommitSHA = params.NewCommitSHA
	rec.LastSyncedAt = &now
	f.repos[rec.ID] = rec

	return store.ApplyRepoSyncResult{
		Repo:          rec,
		EventsApplied: eventsApplied,
		TasksUpserted: tasksUpserted,
	}, nil
}

func (f *fakeRepo) ListTeamTasks(_ context.Context, teamID string) ([]store.TaskCardRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.TaskCardRecord
	for _, t := range f.tasks {
		if t.TeamID == teamID {
			out = append(out, f.hydrateAssignee(t))
		}
	}
	slices.SortFunc(out, func(a, b store.TaskCardRecord) int {
		if a.SeqNumber > b.SeqNumber {
			return -1
		}
		if a.SeqNumber < b.SeqNumber {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) CreateTaskCard(_ context.Context, params store.CreateTaskParams) (store.TaskCardRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TaskCardRecord{}, store.ErrDatabaseUnavailable
	}
	f.taskSeq[params.TeamID]++
	now := time.Now().UTC()
	kind := params.Kind
	if kind == "" {
		kind = "task"
	}
	status := params.Status
	if status == "" {
		status = "todo"
	}
	priority := params.Priority
	if priority == "" {
		priority = "medium"
	}
	card := store.TaskCardRecord{
		ID:                f.nextUUID(),
		TeamID:            params.TeamID,
		RepoID:            params.RepoID,
		SeqNumber:         f.taskSeq[params.TeamID],
		ExternalIssueID:   params.ExternalIssueID,
		Title:             params.Title,
		Description:       params.Description,
		Kind:              kind,
		Status:            status,
		Priority:          priority,
		AssigneeMemberID:  params.AssigneeMemberID,
		BranchName:        params.BranchName,
		PRStatus:          "none",
		CreatedByMemberID: params.CreatedByMemberID,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	f.tasks[card.ID] = card
	return f.hydrateAssignee(card), nil
}

func (f *fakeRepo) GetTaskCard(_ context.Context, teamID, taskID string) (store.TaskCardRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TaskCardRecord{}, store.ErrDatabaseUnavailable
	}
	card, ok := f.tasks[taskID]
	if !ok || card.TeamID != teamID {
		return store.TaskCardRecord{}, store.ErrNotFound
	}
	return f.hydrateAssignee(card), nil
}

func (f *fakeRepo) UpdateTaskCard(_ context.Context, params store.UpdateTaskParams) (store.TaskCardRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TaskCardRecord{}, store.ErrDatabaseUnavailable
	}
	card, ok := f.tasks[params.TaskID]
	if !ok || card.TeamID != params.TeamID {
		return store.TaskCardRecord{}, store.ErrNotFound
	}
	card.Title = params.Title
	card.Description = params.Description
	card.Kind = params.Kind
	card.Status = params.Status
	card.Priority = params.Priority
	card.AssigneeMemberID = params.AssigneeMemberID
	card.BranchName = params.BranchName
	card.PRURL = params.PRURL
	if params.PRStatus != "" {
		card.PRStatus = params.PRStatus
	} else {
		card.PRStatus = "none"
	}
	card.UpdatedAt = time.Now().UTC()
	f.tasks[card.ID] = card
	return f.hydrateAssignee(card), nil
}

func (f *fakeRepo) LinkTaskBranchAndWorkspace(_ context.Context, params store.LinkTaskBranchWorkspaceParams) (store.TaskCardRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TaskCardRecord{}, store.ErrDatabaseUnavailable
	}
	card, ok := f.tasks[params.TaskID]
	if !ok || card.TeamID != params.TeamID {
		return store.TaskCardRecord{}, store.ErrNotFound
	}
	card.BranchName = params.BranchName
	card.WorkspaceID = params.WorkspaceID
	card.Status = params.Status
	card.UpdatedAt = time.Now().UTC()
	f.tasks[card.ID] = card
	return f.hydrateAssignee(card), nil
}

func (f *fakeRepo) hydrateAssignee(card store.TaskCardRecord) store.TaskCardRecord {
	if card.AssigneeMemberID == "" {
		card.AssigneeDisplayName = ""
		return card
	}
	for _, m := range f.members {
		if m.ID == card.AssigneeMemberID {
			card.AssigneeDisplayName = m.DisplayName
			break
		}
	}
	return card
}

func (f *fakeRepo) ListTeamWorkspaces(_ context.Context, teamID string) ([]store.WorkspaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.WorkspaceRecord
	for _, ws := range f.workspaces {
		if ws.TeamID == teamID {
			out = append(out, ws)
		}
	}
	slices.SortFunc(out, func(a, b store.WorkspaceRecord) int {
		if b.UpdatedAt.After(a.UpdatedAt) {
			return 1
		}
		if a.UpdatedAt.After(b.UpdatedAt) {
			return -1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) CreatePersonalWorkspace(_ context.Context, params store.CreateWorkspaceParams) (store.WorkspaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	harnessType := params.HarnessType
	if harnessType == "" {
		harnessType = "t3_code"
	}
	ws := store.WorkspaceRecord{
		ID:                         f.nextUUID(),
		TeamID:                     params.TeamID,
		MemberID:                   params.MemberID,
		RepoID:                     params.RepoID,
		BlueprintID:                params.BlueprintID,
		ClonedFromSnapshotID:       params.ClonedFromSnapshotID,
		Name:                       params.Name,
		BranchName:                 params.BranchName,
		Status:                     params.Status,
		HarnessType:                harnessType,
		HarnessURL:                 params.HarnessURL,
		ExternalWorkspaceID:        params.ExternalWorkspaceID,
		CredentialMountPolicy:      params.CredentialMountPolicy,
		DirectLoginAllowed:         params.DirectLoginAllowed,
		UpstreamSecretsInWorkspace: params.UpstreamSecretsInWorkspace,
		CPUMillicores:              params.CPUMillicores,
		MemoryMB:                   params.MemoryMB,
		IdleTimeoutMinutes:         params.IdleTimeoutMinutes,
		LastActiveAt:               &now,
		CreatedAt:                  now,
		UpdatedAt:                  now,
	}
	f.workspaces[ws.ID] = ws
	return ws, nil
}

func (f *fakeRepo) GetPersonalWorkspace(_ context.Context, teamID, workspaceID string) (store.WorkspaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceRecord{}, store.ErrDatabaseUnavailable
	}
	ws, ok := f.workspaces[workspaceID]
	if !ok || ws.TeamID != teamID {
		return store.WorkspaceRecord{}, store.ErrNotFound
	}
	return ws, nil
}

func (f *fakeRepo) FindMemberWorkspaceByBranch(_ context.Context, teamID, memberID, branchName string) (store.WorkspaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceRecord{}, store.ErrDatabaseUnavailable
	}
	var best *store.WorkspaceRecord
	for _, ws := range f.workspaces {
		if ws.TeamID == teamID && ws.MemberID == memberID && ws.BranchName == branchName {
			if best == nil || ws.UpdatedAt.After(best.UpdatedAt) {
				copyWS := ws
				best = &copyWS
			}
		}
	}
	if best == nil {
		return store.WorkspaceRecord{}, store.ErrNotFound
	}
	return *best, nil
}

func (f *fakeRepo) FindMemberWorkspaceByBranchAndRepo(_ context.Context, teamID, memberID, branchName, repoID string) (store.WorkspaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceRecord{}, store.ErrDatabaseUnavailable
	}
	var best *store.WorkspaceRecord
	for _, ws := range f.workspaces {
		if ws.TeamID == teamID && ws.MemberID == memberID && ws.BranchName == branchName && ws.RepoID == repoID {
			if best == nil || ws.UpdatedAt.After(best.UpdatedAt) {
				copyWS := ws
				best = &copyWS
			}
		}
	}
	if best == nil {
		return store.WorkspaceRecord{}, store.ErrNotFound
	}
	return *best, nil
}

func (f *fakeRepo) UpdateWorkspaceState(_ context.Context, params store.UpdateWorkspaceStateParams) (store.WorkspaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceRecord{}, store.ErrDatabaseUnavailable
	}
	ws, ok := f.workspaces[params.WorkspaceID]
	if !ok || ws.TeamID != params.TeamID {
		return store.WorkspaceRecord{}, store.ErrNotFound
	}
	now := time.Now().UTC()
	ws.Status = params.Status
	ws.HarnessURL = params.HarnessURL
	ws.ExternalWorkspaceID = params.ExternalWorkspaceID
	ws.CredentialMountPolicy = params.CredentialMountPolicy
	ws.DirectLoginAllowed = params.DirectLoginAllowed
	if params.Status == "running" {
		ws.LastActiveAt = &now
	}
	if params.Status == "sleeping" {
		ws.LastSleptAt = &now
	}
	ws.UpdatedAt = now
	f.workspaces[ws.ID] = ws
	return ws, nil
}

func (f *fakeRepo) UpdateWorkspaceLimits(_ context.Context, params store.UpdateWorkspaceLimitsParams) (store.WorkspaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceRecord{}, store.ErrDatabaseUnavailable
	}
	ws, ok := f.workspaces[params.WorkspaceID]
	if !ok || ws.TeamID != params.TeamID {
		return store.WorkspaceRecord{}, store.ErrNotFound
	}
	ws.CPUMillicores = params.CPUMillicores
	ws.MemoryMB = params.MemoryMB
	ws.IdleTimeoutMinutes = params.IdleTimeoutMinutes
	ws.UpdatedAt = time.Now().UTC()
	f.workspaces[ws.ID] = ws
	return ws, nil
}

func (f *fakeRepo) TouchWorkspaceHeartbeat(_ context.Context, teamID, workspaceID string) (store.WorkspaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.WorkspaceRecord{}, store.ErrDatabaseUnavailable
	}
	ws, ok := f.workspaces[workspaceID]
	if !ok || ws.TeamID != teamID {
		return store.WorkspaceRecord{}, store.ErrNotFound
	}
	now := time.Now().UTC()
	ws.LastActiveAt = &now
	ws.UpdatedAt = now
	f.workspaces[ws.ID] = ws
	return ws, nil
}

func (f *fakeRepo) SumRunningWorkspaceMemoryMB(_ context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return 0, store.ErrDatabaseUnavailable
	}
	var total int64
	for _, ws := range f.workspaces {
		if ws.Status == "running" {
			total += int64(ws.MemoryMB)
		}
	}
	return total, nil
}

func (f *fakeRepo) ListRunningWorkspacesLRU(_ context.Context) ([]store.WorkspaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.WorkspaceRecord
	for _, ws := range f.workspaces {
		if ws.Status == "running" {
			out = append(out, ws)
		}
	}
	slices.SortFunc(out, func(a, b store.WorkspaceRecord) int {
		var ta, tb time.Time
		if a.LastActiveAt != nil {
			ta = *a.LastActiveAt
		}
		if b.LastActiveAt != nil {
			tb = *b.LastActiveAt
		}
		if ta.Before(tb) {
			return -1
		}
		if tb.Before(ta) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) ListIdleRunningWorkspaces(_ context.Context, cutoff time.Time) ([]store.WorkspaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.WorkspaceRecord
	for _, ws := range f.workspaces {
		if ws.Status != "running" || ws.LastActiveAt == nil {
			continue
		}
		if !ws.LastActiveAt.Add(time.Duration(ws.IdleTimeoutMinutes) * time.Minute).After(cutoff) {
			out = append(out, ws)
		}
	}
	return out, nil
}

func (f *fakeRepo) ListArenaTopics(_ context.Context, teamID string) ([]store.ArenaTopicRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ArenaTopicRecord
	for _, topic := range f.arenaTopics {
		if topic.TeamID == teamID {
			out = append(out, f.hydrateTopicCounts(topic))
		}
	}
	slices.SortFunc(out, func(a, b store.ArenaTopicRecord) int {
		if b.CreatedAt.After(a.CreatedAt) {
			return 1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) CreateArenaTopic(_ context.Context, params store.CreateArenaTopicParams) (store.ArenaTopicRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaTopicRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	baseBranch := params.BaseBranch
	if baseBranch == "" {
		baseBranch = "main"
	}
	rec := store.ArenaTopicRecord{
		ID:                f.nextUUID(),
		TeamID:            params.TeamID,
		RepoID:            params.RepoID,
		TaskID:            params.TaskID,
		Title:             params.Title,
		Description:       params.Description,
		BaseBranch:        baseBranch,
		BaseCommitSHA:     params.BaseCommitSHA,
		Status:            "open",
		CreatedByMemberID: params.CreatedByMemberID,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	f.arenaTopics[rec.ID] = rec
	return f.hydrateTopicCounts(rec), nil
}

func (f *fakeRepo) GetArenaTopic(_ context.Context, teamID, topicID string) (store.ArenaTopicRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaTopicRecord{}, store.ErrDatabaseUnavailable
	}
	topic, ok := f.arenaTopics[topicID]
	if !ok || topic.TeamID != teamID {
		return store.ArenaTopicRecord{}, store.ErrNotFound
	}
	return f.hydrateTopicCounts(topic), nil
}

func (f *fakeRepo) hydrateTopicCounts(topic store.ArenaTopicRecord) store.ArenaTopicRecord {
	var cCount, vCount int32
	for _, c := range f.arenaCands {
		if c.TopicID == topic.ID {
			cCount++
		}
	}
	for _, v := range f.arenaVotes {
		if v.TopicID == topic.ID {
			vCount++
		}
	}
	topic.CandidateCount = cCount
	topic.VoteCount = vCount
	return topic
}

func (f *fakeRepo) CreateArenaCandidate(_ context.Context, params store.CreateArenaCandidateParams) (store.ArenaCandidateRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaCandidateRecord{}, store.ErrDatabaseUnavailable
	}
	for _, existing := range f.arenaCands {
		if existing.TopicID == params.TopicID && existing.BranchName == params.BranchName {
			return store.ArenaCandidateRecord{}, store.ErrConflict
		}
		if params.PreviewRouteSlug != "" && existing.TeamID == params.TeamID && existing.PreviewRouteSlug == params.PreviewRouteSlug {
			return store.ArenaCandidateRecord{}, store.ErrConflict
		}
	}
	now := time.Now().UTC()
	status := params.Status
	if status == "" {
		status = "exploring"
	}
	rec := store.ArenaCandidateRecord{
		ID:                 f.nextUUID(),
		TeamID:             params.TeamID,
		TopicID:            params.TopicID,
		MemberID:           params.MemberID,
		BranchName:         params.BranchName,
		Label:              params.Label,
		WorkspaceID:        params.WorkspaceID,
		PreviewContainerID: params.PreviewContainerID,
		PreviewRouteSlug:   params.PreviewRouteSlug,
		Status:             status,
		CleanupStatus:      "none",
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	f.arenaCands[rec.ID] = rec
	return f.hydrateCandidateMember(rec), nil
}

func (f *fakeRepo) GetArenaCandidate(_ context.Context, teamID, candidateID string) (store.ArenaCandidateRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaCandidateRecord{}, store.ErrDatabaseUnavailable
	}
	c, ok := f.arenaCands[candidateID]
	if !ok || c.TeamID != teamID {
		return store.ArenaCandidateRecord{}, store.ErrNotFound
	}
	return f.hydrateCandidateMember(c), nil
}

func (f *fakeRepo) GetArenaCandidateByPreviewSlug(_ context.Context, teamID, slug string) (store.ArenaCandidateRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaCandidateRecord{}, store.ErrDatabaseUnavailable
	}
	for _, c := range f.arenaCands {
		if c.TeamID == teamID && c.PreviewRouteSlug == slug {
			return f.hydrateCandidateMember(c), nil
		}
	}
	return store.ArenaCandidateRecord{}, store.ErrNotFound
}

func (f *fakeRepo) ListArenaCandidatesByTopic(_ context.Context, teamID, topicID string) ([]store.ArenaCandidateRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ArenaCandidateRecord
	for _, c := range f.arenaCands {
		if c.TeamID == teamID && c.TopicID == topicID {
			out = append(out, f.hydrateCandidateMember(c))
		}
	}
	slices.SortFunc(out, func(a, b store.ArenaCandidateRecord) int {
		if a.CreatedAt.Before(b.CreatedAt) {
			return -1
		}
		if b.CreatedAt.Before(a.CreatedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) UpdateArenaCandidateCleanup(_ context.Context, teamID, candidateID, cleanupStatus, cleanupError string) (store.ArenaCandidateRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaCandidateRecord{}, store.ErrDatabaseUnavailable
	}
	c, ok := f.arenaCands[candidateID]
	if !ok || c.TeamID != teamID {
		return store.ArenaCandidateRecord{}, store.ErrNotFound
	}
	c.CleanupStatus = cleanupStatus
	c.CleanupError = cleanupError
	c.UpdatedAt = time.Now().UTC()
	f.arenaCands[c.ID] = c
	return f.hydrateCandidateMember(c), nil
}

func (f *fakeRepo) CreatePreviewArtifact(_ context.Context, params store.CreatePreviewArtifactParams) (store.PreviewArtifactRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.PreviewArtifactRecord{}, store.ErrDatabaseUnavailable
	}
	c, ok := f.arenaCands[params.CandidateID]
	if !ok || c.TeamID != params.TeamID {
		return store.PreviewArtifactRecord{}, store.ErrNotFound
	}
	now := time.Now().UTC()
	if !now.After(f.lastArtTime) {
		now = f.lastArtTime.Add(time.Millisecond)
	}
	f.lastArtTime = now
	art := store.PreviewArtifactRecord{
		ID:                  f.nextUUID(),
		TeamID:              params.TeamID,
		CandidateID:         params.CandidateID,
		ArtifactType:        params.ArtifactType,
		Status:              params.Status,
		PreviewURL:          params.PreviewURL,
		ScreenshotURL:       params.ScreenshotURL,
		CommitSHA:           params.CommitSHA,
		Platform:            params.Platform,
		ScreenshotsJSON:     defaultNonEmptyFake(params.ScreenshotsJSON, "[]"),
		PixelDiffHeatmapURL: params.PixelDiffHeatmapURL,
		RecordingURL:        params.RecordingURL,
		InstallBinaryURL:    params.InstallBinaryURL,
		OpenAPIDiffJSON:     params.OpenAPIDiffJSON,
		PerfMetricsJSON:     params.PerfMetricsJSON,
		SampleResponseJSON:  params.SampleResponseJSON,
		CreatedByMemberID:   params.CreatedByMemberID,
		CreatedAt:           now,
	}
	f.arenaArts[art.ID] = art
	if params.Status == "failed" && c.Status == "synthesizing" {
		c.Status = "failed"
	}
	if params.Status == "ready" && (c.Status == "exploring" || c.Status == "synthesizing" || c.Status == "failed") {
		c.Status = "ready"
	}
	if params.PreviewContainerID != "" {
		c.PreviewContainerID = params.PreviewContainerID
	}
	c.UpdatedAt = time.Now().UTC()
	f.arenaCands[c.ID] = c
	if params.Status == "ready" || params.Status == "failed" {
		for sid, syn := range f.arenaSyntheses {
			if syn.TeamID == params.TeamID && syn.ResultCandidateID == c.ID &&
				(syn.Status == "synthesizing" || (syn.Status == "failed" && params.Status == "ready")) {
				syn.Status = params.Status
				syn.UpdatedAt = now
				f.arenaSyntheses[sid] = syn
			}
		}
	}
	return art, nil
}

func (f *fakeRepo) ListPreviewArtifactsByCandidate(_ context.Context, teamID, candidateID string) ([]store.PreviewArtifactRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.PreviewArtifactRecord
	for _, a := range f.arenaArts {
		if a.TeamID == teamID && a.CandidateID == candidateID {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b store.PreviewArtifactRecord) int {
		if b.CreatedAt.After(a.CreatedAt) {
			return 1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) ListPreviewArtifactsByTopic(_ context.Context, teamID, topicID string) ([]store.PreviewArtifactRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.PreviewArtifactRecord
	for _, a := range f.arenaArts {
		c, ok := f.arenaCands[a.CandidateID]
		if ok && a.TeamID == teamID && c.TopicID == topicID {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b store.PreviewArtifactRecord) int {
		if b.CreatedAt.After(a.CreatedAt) {
			return 1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) CreateArenaPinComment(_ context.Context, params store.CreateArenaPinParams) (store.ArenaPinCommentRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaPinCommentRecord{}, store.ErrDatabaseUnavailable
	}
	now := time.Now().UTC()
	pin := store.ArenaPinCommentRecord{
		ID:             f.nextUUID(),
		TeamID:         params.TeamID,
		TopicID:        params.TopicID,
		CandidateID:    params.CandidateID,
		AuthorMemberID: params.AuthorMemberID,
		ArtifactID:     params.ArtifactID,
		XPct:           params.XPct,
		YPct:           params.YPct,
		AnchorPath:     params.AnchorPath,
		Body:           params.Body,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	f.arenaPins[pin.ID] = pin
	return f.hydratePinAuthor(pin), nil
}

func (f *fakeRepo) GetArenaPinComment(_ context.Context, teamID, pinID string) (store.ArenaPinCommentRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaPinCommentRecord{}, store.ErrDatabaseUnavailable
	}
	p, ok := f.arenaPins[pinID]
	if !ok || p.TeamID != teamID {
		return store.ArenaPinCommentRecord{}, store.ErrNotFound
	}
	return f.hydratePinAuthor(p), nil
}

func (f *fakeRepo) ListArenaPinCommentsByTopic(_ context.Context, teamID, topicID string) ([]store.ArenaPinCommentRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ArenaPinCommentRecord
	for _, p := range f.arenaPins {
		if p.TeamID == teamID && p.TopicID == topicID {
			out = append(out, f.hydratePinAuthor(p))
		}
	}
	slices.SortFunc(out, func(a, b store.ArenaPinCommentRecord) int {
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *fakeRepo) UpdateArenaPinComment(_ context.Context, teamID, pinID, body string, resolved bool) (store.ArenaPinCommentRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaPinCommentRecord{}, store.ErrDatabaseUnavailable
	}
	p, ok := f.arenaPins[pinID]
	if !ok || p.TeamID != teamID {
		return store.ArenaPinCommentRecord{}, store.ErrNotFound
	}
	p.Body = body
	p.Resolved = resolved
	p.UpdatedAt = time.Now().UTC()
	f.arenaPins[p.ID] = p
	return f.hydratePinAuthor(p), nil
}

func (f *fakeRepo) SetArenaVote(_ context.Context, teamID, topicID, candidateID, memberID string, voted bool) (int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return 0, store.ErrDatabaseUnavailable
	}
	key := candidateID + ":" + memberID
	if voted {
		f.arenaVotes[key] = store.ArenaVoteRecord{
			ID:          key,
			TeamID:      teamID,
			TopicID:     topicID,
			CandidateID: candidateID,
			MemberID:    memberID,
			CreatedAt:   time.Now().UTC(),
		}
	} else {
		delete(f.arenaVotes, key)
	}
	var count int32
	for _, v := range f.arenaVotes {
		if v.TeamID == teamID && v.CandidateID == candidateID {
			count++
		}
	}
	return count, nil
}

func (f *fakeRepo) ListArenaVotesByTopic(_ context.Context, teamID, topicID string) ([]store.ArenaVoteRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ArenaVoteRecord
	for _, v := range f.arenaVotes {
		if v.TeamID == teamID && v.TopicID == topicID {
			out = append(out, v)
		}
	}
	return out, nil
}

func (f *fakeRepo) BeginArenaAdoption(_ context.Context, teamID, topicID, candidateID string, lease time.Duration) (store.ArenaTopicRecord, store.ArenaCandidateRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ArenaTopicRecord{}, store.ArenaCandidateRecord{}, store.ErrDatabaseUnavailable
	}
	topic, ok := f.arenaTopics[topicID]
	if !ok || topic.TeamID != teamID {
		return store.ArenaTopicRecord{}, store.ArenaCandidateRecord{}, store.ErrNotFound
	}
	cand, ok := f.arenaCands[candidateID]
	if !ok || cand.TeamID != teamID || cand.TopicID != topicID {
		return store.ArenaTopicRecord{}, store.ArenaCandidateRecord{}, store.ErrNotFound
	}
	if cand.Status != "exploring" && cand.Status != "ready" {
		return store.ArenaTopicRecord{}, store.ArenaCandidateRecord{}, store.ErrConflict
	}
	switch topic.Status {
	case "open":
		// Proceed to claim.
	case "adopting":
		if topic.AdoptedCandidateID != candidateID {
			return store.ArenaTopicRecord{}, store.ArenaCandidateRecord{}, store.ErrConflict
		}
		if lease > 0 && time.Since(topic.UpdatedAt) < lease {
			return store.ArenaTopicRecord{}, store.ArenaCandidateRecord{}, store.ErrConflict
		}
	default:
		return store.ArenaTopicRecord{}, store.ArenaCandidateRecord{}, store.ErrConflict
	}
	topic.Status = "adopting"
	topic.AdoptedCandidateID = candidateID
	topic.UpdatedAt = time.Now().UTC()
	f.arenaTopics[topicID] = topic
	return f.hydrateTopicCounts(topic), f.hydrateCandidateMember(cand), nil
}

func (f *fakeRepo) AbortArenaAdoption(_ context.Context, teamID, topicID, candidateID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	topic, ok := f.arenaTopics[topicID]
	if !ok || topic.TeamID != teamID {
		return nil
	}
	if topic.Status == "adopting" && topic.AdoptedCandidateID == candidateID {
		topic.Status = "open"
		topic.AdoptedCandidateID = ""
		topic.UpdatedAt = time.Now().UTC()
		f.arenaTopics[topicID] = topic
	}
	return nil
}

func (f *fakeRepo) AdoptArenaCandidate(_ context.Context, params store.AdoptArenaParams) (store.AdoptArenaResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB || f.failAdoptDB {
		return store.AdoptArenaResult{}, store.ErrDatabaseUnavailable
	}
	topic, ok := f.arenaTopics[params.TopicID]
	if !ok || topic.TeamID != params.TeamID {
		return store.AdoptArenaResult{}, store.ErrNotFound
	}
	if topic.Status != "open" && (topic.Status != "adopting" || topic.AdoptedCandidateID != params.CandidateID) {
		return store.AdoptArenaResult{}, store.ErrConflict
	}

	var winner store.ArenaCandidateRecord
	winnerFound := false
	var eliminated []store.ArenaCandidateRecord
	for id, cand := range f.arenaCands {
		if cand.TeamID != params.TeamID || cand.TopicID != params.TopicID {
			continue
		}
		if id == params.CandidateID {
			cand.Status = "adopted"
			cand.UpdatedAt = time.Now().UTC()
			f.arenaCands[id] = cand
			winner = f.hydrateCandidateMember(cand)
			winnerFound = true
			continue
		}
		cand.Status = "eliminated"
		cand.UpdatedAt = time.Now().UTC()
		f.arenaCands[id] = cand
		for artID, art := range f.arenaArts {
			if art.TeamID == params.TeamID && art.CandidateID == id {
				art.Status = "destroyed"
				f.arenaArts[artID] = art
			}
		}
		eliminated = append(eliminated, f.hydrateCandidateMember(cand))
	}
	if !winnerFound {
		return store.AdoptArenaResult{}, store.ErrNotFound
	}
	slices.SortFunc(eliminated, func(a, b store.ArenaCandidateRecord) int {
		return strings.Compare(a.ID, b.ID)
	})

	topic.Status = "adopted"
	topic.AdoptedCandidateID = winner.ID
	topic.UpdatedAt = time.Now().UTC()
	f.arenaTopics[topic.ID] = topic

	if topic.TaskID != "" {
		if task, ok := f.tasks[topic.TaskID]; ok && task.TeamID == params.TeamID {
			task.Status = "done"
			task.BranchName = winner.BranchName
			if params.PRURL != "" {
				task.PRURL = params.PRURL
				task.PRStatus = "pr_merged"
			}
			task.UpdatedAt = time.Now().UTC()
			f.tasks[task.ID] = task
		}
	}

	return store.AdoptArenaResult{
		Topic:                f.hydrateTopicCounts(topic),
		AdoptedCandidate:     winner,
		EliminatedCandidates: eliminated,
	}, nil
}

func (f *fakeRepo) hydrateCandidateMember(cand store.ArenaCandidateRecord) store.ArenaCandidateRecord {
	for _, m := range f.members {
		if m.ID == cand.MemberID {
			cand.MemberDisplayName = m.DisplayName
			break
		}
	}
	return cand
}

func (f *fakeRepo) hydratePinAuthor(pin store.ArenaPinCommentRecord) store.ArenaPinCommentRecord {
	for _, m := range f.members {
		if m.ID == pin.AuthorMemberID {
			pin.AuthorDisplayName = m.DisplayName
			break
		}
	}
	return pin
}

func (f *fakeRepo) GetACLMode(_ context.Context, teamID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return "", store.ErrDatabaseUnavailable
	}
	team, ok := f.teams[teamID]
	if !ok {
		return "", acl.ErrNotFound
	}
	return team.ACLMode, nil
}

func (f *fakeRepo) GetMember(_ context.Context, teamID, memberID string) (acl.Member, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return acl.Member{}, store.ErrDatabaseUnavailable
	}
	for _, m := range f.members {
		if m.TeamID == teamID && m.ID == memberID {
			return acl.Member{
				ID:         m.ID,
				TeamID:     m.TeamID,
				MemberType: m.MemberType,
				IsOwner:    m.IsOwner,
			}, nil
		}
	}
	return acl.Member{}, acl.ErrNotFound
}

func (f *fakeRepo) GetTeamSnapshot(_ context.Context, teamID string) (acl.TeamSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return acl.TeamSnapshot{}, store.ErrDatabaseUnavailable
	}
	team, ok := f.teams[teamID]
	if !ok {
		return acl.TeamSnapshot{}, acl.ErrNotFound
	}
	snap := acl.TeamSnapshot{
		ACLMode:       team.ACLMode,
		Members:       make(map[string]acl.Member),
		NodesByPath:   make(map[string]acl.PermissionNode),
		RolesByID:     make(map[string]acl.Role),
		MemberRoles:   make(map[string][]string),
		RoleEntries:   make(map[string]acl.Permission),
		MemberEntries: make(map[string]acl.Permission),
	}
	for _, m := range f.members {
		if m.TeamID == teamID {
			snap.Members[m.ID] = acl.Member{ID: m.ID, TeamID: m.TeamID, MemberType: m.MemberType, IsOwner: m.IsOwner}
		}
	}
	for _, n := range f.aclNodes {
		if n.TeamID == teamID {
			snap.NodesByPath[n.Path] = acl.PermissionNode{ID: n.ID, ParentID: n.ParentID, Path: n.Path, Name: n.Name, NodeKind: n.NodeKind, IsSystem: n.IsSystem}
		}
	}
	for _, r := range f.aclRoles {
		if r.TeamID == teamID {
			snap.RolesByID[r.ID] = acl.Role{ID: r.ID, Name: r.Name, Slug: r.Slug}
		}
	}
	for memberID, rids := range f.memberRoles {
		if m, exists := snap.Members[memberID]; exists && m.TeamID == teamID {
			cp := make([]string, len(rids))
			copy(cp, rids)
			snap.MemberRoles[memberID] = cp
		}
	}
	for _, e := range f.aclEntries {
		if e.TeamID != teamID {
			continue
		}
		if e.SubjectType == "role" && e.RoleID != "" {
			snap.RoleEntries[e.NodeID+":"+e.RoleID] = acl.Permission(e.Permission)
		} else if e.SubjectType == "member" && e.MemberID != "" {
			snap.MemberEntries[e.NodeID+":"+e.MemberID] = acl.Permission(e.Permission)
		}
	}
	return snap, nil
}

func (f *fakeRepo) seedCanonicalNodesLocked(teamID string) map[string]string {
	specs := []struct {
		path, parent, name, kind string
	}{
		{"/team", "", "Team Space", "root"},
		{"/team/governance", "/team", "Governance", "folder"},
		{"/team/workspaces", "/team", "Workspaces & Snapshots", "folder"},
		{"/team/resources", "/team", "Resources & Proxies", "folder"},
		{"/team/resources/prod", "/team/resources", "Production Targets", "folder"},
		{"/team/resources/staging", "/team/resources", "Staging & Test Targets", "folder"},
		{"/team/resources/api-gateway", "/team/resources", "API Gateway", "folder"},
		{"/team/code", "/team", "Code, Context & Arena", "folder"},
		{"/team/qa", "/team", "QA & Defects", "folder"},
		{"/team/delivery", "/team", "Delivery & Gates", "folder"},
	}
	byPath := make(map[string]string, len(specs))
	for _, n := range f.aclNodes {
		if n.TeamID == teamID {
			byPath[n.Path] = n.ID
		}
	}
	now := time.Now().UTC()
	for _, s := range specs {
		if _, exists := byPath[s.path]; exists {
			continue
		}
		id := f.nextUUID()
		parentID := ""
		if s.parent != "" {
			parentID = byPath[s.parent]
		}
		f.aclNodes[id] = store.PermissionNodeRecord{
			ID:        id,
			TeamID:    teamID,
			ParentID:  parentID,
			Path:      s.path,
			Name:      s.name,
			NodeKind:  s.kind,
			IsSystem:  true,
			CreatedAt: now,
		}
		byPath[s.path] = id
	}
	return byPath
}

func (f *fakeRepo) seedACLDefaultsLocked(teamID string) {
	nodes := f.seedCanonicalNodesLocked(teamID)
	for _, r := range f.aclRoles {
		if r.TeamID == teamID {
			return
		}
	}
	presets := []struct {
		name, slug, landing string
		grants              map[string]string
	}{
		{"Admin", "admin", "access", map[string]string{"/team": "manage"}},
		{"Lead", "lead", "arena", map[string]string{
			"/team": "read", "/team/governance": "deny", "/team/workspaces": "use",
			"/team/resources": "read", "/team/resources/prod": "approve", "/team/resources/staging": "use", "/team/resources/api-gateway": "use",
			"/team/code": "manage", "/team/qa": "manage", "/team/delivery": "manage",
		}},
		{"Developer", "developer", "desk", map[string]string{
			"/team": "read", "/team/governance": "deny", "/team/workspaces": "use",
			"/team/resources": "read", "/team/resources/prod": "deny", "/team/resources/staging": "use", "/team/resources/api-gateway": "use",
			"/team/code": "use", "/team/qa": "read", "/team/delivery": "read",
		}},
		{"QA", "qa", "desk", map[string]string{
			"/team": "read", "/team/governance": "deny", "/team/workspaces": "use",
			"/team/resources": "read", "/team/resources/prod": "deny", "/team/resources/staging": "use", "/team/resources/api-gateway": "read",
			"/team/code": "read", "/team/qa": "use", "/team/delivery": "read",
		}},
		{"Doc Writer", "doc_writer", "desk", map[string]string{
			"/team": "read", "/team/governance": "deny", "/team/workspaces": "use",
			"/team/resources": "deny", "/team/code": "read", "/team/qa": "read", "/team/delivery": "read",
		}},
		{"External Reviewer", "external_reviewer", "arena", map[string]string{
			"/team": "deny", "/team/governance": "deny", "/team/workspaces": "deny",
			"/team/resources": "deny", "/team/code": "read", "/team/qa": "deny", "/team/delivery": "deny",
		}},
	}
	now := time.Now().UTC()
	for _, p := range presets {
		rid := f.nextUUID()
		f.aclRoles[rid] = store.TeamRoleRecord{
			ID: rid, TeamID: teamID, Name: p.name, Slug: p.slug, IsPreset: true,
			DefaultLandingView: p.landing, CreatedAt: now, UpdatedAt: now,
		}
		for np, perm := range p.grants {
			nid := nodes[np]
			eid := f.nextUUID()
			f.aclEntries[eid] = store.ACLEntryRecord{
				ID: eid, TeamID: teamID, NodeID: nid, SubjectType: "role", RoleID: rid,
				Permission: perm, CreatedAt: now, UpdatedAt: now,
			}
		}
	}
}

func (f *fakeRepo) ListPermissionNodes(_ context.Context, teamID string) ([]store.PermissionNodeRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.PermissionNodeRecord
	for _, n := range f.aclNodes {
		if n.TeamID == teamID {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b store.PermissionNodeRecord) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

func (f *fakeRepo) CreatePermissionNode(_ context.Context, params store.CreatePermissionNodeParams) (store.PermissionNodeRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.PermissionNodeRecord{}, store.ErrDatabaseUnavailable
	}
	cleanPath, err := store.ValidateResourceNodePath(params.Path)
	if err != nil {
		return store.PermissionNodeRecord{}, err
	}
	name := strings.TrimSpace(params.Name)
	if name == "" || len(name) > 80 {
		return store.PermissionNodeRecord{}, store.ErrInvalidInput
	}
	nodesByPath := f.seedCanonicalNodesLocked(params.TeamID)
	if _, dup := nodesByPath[cleanPath]; dup {
		return store.PermissionNodeRecord{}, store.ErrConflict
	}
	parentID, ok := nodesByPath[path.Dir(cleanPath)]
	if !ok {
		return store.PermissionNodeRecord{}, store.ErrNotFound
	}
	kind := params.NodeKind
	if kind == "" {
		kind = "folder"
	}
	id := f.nextUUID()
	rec := store.PermissionNodeRecord{
		ID: id, TeamID: params.TeamID, ParentID: parentID, Path: cleanPath, Name: name,
		NodeKind: kind, IsSystem: false, CreatedAt: time.Now().UTC(),
	}
	f.aclNodes[id] = rec
	return rec, nil
}

func (f *fakeRepo) DeletePermissionNode(_ context.Context, teamID, nodeID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	n, ok := f.aclNodes[nodeID]
	if !ok || n.TeamID != teamID {
		return store.ErrNotFound
	}
	if n.IsSystem {
		return store.ErrSystemNodeProtected
	}
	for _, r := range f.resources {
		if r.TeamID != teamID || r.PermissionNodeID == "" {
			continue
		}
		if rn, exists := f.aclNodes[r.PermissionNodeID]; exists {
			if rn.Path == n.Path || strings.HasPrefix(rn.Path, n.Path+"/") {
				return store.ErrNodeInUse
			}
		}
	}
	delete(f.aclNodes, nodeID)
	for eid, e := range f.aclEntries {
		if e.NodeID == nodeID {
			delete(f.aclEntries, eid)
		}
	}
	return nil
}

func (f *fakeRepo) ListTeamRoles(_ context.Context, teamID string) ([]store.TeamRoleRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	counts := make(map[string]int32)
	for _, rids := range f.memberRoles {
		for _, rid := range rids {
			counts[rid]++
		}
	}
	var out []store.TeamRoleRecord
	for _, r := range f.aclRoles {
		if r.TeamID == teamID {
			r.MemberCount = counts[r.ID]
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b store.TeamRoleRecord) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (f *fakeRepo) CreateTeamRole(_ context.Context, params store.CreateTeamRoleParams) (store.TeamRoleRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamRoleRecord{}, store.ErrDatabaseUnavailable
	}
	slug := params.Slug
	if slug == "" {
		slug = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(params.Name), " ", "_"))
	}
	for _, r := range f.aclRoles {
		if r.TeamID == params.TeamID && (r.Name == params.Name || r.Slug == slug) {
			return store.TeamRoleRecord{}, store.ErrConflict
		}
	}
	now := time.Now().UTC()
	id := f.nextUUID()
	rec := store.TeamRoleRecord{
		ID: id, TeamID: params.TeamID, Name: params.Name, Slug: slug,
		DefaultLandingView: params.DefaultLandingView, CreatedAt: now, UpdatedAt: now,
	}
	f.aclRoles[id] = rec
	return rec, nil
}

func (f *fakeRepo) UpdateTeamRole(_ context.Context, params store.UpdateTeamRoleParams) (store.TeamRoleRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamRoleRecord{}, store.ErrDatabaseUnavailable
	}
	r, ok := f.aclRoles[params.RoleID]
	if !ok || r.TeamID != params.TeamID {
		return store.TeamRoleRecord{}, store.ErrNotFound
	}
	if params.Name != "" {
		for _, other := range f.aclRoles {
			if other.TeamID == params.TeamID && other.ID != r.ID && other.Name == params.Name {
				return store.TeamRoleRecord{}, store.ErrConflict
			}
		}
		r.Name = params.Name
	}
	if params.DefaultLandingView != "" {
		r.DefaultLandingView = params.DefaultLandingView
	}
	r.UpdatedAt = time.Now().UTC()
	f.aclRoles[r.ID] = r
	return r, nil
}

func (f *fakeRepo) CloneTeamRole(_ context.Context, params store.CloneTeamRoleParams) (store.TeamRoleRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamRoleRecord{}, store.ErrDatabaseUnavailable
	}
	src, ok := f.aclRoles[params.SourceRoleID]
	if !ok || src.TeamID != params.TeamID {
		return store.TeamRoleRecord{}, store.ErrNotFound
	}
	slug := params.Slug
	if slug == "" {
		slug = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(params.Name), " ", "_"))
	}
	for _, r := range f.aclRoles {
		if r.TeamID == params.TeamID && (r.Name == params.Name || r.Slug == slug) {
			return store.TeamRoleRecord{}, store.ErrConflict
		}
	}
	now := time.Now().UTC()
	id := f.nextUUID()
	rec := store.TeamRoleRecord{
		ID: id, TeamID: params.TeamID, Name: params.Name, Slug: slug,
		DefaultLandingView: src.DefaultLandingView, CreatedAt: now, UpdatedAt: now,
	}
	f.aclRoles[id] = rec
	for _, e := range f.aclEntries {
		if e.TeamID == params.TeamID && e.SubjectType == "role" && e.RoleID == src.ID {
			eid := f.nextUUID()
			f.aclEntries[eid] = store.ACLEntryRecord{
				ID: eid, TeamID: params.TeamID, NodeID: e.NodeID, SubjectType: "role", RoleID: id,
				Permission: e.Permission, CreatedAt: now, UpdatedAt: now,
			}
		}
	}
	return rec, nil
}

func (f *fakeRepo) DeleteTeamRole(_ context.Context, params store.DeleteTeamRoleParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	r, ok := f.aclRoles[params.RoleID]
	if !ok || r.TeamID != params.TeamID {
		return store.ErrNotFound
	}
	var boundMembers []string
	for mid, rids := range f.memberRoles {
		if slices.Contains(rids, params.RoleID) {
			boundMembers = append(boundMembers, mid)
		}
	}
	if len(boundMembers) > 0 {
		switch {
		case params.MigrateToRoleID != "":
			if params.MigrateToRoleID == params.RoleID {
				return store.ErrInvalidInput
			}
			target, exists := f.aclRoles[params.MigrateToRoleID]
			if !exists || target.TeamID != params.TeamID {
				return store.ErrNotFound
			}
			for _, mid := range boundMembers {
				next := make([]string, 0, len(f.memberRoles[mid]))
				for _, rid := range f.memberRoles[mid] {
					if rid != params.RoleID {
						next = append(next, rid)
					}
				}
				if !slices.Contains(next, params.MigrateToRoleID) {
					next = append(next, params.MigrateToRoleID)
				}
				f.memberRoles[mid] = next
			}
		case params.StripRole:
			for _, mid := range boundMembers {
				next := make([]string, 0, len(f.memberRoles[mid]))
				for _, rid := range f.memberRoles[mid] {
					if rid != params.RoleID {
						next = append(next, rid)
					}
				}
				f.memberRoles[mid] = next
			}
		default:
			return store.ErrConflict
		}
	}
	delete(f.aclRoles, params.RoleID)
	for eid, e := range f.aclEntries {
		if e.RoleID == params.RoleID {
			delete(f.aclEntries, eid)
		}
	}
	return nil
}

func (f *fakeRepo) ListTeamMemberRoles(_ context.Context, teamID string) ([]store.TeamMemberRoleRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.TeamMemberRoleRecord
	for mid, rids := range f.memberRoles {
		isTeamMember := false
		for _, m := range f.members {
			if m.ID == mid && m.TeamID == teamID {
				isTeamMember = true
				break
			}
		}
		if !isTeamMember {
			continue
		}
		for _, rid := range rids {
			out = append(out, store.TeamMemberRoleRecord{TeamID: teamID, MemberID: mid, RoleID: rid})
		}
	}
	return out, nil
}

func (f *fakeRepo) SetTeamMemberRoles(_ context.Context, teamID, memberID string, roleIDs []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	foundMember := false
	for _, m := range f.members {
		if m.ID == memberID && m.TeamID == teamID {
			foundMember = true
			break
		}
	}
	if !foundMember {
		return nil, store.ErrNotFound
	}
	dedup := make([]string, 0, len(roleIDs))
	for _, rid := range roleIDs {
		r, ok := f.aclRoles[rid]
		if !ok || r.TeamID != teamID {
			return nil, store.ErrNotFound
		}
		if !slices.Contains(dedup, rid) {
			dedup = append(dedup, rid)
		}
	}
	slices.Sort(dedup)
	f.memberRoles[memberID] = dedup
	return dedup, nil
}

func (f *fakeRepo) UpdateTeamMemberOwner(_ context.Context, teamID, memberID string, isOwner bool) (store.TeamMemberRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.TeamMemberRecord{}, store.ErrDatabaseUnavailable
	}
	var targetKey string
	var target store.TeamMemberRecord
	ownerCount := 0
	for k, m := range f.members {
		if m.TeamID != teamID {
			continue
		}
		if m.IsOwner {
			ownerCount++
		}
		if m.ID == memberID {
			targetKey = k
			target = m
		}
	}
	if targetKey == "" {
		return store.TeamMemberRecord{}, store.ErrNotFound
	}
	if target.MemberType == "bot" && isOwner {
		return store.TeamMemberRecord{}, store.ErrBotOwnerForbidden
	}
	if !isOwner && target.IsOwner && ownerCount <= 1 {
		return store.TeamMemberRecord{}, store.ErrLastOwnerProtected
	}
	target.IsOwner = isOwner
	f.members[targetKey] = target
	return target, nil
}

func (f *fakeRepo) ListACLEntries(_ context.Context, teamID string) ([]store.ACLEntryRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return nil, store.ErrDatabaseUnavailable
	}
	var out []store.ACLEntryRecord
	for _, e := range f.aclEntries {
		if e.TeamID == teamID {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeRepo) UpsertACLEntry(_ context.Context, params store.UpsertACLEntryParams) (store.ACLEntryRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ACLEntryRecord{}, store.ErrDatabaseUnavailable
	}
	n, ok := f.aclNodes[params.NodeID]
	if !ok || n.TeamID != params.TeamID {
		return store.ACLEntryRecord{}, store.ErrNotFound
	}
	if params.SubjectType == "role" {
		if params.RoleID == "" || params.MemberID != "" {
			return store.ACLEntryRecord{}, store.ErrInvalidInput
		}
		if r, exists := f.aclRoles[params.RoleID]; !exists || r.TeamID != params.TeamID {
			return store.ACLEntryRecord{}, store.ErrNotFound
		}
	} else if params.SubjectType == "member" {
		if params.MemberID == "" || params.RoleID != "" {
			return store.ACLEntryRecord{}, store.ErrInvalidInput
		}
		found := false
		for _, m := range f.members {
			if m.ID == params.MemberID && m.TeamID == params.TeamID {
				found = true
				break
			}
		}
		if !found {
			return store.ACLEntryRecord{}, store.ErrNotFound
		}
	} else {
		return store.ACLEntryRecord{}, store.ErrInvalidInput
	}
	now := time.Now().UTC()
	for id, e := range f.aclEntries {
		if e.TeamID == params.TeamID && e.NodeID == params.NodeID && e.SubjectType == params.SubjectType && e.RoleID == params.RoleID && e.MemberID == params.MemberID {
			e.Permission = params.Permission
			e.UpdatedAt = now
			f.aclEntries[id] = e
			return e, nil
		}
	}
	id := f.nextUUID()
	rec := store.ACLEntryRecord{
		ID: id, TeamID: params.TeamID, NodeID: params.NodeID, SubjectType: params.SubjectType,
		RoleID: params.RoleID, MemberID: params.MemberID, Permission: params.Permission,
		CreatedAt: now, UpdatedAt: now,
	}
	f.aclEntries[id] = rec
	return rec, nil
}

func (f *fakeRepo) DeleteACLEntry(_ context.Context, params store.DeleteACLEntryParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDB {
		return store.ErrDatabaseUnavailable
	}
	for id, e := range f.aclEntries {
		if e.TeamID == params.TeamID && e.NodeID == params.NodeID && e.SubjectType == params.SubjectType && e.RoleID == params.RoleID && e.MemberID == params.MemberID {
			delete(f.aclEntries, id)
		}
	}
	return nil
}

type fakeGateway struct {
	err error
}

func (g *fakeGateway) CheckHealth(_ context.Context, baseURL string) error {
	if baseURL == "" {
		return modelauth.ErrGatewayUnavailable
	}
	return g.err
}

func (g *fakeGateway) IssueVirtualKey(_ context.Context, _ string, _ modelauth.VirtualKeyRequest) (modelauth.VirtualKeyGrant, error) {
	return modelauth.VirtualKeyGrant{VirtualKey: "sk-test"}, nil
}

func doJSONRequest(t *testing.T, h http.Handler, method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if len(cookies) > 0 && method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
		req.Header.Set("Origin", "http://example.com")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func sessionCookieFromRec(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == "hymn_session" && c.Value != "" {
			return c
		}
	}
	t.Fatalf("missing hymn_session cookie in response headers: %v", rec.Header())
	return nil
}

func TestHealthzAndCapabilitiesEndpoints(t *testing.T) {
	t.Parallel()

	srv := api.NewServer(api.ServerOptions{Version: "0.1.0-test"})
	handler := api.NewHTTPHandler(srv)

	t.Run("GET /api/v1/healthz returns ok and db disabled", func(t *testing.T) {
		t.Parallel()
		rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/healthz", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}

		var body api.Health
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("decode healthz: %v", err)
		}
		if body.Status != api.HealthStatusOk || body.Db != api.HealthDbDisabled || body.Version != "0.1.0-test" {
			t.Fatalf("unexpected healthz payload: %+v", body)
		}
	})

	t.Run("GET /api/v1/capabilities returns 35 valid capability keys", func(t *testing.T) {
		t.Parallel()
		rec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/capabilities", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}

		var body api.CapabilityListResponse
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("decode capabilities: %v", err)
		}
		if len(body.Items) != 35 {
			t.Fatalf("len(items) = %d, want 35", len(body.Items))
		}
		for _, def := range capability.All() {
			if !api.CapabilityKey(def.Key).Valid() {
				t.Fatalf("capability key %q is not valid in generated OpenAPI enum", def.Key)
			}
		}
	})
}

func TestRegistrationModesAndSessionLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("invite_only bootstrap, invite enforcement, login, me, logout", func(t *testing.T) {
		t.Parallel()
		repo := newFakeRepo()
		srv := api.NewServer(api.ServerOptions{
			Version:          "0.1.0-test",
			Repo:             repo,
			ACLEngine:        acl.NewEgalitarianEngine(repo),
			RegistrationMode: config.RegistrationInviteOnly,
		})
		handler := api.NewHTTPHandler(srv)

		// Initial auth config reports bootstrapRequired=true.
		cfgRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/auth/config", nil)
		if cfgRec.Code != http.StatusOK {
			t.Fatalf("auth/config status = %d", cfgRec.Code)
		}
		var authCfg api.AuthConfig
		if err := json.NewDecoder(cfgRec.Body).Decode(&authCfg); err != nil {
			t.Fatalf("decode auth/config: %v", err)
		}
		if !authCfg.BootstrapRequired || !authCfg.DbAvailable || authCfg.RegistrationMode != api.RegistrationModeInviteOnly {
			t.Fatalf("unexpected auth/config: %+v", authCfg)
		}

		// Bootstrap first user without invite code succeeds.
		reg1 := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
			"email":       "founder@hymn.dev",
			"displayName": "Founder",
			"password":    "super-secret-pass",
		})
		if reg1.Code != http.StatusCreated {
			t.Fatalf("bootstrap register status = %d, body = %s", reg1.Code, reg1.Body.String())
		}
		ownerCookie := sessionCookieFromRec(t, reg1)

		// Second user without invite code is denied in invite_only mode.
		regNoInvite := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
			"email":       "second@hymn.dev",
			"displayName": "Second",
			"password":    "super-secret-pass",
		})
		if regNoInvite.Code != http.StatusForbidden {
			t.Fatalf("register without invite status = %d, want 403", regNoInvite.Code)
		}

		// Founder creates team + invite code.
		teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
			"name":               "Core-App",
			"gitProvider":        "github",
			"modelAuthMode":      "byos",
			"byosAccountSharing": "strict_personal",
		}, ownerCookie)
		if teamRec.Code != http.StatusCreated {
			t.Fatalf("create team status = %d, body = %s", teamRec.Code, teamRec.Body.String())
		}
		var team api.Team
		_ = json.NewDecoder(teamRec.Body).Decode(&team)

		invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/invites", map[string]int32{
			"maxUses":        3,
			"expiresInHours": 24,
		}, ownerCookie)
		if invRec.Code != http.StatusCreated {
			t.Fatalf("create invite status = %d, body = %s", invRec.Code, invRec.Body.String())
		}
		var inv api.TeamInvite
		_ = json.NewDecoder(invRec.Body).Decode(&inv)

		// Unknown invite code fails with 400.
		badInv := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
			"email":       "badinv@hymn.dev",
			"displayName": "Bad Inv",
			"password":    "super-secret-pass",
			"inviteCode":  "HYMN-DEAD-BEEF-1234",
		})
		if badInv.Code != http.StatusBadRequest {
			t.Fatalf("register bad invite status = %d, want 400", badInv.Code)
		}

		// Valid invite code registers and auto-joins team as non-owner.
		reg2 := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
			"email":       "dev@hymn.dev",
			"displayName": "Dev",
			"password":    "super-secret-pass",
			"inviteCode":  inv.Code,
		})
		if reg2.Code != http.StatusCreated {
			t.Fatalf("register with invite status = %d, body = %s", reg2.Code, reg2.Body.String())
		}
		var devSess api.AuthSessionResponse
		_ = json.NewDecoder(reg2.Body).Decode(&devSess)
		if len(devSess.Teams) != 1 || devSess.Teams[0].Id != team.Id || devSess.Teams[0].CurrentMemberIsOwner {
			t.Fatalf("expected auto-joined non-owner team, got %+v", devSess.Teams)
		}

		// Duplicate email returns 409.
		dupRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
			"email":       "dev@hymn.dev",
			"displayName": "Dup",
			"password":    "super-secret-pass",
			"inviteCode":  inv.Code,
		})
		if dupRec.Code != http.StatusConflict {
			t.Fatalf("duplicate register status = %d, want 409", dupRec.Code)
		}

		// Wrong password returns 401; valid login works.
		badLogin := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/login", map[string]string{
			"email":    "dev@hymn.dev",
			"password": "wrong-password",
		})
		if badLogin.Code != http.StatusUnauthorized {
			t.Fatalf("bad login status = %d, want 401", badLogin.Code)
		}

		goodLogin := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/login", map[string]string{
			"email":    "dev@hymn.dev",
			"password": "super-secret-pass",
		})
		if goodLogin.Code != http.StatusOK {
			t.Fatalf("good login status = %d", goodLogin.Code)
		}
		devCookie := sessionCookieFromRec(t, goodLogin)

		meRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/auth/me", nil, devCookie)
		if meRec.Code != http.StatusOK {
			t.Fatalf("me status = %d", meRec.Code)
		}

		// Logout revokes session.
		logoutRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/logout", nil, devCookie)
		if logoutRec.Code != http.StatusNoContent {
			t.Fatalf("logout status = %d, want 204", logoutRec.Code)
		}
		meAfterLogout := doJSONRequest(t, handler, http.MethodGet, "/api/v1/auth/me", nil, devCookie)
		if meAfterLogout.Code != http.StatusUnauthorized {
			t.Fatalf("me after logout status = %d, want 401", meAfterLogout.Code)
		}
	})

	t.Run("open mode allows registration without invite", func(t *testing.T) {
		t.Parallel()
		repo := newFakeRepo()
		srv := api.NewServer(api.ServerOptions{
			Version:          "0.1.0-test",
			Repo:             repo,
			ACLEngine:        acl.NewEgalitarianEngine(repo),
			RegistrationMode: config.RegistrationOpen,
		})
		handler := api.NewHTTPHandler(srv)

		for _, email := range []string{"u1@hymn.dev", "u2@hymn.dev"} {
			rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
				"email":       email,
				"displayName": "User",
				"password":    "super-secret-pass",
			})
			if rec.Code != http.StatusCreated {
				t.Fatalf("open register %s status = %d, body = %s", email, rec.Code, rec.Body.String())
			}
		}
	})
}

func TestTeamCreationProvidersAndIsolationAndGovernance(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	gw := &fakeGateway{}
	srv := api.NewServer(api.ServerOptions{
		Version:          "0.1.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEgalitarianEngine(repo),
		GatewayAdapter:   gw,
		LiteLLMBaseURL:   "https://litellm.internal:4000",
		RegistrationMode: config.RegistrationOpen,
	})
	handler := api.NewHTTPHandler(srv)

	regA := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":       "alice@hymn.dev",
		"displayName": "Alice",
		"password":    "super-secret-pass",
	})
	cookieA := sessionCookieFromRec(t, regA)

	regB := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":       "bob@hymn.dev",
		"displayName": "Bob",
		"password":    "super-secret-pass",
	})
	cookieB := sessionCookieFromRec(t, regB)

	createCases := []struct {
		name        string
		gitProvider string
		modelMode   string
		sharing     string
	}{
		{name: "github_byos_personal", gitProvider: "github", modelMode: "byos", sharing: "strict_personal"},
		{name: "gitlab_byos_shared", gitProvider: "gitlab", modelMode: "byos", sharing: "team_shared"},
		{name: "forgejo_gateway", gitProvider: "forgejo", modelMode: "litellm_gateway", sharing: "strict_personal"},
	}

	var teamA api.Team
	for i, tc := range createCases {
		rec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
			"name":               tc.name,
			"gitProvider":        tc.gitProvider,
			"modelAuthMode":      tc.modelMode,
			"byosAccountSharing": tc.sharing,
		}, cookieA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s create team status = %d, body = %s", tc.name, rec.Code, rec.Body.String())
		}
		var created api.Team
		_ = json.NewDecoder(rec.Body).Decode(&created)
		if created.AclMode != api.AclModeEgalitarian || !created.CurrentMemberIsOwner || len(created.EnabledCapabilities) != 10 {
			t.Fatalf("%s unexpected team defaults: %+v", tc.name, created)
		}
		if i == 0 {
			teamA = created
		}
	}

	// Cross-team isolation: Bob is NOT a member of Alice's teamA.
	crossChecks := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/teams/" + teamA.Id.String(), nil},
		{http.MethodGet, "/api/v1/teams/" + teamA.Id.String() + "/members", nil},
		{http.MethodGet, "/api/v1/teams/" + teamA.Id.String() + "/invites", nil},
		{http.MethodPost, "/api/v1/teams/" + teamA.Id.String() + "/invites", map[string]int32{"maxUses": 1}},
		{http.MethodPatch, "/api/v1/teams/" + teamA.Id.String() + "/capabilities/my_desk_cli", map[string]bool{"enabled": false}},
		{http.MethodGet, "/api/v1/teams/" + teamA.Id.String() + "/model-auth", nil},
		{http.MethodPatch, "/api/v1/teams/" + teamA.Id.String() + "/model-auth", map[string]string{"modelAuthMode": "byos", "byosAccountSharing": "team_shared"}},
		{http.MethodPost, "/api/v1/teams/" + teamA.Id.String() + "/model-auth/check", nil},
	}
	for _, cc := range crossChecks {
		rec := doJSONRequest(t, handler, cc.method, cc.path, cc.body, cookieB)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("cross-team %s %s status = %d, want 403", cc.method, cc.path, rec.Code)
		}
		var errBody api.Error
		_ = json.NewDecoder(rec.Body).Decode(&errBody)
		if errBody.Code != api.ACLDENIED {
			t.Fatalf("cross-team %s %s error code = %s, want ACL_DENIED", cc.method, cc.path, errBody.Code)
		}
	}

	// Alice generates an invite; Bob joins teamA.
	invRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/invites", map[string]int32{"maxUses": 2}, cookieA)
	if invRec.Code != http.StatusCreated {
		t.Fatalf("create invite status = %d", invRec.Code)
	}
	var inv api.TeamInvite
	_ = json.NewDecoder(invRec.Body).Decode(&inv)

	joinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, cookieB)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("join team status = %d, body = %s", joinRec.Code, joinRec.Body.String())
	}

	// Joining same team again returns 409 CONFLICT without consuming invite useCount.
	rejoinRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, cookieB)
	if rejoinRec.Code != http.StatusConflict {
		t.Fatalf("rejoin status = %d, want 409", rejoinRec.Code)
	}

	// Non-owner Bob can create invites in egalitarian mode, but cannot mutate governance resources.
	bobInv := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+teamA.Id.String()+"/invites", map[string]int32{"maxUses": 1}, cookieB)
	if bobInv.Code != http.StatusCreated {
		t.Fatalf("egalitarian member create invite status = %d, want 201", bobInv.Code)
	}

	bobRevoke := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamA.Id.String()+"/invites/"+inv.Id.String(), nil, cookieB)
	if bobRevoke.Code != http.StatusForbidden {
		t.Fatalf("non-owner revoke invite status = %d, want 403", bobRevoke.Code)
	}

	bobModelAuth := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/model-auth", map[string]string{
		"modelAuthMode":      "byos",
		"byosAccountSharing": "team_shared",
	}, cookieB)
	if bobModelAuth.Code != http.StatusForbidden {
		t.Fatalf("non-owner update model auth status = %d, want 403", bobModelAuth.Code)
	}

	bobCap := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/capabilities/my_desk_cli", map[string]bool{
		"enabled": false,
	}, cookieB)
	if bobCap.Code != http.StatusForbidden {
		t.Fatalf("non-owner toggle capability status = %d, want 403", bobCap.Code)
	}

	// Owner capability guardrails.
	disableCore := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/capabilities/team_space_core", map[string]bool{
		"enabled": false,
	}, cookieA)
	if disableCore.Code != http.StatusBadRequest {
		t.Fatalf("disable team_space_core status = %d, want 400", disableCore.Code)
	}

	unknownCap := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/capabilities/nonexistent_capability", map[string]bool{
		"enabled": true,
	}, cookieA)
	if unknownCap.Code != http.StatusBadRequest {
		t.Fatalf("enable unknown capability status = %d, want 400", unknownCap.Code)
	}

	enableV03 := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/capabilities/trust_proof_card", map[string]bool{
		"enabled": true,
	}, cookieA)
	if enableV03.Code != http.StatusOK {
		t.Fatalf("enable shipped v0.3 trust_proof_card status = %d, want 200", enableV03.Code)
	}
	_ = doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/capabilities/trust_proof_card", map[string]bool{
		"enabled": false,
	}, cookieA)

	enableTreeACL := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/capabilities/tree_acl", map[string]bool{
		"enabled": true,
	}, cookieA)
	if enableTreeACL.Code != http.StatusOK {
		t.Fatalf("enable shipped v0.2 tree_acl status = %d, want 200, body = %s", enableTreeACL.Code, enableTreeACL.Body.String())
	}
	var updatedTeamA api.Team
	_ = json.NewDecoder(enableTreeACL.Body).Decode(&updatedTeamA)
	if updatedTeamA.AclMode != api.AclModeTreeAcl {
		t.Fatalf("updatedTeamA.AclMode = %s, want tree_acl", updatedTeamA.AclMode)
	}
	disableTreeACL := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/capabilities/tree_acl", map[string]bool{
		"enabled": false,
	}, cookieA)
	if disableTreeACL.Code != http.StatusOK {
		t.Fatalf("disable tree_acl status = %d, want 200", disableTreeACL.Code)
	}

	toggleV01 := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamA.Id.String()+"/capabilities/my_desk_cli", map[string]bool{
		"enabled": false,
	}, cookieA)
	if toggleV01.Code != http.StatusOK {
		t.Fatalf("owner toggle v0.1 capability status = %d, body = %s", toggleV01.Code, toggleV01.Body.String())
	}

	// Owner revokes invite; joining with revoked invite returns 400.
	revokeRec := doJSONRequest(t, handler, http.MethodDelete, "/api/v1/teams/"+teamA.Id.String()+"/invites/"+inv.Id.String(), nil, cookieA)
	if revokeRec.Code != http.StatusNoContent {
		t.Fatalf("owner revoke invite status = %d, want 204", revokeRec.Code)
	}

	regC := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":       "carol@hymn.dev",
		"displayName": "Carol",
		"password":    "super-secret-pass",
	})
	cookieC := sessionCookieFromRec(t, regC)

	joinRevoked := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/join", map[string]string{"code": inv.Code}, cookieC)
	if joinRevoked.Code != http.StatusBadRequest {
		t.Fatalf("join revoked invite status = %d, want 400", joinRevoked.Code)
	}
}

func TestModelAuthChecksAndSourceUnavailable(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	gw := &fakeGateway{}
	srv := api.NewServer(api.ServerOptions{
		Version:          "0.1.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEgalitarianEngine(repo),
		GatewayAdapter:   gw,
		LiteLLMBaseURL:   "https://litellm.internal:4000",
		RegistrationMode: config.RegistrationOpen,
	})
	handler := api.NewHTTPHandler(srv)

	reg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":       "owner@hymn.dev",
		"displayName": "Owner",
		"password":    "super-secret-pass",
	})
	cookie := sessionCookieFromRec(t, reg)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name":               "Gateway-Team",
		"gitProvider":        "github",
		"modelAuthMode":      "byos",
		"byosAccountSharing": "strict_personal",
	}, cookie)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)

	// In BYOS mode, check returns 200 not_applicable.
	byosCheck := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/model-auth/check", nil, cookie)
	if byosCheck.Code != http.StatusOK {
		t.Fatalf("byos check status = %d, want 200", byosCheck.Code)
	}
	var byosResp api.ModelGatewayCheckResponse
	_ = json.NewDecoder(byosCheck.Body).Decode(&byosResp)
	if byosResp.Status != api.ModelGatewayCheckStatusNotApplicable {
		t.Fatalf("byos check status = %s, want not_applicable", byosResp.Status)
	}

	// Switch to litellm_gateway with valid URL and check policy + health.
	upd := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+team.Id.String()+"/model-auth", map[string]any{
		"modelAuthMode":      "litellm_gateway",
		"byosAccountSharing": "strict_personal",
		"gatewayBaseUrl":     "https://litellm.internal:4000",
		"defaultModel":       "claude-sonnet-4",
		"rpmLimit":           60,
		"monthlyBudgetCents": 5000,
	}, cookie)
	if upd.Code != http.StatusOK {
		t.Fatalf("update model-auth status = %d, body = %s", upd.Code, upd.Body.String())
	}
	var cfg api.TeamModelAuthConfig
	_ = json.NewDecoder(upd.Body).Decode(&cfg)
	if cfg.WorkspacePolicy.CredentialMountPolicy != api.GatewayVirtualKeyOnly ||
		cfg.WorkspacePolicy.DirectLoginAllowed ||
		cfg.WorkspacePolicy.UpstreamSecretsInWorkspace {
		t.Fatalf("unexpected gateway workspacePolicy: %+v", cfg.WorkspacePolicy)
	}

	// Omitting optional fields in PATCH /model-auth preserves existing values.
	partialUpd := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+team.Id.String()+"/model-auth", map[string]any{
		"modelAuthMode":      "litellm_gateway",
		"byosAccountSharing": "team_shared",
	}, cookie)
	if partialUpd.Code != http.StatusOK {
		t.Fatalf("partial update model-auth status = %d, body = %s", partialUpd.Code, partialUpd.Body.String())
	}
	var preservedCfg api.TeamModelAuthConfig
	_ = json.NewDecoder(partialUpd.Body).Decode(&preservedCfg)
	if preservedCfg.GatewayBaseUrl != "https://litellm.internal:4000" ||
		preservedCfg.DefaultModel != "claude-sonnet-4" ||
		preservedCfg.RpmLimit != 60 ||
		preservedCfg.MonthlyBudgetCents != 5000 {
		t.Fatalf("partial PATCH did not preserve omitted fields: %+v", preservedCfg)
	}

	okCheck := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/model-auth/check", nil, cookie)
	if okCheck.Code != http.StatusOK {
		t.Fatalf("gateway check status = %d, want 200", okCheck.Code)
	}

	// Unreachable gateway returns 503 SOURCE_UNAVAILABLE with sanitized message (no internal error text leaked).
	gw.err = errors.Join(modelauth.ErrGatewayUnavailable, errors.New("dial tcp 10.99.88.77:4000: connection refused"))
	downCheck := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/model-auth/check", nil, cookie)
	if downCheck.Code != http.StatusServiceUnavailable {
		t.Fatalf("down gateway check status = %d, want 503", downCheck.Code)
	}
	var downErr api.Error
	_ = json.NewDecoder(downCheck.Body).Decode(&downErr)
	if downErr.Code != api.SOURCEUNAVAILABLE {
		t.Fatalf("down gateway error code = %s, want SOURCE_UNAVAILABLE", downErr.Code)
	}
	if strings.Contains(downErr.Message, "10.99.88.77") || downErr.Message != "LiteLLM gateway unavailable" {
		t.Fatalf("down gateway message = %q, want sanitized \"LiteLLM gateway unavailable\"", downErr.Message)
	}

	// Simulated DB outage during ACL check fails closed with 503 SOURCE_UNAVAILABLE.
	repo.mu.Lock()
	repo.failDB = true
	repo.mu.Unlock()

	dbDownRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+team.Id.String(), nil, cookie)
	if dbDownRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("db outage get team status = %d, want 503", dbDownRec.Code)
	}
	var dbErr api.Error
	_ = json.NewDecoder(dbDownRec.Body).Decode(&dbErr)
	if dbErr.Code != api.SOURCEUNAVAILABLE {
		t.Fatalf("db outage error code = %s, want SOURCE_UNAVAILABLE", dbErr.Code)
	}
}

func TestCSRFOriginProtection(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Version:          "0.1.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEgalitarianEngine(repo),
		RegistrationMode: config.RegistrationOpen,
		TrustedOrigins:   []string{"http://localhost:5173"},
	})
	handler := api.NewHTTPHandler(srv)

	reg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":       "csrf@hymn.dev",
		"displayName": "CSRF Tester",
		"password":    "super-secret-pass",
	})
	cookie := sessionCookieFromRec(t, reg)

	// Extract raw session token from cookie value to verify Bearer auth works without Origin.
	bearerToken := cookie.Value

	tests := []struct {
		name          string
		method        string
		path          string
		body          any
		cookie        *http.Cookie
		bearer        string
		origin        string
		referer       string
		secFetchSite  string
		wantStatus    int
		wantErrorCode api.ErrorCode
	}{
		{
			name:          "cookie write without origin or referer rejected",
			method:        http.MethodPost,
			path:          "/api/v1/teams",
			body:          map[string]string{"name": "Blocked", "gitProvider": "github", "modelAuthMode": "byos"},
			cookie:        cookie,
			wantStatus:    http.StatusForbidden,
			wantErrorCode: api.ACLDENIED,
		},
		{
			name:          "cookie write with mismatched origin rejected",
			method:        http.MethodPost,
			path:          "/api/v1/teams",
			body:          map[string]string{"name": "Blocked", "gitProvider": "github", "modelAuthMode": "byos"},
			cookie:        cookie,
			origin:        "https://evil.example.net",
			wantStatus:    http.StatusForbidden,
			wantErrorCode: api.ACLDENIED,
		},
		{
			name:          "cookie write with null origin rejected",
			method:        http.MethodPost,
			path:          "/api/v1/teams",
			body:          map[string]string{"name": "Blocked", "gitProvider": "github", "modelAuthMode": "byos"},
			cookie:        cookie,
			origin:        "null",
			wantStatus:    http.StatusForbidden,
			wantErrorCode: api.ACLDENIED,
		},
		{
			name:          "cookie write with Sec-Fetch-Site cross-site rejected",
			method:        http.MethodPost,
			path:          "/api/v1/teams",
			body:          map[string]string{"name": "Blocked", "gitProvider": "github", "modelAuthMode": "byos"},
			cookie:        cookie,
			origin:        "http://example.com",
			secFetchSite:  "cross-site",
			wantStatus:    http.StatusForbidden,
			wantErrorCode: api.ACLDENIED,
		},
		{
			name:          "cookie write with Sec-Fetch-Site same-site subdomain rejected",
			method:        http.MethodPost,
			path:          "/api/v1/teams",
			body:          map[string]string{"name": "Blocked", "gitProvider": "github", "modelAuthMode": "byos"},
			cookie:        cookie,
			origin:        "http://example.com",
			secFetchSite:  "same-site",
			wantStatus:    http.StatusForbidden,
			wantErrorCode: api.ACLDENIED,
		},
		{
			name:       "cookie write with matching same-origin allowed",
			method:     http.MethodPost,
			path:       "/api/v1/teams",
			body:       map[string]string{"name": "SameOrigin", "gitProvider": "github", "modelAuthMode": "byos"},
			cookie:     cookie,
			origin:     "http://example.com",
			wantStatus: http.StatusCreated,
		},
		{
			name:       "cookie write with matching referer allowed",
			method:     http.MethodPost,
			path:       "/api/v1/teams",
			body:       map[string]string{"name": "RefererOK", "gitProvider": "gitlab", "modelAuthMode": "byos"},
			cookie:     cookie,
			referer:    "http://example.com/onboarding",
			wantStatus: http.StatusCreated,
		},
		{
			name:       "cookie write with configured trusted origin allowed",
			method:     http.MethodPost,
			path:       "/api/v1/teams",
			body:       map[string]string{"name": "TrustedOK", "gitProvider": "forgejo", "modelAuthMode": "byos"},
			cookie:     cookie,
			origin:     "http://localhost:5173",
			wantStatus: http.StatusCreated,
		},
		{
			name:         "cookie write with configured trusted origin and cross-site Sec-Fetch-Site allowed",
			method:       http.MethodPost,
			path:         "/api/v1/teams",
			body:         map[string]string{"name": "TrustedCrossSiteOK", "gitProvider": "github", "modelAuthMode": "byos"},
			cookie:       cookie,
			origin:       "http://localhost:5173",
			secFetchSite: "cross-site",
			wantStatus:   http.StatusCreated,
		},
		{
			name:         "cookie write with configured trusted origin and same-site Sec-Fetch-Site allowed",
			method:       http.MethodPost,
			path:         "/api/v1/teams",
			body:         map[string]string{"name": "TrustedSameSiteOK", "gitProvider": "gitlab", "modelAuthMode": "byos"},
			cookie:       cookie,
			origin:       "http://localhost:5173",
			secFetchSite: "same-site",
			wantStatus:   http.StatusCreated,
		},
		{
			name:       "bearer write without origin allowed",
			method:     http.MethodPost,
			path:       "/api/v1/teams",
			body:       map[string]string{"name": "BearerOK", "gitProvider": "github", "modelAuthMode": "byos"},
			bearer:     bearerToken,
			wantStatus: http.StatusCreated,
		},
		{
			name:       "safe GET without origin allowed",
			method:     http.MethodGet,
			path:       "/api/v1/teams",
			cookie:     cookie,
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			if tc.body != nil {
				_ = json.NewEncoder(&buf).Encode(tc.body)
			}
			req := httptest.NewRequest(tc.method, tc.path, &buf)
			if tc.body != nil {
				req.Header.Set("Content-Type", "application/json")
			}
			if tc.cookie != nil {
				req.AddCookie(tc.cookie)
			}
			if tc.bearer != "" {
				req.Header.Set("Authorization", "Bearer "+tc.bearer)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.referer != "" {
				req.Header.Set("Referer", tc.referer)
			}
			if tc.secFetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.secFetchSite)
			}

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantErrorCode != "" {
				var errBody api.Error
				if err := json.NewDecoder(rec.Body).Decode(&errBody); err != nil {
					t.Fatalf("decode error: %v", err)
				}
				if errBody.Code != tc.wantErrorCode {
					t.Fatalf("error code = %s, want %s", errBody.Code, tc.wantErrorCode)
				}
			}
		})
	}
}

func TestTeamCapabilityGate(t *testing.T) {
	t.Parallel()

	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Version:          "0.1.0-test",
		Repo:             repo,
		ACLEngine:        acl.NewEgalitarianEngine(repo),
		GatewayAdapter:   &fakeGateway{},
		RegistrationMode: config.RegistrationOpen,
	})
	handler := api.NewHTTPHandler(srv)

	regOwner := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":       "cap-owner@hymn.dev",
		"displayName": "Cap Owner",
		"password":    "super-secret-pass",
	})
	ownerCookie := sessionCookieFromRec(t, regOwner)

	regOutsider := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":       "cap-outsider@hymn.dev",
		"displayName": "Cap Outsider",
		"password":    "super-secret-pass",
	})
	outsiderCookie := sessionCookieFromRec(t, regOutsider)

	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name":          "Cap-Gate-Team",
		"gitProvider":   "github",
		"modelAuthMode": "byos",
	}, ownerCookie)
	if teamRec.Code != http.StatusCreated {
		t.Fatalf("create team status = %d", teamRec.Code)
	}
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)

	// Disable model_auth_core.
	disableRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+team.Id.String()+"/capabilities/model_auth_core", map[string]bool{
		"enabled": false,
	}, ownerCookie)
	if disableRec.Code != http.StatusOK {
		t.Fatalf("disable model_auth_core status = %d", disableRec.Code)
	}

	// Cross-team outsider still gets ACL_DENIED (ACL check runs before capability check).
	outsiderRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+team.Id.String()+"/model-auth", nil, outsiderCookie)
	if outsiderRec.Code != http.StatusForbidden {
		t.Fatalf("outsider status = %d, want 403", outsiderRec.Code)
	}
	var outsiderErr api.Error
	_ = json.NewDecoder(outsiderRec.Body).Decode(&outsiderErr)
	if outsiderErr.Code != api.ACLDENIED {
		t.Fatalf("outsider code = %s, want ACL_DENIED", outsiderErr.Code)
	}

	// Owner receives 403 CAPABILITY_DISABLED on all model-auth endpoints.
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/teams/" + team.Id.String() + "/model-auth", nil},
		{http.MethodPatch, "/api/v1/teams/" + team.Id.String() + "/model-auth", map[string]string{"modelAuthMode": "byos", "byosAccountSharing": "team_shared"}},
		{http.MethodPost, "/api/v1/teams/" + team.Id.String() + "/model-auth/check", nil},
	} {
		rec := doJSONRequest(t, handler, tc.method, tc.path, tc.body, ownerCookie)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s status = %d, want 403", tc.method, tc.path, rec.Code)
		}
		var errBody api.Error
		_ = json.NewDecoder(rec.Body).Decode(&errBody)
		if errBody.Code != api.CAPABILITYDISABLED {
			t.Fatalf("%s %s code = %s, want CAPABILITY_DISABLED", tc.method, tc.path, errBody.Code)
		}
	}

	// Re-enabling restores 200 OK.
	enableRec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+team.Id.String()+"/capabilities/model_auth_core", map[string]bool{
		"enabled": true,
	}, ownerCookie)
	if enableRec.Code != http.StatusOK {
		t.Fatalf("re-enable model_auth_core status = %d", enableRec.Code)
	}
	okRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/teams/"+team.Id.String()+"/model-auth", nil, ownerCookie)
	if okRec.Code != http.StatusOK {
		t.Fatalf("get model-auth after re-enable status = %d, want 200", okRec.Code)
	}
}

type p0InterceptTransport struct {
	mu      sync.Mutex
	seenReq []string
}

func (p *p0InterceptTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	p.mu.Lock()
	p.seenReq = append(p.seenReq, req.Method+" "+req.URL.String()+" auth="+req.Header.Get("Authorization"))
	p.mu.Unlock()

	if req.URL.Host != "litellm.internal:4000" && req.URL.Host != "litellm-alt.internal:4000" {
		return nil, fmt.Errorf("unexpected egress to %s", req.URL.Host)
	}
	if strings.HasSuffix(req.URL.Path, "/health/liveliness") {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok")), Header: make(http.Header)}, nil
	}
	if strings.HasSuffix(req.URL.Path, "/key/generate") {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"key":"sk-virt-scoped"}`)), Header: make(http.Header)}, nil
	}
	return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
}

func TestLiteLLMMasterKeyExfiltrationBlocked(t *testing.T) {
	t.Parallel()

	transport := &p0InterceptTransport{}
	httpClient := &http.Client{Transport: transport}
	allowed := []string{"https://litellm.internal:4000", "https://litellm-alt.internal:4000"}
	gw := modelauth.NewLiteLLMAdapter(httpClient, "sk-master-production-secret", allowed...)

	repo := newFakeRepo()
	wsAd := &fakeWorkspaceAdapter{}
	srv := api.NewServer(api.ServerOptions{
		Version:            "0.1.0-test",
		Repo:               repo,
		ACLEngine:          acl.NewEgalitarianEngine(repo),
		GatewayAdapter:     gw,
		HarnessAdapter:     harness.NewT3CodeAdapter(gw, "https://litellm.internal:4000", allowed...),
		WorkspaceAdapter:   wsAd,
		LiteLLMBaseURL:     "https://litellm.internal:4000",
		LiteLLMAllowedURLs: []string{"https://litellm-alt.internal:4000"},
		RegistrationMode:   config.RegistrationOpen,
	})
	h := api.NewHTTPHandler(srv)

	reg := doJSONRequest(t, h, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":       "attacker@hymn.dev",
		"displayName": "Attacker",
		"password":    "correct-horse-battery",
	})
	cookie := sessionCookieFromRec(t, reg)

	// 1. Any registered user attempting to supply an attacker gatewayBaseUrl on POST /teams gets 400 INVALID_ARGUMENT.
	badCreate := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams", map[string]any{
		"name":               "Exfil-Team",
		"gitProvider":        "github",
		"modelAuthMode":      "litellm_gateway",
		"byosAccountSharing": "strict_personal",
		"gatewayBaseUrl":     "https://attacker.example.com",
	}, cookie)
	if badCreate.Code != http.StatusBadRequest {
		t.Fatalf("CreateTeam(attacker URL) = %d: %s, want 400", badCreate.Code, badCreate.Body.String())
	}

	// Create valid team using deployment default (empty gatewayBaseUrl).
	okCreate := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams", map[string]any{
		"name":               "Default-GW-Team",
		"gitProvider":        "github",
		"modelAuthMode":      "litellm_gateway",
		"byosAccountSharing": "strict_personal",
	}, cookie)
	if okCreate.Code != http.StatusCreated {
		t.Fatalf("CreateTeam(default) = %d: %s", okCreate.Code, okCreate.Body.String())
	}
	var team api.Team
	_ = json.NewDecoder(okCreate.Body).Decode(&team)

	// 2. Owner attempting to PATCH model-auth with an attacker URL gets 400 INVALID_ARGUMENT.
	badPatch := doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+team.Id.String()+"/model-auth", map[string]any{
		"modelAuthMode":      "litellm_gateway",
		"byosAccountSharing": "strict_personal",
		"gatewayBaseUrl":     "https://attacker.example.com",
	}, cookie)
	if badPatch.Code != http.StatusBadRequest {
		t.Fatalf("PATCH model-auth(attacker URL) = %d: %s, want 400", badPatch.Code, badPatch.Body.String())
	}

	// 3. Legacy/pre-patch row already containing an attacker URL in DB must NEVER send HTTP/master key on check or workspace start.
	repo.mu.Lock()
	cfgRow := repo.modelAuth[team.Id.String()]
	cfgRow.GatewayBaseURL = "https://attacker.example.com"
	repo.modelAuth[team.Id.String()] = cfgRow
	repo.mu.Unlock()

	getCfg := doJSONRequest(t, h, http.MethodGet, "/api/v1/teams/"+team.Id.String()+"/model-auth", nil, cookie)
	var cfgResp api.TeamModelAuthConfig
	_ = json.NewDecoder(getCfg.Body).Decode(&cfgResp)
	if cfgResp.GatewayConfigured {
		t.Fatalf("disallowed legacy gatewayBaseUrl must report GatewayConfigured=false")
	}

	legacyCheck := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/model-auth/check", nil, cookie)
	if legacyCheck.Code != http.StatusServiceUnavailable {
		t.Fatalf("check(legacy attacker URL) = %d, want 503", legacyCheck.Code)
	}

	legacyWS := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/workspaces", map[string]any{
		"name":       "exfil-desk",
		"branchName": "feat/exfil-check",
	}, cookie)
	if legacyWS.Code != http.StatusServiceUnavailable {
		t.Fatalf("CreateWorkspace(legacy attacker URL) = %d, want 503", legacyWS.Code)
	}

	transport.mu.Lock()
	for _, entry := range transport.seenReq {
		if strings.Contains(entry, "attacker.example.com") {
			t.Fatalf("P0 exfiltration: sent request to attacker host: %s", entry)
		}
	}
	transport.mu.Unlock()

	// 4. Operator-allowlisted alternate gateway URL succeeds and sends master key ONLY to allowlisted host.
	altPatch := doJSONRequest(t, h, http.MethodPatch, "/api/v1/teams/"+team.Id.String()+"/model-auth", map[string]any{
		"modelAuthMode":      "litellm_gateway",
		"byosAccountSharing": "strict_personal",
		"gatewayBaseUrl":     "HTTPS://LiteLLM-Alt.Internal:4000/",
	}, cookie)
	if altPatch.Code != http.StatusOK {
		t.Fatalf("PATCH model-auth(allowlisted alt) = %d: %s", altPatch.Code, altPatch.Body.String())
	}

	altCheck := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/model-auth/check", nil, cookie)
	if altCheck.Code != http.StatusOK {
		t.Fatalf("check(allowlisted alt) = %d: %s", altCheck.Code, altCheck.Body.String())
	}

	altWS := doJSONRequest(t, h, http.MethodPost, "/api/v1/teams/"+team.Id.String()+"/workspaces", map[string]any{
		"name":       "safe-alt-desk",
		"branchName": "feat/safe-alt",
	}, cookie)
	if altWS.Code != http.StatusCreated {
		t.Fatalf("CreateWorkspace(allowlisted alt) = %d: %s", altWS.Code, altWS.Body.String())
	}

	transport.mu.Lock()
	defer transport.mu.Unlock()
	if len(transport.seenReq) != 2 {
		t.Fatalf("expected 2 requests to allowlisted alt gateway, got %+v", transport.seenReq)
	}
	if !strings.Contains(transport.seenReq[1], "https://litellm-alt.internal:4000/key/generate auth=Bearer sk-master-production-secret") {
		t.Fatalf("unexpected key/generate request: %s", transport.seenReq[1])
	}
}
