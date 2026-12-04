import type { components } from "./schema.d.ts";

export type AclEffectiveResponse =
  components["schemas"]["AclEffectiveResponse"];
export type AclEffectiveSourceType =
  components["schemas"]["AclEffectiveSourceType"];
export type AclEntry = components["schemas"]["AclEntry"];
export type AclLandingView = components["schemas"]["AclLandingView"];
export type AclMemberSummary = components["schemas"]["AclMemberSummary"];
export type AclMode = components["schemas"]["AclMode"];
export type AclNodeKind = components["schemas"]["AclNodeKind"];
export type AclOverviewResponse = components["schemas"]["AclOverviewResponse"];
export type AclPermission = components["schemas"]["AclPermission"];
export type AclSubjectType = components["schemas"]["AclSubjectType"];
export type AdoptArenaCandidateResponse =
  components["schemas"]["AdoptArenaCandidateResponse"];
export type ApiError = components["schemas"]["Error"];
export type ArenaCandidate = components["schemas"]["ArenaCandidate"];
export type ArenaCandidateStatus =
  components["schemas"]["ArenaCandidateStatus"];
export type ArenaCleanupResult = components["schemas"]["ArenaCleanupResult"];
export type ArenaCleanupStatus = components["schemas"]["ArenaCleanupStatus"];
export type ArenaPinComment = components["schemas"]["ArenaPinComment"];
export type ArenaTopicDetail = components["schemas"]["ArenaTopicDetail"];
export type ArenaTopicStatus = components["schemas"]["ArenaTopicStatus"];
export type ArenaTopicSummary = components["schemas"]["ArenaTopicSummary"];
export type ArenaVoteResponse = components["schemas"]["ArenaVoteResponse"];
export type AuthConfig = components["schemas"]["AuthConfig"];
export type AuthSessionResponse = components["schemas"]["AuthSessionResponse"];
export type BlueprintAITools = components["schemas"]["BlueprintAITools"];
export type BlueprintRolePreset = components["schemas"]["BlueprintRolePreset"];
export type BugReport = components["schemas"]["BugReport"];
export type ByosAccountSharing = components["schemas"]["ByosAccountSharing"];
export type CapabilityDefinition = components["schemas"]["CapabilityDefinition"];
export type CapabilityKey = components["schemas"]["CapabilityKey"];
export type CloneWorkspaceSnapshotResponse =
  components["schemas"]["CloneWorkspaceSnapshotResponse"];
export type ContainerProxyAction =
  components["schemas"]["ContainerProxyAction"];
export type ContainerProxyActionResponse =
  components["schemas"]["ContainerProxyActionResponse"];
export type CreateWorkspaceIDESessionResponse =
  components["schemas"]["CreateWorkspaceIDESessionResponse"];
export type CredentialMountPolicy = components["schemas"]["CredentialMountPolicy"];
export type DCOCheckResult = components["schemas"]["DCOCheckResult"];
export type DCOSignoffResponse = components["schemas"]["DCOSignoffResponse"];
export type EffectivePermission = components["schemas"]["EffectivePermission"];
export type GitProvider = components["schemas"]["GitProvider"];
export type GitRepository = components["schemas"]["GitRepository"];
export type HTTPProxyMethod = components["schemas"]["HTTPProxyMethod"];
export type HTTPProxyResponse = components["schemas"]["HTTPProxyResponse"];
export type HarnessType = components["schemas"]["HarnessType"];
export type IDEClientKind = components["schemas"]["IDEClientKind"];
export type LaunchTaskDeskResponse = components["schemas"]["LaunchTaskDeskResponse"];
export type LocalLLMHealthResponse =
  components["schemas"]["LocalLLMHealthResponse"];
export type LocalLLMHealthStatus =
  components["schemas"]["LocalLLMHealthStatus"];
export type LocalLLMProvider = components["schemas"]["LocalLLMProvider"];
export type LocalLLMProviderType =
  components["schemas"]["LocalLLMProviderType"];
export type ManagedResource = components["schemas"]["ManagedResource"];
export type ManagedResourceKind = components["schemas"]["ManagedResourceKind"];
export type ManagedResourcePolicy =
  components["schemas"]["ManagedResourcePolicy"];
export type ModelAuthMode = components["schemas"]["ModelAuthMode"];
export type ModelBudgetResponse = components["schemas"]["ModelBudgetResponse"];
export type ModelBudgetStatus = components["schemas"]["ModelBudgetStatus"];
export type ModelGatewayCheckResponse = components["schemas"]["ModelGatewayCheckResponse"];
export type PermissionNode = components["schemas"]["PermissionNode"];
export type PersonalWorkspace = components["schemas"]["PersonalWorkspace"];
export type PipelineRun = components["schemas"]["PipelineRun"];
export type PipelineStage = components["schemas"]["PipelineStage"];
export type PipelineStatus = components["schemas"]["PipelineStatus"];
export type PipelineTriggerSource =
  components["schemas"]["PipelineTriggerSource"];
export type PreviewArtifact = components["schemas"]["PreviewArtifact"];
export type PreviewArtifactStatus =
  components["schemas"]["PreviewArtifactStatus"];
export type PreviewArtifactType = components["schemas"]["PreviewArtifactType"];
export type PreviewRouteResolution =
  components["schemas"]["PreviewRouteResolution"];
export type ProxyAuditLog = components["schemas"]["ProxyAuditLog"];
export type QAPreviewCandidate = components["schemas"]["QAPreviewCandidate"];
export type RegistrationMode = components["schemas"]["RegistrationMode"];
export type RotateCIWebhookSecretResponse =
  components["schemas"]["RotateCIWebhookSecretResponse"];
export type SQLProxyQueryResponse =
  components["schemas"]["SQLProxyQueryResponse"];
export type SSHProxyExecResponse =
  components["schemas"]["SSHProxyExecResponse"];
export type SyncGitRepoResponse = components["schemas"]["SyncGitRepoResponse"];
export type TaskCard = components["schemas"]["TaskCard"];
export type TaskKind = components["schemas"]["TaskKind"];
export type TaskPrStatus = components["schemas"]["TaskPrStatus"];
export type TaskPriority = components["schemas"]["TaskPriority"];
export type TaskStatus = components["schemas"]["TaskStatus"];
export type Team = components["schemas"]["Team"];
export type TeamInvite = components["schemas"]["TeamInvite"];
export type TeamMember = components["schemas"]["TeamMember"];
export type TeamModelAuthConfig = components["schemas"]["TeamModelAuthConfig"];
export type TeamRole = components["schemas"]["TeamRole"];
export type UnsignedCommit = components["schemas"]["UnsignedCommit"];
export type User = components["schemas"]["User"];
export type WorkspaceActionResponse = components["schemas"]["WorkspaceActionResponse"];
export type WorkspaceBlueprint = components["schemas"]["WorkspaceBlueprint"];
export type WorkspaceIDESession = components["schemas"]["WorkspaceIDESession"];
export type WorkspaceModelPolicy = components["schemas"]["WorkspaceModelPolicy"];
export type WorkspaceSnapshot = components["schemas"]["WorkspaceSnapshot"];
export type WorkspaceSnapshotStatus =
  components["schemas"]["WorkspaceSnapshotStatus"];
export type WorkspaceStatus = components["schemas"]["WorkspaceStatus"];

export function hasCapability(team: Team, key: CapabilityKey): boolean {
  return team.enabledCapabilities.includes(key);
}
