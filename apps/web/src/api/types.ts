import type { components } from "./schema.d.ts";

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
export type ByosAccountSharing = components["schemas"]["ByosAccountSharing"];
export type CapabilityDefinition = components["schemas"]["CapabilityDefinition"];
export type CapabilityKey = components["schemas"]["CapabilityKey"];
export type CredentialMountPolicy = components["schemas"]["CredentialMountPolicy"];
export type GitProvider = components["schemas"]["GitProvider"];
export type GitRepository = components["schemas"]["GitRepository"];
export type HarnessType = components["schemas"]["HarnessType"];
export type LaunchTaskDeskResponse = components["schemas"]["LaunchTaskDeskResponse"];
export type ModelAuthMode = components["schemas"]["ModelAuthMode"];
export type ModelGatewayCheckResponse = components["schemas"]["ModelGatewayCheckResponse"];
export type PersonalWorkspace = components["schemas"]["PersonalWorkspace"];
export type PreviewArtifact = components["schemas"]["PreviewArtifact"];
export type PreviewArtifactStatus =
  components["schemas"]["PreviewArtifactStatus"];
export type PreviewArtifactType = components["schemas"]["PreviewArtifactType"];
export type PreviewRouteResolution =
  components["schemas"]["PreviewRouteResolution"];
export type RegistrationMode = components["schemas"]["RegistrationMode"];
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
export type User = components["schemas"]["User"];
export type WorkspaceActionResponse = components["schemas"]["WorkspaceActionResponse"];
export type WorkspaceModelPolicy = components["schemas"]["WorkspaceModelPolicy"];
export type WorkspaceStatus = components["schemas"]["WorkspaceStatus"];

export function hasCapability(team: Team, key: CapabilityKey): boolean {
  return team.enabledCapabilities.includes(key);
}
