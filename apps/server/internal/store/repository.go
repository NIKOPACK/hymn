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
	// ErrLastOwnerProtected indicates an attempt to demote the last Team Owner.
	ErrLastOwnerProtected = errors.New("store: cannot demote the last team owner")
	// ErrSystemNodeProtected indicates an attempt to delete a system permission node.
	ErrSystemNodeProtected = errors.New("store: cannot delete system permission node")
	// ErrBotOwnerForbidden indicates a bot member cannot be promoted to Team Owner.
	ErrBotOwnerForbidden = errors.New("store: bot members cannot be team owner")
	// ErrInvalidInput indicates invalid store input parameters.
	ErrInvalidInput = errors.New("store: invalid input")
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
	ID                       string
	TeamID                   string
	Provider                 string
	Name                     string
	RemoteURL                string
	Owner                    string
	RepoName                 string
	DefaultBranch            string
	EncryptedAccessToken     string
	EncryptedCIWebhookSecret string
	LastSyncedEventCursor    string
	LastCommitSHA            string
	LastSyncedAt             *time.Time
	CreatedAt                time.Time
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
	BlueprintID                string
	ClonedFromSnapshotID       string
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
	BlueprintID                string
	ClonedFromSnapshotID       string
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

// PreviewArtifactRecord represents a Web, API, Mobile, or Desktop preview artifact for a candidate branch.
type PreviewArtifactRecord struct {
	ID                  string
	TeamID              string
	CandidateID         string
	ArtifactType        string
	Status              string
	PreviewURL          string
	ScreenshotURL       string
	CommitSHA           string
	Platform            string
	ScreenshotsJSON     string
	PixelDiffHeatmapURL string
	RecordingURL        string
	InstallBinaryURL    string
	OpenAPIDiffJSON     string
	PerfMetricsJSON     string
	SampleResponseJSON  string
	CreatedByMemberID   string
	CreatedAt           time.Time
}

// CreatePreviewArtifactParams captures inputs for recording a PreviewArtifact.
type CreatePreviewArtifactParams struct {
	TeamID              string
	CandidateID         string
	ArtifactType        string
	Status              string
	PreviewURL          string
	ScreenshotURL       string
	CommitSHA           string
	Platform            string
	ScreenshotsJSON     string
	PixelDiffHeatmapURL string
	RecordingURL        string
	InstallBinaryURL    string
	OpenAPIDiffJSON     string
	PerfMetricsJSON     string
	SampleResponseJSON  string
	PreviewContainerID  string
	CreatedByMemberID   string
}

// OpenArenaCandidateMatch binds a candidate in an open topic to its topic repo ID.
type OpenArenaCandidateMatch struct {
	Candidate   ArenaCandidateRecord
	TopicRepoID string
}

