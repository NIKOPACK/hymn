package store

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrNotFound indicates the requested entity does not exist.
	ErrNotFound = errors.New("store: not found")
	// ErrConflict indicates a duplicate email, membership, or conflicting state.
	ErrConflict = errors.New("store: conflict")
	// ErrInvalidInvite indicates an expired, revoked, exhausted, or missing invite code.
	ErrInvalidInvite = errors.New("store: invalid invite")
	// ErrDatabaseUnavailable indicates the database pool is unconfigured or unreachable.
	ErrDatabaseUnavailable = errors.New("store: database unavailable")
)

// UserRecord represents an authenticated platform user.
type UserRecord struct {
	ID           string
	Email        string
	DisplayName  string
	PasswordHash string
	CreatedAt    time.Time
}

// TeamRecord represents an isolated team space and the caller's membership state.
type TeamRecord struct {
	ID                   string
	Name                 string
	GitProvider          string
	ModelAuthMode        string
	ByosAccountSharing   string
	ACLMode              string
	EnabledCapabilities  []string
	CurrentMemberID      string
	CurrentMemberIsOwner bool
	CreatedAt            time.Time
}

// TeamMemberRecord represents a team space member row.
type TeamMemberRecord struct {
	ID          string
	TeamID      string
	MemberType  string
	DisplayName string
	Email       string
	IsOwner     bool
	CreatedAt   time.Time
}

// TeamInviteRecord represents a team space invite code.
type TeamInviteRecord struct {
	ID                string
	TeamID            string
	Code              string
	CreatedByMemberID string
	MaxUses           int32
	UseCount          int32
	ExpiresAt         time.Time
	Revoked           bool
	CreatedAt         time.Time
}

// TeamModelAuthRecord represents a team's model authentication configuration.
type TeamModelAuthRecord struct {
	TeamID             string
	ModelAuthMode      string
	ByosAccountSharing string
	GatewayBaseURL     string
	DefaultModel       string
	RPMLimit           int32
	MonthlyBudgetCents int32
}

// RegisterUserParams captures inputs for creating a user account and optional invite join.
type RegisterUserParams struct {
	Email                     string
	DisplayName               string
	PasswordHash              string
	InviteCode                string
	RequireInviteIfUsersExist bool
}

// CreateTeamParams captures inputs for creating a new isolated team space.
type CreateTeamParams struct {
	UserID              string
	Name                string
	GitProvider         string
	ModelAuthMode       string
	ByosAccountSharing  string
	GatewayBaseURL      string
	DefaultModel        string
	DefaultCapabilities []string
}

// CreateInviteParams captures inputs for generating a team invite.
type CreateInviteParams struct {
	TeamID            string
	CreatedByMemberID string
	Code              string
	MaxUses           int32
	ExpiresAt         time.Time
}

// UpdateTeamModelAuthParams captures inputs for updating team model authentication.
type UpdateTeamModelAuthParams struct {
	TeamID             string
	ModelAuthMode      string
	ByosAccountSharing string
	GatewayBaseURL     string
	DefaultModel       string
	RPMLimit           int32
	MonthlyBudgetCents int32
}

// GitRepoRecord represents a connected team git repository and its sync bookmark.
type GitRepoRecord struct {
	ID                    string
	TeamID                string
	Provider              string
	Name                  string
	RemoteURL             string
	Owner                 string
	RepoName              string
	DefaultBranch         string
	EncryptedAccessToken  string
	LastSyncedEventCursor string
	LastCommitSHA         string
	LastSyncedAt          *time.Time
	CreatedAt             time.Time
}

// CreateRepoParams captures inputs for connecting a git repository to a team.
type CreateRepoParams struct {
	TeamID               string
	Provider             string
	Name                 string
	RemoteURL            string
	Owner                string
	RepoName             string
	DefaultBranch        string
	EncryptedAccessToken string
}

// SyncEventInput represents a single external issue or PR event during incremental sync.
type SyncEventInput struct {
	ExternalEventID string
	EventType       string
	ExternalIssueID string
	Title           string
	Description     string
	Kind            string
	Status          string
	PRURL           string
	PRStatus        string
	CursorValue     string
	CommitSHA       string
}

// ApplyRepoSyncParams captures inputs for transactionally applying git sync events and advancing bookmarks.
type ApplyRepoSyncParams struct {
	TeamID       string
	RepoID       string
	MemberID     string
	NewCursor    string
	NewCommitSHA string
	Events       []SyncEventInput
}

