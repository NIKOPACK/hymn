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
	// ErrNodeInUse indicates a permission node or its subtree still has bound managed resources.
	ErrNodeInUse = errors.New("store: permission node is still referenced by managed resources")
	// ErrBudgetExceeded indicates a team's monthly model budget or RPM limit has been exceeded.
	ErrBudgetExceeded = errors.New("store: team model budget or RPM limit exceeded")
	// ErrApprovalExpired indicates an approval request expired before decision or execution.
	ErrApprovalExpired = errors.New("store: approval request expired")
	// ErrShareLinkLocked indicates a public review share link is temporarily locked due to failed attempts.
	ErrShareLinkLocked = errors.New("store: share link is temporarily locked")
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
	ID                       string
	TeamID                   string
	TaskID                   string
	CandidateID              string
	ReporterMemberID         string
	ReporterDisplayName      string
	PreviewURL               string
	BranchName               string
	CommitSHA                string
	Viewport                 string
	UserAgent                string
	ReproSteps               string
	ScreenshotDataURL        string
	AnnotationsJSON          string
	ConsoleErrorsJSON        string
	NetworkErrorsJSON        string
	ReplayEventsJSON         string
	ReplayDurationMs         int32
	ReplayEventCount         int32
	ReplaySummary            string
	AIFixStatus              string
	AIFixBranch              string
	AIFixWorkspaceID         string
	AIFixHarness             string
	AIFixPromptSummary       string
	AIFixPreviewURL          string
	AIFixTriggeredByMemberID string
	AIFixTriggeredByName     string
	AIFixTriggeredAt         *time.Time
	CreatedAt                time.Time
	TaskSeqNumber            int32
	TaskTitle                string
	TaskDescription          string
	TaskStatus               string
	TaskPriority             string
	TaskRepoID               string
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
	ReplayEventsJSON  string
	ReplayDurationMs  int32
	ReplayEventCount  int32
	ReplaySummary     string
}

// UpdateBugReportAIFixParams captures inputs for atomically recording an AI fix handoff on a bug report.
type UpdateBugReportAIFixParams struct {
	DispatchID          string
	TeamID              string
	BugID               string
	Status              string
	BranchName          string
	WorkspaceID         string
	Harness             string
	PromptSummary       string
	TriggeredByMemberID string
	TriggeredAt         time.Time
}

// UpdateBugReportAIFixStatusParams captures inputs for updating AI fix status and optional preview URL.
type UpdateBugReportAIFixStatusParams struct {
	TeamID        string
	BugID         string
	Status        string
	HasPreviewURL bool
	PreviewURL    string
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
	ID                 string
	TeamID             string
	ResourceID         string
	MemberID           string
	Kind               string
	Action             string
	RequestSummary     string
	Decision           string
	RewrittenSummary   string
	ErrorMessage       string
	DurationMS         int64
	CreatedAt          time.Time
	PermissionNodePath string
}