// QAPreviewCandidateRecord summarizes an open exploration candidate for QA Dual Desk review.
type QAPreviewCandidateRecord struct {
	CandidateID       string
	TeamID            string
	TopicID           string
	TopicTitle        string
	RepoID            string
	MemberID          string
	MemberDisplayName string
	BranchName        string
	Label             string
	WorkspaceID       string
	WorkspaceStatus   string
	PreviewRouteSlug  string
	CandidateStatus   string
	OpenBugCount      int32
	Artifacts         []PreviewArtifactRecord
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// BugReportRecord represents a QA/Bug Ball defect report linked atomically to a task card.
type BugReportRecord struct {
	ID                  string
	TeamID              string
	TaskID              string
	CandidateID         string
	ReporterMemberID    string
	ReporterDisplayName string
	PreviewURL          string
	BranchName          string
	CommitSHA           string
	Viewport            string
	UserAgent           string
	ReproSteps          string
	ScreenshotDataURL   string
	AnnotationsJSON     string
	ConsoleErrorsJSON   string
	NetworkErrorsJSON   string
	CreatedAt           time.Time
	TaskSeqNumber       int32
	TaskTitle           string
	TaskDescription     string
	TaskStatus          string
	TaskPriority        string
	TaskRepoID          string
}

// CreateBugReportParams captures inputs for atomically creating a bug task card and bug report.
type CreateBugReportParams struct {
	TeamID            string
	ReporterMemberID  string
	RepoID            string
	CandidateID       string
	Title             string
	Description       string
	Priority          string
	PreviewURL        string
	BranchName        string
	CommitSHA         string
	Viewport          string
	UserAgent         string
	ReproSteps        string
	ScreenshotDataURL string
	AnnotationsJSON   string
	ConsoleErrorsJSON string
	NetworkErrorsJSON string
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

// PermissionNodeRecord represents a node in a team's permission tree.
type PermissionNodeRecord struct {
	ID        string
	TeamID    string
	ParentID  string
	Path      string
	Name      string
	NodeKind  string
	IsSystem  bool
	CreatedAt time.Time
}

// TeamRoleRecord represents a team ACL role and its bound member count.
type TeamRoleRecord struct {
	ID                 string
	TeamID             string
	Name               string
	Slug               string
	IsPreset           bool
	DefaultLandingView string
	MemberCount        int32
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// TeamMemberRoleRecord represents a binding between a team member and a role.
type TeamMemberRoleRecord struct {
	TeamID    string
	MemberID  string
	RoleID    string
	CreatedAt time.Time
}

// ACLEntryRecord represents an explicit role or member ACL entry on a permission node.
type ACLEntryRecord struct {
	ID          string
	TeamID      string
	NodeID      string
	SubjectType string
	RoleID      string
	MemberID    string
	Permission  string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CreateTeamRoleParams captures inputs for creating a team ACL role.
type CreateTeamRoleParams struct {
	TeamID             string
	Name               string
	Slug               string
	DefaultLandingView string
}

// UpdateTeamRoleParams captures inputs for updating a team ACL role.
type UpdateTeamRoleParams struct {
	TeamID             string
	RoleID             string
	Name               string
	Slug               string
	DefaultLandingView string
}

// CloneTeamRoleParams captures inputs for cloning a team ACL role and its ACL entries.
type CloneTeamRoleParams struct {
	TeamID       string
	SourceRoleID string
	Name         string
	Slug         string
}

// DeleteTeamRoleParams captures inputs for deleting a team ACL role with optional member migration.
type DeleteTeamRoleParams struct {
	TeamID          string
	RoleID          string
	MigrateToRoleID string
	StripRole       bool
}

// CreatePermissionNodeParams captures inputs for creating a custom resource permission node.
type CreatePermissionNodeParams struct {
	TeamID   string
	Path     string
	Name     string
	NodeKind string
}

// UpsertACLEntryParams captures inputs for setting an explicit ACL entry.
type UpsertACLEntryParams struct {
	TeamID      string
	NodeID      string
	SubjectType string
	RoleID      string
	MemberID    string
	Permission  string
}

// DeleteACLEntryParams captures inputs for removing an explicit ACL entry (restoring inheritance).
type DeleteACLEntryParams struct {
	TeamID      string
	NodeID      string
	SubjectType string
	RoleID      string
	MemberID    string
}

// ManagedResourceRecord represents a zero-secret managed target resource and its ACL tree node.
type ManagedResourceRecord struct {
	ID                 string
	TeamID             string
	PermissionNodeID   string
	PermissionNodePath string
	Name               string
	Kind               string
	TargetHost         string
	TargetPort         int32
	TargetUser         string
	TargetDatabase     string
	BaseURL            string
	EncryptedSecret    string
	HostKeyFingerprint string
	PolicyJSON         string
	CreatedByMemberID  string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// CreateManagedResourceParams captures inputs for registering a managed resource and its linked permission node.
type CreateManagedResourceParams struct {
	TeamID             string
	ParentNodePath     string
	Name               string
	Kind               string
	TargetHost         string
	TargetPort         int32
	TargetUser         string
	TargetDatabase     string
	BaseURL            string
	EncryptedSecret    string
	HostKeyFingerprint string
	PolicyJSON         string
	CreatedByMemberID  string
}

// UpdateManagedResourceParams captures inputs for updating a managed resource.
type UpdateManagedResourceParams struct {
	TeamID             string
	ResourceID         string
	Name               string
	TargetHost         string
	TargetPort         int32
	TargetUser         string
	TargetDatabase     string
	BaseURL            string
	EncryptedSecret    string
	ReplaceSecret      bool
	HostKeyFingerprint string
	PolicyJSON         string
}

// ProxyAuditLogRecord represents a proxy or model budget decision audit entry.
type ProxyAuditLogRecord struct {
	ID               string
	TeamID           string
	ResourceID       string
	MemberID         string
	Kind             string
	Action           string
	RequestSummary   string
	Decision         string
	RewrittenSummary string
	ErrorMessage     string
	DurationMS       int64
	CreatedAt        time.Time
}

// CreateProxyAuditLogParams captures inputs for recording a proxy audit log entry.
type CreateProxyAuditLogParams struct {
	TeamID           string
	ResourceID       string
	MemberID         string
	Kind             string
	Action           string
	RequestSummary   string
	Decision         string
	RewrittenSummary string
	ErrorMessage     string
	DurationMS       int64
}

// ListProxyAuditLogsParams filters proxy audit log queries.
type ListProxyAuditLogsParams struct {
	TeamID     string
	Kind       string
	ResourceID string
	Limit      int32
}

// ModelUsageRecord represents one recorded model usage ledger entry.
type ModelUsageRecord struct {
	ID           string
	TeamID       string
	MemberID     string
	ModelName    string
	ProviderKind string
	InputTokens  int32
	OutputTokens int32
	CostCents    int32
	CreatedAt    time.Time
}

// CreateModelUsageParams captures inputs for appending a model usage entry.
type CreateModelUsageParams struct {
	TeamID       string
	MemberID     string
	ModelName    string
	ProviderKind string
	InputTokens  int32
	OutputTokens int32
	CostCents    int32
}

// ModelBudgetSummary captures aggregated monthly cost and recent 60s RPM counts.
type ModelBudgetSummary struct {
	UsedCents  int64
	CurrentRPM int64
}

// LocalLLMProviderRecord represents a configured local/LAN LLM endpoint for a team.
type LocalLLMProviderRecord struct {
	ID                string
	TeamID            string
	Name              string
	ProviderType      string
	BaseURL           string
	ModelIDs          []string
	EncryptedAPIKey   string
	AirGappedFallback bool
	Enabled           bool
	LastHealthStatus  string
	LastCheckedAt     *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// CreateLocalLLMProviderParams captures inputs for creating a local LLM provider.
type CreateLocalLLMProviderParams struct {
	TeamID            string
	Name              string
	ProviderType      string
	BaseURL           string
	ModelIDs          []string
	EncryptedAPIKey   string
	AirGappedFallback bool
	Enabled           bool
}

// UpdateLocalLLMProviderParams captures inputs for updating a local LLM provider.
type UpdateLocalLLMProviderParams struct {
	TeamID            string
	ProviderID        string
	Name              string
	ProviderType      string
	BaseURL           string
	ModelIDs          []string
	EncryptedAPIKey   string
	ReplaceAPIKey     bool
	AirGappedFallback bool
	Enabled           bool
}

// UpdateLocalLLMProviderHealthParams captures health probe outcomes for a local LLM provider.
type UpdateLocalLLMProviderHealthParams struct {
	TeamID           string
	ProviderID       string
	LastHealthStatus string
	ModelIDs         []string
}

// WorkspaceBlueprintRecord represents a reusable team workspace blueprint template.
type WorkspaceBlueprintRecord struct {
	ID                 string
	TeamID             string
	Name               string
	RolePreset         string
	LanguageStacks     []string
	ExposedPorts       []int32
	AIToolsJSON        []byte
	SharedCachePaths   []string
	CPUMillicores      int32
	MemoryMB           int32
	IdleTimeoutMinutes int32
	SourceSnapshotID   string
	CreatedByMemberID  string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// CreateWorkspaceBlueprintParams captures inputs for creating a workspace blueprint.
type CreateWorkspaceBlueprintParams struct {
	TeamID             string
	Name               string
	RolePreset         string
	LanguageStacks     []string
	ExposedPorts       []int32
	AIToolsJSON        []byte
	SharedCachePaths   []string
	CPUMillicores      int32
	MemoryMB           int32
	IdleTimeoutMinutes int32
	SourceSnapshotID   string
	CreatedByMemberID  string
}

// UpdateWorkspaceBlueprintParams captures inputs for updating a workspace blueprint.
type UpdateWorkspaceBlueprintParams struct {
	TeamID             string
	BlueprintID        string
	Name               string
	RolePreset         string
	LanguageStacks     []string
	ExposedPorts       []int32
	AIToolsJSON        []byte
	SharedCachePaths   []string
	CPUMillicores      int32
	MemoryMB           int32
	IdleTimeoutMinutes int32
}

// WorkspaceSnapshotRecord represents a zero-secret frozen workspace handoff snapshot.
type WorkspaceSnapshotRecord struct {
	ID                   string
	TeamID               string
	SourceWorkspaceID    string
	CreatorMemberID      string
	RecipientMemberID    string
	BranchName           string
	CommitSHA            string
	HandoffNote          string
	DirtyDiffSummary     string
	UntrackedFiles       []string
	CachePaths           []string
	SanitizedT3StateJSON []byte
	StrippedSecretPaths  []string
	SizeBytes            int64
	Status               string
	CreatedAt            time.Time
}

// CreateWorkspaceSnapshotParams captures inputs for persisting a sanitized workspace snapshot.
type CreateWorkspaceSnapshotParams struct {
	TeamID               string
	SourceWorkspaceID    string
	CreatorMemberID      string
	RecipientMemberID    string
	BranchName           string
	CommitSHA            string
	HandoffNote          string
	DirtyDiffSummary     string
	UntrackedFiles       []string
	CachePaths           []string
	SanitizedT3StateJSON []byte
	StrippedSecretPaths  []string
	SizeBytes            int64
	Status               string
}

// WorkspaceIDESessionRecord represents a short-lived local IDE bridge session (token stored as SHA-256 hash only).
type WorkspaceIDESessionRecord struct {
	ID          string
	TeamID      string
	WorkspaceID string
	MemberID    string
	ClientKind  string
	TokenHash   string
	ExpiresAt   time.Time
	RevokedAt   *time.Time
	CreatedAt   time.Time
}

// CreateWorkspaceIDESessionParams captures inputs for recording a local IDE bridge session.
type CreateWorkspaceIDESessionParams struct {
	TeamID      string
	WorkspaceID string
	MemberID    string
	ClientKind  string
	TokenHash   string
	ExpiresAt   time.Time
}

// PipelineStageRecord represents a single visual block stage in a pipeline run.
type PipelineStageRecord struct {
	ID           string
	RunID        string
	StageKey     string
	Label        string
	Position     int32
	Status       string
	Summary      string
	RawLog       string
	MetadataJSON string
	UpdatedAt    time.Time
}

// PipelineRunRecord represents a visual pipeline run and its ordered stages.
type PipelineRunRecord struct {
	ID                  string
	TeamID              string
	RepoID              string
	BranchName          string
	BaseBranch          string
	CommitSHA           string
	Status              string
	TriggerSource       string
	RawConfigYAML       string
	TriggeredByMemberID string
	Stages              []PipelineStageRecord
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// CreatePipelineStageParams captures inputs for initializing a pipeline stage.
type CreatePipelineStageParams struct {
	StageKey     string
	Label        string
	Position     int32
	Status       string
	Summary      string
	RawLog       string
	MetadataJSON string
}

// CreatePipelineRunParams captures inputs for creating a pipeline run and its stages.
type CreatePipelineRunParams struct {
	TeamID              string
	RepoID              string
	BranchName          string
	BaseBranch          string
	CommitSHA           string
	TriggerSource       string
	RawConfigYAML       string
	TriggeredByMemberID string
	Stages              []CreatePipelineStageParams
}

// UpdatePipelineStageParams captures partial updates for a pipeline stage.
type UpdatePipelineStageParams struct {
	TeamID          string
	RunID           string
	StageID         string
	Status          string
	HasStatus       bool
	Summary         string
	HasSummary      bool
	RawLog          string
	HasRawLog       bool
	MetadataJSON    string
	HasMetadataJSON bool
}

// UpdatePipelineStageByKeyParams updates a named stage (e.g., dco_check) on a pipeline run.
type UpdatePipelineStageByKeyParams struct {
	TeamID       string
	RunID        string
	StageKey     string
	Status       string
	Summary      string
	RawLog       string
	MetadataJSON string
}

// DCOCheckResultRecord represents a persisted DCO commit sign-off check result.
type DCOCheckResultRecord struct {
	ID                  string
	TeamID              string
	RepoID              string
	RunID               string
	BranchName          string
	BaseBranch          string
	Passed              bool
	TotalCommits        int32
	UnsignedCommitsJSON string
	CheckedAt           time.Time
}

// CreateDCOCheckResultParams captures inputs for persisting a DCO check result.
type CreateDCOCheckResultParams struct {
	TeamID              string
	RepoID              string
	RunID               string
	BranchName          string
	BaseBranch          string
	Passed              bool
	TotalCommits        int32
	UnsignedCommitsJSON string
}

// ComputePipelineRunStatus derives a pipeline run's overall status from its ordered stages.
func ComputePipelineRunStatus(stages []PipelineStageRecord) string {
	if len(stages) == 0 {
		return "pending"
	}
	hasRunning := false
	hasWarning := false
	allPassed := true
	for _, st := range stages {
		switch st.Status {
		case "failed":
			return "failed"
		case "running":
			hasRunning = true
			allPassed = false
		case "warning":
			hasWarning = true
			allPassed = false
		case "passed":
		default:
			allPassed = false
		}
	}
	if hasRunning {
		return "running"
	}
	if hasWarning {
		return "warning"
	}
	if allPassed {
		return "passed"
	}
	return "pending"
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
	GetGitRepositoryByID(ctx context.Context, repoID string) (GitRepoRecord, error)
	SetGitRepositoryCIWebhookSecret(ctx context.Context, teamID, repoID, encryptedSecret string) (GitRepoRecord, error)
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
	FindOpenArenaCandidatesByBranch(ctx context.Context, teamID, branchName string) ([]OpenArenaCandidateMatch, error)
	GetArenaCandidateByTopicAndBranch(ctx context.Context, teamID, topicID, branchName string) (ArenaCandidateRecord, error)

	CreateArenaPinComment(ctx context.Context, params CreateArenaPinParams) (ArenaPinCommentRecord, error)
	GetArenaPinComment(ctx context.Context, teamID, pinID string) (ArenaPinCommentRecord, error)
	ListArenaPinCommentsByTopic(ctx context.Context, teamID, topicID string) ([]ArenaPinCommentRecord, error)
	UpdateArenaPinComment(ctx context.Context, teamID, pinID, body string, resolved bool) (ArenaPinCommentRecord, error)

	SetArenaVote(ctx context.Context, teamID, topicID, candidateID, memberID string, voted bool) (int32, error)
	ListArenaVotesByTopic(ctx context.Context, teamID, topicID string) ([]ArenaVoteRecord, error)

	BeginArenaAdoption(ctx context.Context, teamID, topicID, candidateID string, lease time.Duration) (ArenaTopicRecord, ArenaCandidateRecord, error)
	AbortArenaAdoption(ctx context.Context, teamID, topicID, candidateID string) error
	AdoptArenaCandidate(ctx context.Context, params AdoptArenaParams) (AdoptArenaResult, error)

	ListPermissionNodes(ctx context.Context, teamID string) ([]PermissionNodeRecord, error)
	CreatePermissionNode(ctx context.Context, params CreatePermissionNodeParams) (PermissionNodeRecord, error)
	DeletePermissionNode(ctx context.Context, teamID, nodeID string) error

	ListTeamRoles(ctx context.Context, teamID string) ([]TeamRoleRecord, error)
	CreateTeamRole(ctx context.Context, params CreateTeamRoleParams) (TeamRoleRecord, error)
	UpdateTeamRole(ctx context.Context, params UpdateTeamRoleParams) (TeamRoleRecord, error)
	CloneTeamRole(ctx context.Context, params CloneTeamRoleParams) (TeamRoleRecord, error)
	DeleteTeamRole(ctx context.Context, params DeleteTeamRoleParams) error

	ListTeamMemberRoles(ctx context.Context, teamID string) ([]TeamMemberRoleRecord, error)
	SetTeamMemberRoles(ctx context.Context, teamID, memberID string, roleIDs []string) ([]string, error)
	UpdateTeamMemberOwner(ctx context.Context, teamID, memberID string, isOwner bool) (TeamMemberRecord, error)

	ListACLEntries(ctx context.Context, teamID string) ([]ACLEntryRecord, error)
	UpsertACLEntry(ctx context.Context, params UpsertACLEntryParams) (ACLEntryRecord, error)
	DeleteACLEntry(ctx context.Context, params DeleteACLEntryParams) error

	ListManagedResources(ctx context.Context, teamID string) ([]ManagedResourceRecord, error)
	GetManagedResource(ctx context.Context, teamID, resourceID string) (ManagedResourceRecord, error)
	CreateManagedResource(ctx context.Context, params CreateManagedResourceParams) (ManagedResourceRecord, error)
	UpdateManagedResource(ctx context.Context, params UpdateManagedResourceParams) (ManagedResourceRecord, error)
	DeleteManagedResource(ctx context.Context, teamID, resourceID string) error

	InsertProxyAuditLog(ctx context.Context, params CreateProxyAuditLogParams) (ProxyAuditLogRecord, error)
	ListProxyAuditLogs(ctx context.Context, params ListProxyAuditLogsParams) ([]ProxyAuditLogRecord, error)

	InsertModelUsage(ctx context.Context, params CreateModelUsageParams) (ModelUsageRecord, error)
	GetModelBudgetSummary(ctx context.Context, teamID string, monthStart, rpmWindowStart time.Time) (ModelBudgetSummary, error)

	ListLocalLLMProviders(ctx context.Context, teamID string) ([]LocalLLMProviderRecord, error)
	GetLocalLLMProvider(ctx context.Context, teamID, providerID string) (LocalLLMProviderRecord, error)
	CreateLocalLLMProvider(ctx context.Context, params CreateLocalLLMProviderParams) (LocalLLMProviderRecord, error)
	UpdateLocalLLMProvider(ctx context.Context, params UpdateLocalLLMProviderParams) (LocalLLMProviderRecord, error)
	UpdateLocalLLMProviderHealth(ctx context.Context, params UpdateLocalLLMProviderHealthParams) (LocalLLMProviderRecord, error)
	DeleteLocalLLMProvider(ctx context.Context, teamID, providerID string) error

	ListWorkspaceBlueprints(ctx context.Context, teamID string) ([]WorkspaceBlueprintRecord, error)
	GetWorkspaceBlueprint(ctx context.Context, teamID, blueprintID string) (WorkspaceBlueprintRecord, error)
	CreateWorkspaceBlueprint(ctx context.Context, params CreateWorkspaceBlueprintParams) (WorkspaceBlueprintRecord, error)
	UpdateWorkspaceBlueprint(ctx context.Context, params UpdateWorkspaceBlueprintParams) (WorkspaceBlueprintRecord, error)
	DeleteWorkspaceBlueprint(ctx context.Context, teamID, blueprintID string) error

	ListWorkspaceSnapshots(ctx context.Context, teamID string) ([]WorkspaceSnapshotRecord, error)
	GetWorkspaceSnapshot(ctx context.Context, teamID, snapshotID string) (WorkspaceSnapshotRecord, error)
	CreateWorkspaceSnapshot(ctx context.Context, params CreateWorkspaceSnapshotParams) (WorkspaceSnapshotRecord, error)
	UpdateWorkspaceSnapshotStatus(ctx context.Context, teamID, snapshotID, status string) (WorkspaceSnapshotRecord, error)

	ListWorkspaceIDESessions(ctx context.Context, teamID, workspaceID string) ([]WorkspaceIDESessionRecord, error)
	CreateWorkspaceIDESession(ctx context.Context, params CreateWorkspaceIDESessionParams) (WorkspaceIDESessionRecord, error)
	RevokeWorkspaceIDESession(ctx context.Context, teamID, workspaceID, sessionID string) (WorkspaceIDESessionRecord, error)

	ListQAPreviewCandidates(ctx context.Context, teamID string) ([]QAPreviewCandidateRecord, error)
	CreateBugReportWithTask(ctx context.Context, params CreateBugReportParams) (BugReportRecord, error)
	ListBugReports(ctx context.Context, teamID string) ([]BugReportRecord, error)
	GetBugReport(ctx context.Context, teamID, bugID string) (BugReportRecord, error)

	ListPipelineRuns(ctx context.Context, teamID string) ([]PipelineRunRecord, error)
	GetPipelineRun(ctx context.Context, teamID, runID string) (PipelineRunRecord, error)
	CreatePipelineRun(ctx context.Context, params CreatePipelineRunParams) (PipelineRunRecord, error)
	UpdatePipelineStage(ctx context.Context, params UpdatePipelineStageParams) (PipelineRunRecord, error)
	UpdatePipelineStageByKey(ctx context.Context, params UpdatePipelineStageByKeyParams) (PipelineRunRecord, error)
	CreateDCOCheckResult(ctx context.Context, params CreateDCOCheckResultParams) (DCOCheckResultRecord, error)
	ListDCOCheckResults(ctx context.Context, teamID string) ([]DCOCheckResultRecord, error)
}