// ApplyRepoSyncResult summarizes the persisted repository bookmark and sync counts.
type ApplyRepoSyncResult struct {
	Repo          GitRepoRecord
	EventsApplied int32
	TasksUpserted int32
}

// TaskCardRecord represents a minimal team task card.
type TaskCardRecord struct {
	ID                  string
	TeamID              string
	RepoID              string
	SeqNumber           int32
	ExternalIssueID     string
	Title               string
	Description         string
	Kind                string
	Status              string
	Priority            string
	AssigneeMemberID    string
	AssigneeDisplayName string
	BranchName          string
	PRURL               string
	PRStatus            string
	WorkspaceID         string
	CreatedByMemberID   string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// CreateTaskParams captures inputs for creating a team task card.
type CreateTaskParams struct {
	TeamID            string
	RepoID            string
	ExternalIssueID   string
	Title             string
	Description       string
	Kind              string
	Status            string
	Priority          string
	AssigneeMemberID  string
	BranchName        string
	CreatedByMemberID string
}

// UpdateTaskParams captures fields for updating a task card.
type UpdateTaskParams struct {
	TeamID           string
	TaskID           string
	Title            string
	Description      string
	Kind             string
	Status           string
	Priority         string
	AssigneeMemberID string
	BranchName       string
	PRURL            string
	PRStatus         string
}

// LinkTaskBranchWorkspaceParams captures inputs for binding a branch and workspace to a task.
type LinkTaskBranchWorkspaceParams struct {
	TeamID      string
	TaskID      string
	BranchName  string
	WorkspaceID string
	Status      string
}

// WorkspaceRecord represents a personal Coder/T3 Code developer workspace.
type WorkspaceRecord struct {
	ID                         string
	TeamID                     string
	MemberID                   string
	RepoID                     string
	Name                       string
	BranchName                 string
	Status                     string
	HarnessType                string
	HarnessURL                 string
	ExternalWorkspaceID        string
	CredentialMountPolicy      string
	DirectLoginAllowed         bool
	UpstreamSecretsInWorkspace bool
	CPUMillicores              int32
	MemoryMB                   int32
	IdleTimeoutMinutes         int32
	LastActiveAt               *time.Time
	LastSleptAt                *time.Time
	CreatedAt                  time.Time
	UpdatedAt                  time.Time
}

// CreateWorkspaceParams captures inputs for creating a personal workspace.
type CreateWorkspaceParams struct {
	TeamID                     string
	MemberID                   string
	RepoID                     string
	Name                       string
	BranchName                 string
	Status                     string
	HarnessType                string
	HarnessURL                 string
	ExternalWorkspaceID        string
	CredentialMountPolicy      string
	DirectLoginAllowed         bool
	UpstreamSecretsInWorkspace bool
	CPUMillicores              int32
	MemoryMB                   int32
	IdleTimeoutMinutes         int32
}

// UpdateWorkspaceStateParams captures runtime state updates after Coder/T3 transitions.
type UpdateWorkspaceStateParams struct {
	TeamID                string
	WorkspaceID           string
	Status                string
	HarnessURL            string
	ExternalWorkspaceID   string
	CredentialMountPolicy string
	DirectLoginAllowed    bool
}

// UpdateWorkspaceLimitsParams captures CPU/RAM/idle sleep quota updates.
type UpdateWorkspaceLimitsParams struct {
	TeamID             string
	WorkspaceID        string
	CPUMillicores      int32
	MemoryMB           int32
	IdleTimeoutMinutes int32
}

// ArenaTopicRecord represents a same-baseline multi-branch exploration topic.
type ArenaTopicRecord struct {
	ID                 string
	TeamID             string
	RepoID             string
	TaskID             string
	Title              string
	Description        string
	BaseBranch         string
	BaseCommitSHA      string
	Status             string
	AdoptedCandidateID string
	CandidateCount     int32
	VoteCount          int32
	CreatedByMemberID  string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// CreateArenaTopicParams captures inputs for creating a Branch Arena topic.
type CreateArenaTopicParams struct {
	TeamID            string
	RepoID            string
	TaskID            string
	Title             string
	Description       string
	BaseBranch        string
	BaseCommitSHA     string
	CreatedByMemberID string
}

// ArenaCandidateRecord represents a candidate exploration branch within a topic.
type ArenaCandidateRecord struct {
	ID                 string
	TeamID             string
	TopicID            string
	MemberID           string
	MemberDisplayName  string
	BranchName         string
	Label              string
	WorkspaceID        string
	PreviewContainerID string
	PreviewRouteSlug   string
	Status             string
	CleanupStatus      string
	CleanupError       string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// CreateArenaCandidateParams captures inputs for joining a topic with a candidate branch.
type CreateArenaCandidateParams struct {
	TeamID             string
	TopicID            string
	MemberID           string
	BranchName         string
	Label              string
	WorkspaceID        string
	PreviewContainerID string
	PreviewRouteSlug   string
	Status             string
}

// PreviewArtifactRecord represents a Web or API preview artifact for a candidate branch.
type PreviewArtifactRecord struct {
	ID                 string
	TeamID             string
	CandidateID        string
	ArtifactType       string
	Status             string
	PreviewURL         string
	ScreenshotURL      string
	OpenAPIDiffJSON    string
	PerfMetricsJSON    string
	SampleResponseJSON string
	CreatedByMemberID  string
	CreatedAt          time.Time
}

// CreatePreviewArtifactParams captures inputs for recording a PreviewArtifact.
type CreatePreviewArtifactParams struct {
	TeamID             string
	CandidateID        string
	ArtifactType       string
	Status             string
	PreviewURL         string
	ScreenshotURL      string
	OpenAPIDiffJSON    string
	PerfMetricsJSON    string
	SampleResponseJSON string
	PreviewContainerID string
	CreatedByMemberID  string
}

// ArenaPinCommentRecord represents a coordinate or API path pin comment on a preview.
type ArenaPinCommentRecord struct {
	ID                string
	TeamID            string
	TopicID           string
	CandidateID       string
	AuthorMemberID    string
	AuthorDisplayName string
	ArtifactID        string
	XPct              float64
	YPct              float64
	AnchorPath        string
	Body              string
	Resolved          bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// CreateArenaPinParams captures inputs for creating an Arena pin comment.
type CreateArenaPinParams struct {
	TeamID         string
	TopicID        string
	CandidateID    string
	AuthorMemberID string
	ArtifactID     string
	XPct           float64
	YPct           float64
	AnchorPath     string
	Body           string
}

// ArenaVoteRecord represents a member vote for a candidate branch.
type ArenaVoteRecord struct {
	ID          string
	TeamID      string
	TopicID     string
	CandidateID string
	MemberID    string
	CreatedAt   time.Time
}

// AdoptArenaParams captures inputs for atomically adopting a candidate in PostgreSQL.
type AdoptArenaParams struct {
	TeamID      string
	TopicID     string
	CandidateID string
	PRURL       string
}

// AdoptArenaResult holds the updated winner and list of eliminated sibling candidates.
type AdoptArenaResult struct {
	Topic                ArenaTopicRecord
	AdoptedCandidate     ArenaCandidateRecord
	EliminatedCandidates []ArenaCandidateRecord
}

// Repository defines transactional persistence operations for Hymn control plane.
type Repository interface {
	Ping(ctx context.Context) error
	CountUsers(ctx context.Context) (int64, error)
	RegisterUser(ctx context.Context, params RegisterUserParams) (UserRecord, error)
	GetUserByEmail(ctx context.Context, email string) (UserRecord, error)
	CreateSession(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error
	GetSessionUser(ctx context.Context, tokenHash string) (UserRecord, error)
	DeleteSession(ctx context.Context, tokenHash string) error

	ListTeamsForUser(ctx context.Context, userID string) ([]TeamRecord, error)
	CreateTeam(ctx context.Context, params CreateTeamParams) (TeamRecord, error)
	JoinTeamByInvite(ctx context.Context, userID, inviteCode string) (TeamRecord, error)
	GetTeamForUser(ctx context.Context, teamID, userID string) (TeamRecord, error)
	GetTeamMemberByUser(ctx context.Context, teamID, userID string) (TeamMemberRecord, error)
	ListTeamMembers(ctx context.Context, teamID string) ([]TeamMemberRecord, error)

	ListTeamInvites(ctx context.Context, teamID string) ([]TeamInviteRecord, error)
	CreateTeamInvite(ctx context.Context, params CreateInviteParams) (TeamInviteRecord, error)
	RevokeTeamInvite(ctx context.Context, teamID, inviteID string) error

	SetTeamCapability(ctx context.Context, teamID, userID, capabilityKey string, enabled bool) (TeamRecord, error)
	IsCapabilityEnabled(ctx context.Context, teamID, capabilityKey string) (bool, error)
	GetTeamModelAuth(ctx context.Context, teamID string) (TeamModelAuthRecord, error)
	UpdateTeamModelAuth(ctx context.Context, params UpdateTeamModelAuthParams) (TeamModelAuthRecord, error)

	ListTeamRepos(ctx context.Context, teamID string) ([]GitRepoRecord, error)
	CreateGitRepository(ctx context.Context, params CreateRepoParams) (GitRepoRecord, error)
	GetGitRepository(ctx context.Context, teamID, repoID string) (GitRepoRecord, error)
	ApplyRepoSync(ctx context.Context, params ApplyRepoSyncParams) (ApplyRepoSyncResult, error)

	ListTeamTasks(ctx context.Context, teamID string) ([]TaskCardRecord, error)
	CreateTaskCard(ctx context.Context, params CreateTaskParams) (TaskCardRecord, error)
	GetTaskCard(ctx context.Context, teamID, taskID string) (TaskCardRecord, error)
	UpdateTaskCard(ctx context.Context, params UpdateTaskParams) (TaskCardRecord, error)
	LinkTaskBranchAndWorkspace(ctx context.Context, params LinkTaskBranchWorkspaceParams) (TaskCardRecord, error)

	ListTeamWorkspaces(ctx context.Context, teamID string) ([]WorkspaceRecord, error)
	CreatePersonalWorkspace(ctx context.Context, params CreateWorkspaceParams) (WorkspaceRecord, error)
	GetPersonalWorkspace(ctx context.Context, teamID, workspaceID string) (WorkspaceRecord, error)
	FindMemberWorkspaceByBranch(ctx context.Context, teamID, memberID, branchName string) (WorkspaceRecord, error)
	UpdateWorkspaceState(ctx context.Context, params UpdateWorkspaceStateParams) (WorkspaceRecord, error)
	UpdateWorkspaceLimits(ctx context.Context, params UpdateWorkspaceLimitsParams) (WorkspaceRecord, error)
	TouchWorkspaceHeartbeat(ctx context.Context, teamID, workspaceID string) (WorkspaceRecord, error)
	SumRunningWorkspaceMemoryMB(ctx context.Context) (int64, error)
	ListRunningWorkspacesLRU(ctx context.Context) ([]WorkspaceRecord, error)
	ListIdleRunningWorkspaces(ctx context.Context, cutoff time.Time) ([]WorkspaceRecord, error)

	ListArenaTopics(ctx context.Context, teamID string) ([]ArenaTopicRecord, error)
	CreateArenaTopic(ctx context.Context, params CreateArenaTopicParams) (ArenaTopicRecord, error)
	GetArenaTopic(ctx context.Context, teamID, topicID string) (ArenaTopicRecord, error)

	CreateArenaCandidate(ctx context.Context, params CreateArenaCandidateParams) (ArenaCandidateRecord, error)
	GetArenaCandidate(ctx context.Context, teamID, candidateID string) (ArenaCandidateRecord, error)
	GetArenaCandidateByPreviewSlug(ctx context.Context, teamID, slug string) (ArenaCandidateRecord, error)
	ListArenaCandidatesByTopic(ctx context.Context, teamID, topicID string) ([]ArenaCandidateRecord, error)
	UpdateArenaCandidateCleanup(ctx context.Context, teamID, candidateID, cleanupStatus, cleanupError string) (ArenaCandidateRecord, error)

	CreatePreviewArtifact(ctx context.Context, params CreatePreviewArtifactParams) (PreviewArtifactRecord, error)
	ListPreviewArtifactsByCandidate(ctx context.Context, teamID, candidateID string) ([]PreviewArtifactRecord, error)
	ListPreviewArtifactsByTopic(ctx context.Context, teamID, topicID string) ([]PreviewArtifactRecord, error)

	CreateArenaPinComment(ctx context.Context, params CreateArenaPinParams) (ArenaPinCommentRecord, error)
	GetArenaPinComment(ctx context.Context, teamID, pinID string) (ArenaPinCommentRecord, error)
	ListArenaPinCommentsByTopic(ctx context.Context, teamID, topicID string) ([]ArenaPinCommentRecord, error)
	UpdateArenaPinComment(ctx context.Context, teamID, pinID, body string, resolved bool) (ArenaPinCommentRecord, error)

	SetArenaVote(ctx context.Context, teamID, topicID, candidateID, memberID string, voted bool) (int32, error)
	ListArenaVotesByTopic(ctx context.Context, teamID, topicID string) ([]ArenaVoteRecord, error)

	BeginArenaAdoption(ctx context.Context, teamID, topicID, candidateID string, lease time.Duration) (ArenaTopicRecord, ArenaCandidateRecord, error)
	AbortArenaAdoption(ctx context.Context, teamID, topicID, candidateID string) error
	AdoptArenaCandidate(ctx context.Context, params AdoptArenaParams) (AdoptArenaResult, error)
}