// CreateProxyAuditLogParams captures inputs for recording a proxy audit log entry.
type CreateProxyAuditLogParams struct {
	TeamID             string
	ResourceID         string
	MemberID           string
	Kind               string
	Action             string
	RequestSummary     string
	Decision           string
	RewrittenSummary   string
	ErrorMessage       string
	DurationMS         int64
	PermissionNodePath string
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

// RecordModelUsageAtomicParams captures inputs for atomically checking and recording team model usage.
type RecordModelUsageAtomicParams struct {
	TeamID         string
	MemberID       string
	ModelName      string
	ProviderKind   string
	InputTokens    int32
	OutputTokens   int32
	CostCents      int32
	MonthStart     time.Time
	RPMWindowStart time.Time
}

// RecordModelUsageAtomicResult captures the outcome of an atomic budget check and usage insert.
type RecordModelUsageAtomicResult struct {
	Record             ModelUsageRecord
	Exceeded           bool
	UsedCents          int64
	MonthlyBudgetCents int32
	CurrentRPM         int64
	RPMLimit           int32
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
	ID                        string
	TeamID                    string
	SourceWorkspaceID         string
	CreatorMemberID           string
	RecipientMemberID         string
	BranchName                string
	CommitSHA                 string
	HandoffNote               string
	DirtyDiffSummary          string
	UntrackedFiles            []string
	UntrackedFileContentsJSON []byte
	CachePaths                []string
	SanitizedT3StateJSON      []byte
	StrippedSecretPaths       []string
	SizeBytes                 int64
	Status                    string
	CreatedAt                 time.Time
}

// CreateWorkspaceSnapshotParams captures inputs for persisting a sanitized workspace snapshot.
type CreateWorkspaceSnapshotParams struct {
	TeamID                    string
	SourceWorkspaceID         string
	CreatorMemberID           string
	RecipientMemberID         string
	BranchName                string
	CommitSHA                 string
	HandoffNote               string
	DirtyDiffSummary          string
	UntrackedFiles            []string
	UntrackedFileContentsJSON []byte
	CachePaths                []string
	SanitizedT3StateJSON      []byte
	StrippedSecretPaths       []string
	SizeBytes                 int64
	Status                    string
}

// WorkspaceIDESessionRecord represents a short-lived local IDE bridge session (token stored as SHA-256 hash only).
type WorkspaceIDESessionRecord struct {
	ID              string
	TeamID          string
	WorkspaceID     string
	MemberID        string
	ClientKind      string
	TokenHash       string
	ExternalTokenID string
	SSHPublicKey    string
	ExpiresAt       time.Time
	RevokedAt       *time.Time
	CreatedAt       time.Time
}

// ActiveWorkspaceIDEPublicKey pairs a session owner's member ID with an active SSH public key.
type ActiveWorkspaceIDEPublicKey struct {
	MemberID     string
	SSHPublicKey string
}

// CreateWorkspaceIDESessionParams captures inputs for recording a local IDE bridge session.
type CreateWorkspaceIDESessionParams struct {
	TeamID          string
	WorkspaceID     string
	MemberID        string
	ClientKind      string
	TokenHash       string
	ExternalTokenID string
	SSHPublicKey    string
	ExpiresAt       time.Time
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
	CommitSHA           string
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
	CommitSHA           string
	TeamID              string
	RepoID              string
	RunID               string
	BranchName          string
	BaseBranch          string
	Passed              bool
	TotalCommits        int32
	UnsignedCommitsJSON string
}

// ApprovalRequestRecord represents a persisted high-risk operation approval ticket.
type ApprovalRequestRecord struct {
	ID                  string
	TeamID              string
	ResourceID          string
	ResourceName        string
	PermissionNodePath  string
	Kind                string
	RequesterMemberID   string
	RequesterName       string
	WorkspaceID         string
	RequesterHarness    string
	ActionSummary       string
	RequestPayloadJSON  string
	Status              string
	TimeoutSeconds      int32
	ExpiresAt           time.Time
	DecidedByMemberID   string
	DecidedByName       string
	DecisionNote        string
	DecidedAt           *time.Time
	ExecutedAt          *time.Time
	ExecutionStatus     string
	ExecutionResultJSON string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// CreateApprovalRequestParams captures inputs for creating a pending approval request.
type CreateApprovalRequestParams struct {
	TeamID             string
	ResourceID         string
	ResourceName       string
	PermissionNodePath string
	Kind               string
	RequesterMemberID  string
	WorkspaceID        string
	RequesterHarness   string
	ActionSummary      string
	RequestPayloadJSON string
	TimeoutSeconds     int32
	ExpiresAt          time.Time
}

// ListApprovalRequestsParams filters approval requests for a team.
type ListApprovalRequestsParams struct {
	TeamID string
	Status string
}

// DecideApprovalRequestParams captures inputs for atomically approving or rejecting a pending request.
type DecideApprovalRequestParams struct {
	TeamID            string
	ApprovalID        string
	DecidedByMemberID string
	Decision          string // "approved" or "rejected"
	DecisionNote      string
	Now               time.Time
}

// ClaimApprovalRequestParams captures inputs for atomically claiming an approved request for single-use execution.
type ClaimApprovalRequestParams struct {
	TeamID     string
	ApprovalID string
	Now        time.Time
}

// CompleteApprovalRequestExecutionParams captures execution status and sanitized result metadata.
type CompleteApprovalRequestExecutionParams struct {
	TeamID              string
	ApprovalID          string
	ExecutionStatus     string
	ExecutionResultJSON string
}

// SkillshareConfigRecord represents a team's persisted .skillshare synchronization configuration.
type SkillshareConfigRecord struct {
	ID                    string
	TeamID                string
	RepoID                string
	SourceDir             string
	Targets               []string
	RulesReadonlyLocked   bool
	ManifestJSON          []byte
	LastAuditStatus       string
	LastAuditFindingsJSON string
	LastSyncedCommitSHA   string
	LastSyncedAt          *time.Time
	UpdatedByMemberID     string
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// UpsertSkillshareConfigParams captures inputs for creating or updating a team's skillshare config.
type UpsertSkillshareConfigParams struct {
	TeamID                string
	RepoID                string
	SourceDir             string
	Targets               []string
	RulesReadonlyLocked   bool
	ManifestJSON          []byte
	LastAuditStatus       string
	LastAuditFindingsJSON string
	UpdatedByMemberID     string
}

// UpdateSkillshareSyncStateParams captures inputs for recording a skillshare sync outcome.
type UpdateSkillshareSyncStateParams struct {
	TeamID                string
	LastAuditStatus       string
	LastAuditFindingsJSON string
	LastSyncedCommitSHA   string
	LastSyncedAt          time.Time
	UpdatedByMemberID     string
}

// SkillshareAuditRunRecord represents one persisted skillshare security audit scan.
type SkillshareAuditRunRecord struct {
	ID                string
	TeamID            string
	SourceLabel       string
	Status            string
	FindingsJSON      string
	BlockedCount      int32
	WarningCount      int32
	ScannedByMemberID string
	CreatedAt         time.Time
}

// CreateSkillshareAuditRunParams captures inputs for recording a skillshare audit run.
type CreateSkillshareAuditRunParams struct {
	TeamID            string
	SourceLabel       string
	Status            string
	FindingsJSON      string
	BlockedCount      int32
	WarningCount      int32
	ScannedByMemberID string
}

// ContextFreshnessDocRecord represents a tracked markdown/rules document and its commit bookmark.
type ContextFreshnessDocRecord struct {
	ID                  string
	TeamID              string
	RepoID              string
	DocPath             string
	DocKind             string
	VerifiedAtCommitSHA string
	LatestCommitSHA     string
	Status              string
	LineCount           int32
	LineBudget          int32
	WatchedSymbolsJSON  string
	DriftReasonsJSON    string
	SyncBranchName      string
	LastCheckedAt       time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// UpsertContextFreshnessDocParams captures inputs for upserting a context freshness document record.
type UpsertContextFreshnessDocParams struct {
	TeamID              string
	RepoID              string
	DocPath             string
	DocKind             string
	VerifiedAtCommitSHA string
	LatestCommitSHA     string
	Status              string
	LineCount           int32
	LineBudget          int32
	WatchedSymbolsJSON  string
	DriftReasonsJSON    string
	SyncBranchName      string
}

// UpdateContextFreshnessDocSyncParams captures inputs for syncing/re-verifying a freshness document.
type UpdateContextFreshnessDocSyncParams struct {
	TeamID              string
	DocID               string
	VerifiedAtCommitSHA string
	Status              string
	DriftReasonsJSON    string
	SyncBranchName      string
}

// RuleLintDistillationRecord represents a natural-language rule distilled into a deterministic lint snippet.
type RuleLintDistillationRecord struct {
	ID                   string
	TeamID               string
	DocID                string
	RuleText             string
	ViolationCount       int32
	TargetLinter         string
	GeneratedLintSnippet string
	PromptLinesSaved     int32
	Status               string
	CreatedByMemberID    string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// CreateRuleLintDistillationParams captures inputs for persisting a distilled lint rule.
type CreateRuleLintDistillationParams struct {
	TeamID               string
	DocID                string
	RuleText             string
	ViolationCount       int32
	TargetLinter         string
	GeneratedLintSnippet string
	PromptLinesSaved     int32
	CreatedByMemberID    string
}

// FileLaneClaimRecord represents an active or persisted F3.6 file-lane claim.
type FileLaneClaimRecord struct {
	ID                string
	TeamID            string
	WorkspaceID       string
	MemberID          string
	MemberDisplayName string
	TaskID            string
	BranchName        string
	LaneMode          string
	Paths             []string
	HarnessType       string
	LastHeartbeatAt   time.Time
	ExpiresAt         time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// UpsertFileLaneClaimParams captures inputs for upserting a member's soft or hard file lane claim.
type UpsertFileLaneClaimParams struct {
	TeamID      string
	WorkspaceID string
	MemberID    string
	TaskID      string
	BranchName  string
	LaneMode    string
	Paths       []string
	HarnessType string
	Now         time.Time
	ExpiresAt   time.Time
}

// AcquireHardFileLaneLockParams captures inputs for atomically checking conflicts and acquiring a hard file-lane lock.
type AcquireHardFileLaneLockParams struct {
	TeamID      string
	WorkspaceID string
	MemberID    string
	TaskID      string
	BranchName  string
	Paths       []string
	HarnessType string
	Force       bool
	Now         time.Time
	ExpiresAt   time.Time
}

// FileLaneCollisionPair identifies an active (otherClaimID, path) overlap pair for a claim.
type FileLaneCollisionPair struct {
	OtherClaimID string
	Path         string
}

// FileLaneCollisionRecord represents a detected file-lane overlap between active claims.
type FileLaneCollisionRecord struct {
	ID                         string
	TeamID                     string
	Path                       string
	ActiveClaimID              string
	CollidingClaimID           string
	ActiveMemberID             string
	ActiveMemberDisplayName    string
	CollidingMemberID          string
	CollidingMemberDisplayName string
	ActiveBranchName           string
	CollidingBranchName        string
	Severity                   string
	Status                     string
	AvoidanceHint              string
	ResolvedByMemberID         string
	ResolvedAt                 *time.Time
	CreatedAt                  time.Time
	UpdatedAt                  time.Time
}

// UpsertFileLaneCollisionParams captures inputs for recording or refreshing an open collision.
type UpsertFileLaneCollisionParams struct {
	TeamID            string
	Path              string
	ActiveClaimID     string
	CollidingClaimID  string
	ActiveMemberID    string
	CollidingMemberID string
	Severity          string
	AvoidanceHint     string
	Now               time.Time
}

// ResolveFileLaneCollisionParams captures inputs for acknowledging or resolving a collision.
type ResolveFileLaneCollisionParams struct {
	TeamID             string
	CollisionID        string
	Status             string
	ResolvedByMemberID string
	Now                time.Time
}

// ArenaSynthesisRecord represents an F4.6 multi-branch highlight synthesis job and target candidate.
type ArenaSynthesisRecord struct {
	ID                 string
	TeamID             string
	TopicID            string
	ResultCandidateID  string
	SourcePinIDs       []string
	SourceCandidateIDs []string
	SynthesisPrompt    string
	HarnessType        string
	Status             string
	CreatedByMemberID  string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// CreateArenaSynthesisParams captures inputs for persisting a hybrid synthesis record.
type CreateArenaSynthesisParams struct {
	TeamID             string
	TopicID            string
	ResultCandidateID  string
	SourcePinIDs       []string
	SourceCandidateIDs []string
	SynthesisPrompt    string
	HarnessType        string
	Status             string
	CreatedByMemberID  string
}

// ArenaShareLinkRecord represents an F4.7 time-limited external review link (hashed token & access code only).
type ArenaShareLinkRecord struct {
	ID                string
	TeamID            string
	TopicID           string
	TokenHash         string
	AccessCodeHash    string
	Label             string
	AllowPins         bool
	AllowVotes        bool
	ExpiresAt         time.Time
	RevokedAt         *time.Time
	FailedAttempts    int32
	LockedUntil       *time.Time
	CreatedByMemberID string
	LastAccessedAt    *time.Time
	CreatedAt         time.Time
	GuestPinCount     int32
	GuestVoteCount    int32
}

// VerifyArenaShareLinkAccessParams captures inputs for atomic FOR UPDATE verification of a share link's access code.
type VerifyArenaShareLinkAccessParams struct {
	TokenHash      string
	Now            time.Time
	LockThreshold  int32
	LockUntil      time.Time
	AccessCodeHash string
	CodeMatched    bool
}

// CreateArenaShareLinkParams captures inputs for persisting a shareable review link.
type CreateArenaShareLinkParams struct {
	TeamID            string
	TopicID           string
	TokenHash         string
	AccessCodeHash    string
	Label             string
	AllowPins         bool
	AllowVotes        bool
	ExpiresAt         time.Time
	CreatedByMemberID string
}

// ArenaGuestPinRecord represents an external reviewer pin comment attached to a candidate.
type ArenaGuestPinRecord struct {
	ID          string
	TeamID      string
	TopicID     string
	CandidateID string
	ShareLinkID string
	GuestName   string
	GuestKey    string
	XPct        float64
	YPct        float64
	Body        string
	CreatedAt   time.Time
}

// CreateArenaGuestPinParams captures inputs for creating an external guest review pin.
type CreateArenaGuestPinParams struct {
	TeamID      string
	TopicID     string
	CandidateID string
	ShareLinkID string
	GuestName   string
	GuestKey    string
	XPct        float64
	YPct        float64
	Body        string
}

// ArenaGuestVoteRecord represents an external guest reviewer vote on a candidate.
type ArenaGuestVoteRecord struct {
	ID          string
	TeamID      string
	TopicID     string
	CandidateID string
	ShareLinkID string
	GuestKey    string
	GuestName   string
	CreatedAt   time.Time
}

// SetArenaGuestVoteParams captures inputs for toggling an external guest vote.
type SetArenaGuestVoteParams struct {
	TeamID      string
	TopicID     string
	CandidateID string
	ShareLinkID string
	GuestKey    string
	GuestName   string
	Voted       bool
}

// TeamBotProfileRecord represents a team bot member profile and live workload/spend summary.
type TeamBotProfileRecord struct {
	MemberID            string
	TeamID              string
	DisplayName         string
	Slug                string
	HarnessType         string
	ModelID             string
	Status              string
	MonthlyBudgetCents  int32
	EgressAllowlist     []string
	RulesReadonlyLocked bool
	MaxConcurrentJobs   int32
	RunningJobCount     int32
	QueuedJobCount      int32
	MonthSpendCents     int64
	CreatedByMemberID   string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// CreateTeamBotParams captures inputs for creating a team bot member and profile.
type CreateTeamBotParams struct {
	TeamID              string
	DisplayName         string
	Slug                string
	HarnessType         string
	ModelID             string
	MonthlyBudgetCents  int32
	EgressAllowlist     []string
	RulesReadonlyLocked bool
	MaxConcurrentJobs   int32
	RoleIDs             []string
	CreatedByMemberID   string
}

// UpdateTeamBotParams captures mutable profile updates for a team bot.
type UpdateTeamBotParams struct {
	TeamID              string
	BotMemberID         string
	DisplayName         string
	HarnessType         string
	ModelID             string
	Status              string
	MonthlyBudgetCents  int32
	EgressAllowlist     []string
	RulesReadonlyLocked bool
	MaxConcurrentJobs   int32
}

// AsyncAgentJobRecord represents an F8.1 autonomous bot job and its PR/handoff receipt.
type AsyncAgentJobRecord struct {
	ID                   string
	TeamID               string
	BotMemberID          string
	BotDisplayName       string
	BotSlug              string
	SponsorMemberID      string
	SponsorDisplayName   string
	TaskID               string
	BugID                string
	RepoID               string
	Title                string
	Instructions         string
	BaseBranch           string
	WorkingBranch        string
	Priority             string
	QueuePosition        int32
	BlockedReason        string
	DependsOnJobID       string
	Status               string
	StatusDetail         string
	PRNumber             int32
	PRURL                string
	PRCommitSHA          string
	SnapshotID           string
	FileLaneClaimID      string
	TargetPaths          []string
	TouchedPaths         []string
	RuleViolationBlocked bool
	EgressPolicyApplied  bool
	StartedAt            *time.Time
	FinishedAt           *time.Time
	CancelledByMemberID  string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// ListAsyncAgentJobsParams filters team bot jobs.
type ListAsyncAgentJobsParams struct {
	TeamID      string
	BotMemberID string
	Status      string
}

// CreateAsyncAgentJobParams captures inputs for queuing a bot job.
type CreateAsyncAgentJobParams struct {
	TeamID          string
	BotMemberID     string
	SponsorMemberID string
	TaskID          string
	BugID           string
	RepoID          string
	Title           string
	Instructions    string
	BaseBranch      string
	WorkingBranch   string
	Priority        string
	QueuePosition   int32
	DependsOnJobID  string
	TargetPaths     []string
	Now             time.Time
}

// StartAsyncAgentJobParams captures inputs for atomically starting a queued bot job.
type StartAsyncAgentJobParams struct {
	TeamID          string
	JobID           string
	WorkingBranch   string
	FileLaneClaimID string
	Now             time.Time
}

// StopAsyncAgentJobParams captures inputs for cancelling/yielding a bot job.
type StopAsyncAgentJobParams struct {
	TeamID              string
	JobID               string
	CancelledByMemberID string
	Detail              string
	Now                 time.Time
}

// CompleteAsyncAgentJobConflictParams captures inputs for freezing a conflict handoff on a bot job.
type CompleteAsyncAgentJobConflictParams struct {
	TeamID       string
	JobID        string
	SnapshotID   string
	Snapshot     *CreateWorkspaceSnapshotParams
	TouchedPaths []string
	Detail       string
	Now          time.Time
}

// CompleteAsyncAgentJobPRParams captures inputs for recording a verified remote PR receipt on a bot job.
type CompleteAsyncAgentJobPRParams struct {
	TeamID       string
	JobID        string
	PRNumber     int32
	PRURL        string
	PRCommitSHA  string
	TouchedPaths []string
	Detail       string
	Now          time.Time
}

// RuleProposalRecord represents a bot-submitted rule change proposal.
type RuleProposalRecord struct {
	ID                string
	TeamID            string
	BotMemberID       string
	BotDisplayName    string
	JobID             string
	TargetFile        string
	Summary           string
	DiffSnippet       string
	Rationale         string
	Status            string
	DecidedByMemberID string
	DecidedByName     string
	DecisionNote      string
	DecidedAt         *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// CreateRuleProposalParams captures inputs for submitting a rule proposal.
type CreateRuleProposalParams struct {
	TeamID      string
	BotMemberID string
	JobID       string
	TargetFile  string
	Summary     string
	DiffSnippet string
	Rationale   string
}

// DecideRuleProposalParams captures inputs for accepting or rejecting a rule proposal.
type DecideRuleProposalParams struct {
	TeamID            string
	ProposalID        string
	DecidedByMemberID string
	Decision          string
	DecisionNote      string
	Now               time.Time
}

// ReorderPipelineStagesParams captures inputs for reordering stages within a pipeline run.
type ReorderPipelineStagesParams struct {
	TeamID   string
	RunID    string
	StageIDs []string
}

// TrustProofCardRecord represents a persisted heterogeneous dual-blind verification proof card.
type TrustProofCardRecord struct {
	ID                        string
	TeamID                    string
	RepoID                    string
	TopicID                   string
	CandidateID               string
	PipelineRunID             string
	BranchName                string
	BaseBranch                string
	CommitSHA                 string
	PRNumber                  int32
	BuilderEngine             string
	VerifierEngine            string
	HeterogeneousVerified     bool
	FallbackSameOrigin        bool
	VerifierReadonly          bool
	VerifierEgressAllowlisted bool
	OverallStatus             string
	AcceptanceCriteriaJSON    string
	VisualContractSummaryJSON string
	QASignalsJSON             string
	TopRisksJSON              string
	UnverifiedScopesJSON      string
	RawDiffSummary            string
	RawDiffLineCount          int32
	DiffTruncated             bool
	GeneratedByMemberID       string
	GeneratedByName           string
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

// ListTrustProofCardsParams filters trust proof cards for a team space.
type ListTrustProofCardsParams struct {
	TeamID        string
	CandidateID   string
	PipelineRunID string
	BranchName    string
}

// CreateTrustProofCardParams captures inputs for persisting a trust proof card.
type CreateTrustProofCardParams struct {
	TeamID                    string
	RepoID                    string
	TopicID                   string
	CandidateID               string
	PipelineRunID             string
	BranchName                string
	BaseBranch                string
	CommitSHA                 string
	PRNumber                  int32
	BuilderEngine             string
	VerifierEngine            string
	HeterogeneousVerified     bool
	FallbackSameOrigin        bool
	VerifierReadonly          bool
	VerifierEgressAllowlisted bool
	OverallStatus             string
	AcceptanceCriteriaJSON    string
	VisualContractSummaryJSON string
	QASignalsJSON             string
	TopRisksJSON              string
	UnverifiedScopesJSON      string
	RawDiffSummary            string
	RawDiffLineCount          int32
	DiffTruncated             bool
	GeneratedByMemberID       string
}

// DocCheckRuleRecord represents a source-to-doc synchronization rule.
type DocCheckRuleRecord struct {
	ID                string
	TeamID            string
	RepoID            string
	Name              string
	SourceGlob        string
	RequiredDocGlobs  []string
	Enforcement       string
	Enabled           bool
	CreatedByMemberID string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// CreateDocCheckRuleParams captures inputs for creating a doc check rule.
type CreateDocCheckRuleParams struct {
	TeamID            string
	RepoID            string
	Name              string
	SourceGlob        string
	RequiredDocGlobs  []string
	Enforcement       string
	Enabled           bool
	CreatedByMemberID string
}

// DocCheckResultRecord represents a persisted Doc Check execution result.
type DocCheckResultRecord struct {
	BaseBranch            string
	VerifiedDiff          bool
	ID                    string
	TeamID                string
	RepoID                string
	RunID                 string
	BranchName            string
	CommitSHA             string
	Enforcement           string
	Status                string
	BrokenLinksJSON       string
	LintIssuesJSON        string
	MissingDocUpdatesJSON string
	FreshnessStatus       string
	Summary               string
	CheckedByMemberID     string
	CheckedAt             time.Time
}

// ListDocCheckResultsParams filters doc check results for a team space.
type ListDocCheckResultsParams struct {
	TeamID     string
	BranchName string
	RunID      string
	RepoID     string
}

// CreateDocCheckResultParams captures inputs for persisting a doc check result.
type CreateDocCheckResultParams struct {
	BaseBranch            string
	VerifiedDiff          bool
	TeamID                string
	RepoID                string
	RunID                 string
	BranchName            string
	CommitSHA             string
	Enforcement           string
	Status                string
	BrokenLinksJSON       string
	LintIssuesJSON        string
	MissingDocUpdatesJSON string
	FreshnessStatus       string
	Summary               string
	CheckedByMemberID     string
	UpdatePipelineStage   bool
	StageMetadataJSON     string
}

// ReleaseRecord represents an immutable release gate or rollback record.
type ReleaseRecord struct {
	IsActive              bool
	ID                    string
	TeamID                string
	RepoID                string
	PipelineRunID         string
	TargetEnvironment     string
	VersionTag            string
	CommitSHA             string
	BranchName            string
	ImageOrArtifactRef    string
	Status                string
	PreviousReleaseID     string
	RolledBackToReleaseID string
	RequestedByMemberID   string
	RequestedByName       string
	ApprovedByMemberID    string
	ApprovedByName        string
	ApprovedAt            *time.Time
	DecisionNote          string
	RolledBackByMemberID  string
	RolledBackByName      string
	RolledBackAt          *time.Time
	RollbackReason        string
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// ListReleaseRecordsParams filters release records for a team space.
type ListReleaseRecordsParams struct {
	TeamID            string
	TargetEnvironment string
	Status            string
}

// CreateReleaseRecordParams captures inputs for requesting a gated release.
type CreateReleaseRecordParams struct {
	TeamID              string
	RepoID              string
	PipelineRunID       string
	TargetEnvironment   string
	VersionTag          string
	CommitSHA           string
	BranchName          string
	ImageOrArtifactRef  string
	RequestedByMemberID string
}

// DecideReleaseRecordParams captures inputs for approving or rejecting a waiting_approval release.
type DecideReleaseRecordParams struct {
	TeamID             string
	ReleaseID          string
	Decision           string // "released" | "rejected"
	ApprovedByMemberID string
	DecisionNote       string
	IgnorePendingDCO   bool
	Now                time.Time
}

// RollbackReleaseRecordParams captures inputs for atomically rolling back a released version.
type RollbackReleaseRecordParams struct {
	TeamID               string
	ReleaseID            string
	TargetReleaseID      string
	RolledBackByMemberID string
	RollbackReason       string
	Now                  time.Time
}

// RollbackReleaseResult holds the superseded release and the newly created rollback release record.
type RollbackReleaseResult struct {
	RolledBack ReleaseRecord
	Restored   ReleaseRecord
}

// ComputePipelineRunStatus derives a pipeline run's overall status from its ordered stages.
func ComputePipelineRunStatus(stages []PipelineStageRecord) string {
	if len(stages) == 0 {
		return "pending"
	}
	hasRunning := false
	hasWaitingApproval := false
	hasWarning := false
	allPassed := true
	for _, st := range stages {
		switch st.Status {
		case "failed":
			return "failed"
		case "running":
			hasRunning = true
			allPassed = false
		case "waiting_approval":
			hasWaitingApproval = true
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
	if hasWaitingApproval {
		return "waiting_approval"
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
	GetPersonalWorkspaceByID(ctx context.Context, workspaceID string) (WorkspaceRecord, error)
	ExistsPreviewSlugInTeam(ctx context.Context, teamID, slug string) (bool, error)
	FindMemberWorkspaceByBranch(ctx context.Context, teamID, memberID, branchName string) (WorkspaceRecord, error)
	FindMemberWorkspaceByBranchAndRepo(ctx context.Context, teamID, memberID, branchName, repoID string) (WorkspaceRecord, error)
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
	RecordTeamModelUsageAtomic(ctx context.Context, params RecordModelUsageAtomicParams) (RecordModelUsageAtomicResult, error)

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
	GetWorkspaceIDESession(ctx context.Context, teamID, workspaceID, sessionID string) (WorkspaceIDESessionRecord, error)
	GetWorkspaceIDESessionByTokenHash(ctx context.Context, tokenHash string) (WorkspaceIDESessionRecord, error)
	ListActiveWorkspaceIDEPublicKeys(ctx context.Context, workspaceID string) ([]ActiveWorkspaceIDEPublicKey, error)
	CreateWorkspaceIDESession(ctx context.Context, params CreateWorkspaceIDESessionParams) (WorkspaceIDESessionRecord, error)
	RevokeWorkspaceIDESession(ctx context.Context, teamID, workspaceID, sessionID string) (WorkspaceIDESessionRecord, error)

	ListQAPreviewCandidates(ctx context.Context, teamID string) ([]QAPreviewCandidateRecord, error)
	CreateBugReportWithTask(ctx context.Context, params CreateBugReportParams) (BugReportRecord, error)
	ListBugReports(ctx context.Context, teamID string) ([]BugReportRecord, error)
	GetBugReport(ctx context.Context, teamID, bugID string) (BugReportRecord, error)
	GetBugReportByTask(ctx context.Context, teamID, taskID string) (BugReportRecord, error)
	UpdateBugReportAIFix(ctx context.Context, params UpdateBugReportAIFixParams) (BugReportRecord, error)
	ReserveBugAIFix(ctx context.Context, teamID, bugID string) (string, error)
	ReleaseBugAIFixReservation(ctx context.Context, teamID, bugID, dispatchID string) error
	UpdateBugReportAIFixStatus(ctx context.Context, params UpdateBugReportAIFixStatusParams) (BugReportRecord, error)

	ListPipelineRuns(ctx context.Context, teamID string) ([]PipelineRunRecord, error)
	GetPipelineRun(ctx context.Context, teamID, runID string) (PipelineRunRecord, error)
	CreatePipelineRun(ctx context.Context, params CreatePipelineRunParams) (PipelineRunRecord, error)
	UpdatePipelineStage(ctx context.Context, params UpdatePipelineStageParams) (PipelineRunRecord, error)
	UpdatePipelineStageByKey(ctx context.Context, params UpdatePipelineStageByKeyParams) (PipelineRunRecord, error)
	CreateDCOCheckResult(ctx context.Context, params CreateDCOCheckResultParams) (DCOCheckResultRecord, error)
	ListDCOCheckResults(ctx context.Context, teamID string) ([]DCOCheckResultRecord, error)

	CreateApprovalRequest(ctx context.Context, params CreateApprovalRequestParams) (ApprovalRequestRecord, error)
	ListApprovalRequests(ctx context.Context, params ListApprovalRequestsParams) ([]ApprovalRequestRecord, error)
	GetApprovalRequest(ctx context.Context, teamID, approvalID string) (ApprovalRequestRecord, error)
	ExpireStaleApprovalRequests(ctx context.Context, teamID string, now time.Time) ([]ApprovalRequestRecord, error)
	DecideApprovalRequest(ctx context.Context, params DecideApprovalRequestParams) (ApprovalRequestRecord, error)
	ClaimApprovalRequestForExecution(ctx context.Context, params ClaimApprovalRequestParams) (ApprovalRequestRecord, error)
	CompleteApprovalRequestExecution(ctx context.Context, params CompleteApprovalRequestExecutionParams) (ApprovalRequestRecord, error)

	GetSkillshareConfig(ctx context.Context, teamID string) (SkillshareConfigRecord, error)
	UpsertSkillshareConfig(ctx context.Context, params UpsertSkillshareConfigParams) (SkillshareConfigRecord, error)
	UpdateSkillshareSyncState(ctx context.Context, params UpdateSkillshareSyncStateParams) (SkillshareConfigRecord, error)
	CreateSkillshareAuditRun(ctx context.Context, params CreateSkillshareAuditRunParams) (SkillshareAuditRunRecord, error)
	ListSkillshareAuditRuns(ctx context.Context, teamID string, limit int32) ([]SkillshareAuditRunRecord, error)

	ListContextFreshnessDocs(ctx context.Context, teamID string) ([]ContextFreshnessDocRecord, error)
	GetContextFreshnessDoc(ctx context.Context, teamID, docID string) (ContextFreshnessDocRecord, error)
	UpsertContextFreshnessDoc(ctx context.Context, params UpsertContextFreshnessDocParams) (ContextFreshnessDocRecord, error)
	UpdateContextFreshnessDocSync(ctx context.Context, params UpdateContextFreshnessDocSyncParams) (ContextFreshnessDocRecord, error)

	ListRuleLintDistillations(ctx context.Context, teamID string) ([]RuleLintDistillationRecord, error)
	GetRuleLintDistillation(ctx context.Context, teamID, distillationID string) (RuleLintDistillationRecord, error)
	CreateRuleLintDistillation(ctx context.Context, params CreateRuleLintDistillationParams) (RuleLintDistillationRecord, error)
	UpdateRuleLintDistillationStatus(ctx context.Context, teamID, distillationID, status string) (RuleLintDistillationRecord, error)

	ListActiveFileLaneClaims(ctx context.Context, teamID, branchName string, now time.Time) ([]FileLaneClaimRecord, error)
	GetFileLaneClaim(ctx context.Context, teamID, claimID string) (FileLaneClaimRecord, error)
	UpsertFileLaneClaim(ctx context.Context, params UpsertFileLaneClaimParams) (FileLaneClaimRecord, error)
	AcquireHardFileLaneLock(ctx context.Context, params AcquireHardFileLaneLockParams) (FileLaneClaimRecord, error)
	DeleteFileLaneClaim(ctx context.Context, teamID, claimID, resolvedByMemberID string, now time.Time) error
	ListFileLaneCollisions(ctx context.Context, teamID, branchName string, now time.Time) ([]FileLaneCollisionRecord, error)
	GetFileLaneCollision(ctx context.Context, teamID, collisionID string) (FileLaneCollisionRecord, error)
	UpsertFileLaneCollision(ctx context.Context, params UpsertFileLaneCollisionParams) (FileLaneCollisionRecord, error)
	ResolveStaleOpenFileLaneCollisions(ctx context.Context, teamID, claimID, resolvedByMemberID string, activePairs []FileLaneCollisionPair, now time.Time) error
	ResolveFileLaneCollision(ctx context.Context, params ResolveFileLaneCollisionParams) (FileLaneCollisionRecord, error)

	CreateArenaSynthesis(ctx context.Context, params CreateArenaSynthesisParams) (ArenaSynthesisRecord, error)
	CreateSynthesisCandidate(ctx context.Context, candidate CreateArenaCandidateParams, synthesis CreateArenaSynthesisParams) (ArenaCandidateRecord, ArenaSynthesisRecord, error)
	ListArenaSynthesesByTopic(ctx context.Context, teamID, topicID string) ([]ArenaSynthesisRecord, error)

	CreateArenaShareLink(ctx context.Context, params CreateArenaShareLinkParams) (ArenaShareLinkRecord, error)
	ListArenaShareLinksByTopic(ctx context.Context, teamID, topicID string) ([]ArenaShareLinkRecord, error)
	GetArenaShareLinkByID(ctx context.Context, teamID, linkID string) (ArenaShareLinkRecord, error)
	GetArenaShareLinkByTokenHash(ctx context.Context, tokenHash string) (ArenaShareLinkRecord, error)
	RevokeArenaShareLink(ctx context.Context, teamID, topicID, linkID string, now time.Time) error
	RecordArenaShareLinkFailedAttempt(ctx context.Context, linkID string, now time.Time, lockThreshold int32, lockUntil time.Time) (ArenaShareLinkRecord, error)
	ResetArenaShareLinkAccess(ctx context.Context, linkID string, now time.Time) (ArenaShareLinkRecord, error)
	VerifyArenaShareLinkAccess(ctx context.Context, params VerifyArenaShareLinkAccessParams) (ArenaShareLinkRecord, bool, error)
	CreateArenaGuestPin(ctx context.Context, params CreateArenaGuestPinParams) (ArenaGuestPinRecord, error)
	ListArenaGuestPinsByTopic(ctx context.Context, teamID, topicID string) ([]ArenaGuestPinRecord, error)
	SetArenaGuestVote(ctx context.Context, params SetArenaGuestVoteParams) (int32, error)
	ListArenaGuestVotesByTopic(ctx context.Context, teamID, topicID string) ([]ArenaGuestVoteRecord, error)

	ListTeamBotProfiles(ctx context.Context, teamID string, monthStart time.Time) ([]TeamBotProfileRecord, error)
	GetTeamBotProfile(ctx context.Context, teamID, botMemberID string, monthStart time.Time) (TeamBotProfileRecord, error)
	CreateTeamBot(ctx context.Context, params CreateTeamBotParams) (TeamBotProfileRecord, error)
	UpdateTeamBot(ctx context.Context, params UpdateTeamBotParams, monthStart time.Time) (TeamBotProfileRecord, error)
	DeleteTeamBot(ctx context.Context, teamID, botMemberID string) error

	ListAsyncAgentJobs(ctx context.Context, params ListAsyncAgentJobsParams) ([]AsyncAgentJobRecord, error)
	GetAsyncAgentJob(ctx context.Context, teamID, jobID string) (AsyncAgentJobRecord, error)
	CreateAsyncAgentJob(ctx context.Context, params CreateAsyncAgentJobParams) (AsyncAgentJobRecord, error)
	UpdateAsyncAgentJobWorkingBranch(ctx context.Context, teamID, jobID, workingBranch string) error
	UpdateAsyncAgentJobQueuePositions(ctx context.Context, teamID string, positions map[string]int32) error
	StartAsyncAgentJob(ctx context.Context, params StartAsyncAgentJobParams) (AsyncAgentJobRecord, error)
	StopAsyncAgentJob(ctx context.Context, params StopAsyncAgentJobParams) (AsyncAgentJobRecord, error)
	CompleteAsyncAgentJobConflict(ctx context.Context, params CompleteAsyncAgentJobConflictParams) (AsyncAgentJobRecord, error)
	CompleteAsyncAgentJobPR(ctx context.Context, params CompleteAsyncAgentJobPRParams) (AsyncAgentJobRecord, error)
	MarkAsyncAgentJobRuleViolation(ctx context.Context, teamID, jobID, detail string, touchedPaths []string) (AsyncAgentJobRecord, error)

	ListRuleProposals(ctx context.Context, teamID, status string) ([]RuleProposalRecord, error)
	GetRuleProposal(ctx context.Context, teamID, proposalID string) (RuleProposalRecord, error)
	CreateRuleProposal(ctx context.Context, params CreateRuleProposalParams) (RuleProposalRecord, error)
	DecideRuleProposal(ctx context.Context, params DecideRuleProposalParams) (RuleProposalRecord, error)

	ReorderPipelineStages(ctx context.Context, params ReorderPipelineStagesParams) (PipelineRunRecord, error)

	ListTrustProofCards(ctx context.Context, params ListTrustProofCardsParams) ([]TrustProofCardRecord, error)
	GetTrustProofCard(ctx context.Context, teamID, cardID string) (TrustProofCardRecord, error)
	CreateTrustProofCard(ctx context.Context, params CreateTrustProofCardParams) (TrustProofCardRecord, error)

	ListDocCheckRules(ctx context.Context, teamID string) ([]DocCheckRuleRecord, error)
	GetDocCheckRule(ctx context.Context, teamID, ruleID string) (DocCheckRuleRecord, error)
	CreateDocCheckRule(ctx context.Context, params CreateDocCheckRuleParams) (DocCheckRuleRecord, error)
	DeleteDocCheckRule(ctx context.Context, teamID, ruleID string) error
	ListDocCheckResults(ctx context.Context, params ListDocCheckResultsParams) ([]DocCheckResultRecord, error)
	CreateDocCheckResult(ctx context.Context, params CreateDocCheckResultParams) (DocCheckResultRecord, error)

	ListReleaseRecords(ctx context.Context, params ListReleaseRecordsParams) ([]ReleaseRecord, error)
	GetReleaseRecord(ctx context.Context, teamID, releaseID string) (ReleaseRecord, error)
	CreateReleaseRecord(ctx context.Context, params CreateReleaseRecordParams) (ReleaseRecord, error)
	DecideReleaseRecord(ctx context.Context, params DecideReleaseRecordParams) (ReleaseRecord, error)
	RollbackReleaseRecord(ctx context.Context, params RollbackReleaseRecordParams) (RollbackReleaseResult, error)
}
