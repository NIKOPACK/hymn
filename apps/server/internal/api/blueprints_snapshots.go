package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	"github.com/hymn-dev/hymn/apps/server/internal/workspace"
)

func toAPIBlueprintAITools(raw []byte) BlueprintAITools {
	var tools BlueprintAITools
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &tools)
	}
	return tools
}

func encodeBlueprintAITools(in *BlueprintAITools) []byte {
	if in == nil {
		return []byte(`{"t3Code":true,"claudeCode":true,"codex":true}`)
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return []byte("{}")
	}
	return raw
}

func toAPIWorkspaceBlueprint(rec store.WorkspaceBlueprintRecord) WorkspaceBlueprint {
	stacks := rec.LanguageStacks
	if stacks == nil {
		stacks = []string{}
	}
	ports := rec.ExposedPorts
	if ports == nil {
		ports = []int32{}
	}
	caches := rec.SharedCachePaths
	if caches == nil {
		caches = []string{}
	}
	return WorkspaceBlueprint{
		Id:                 parseOpenAPIUUID(rec.ID),
		TeamId:             parseOpenAPIUUID(rec.TeamID),
		Name:               rec.Name,
		RolePreset:         BlueprintRolePreset(rec.RolePreset),
		LanguageStacks:     stacks,
		ExposedPorts:       ports,
		AiTools:            toAPIBlueprintAITools(rec.AIToolsJSON),
		SharedCachePaths:   caches,
		CpuMillicores:      rec.CPUMillicores,
		MemoryMb:           rec.MemoryMB,
		IdleTimeoutMinutes: rec.IdleTimeoutMinutes,
		SourceSnapshotId:   parseOptionalOpenAPIUUID(rec.SourceSnapshotID),
		CreatedByMemberId:  parseOptionalOpenAPIUUID(rec.CreatedByMemberID),
		CreatedAt:          rec.CreatedAt,
		UpdatedAt:          rec.UpdatedAt,
	}
}

func toAPIWorkspaceSnapshot(rec store.WorkspaceSnapshotRecord) WorkspaceSnapshot {
	state := map[string]any{}
	if len(rec.SanitizedT3StateJSON) > 0 {
		_ = json.Unmarshal(rec.SanitizedT3StateJSON, &state)
	}
	if state == nil {
		state = map[string]any{}
	}
	untracked := rec.UntrackedFiles
	if untracked == nil {
		untracked = []string{}
	}
	caches := rec.CachePaths
	if caches == nil {
		caches = []string{}
	}
	stripped := rec.StrippedSecretPaths
	if stripped == nil {
		stripped = []string{}
	}
	var untrackedContents *map[string]string
	if len(rec.UntrackedFileContentsJSON) > 0 {
		var parsed map[string]string
		if err := json.Unmarshal(rec.UntrackedFileContentsJSON, &parsed); err == nil && len(parsed) > 0 {
			untrackedContents = &parsed
		}
	}
	return WorkspaceSnapshot{
		Id:                    parseOpenAPIUUID(rec.ID),
		TeamId:                parseOpenAPIUUID(rec.TeamID),
		SourceWorkspaceId:     parseOptionalOpenAPIUUID(rec.SourceWorkspaceID),
		CreatorMemberId:       parseOpenAPIUUID(rec.CreatorMemberID),
		RecipientMemberId:     parseOptionalOpenAPIUUID(rec.RecipientMemberID),
		BranchName:            rec.BranchName,
		CommitSha:             rec.CommitSHA,
		HandoffNote:           rec.HandoffNote,
		DirtyDiffSummary:      rec.DirtyDiffSummary,
		UntrackedFiles:        untracked,
		UntrackedFileContents: untrackedContents,
		CachePaths:            caches,
		SanitizedT3State:      state,
		StrippedSecretPaths:   stripped,
		SizeBytes:             rec.SizeBytes,
		Status:                WorkspaceSnapshotStatus(rec.Status),
		CreatedAt:             rec.CreatedAt,
	}
}

func toAPIWorkspaceIDESession(rec store.WorkspaceIDESessionRecord) WorkspaceIDESession {
	return WorkspaceIDESession{
		Id:          parseOpenAPIUUID(rec.ID),
		TeamId:      parseOpenAPIUUID(rec.TeamID),
		WorkspaceId: parseOpenAPIUUID(rec.WorkspaceID),
		MemberId:    parseOpenAPIUUID(rec.MemberID),
		ClientKind:  IDEClientKind(rec.ClientKind),
		ExpiresAt:   rec.ExpiresAt,
		RevokedAt:   rec.RevokedAt,
		Revoked:     rec.RevokedAt != nil,
		CreatedAt:   rec.CreatedAt,
	}
}

func validateBlueprintFields(
	name string,
	rolePreset BlueprintRolePreset,
	ports []int32,
	cachePaths []string,
	cpu, mem, idle int32,
) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "blueprint name is required"
	}
	if len(trimmed) > 100 {
		return "blueprint name must not exceed 100 characters"
	}
	if !rolePreset.Valid() {
		return "rolePreset must be dev, qa, doc, or general"
	}
	if limitErr := validateWorkspaceLimits(cpu, mem, idle); limitErr != "" {
		return limitErr
	}
	for _, p := range ports {
		if p < 1 || p > 65535 {
			return "exposedPorts entries must be between 1 and 65535"
		}
	}
	sanitized, err := workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
		CachePaths: cachePaths,
	})
	if err != nil {
		return err.Error()
	}
	if len(sanitized.StrippedSecretPaths) > 0 {
		return "sharedCachePaths must not reference forbidden credential paths"
	}
	return ""
}

func cleanStringSlice(in *[]string, fallback []string) []string {
	if in == nil {
		return fallback
	}
	out := make([]string, 0, len(*in))
	for _, item := range *in {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (s *Server) resolveBlueprintForLaunch(ctx context.Context, teamID, blueprintID string) (store.WorkspaceBlueprintRecord, ErrorCode, string, int) {
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "workspace_blueprints"); capStatus != http.StatusOK {
		return store.WorkspaceBlueprintRecord{}, capErr.Code, capErr.Message, capStatus
	}
	bp, err := s.repo.GetWorkspaceBlueprint(ctx, teamID, blueprintID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.WorkspaceBlueprintRecord{}, INVALIDARGUMENT, "blueprintId does not belong to this team", http.StatusBadRequest
		}
		return store.WorkspaceBlueprintRecord{}, SOURCEUNAVAILABLE, "database unavailable", http.StatusServiceUnavailable
	}
	return bp, "", "", http.StatusOK
}

// ListWorkspaceBlueprints lists reusable workspace blueprints in a team space.
func (s *Server) ListWorkspaceBlueprints(ctx context.Context, request ListWorkspaceBlueprintsRequestObject) (ListWorkspaceBlueprintsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListWorkspaceBlueprints401JSONResponse(errBody), nil
		}
		return ListWorkspaceBlueprints503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionView, "workspace_blueprints"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListWorkspaceBlueprints503JSONResponse(aclErr), nil
		}
		return ListWorkspaceBlueprints403JSONResponse(aclErr), nil
	}

	rows, err := s.repo.ListWorkspaceBlueprints(ctx, teamID)
	if err != nil {
		return ListWorkspaceBlueprints503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]WorkspaceBlueprint, 0, len(rows))
	for _, row := range rows {
		items = append(items, toAPIWorkspaceBlueprint(row))
	}
	return ListWorkspaceBlueprints200JSONResponse{Items: items}, nil
}

// CreateWorkspaceBlueprint creates a reusable workspace blueprint template.
func (s *Server) CreateWorkspaceBlueprint(ctx context.Context, request CreateWorkspaceBlueprintRequestObject) (CreateWorkspaceBlueprintResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateWorkspaceBlueprint401JSONResponse(errBody), nil
		}
		return CreateWorkspaceBlueprint503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionManage, "workspace_blueprints")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateWorkspaceBlueprint503JSONResponse(aclErr), nil
		}
		return CreateWorkspaceBlueprint403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return CreateWorkspaceBlueprint400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	cpu := int32(2000)
	mem := int32(2048)
	idle := int32(30)
	if request.Body.CpuMillicores != nil {
		cpu = *request.Body.CpuMillicores
	}
	if request.Body.MemoryMb != nil {
		mem = *request.Body.MemoryMb
	}
	if request.Body.IdleTimeoutMinutes != nil {
		idle = *request.Body.IdleTimeoutMinutes
	}
	stacks := cleanStringSlice(request.Body.LanguageStacks, []string{})
	caches := cleanStringSlice(request.Body.SharedCachePaths, []string{})
	var ports []int32
	if request.Body.ExposedPorts != nil {
		ports = *request.Body.ExposedPorts
	}

	if msg := validateBlueprintFields(request.Body.Name, request.Body.RolePreset, ports, caches, cpu, mem, idle); msg != "" {
		return CreateWorkspaceBlueprint400JSONResponse{Code: INVALIDARGUMENT, Message: msg}, nil
	}

	created, err := s.repo.CreateWorkspaceBlueprint(ctx, store.CreateWorkspaceBlueprintParams{
		TeamID:             teamID,
		Name:               strings.TrimSpace(request.Body.Name),
		RolePreset:         string(request.Body.RolePreset),
		LanguageStacks:     stacks,
		ExposedPorts:       ports,
		AIToolsJSON:        encodeBlueprintAITools(request.Body.AiTools),
		SharedCachePaths:   caches,
		CPUMillicores:      cpu,
		MemoryMB:           mem,
		IdleTimeoutMinutes: idle,
		CreatedByMemberID:  member.ID,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return CreateWorkspaceBlueprint409JSONResponse{Code: CONFLICT, Message: "blueprint name already exists in this team"}, nil
		}
		if errors.Is(err, store.ErrInvalidInput) {
			return CreateWorkspaceBlueprint400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid blueprint input"}, nil
		}
		return CreateWorkspaceBlueprint503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return CreateWorkspaceBlueprint201JSONResponse(toAPIWorkspaceBlueprint(created)), nil
}

// UpdateWorkspaceBlueprint updates a workspace blueprint template.
func (s *Server) UpdateWorkspaceBlueprint(ctx context.Context, request UpdateWorkspaceBlueprintRequestObject) (UpdateWorkspaceBlueprintResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateWorkspaceBlueprint401JSONResponse(errBody), nil
		}
		return UpdateWorkspaceBlueprint503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionManage, "workspace_blueprints"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateWorkspaceBlueprint503JSONResponse(aclErr), nil
		}
		return UpdateWorkspaceBlueprint403JSONResponse(aclErr), nil
	}
	if request.Body == nil {
		return UpdateWorkspaceBlueprint400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	existing, err := s.repo.GetWorkspaceBlueprint(ctx, teamID, request.BlueprintId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return UpdateWorkspaceBlueprint404JSONResponse{Code: NOTFOUND, Message: "blueprint not found"}, nil
		}
		return UpdateWorkspaceBlueprint503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	name := existing.Name
	if request.Body.Name != nil {
		name = strings.TrimSpace(*request.Body.Name)
	}
	rolePreset := BlueprintRolePreset(existing.RolePreset)
	if request.Body.RolePreset != nil {
		rolePreset = *request.Body.RolePreset
	}
	stacks := cleanStringSlice(request.Body.LanguageStacks, existing.LanguageStacks)
	caches := cleanStringSlice(request.Body.SharedCachePaths, existing.SharedCachePaths)
	ports := existing.ExposedPorts
	if request.Body.ExposedPorts != nil {
		ports = *request.Body.ExposedPorts
	}
	aiToolsBytes := existing.AIToolsJSON
	if request.Body.AiTools != nil {
		aiToolsBytes = encodeBlueprintAITools(request.Body.AiTools)
	}
	cpu := existing.CPUMillicores
	if request.Body.CpuMillicores != nil {
		cpu = *request.Body.CpuMillicores
	}
	mem := existing.MemoryMB
	if request.Body.MemoryMb != nil {
		mem = *request.Body.MemoryMb
	}
	idle := existing.IdleTimeoutMinutes
	if request.Body.IdleTimeoutMinutes != nil {
		idle = *request.Body.IdleTimeoutMinutes
	}

	if msg := validateBlueprintFields(name, rolePreset, ports, caches, cpu, mem, idle); msg != "" {
		return UpdateWorkspaceBlueprint400JSONResponse{Code: INVALIDARGUMENT, Message: msg}, nil
	}

	updated, err := s.repo.UpdateWorkspaceBlueprint(ctx, store.UpdateWorkspaceBlueprintParams{
		TeamID:             teamID,
		BlueprintID:        existing.ID,
		Name:               name,
		RolePreset:         string(rolePreset),
		LanguageStacks:     stacks,
		ExposedPorts:       ports,
		AIToolsJSON:        aiToolsBytes,
		SharedCachePaths:   caches,
		CPUMillicores:      cpu,
		MemoryMB:           mem,
		IdleTimeoutMinutes: idle,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return UpdateWorkspaceBlueprint409JSONResponse{Code: CONFLICT, Message: "blueprint name already exists in this team"}, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return UpdateWorkspaceBlueprint404JSONResponse{Code: NOTFOUND, Message: "blueprint not found"}, nil
		}
		return UpdateWorkspaceBlueprint503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return UpdateWorkspaceBlueprint200JSONResponse(toAPIWorkspaceBlueprint(updated)), nil
}

// DeleteWorkspaceBlueprint deletes a workspace blueprint template.
func (s *Server) DeleteWorkspaceBlueprint(ctx context.Context, request DeleteWorkspaceBlueprintRequestObject) (DeleteWorkspaceBlueprintResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DeleteWorkspaceBlueprint401JSONResponse(errBody), nil
		}
		return DeleteWorkspaceBlueprint503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionManage, "workspace_blueprints"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DeleteWorkspaceBlueprint503JSONResponse(aclErr), nil
		}
		return DeleteWorkspaceBlueprint403JSONResponse(aclErr), nil
	}

	if err := s.repo.DeleteWorkspaceBlueprint(ctx, teamID, request.BlueprintId.String()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DeleteWorkspaceBlueprint404JSONResponse{Code: NOTFOUND, Message: "blueprint not found"}, nil
		}
		return DeleteWorkspaceBlueprint503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return DeleteWorkspaceBlueprint204Response{}, nil
}

// ListWorkspaceSnapshots lists zero-secret sanitized workspace handoff snapshots for a team space.
func (s *Server) ListWorkspaceSnapshots(ctx context.Context, request ListWorkspaceSnapshotsRequestObject) (ListWorkspaceSnapshotsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListWorkspaceSnapshots401JSONResponse(errBody), nil
		}
		return ListWorkspaceSnapshots503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionView, "workspace_snapshot_handoff"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListWorkspaceSnapshots503JSONResponse(aclErr), nil
		}
		return ListWorkspaceSnapshots403JSONResponse(aclErr), nil
	}

	rows, err := s.repo.ListWorkspaceSnapshots(ctx, teamID)
	if err != nil {
		return ListWorkspaceSnapshots503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]WorkspaceSnapshot, 0, len(rows))
	for _, row := range rows {
		items = append(items, toAPIWorkspaceSnapshot(row))
	}
	return ListWorkspaceSnapshots200JSONResponse{Items: items}, nil
}

// CreateWorkspaceSnapshot freezes a zero-secret sanitized snapshot of a workspace for handoff or blueprint promotion.
func (s *Server) CreateWorkspaceSnapshot(ctx context.Context, request CreateWorkspaceSnapshotRequestObject) (CreateWorkspaceSnapshotResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateWorkspaceSnapshot401JSONResponse(errBody), nil
		}
		return CreateWorkspaceSnapshot503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "workspace_snapshot_handoff")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateWorkspaceSnapshot503JSONResponse(aclErr), nil
		}
		return CreateWorkspaceSnapshot403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return CreateWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	sourceWSID := ""
	branchName := strings.TrimSpace(derefString(request.Body.BranchName))
	if request.Body.SourceWorkspaceId != nil {
		sourceWSID = request.Body.SourceWorkspaceId.String()
		ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, sourceWSID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return CreateWorkspaceSnapshot404JSONResponse{Code: NOTFOUND, Message: "source workspace not found"}, nil
			}
			return CreateWorkspaceSnapshot503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if !canControlWorkspace(member, ws) {
			return CreateWorkspaceSnapshot403JSONResponse{Code: ACLDENIED, Message: "only workspace owner or team owner may freeze this workspace"}, nil
		}
		if branchName == "" {
			branchName = ws.BranchName
		}
	}
	if branchName != "" {
		if err := gitadapter.ValidateBranchName(branchName); err != nil {
			return CreateWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid branchName"}, nil
		}
	}

	recipientID := ""
	if request.Body.RecipientMemberId != nil {
		recipientID = request.Body.RecipientMemberId.String()
		ok, memberErr := s.teamHasMember(ctx, teamID, recipientID)
		if memberErr != nil {
			return CreateWorkspaceSnapshot503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if !ok {
			return CreateWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: "recipientMemberId does not belong to this team"}, nil
		}
	}

	var t3Bytes []byte
	if request.Body.T3State != nil {
		encoded, encErr := json.Marshal(request.Body.T3State)
		if encErr != nil {
			return CreateWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid t3State JSON"}, nil
		}
		t3Bytes = encoded
	}

	var untracked []string
	if request.Body.UntrackedFiles != nil {
		untracked = *request.Body.UntrackedFiles
	}
	var untrackedContents map[string]string
	if request.Body.UntrackedFileContents != nil {
		untrackedContents = *request.Body.UntrackedFileContents
	}
	var caches []string
	if request.Body.CachePaths != nil {
		caches = *request.Body.CachePaths
	}
	var sizeBytes int64
	if request.Body.SizeBytes != nil {
		sizeBytes = *request.Body.SizeBytes
	}

	sanitized, sanErr := workspace.SanitizeSnapshotPayload(workspace.SanitizeSnapshotInput{
		DirtyDiffSummary:      derefString(request.Body.DirtyDiffSummary),
		UntrackedFiles:        untracked,
		UntrackedFileContents: untrackedContents,
		CachePaths:            caches,
		T3StateJSON:           t3Bytes,
		SizeBytes:             sizeBytes,
	})
	if sanErr != nil {
		return CreateWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: sanErr.Error()}, nil
	}

	var sanitizedT3State any
	if len(sanitized.SanitizedT3StateJSON) > 0 {
		_ = json.Unmarshal(sanitized.SanitizedT3StateJSON, &sanitizedT3State)
	}
	commitSHA := strings.TrimSpace(derefString(request.Body.CommitSha))
	handoffNote := strings.TrimSpace(derefString(request.Body.HandoffNote))
	if _, bundleErr := workspace.EncodeSnapshotRestoreBundle(workspace.SnapshotRestoreBundle{
		SnapshotID:            "f81d4fae-7dec-11d0-a765-00a0c91e6bf6",
		BranchName:            branchName,
		CommitSHA:             commitSHA,
		HandoffNote:           handoffNote,
		DirtyDiffSummary:      sanitized.DirtyDiffSummary,
		UntrackedFiles:        sanitized.UntrackedFiles,
		UntrackedFileContents: sanitized.UntrackedFileContents,
		CachePaths:            sanitized.CachePaths,
		SanitizedT3State:      sanitizedT3State,
	}); bundleErr != nil {
		return CreateWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: bundleErr.Error()}, nil
	}

	created, err := s.repo.CreateWorkspaceSnapshot(ctx, store.CreateWorkspaceSnapshotParams{
		TeamID:                    teamID,
		SourceWorkspaceID:         sourceWSID,
		CreatorMemberID:           member.ID,
		RecipientMemberID:         recipientID,
		BranchName:                branchName,
		CommitSHA:                 commitSHA,
		HandoffNote:               handoffNote,
		DirtyDiffSummary:          sanitized.DirtyDiffSummary,
		UntrackedFiles:            sanitized.UntrackedFiles,
		UntrackedFileContentsJSON: sanitized.UntrackedFileContentsJSON,
		CachePaths:                sanitized.CachePaths,
		SanitizedT3StateJSON:      sanitized.SanitizedT3StateJSON,
		StrippedSecretPaths:       sanitized.StrippedSecretPaths,
		SizeBytes:                 sanitized.SizeBytes,
		Status:                    string(WorkspaceSnapshotStatusReady),
	})
	if err != nil {
		return CreateWorkspaceSnapshot503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return CreateWorkspaceSnapshot201JSONResponse(toAPIWorkspaceSnapshot(created)), nil
}

// CloneWorkspaceSnapshot clones a sanitized snapshot into the caller's personal My Desk,
// strictly rebinding Tree ACL resource visibility and BYOS / LiteLLM credentials to the caller.
func (s *Server) CloneWorkspaceSnapshot(ctx context.Context, request CloneWorkspaceSnapshotRequestObject) (CloneWorkspaceSnapshotResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CloneWorkspaceSnapshot401JSONResponse(errBody), nil
		}
		return CloneWorkspaceSnapshot503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "workspace_snapshot_handoff")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CloneWorkspaceSnapshot503JSONResponse(aclErr), nil
		}
		return CloneWorkspaceSnapshot403JSONResponse(aclErr), nil
	}

	snap, err := s.repo.GetWorkspaceSnapshot(ctx, teamID, request.SnapshotId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CloneWorkspaceSnapshot404JSONResponse{Code: NOTFOUND, Message: "snapshot not found"}, nil
		}
		return CloneWorkspaceSnapshot503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if snap.Status == string(WorkspaceSnapshotStatusExpired) {
		return CloneWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: "snapshot has expired"}, nil
	}

	blueprintID := ""
	blueprintPreset := ""
	var bpRec *store.WorkspaceBlueprintRecord
	cpu := int32(2000)
	mem := int32(2048)
	idle := int32(30)
	wsName := ""
	if request.Body != nil {
		if request.Body.BlueprintId != nil {
			blueprintID = request.Body.BlueprintId.String()
			bp, bpCode, bpMsg, bpStatus := s.resolveBlueprintForLaunch(ctx, teamID, blueprintID)
			if bpStatus != http.StatusOK {
				switch bpStatus {
				case http.StatusForbidden:
					return CloneWorkspaceSnapshot403JSONResponse{Code: bpCode, Message: bpMsg}, nil
				case http.StatusBadRequest:
					return CloneWorkspaceSnapshot400JSONResponse{Code: bpCode, Message: bpMsg}, nil
				default:
					return CloneWorkspaceSnapshot503JSONResponse{Code: bpCode, Message: bpMsg}, nil
				}
			}
			bpCopy := bp
			bpRec = &bpCopy
			blueprintPreset = bp.RolePreset
			cpu = bp.CPUMillicores
			mem = bp.MemoryMB
			idle = bp.IdleTimeoutMinutes
		}
		if request.Body.Name != nil {
			wsName = strings.TrimSpace(*request.Body.Name)
		}
		if request.Body.CpuMillicores != nil {
			cpu = *request.Body.CpuMillicores
		}
		if request.Body.MemoryMb != nil {
			mem = *request.Body.MemoryMb
		}
		if request.Body.IdleTimeoutMinutes != nil {
			idle = *request.Body.IdleTimeoutMinutes
		}
	}
	if limitErr := validateWorkspaceLimits(cpu, mem, idle); limitErr != "" {
		return CloneWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: limitErr}, nil
	}

	branchName := snap.BranchName
	if branchName == "" {
		branchName = "main"
	}
	if wsName == "" {
		wsName = "handoff-" + snap.ID[:8]
	}
	if len(wsName) > 100 {
		return CloneWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: "workspace name must not exceed 100 characters"}, nil
	}

	// Recompute caller's own authorized resource list via Tree ACL (never inherit creator's access).
	authorizedResources, resStatus, resErr := s.resolveCallerAuthorizedResourcePaths(ctx, teamID, member.ID)
	if resStatus != http.StatusOK {
		return CloneWorkspaceSnapshot503JSONResponse(resErr), nil
	}

	repoID := ""
	if snap.SourceWorkspaceID != "" {
		if srcWS, srcErr := s.repo.GetPersonalWorkspace(ctx, teamID, snap.SourceWorkspaceID); srcErr == nil {
			repoID = srcWS.RepoID
		}
	}

	var snapContents map[string]string
	if len(snap.UntrackedFileContentsJSON) > 0 {
		_ = json.Unmarshal(snap.UntrackedFileContentsJSON, &snapContents)
	}
	var snapT3State any
	if len(snap.SanitizedT3StateJSON) > 0 {
		_ = json.Unmarshal(snap.SanitizedT3StateJSON, &snapT3State)
	}
	bundleB64, bundleErr := workspace.EncodeSnapshotRestoreBundle(workspace.SnapshotRestoreBundle{
		SnapshotID:            snap.ID,
		BranchName:            branchName,
		CommitSHA:             snap.CommitSHA,
		HandoffNote:           snap.HandoffNote,
		DirtyDiffSummary:      snap.DirtyDiffSummary,
		UntrackedFiles:        snap.UntrackedFiles,
		UntrackedFileContents: snapContents,
		CachePaths:            snap.CachePaths,
		SanitizedT3State:      snapT3State,
	})
	if bundleErr != nil {
		return CloneWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: bundleErr.Error()}, nil
	}

	opts := provisionWorkspaceOptions{
		TeamID:               teamID,
		MemberID:             member.ID,
		RepoID:               repoID,
		BlueprintID:          blueprintID,
		BlueprintPreset:      blueprintPreset,
		ClonedFromSnapshotID: snap.ID,
		SnapshotCommitSHA:    snap.CommitSHA,
		SnapshotBundleB64:    bundleB64,
		Name:                 wsName,
		BranchName:           branchName,
		CPUMillicores:        cpu,
		MemoryMB:             mem,
		IdleTimeoutMinutes:   idle,
	}
	if bpRec != nil {
		opts.BlueprintLanguageStacks = bpRec.LanguageStacks
		opts.BlueprintExposedPorts = bpRec.ExposedPorts
		if len(bpRec.AIToolsJSON) > 0 {
			opts.BlueprintAIToolsJSON = string(bpRec.AIToolsJSON)
		}
		opts.BlueprintSharedCachePaths = bpRec.SharedCachePaths
	}

	ws, sleptIDs, errCode, errMsg, launchStatus := s.provisionAndStartWorkspace(ctx, opts)
	if launchStatus != http.StatusCreated {
		switch launchStatus {
		case http.StatusConflict:
			return CloneWorkspaceSnapshot409JSONResponse{Code: errCode, Message: errMsg}, nil
		default:
			return CloneWorkspaceSnapshot503JSONResponse{Code: errCode, Message: errMsg}, nil
		}
	}

	stripped := snap.StrippedSecretPaths
	if stripped == nil {
		stripped = []string{}
	}
	return CloneWorkspaceSnapshot201JSONResponse{
		Workspace:                     toAPIWorkspace(ws),
		Snapshot:                      toAPIWorkspaceSnapshot(snap),
		SleptWorkspaceIds:             parseUUIDSlice(sleptIDs),
		ReboundMemberId:               parseOpenAPIUUID(member.ID),
		AuthorizedResourcePaths:       authorizedResources,
		CredentialMountPolicy:         CredentialMountPolicy(ws.CredentialMountPolicy),
		DirectLoginAllowed:            ws.DirectLoginAllowed,
		StaticCredentialCopyForbidden: true,
		StrippedSecretPaths:           stripped,
	}, nil
}

func (s *Server) resolveCallerAuthorizedResourcePaths(ctx context.Context, teamID, memberID string) ([]string, int, Error) {
	resources, err := s.repo.ListManagedResources(ctx, teamID)
	if err != nil {
		return nil, http.StatusServiceUnavailable, Error{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}
	}
	authorized := make([]string, 0, len(resources))
	for _, res := range resources {
		nodePath := strings.TrimSpace(res.PermissionNodePath)
		if nodePath == "" {
			continue
		}
		dec, checkErr := s.aclEngine.Check(ctx, teamID, memberID, acl.Node{Path: nodePath}, acl.ActionUse)
		if dec.Reason == acl.ReasonSourceUnavailable {
			return nil, http.StatusServiceUnavailable, Error{
				Code:    SOURCEUNAVAILABLE,
				Message: "authorization source unavailable",
			}
		}
		if checkErr == nil && dec.Allowed {
			authorized = append(authorized, nodePath)
		}
	}
	slices.Sort(authorized)
	return authorized, http.StatusOK, Error{}
}

// PromoteWorkspaceSnapshot freezes a verified snapshot into a reusable team workspace blueprint.
func (s *Server) PromoteWorkspaceSnapshot(ctx context.Context, request PromoteWorkspaceSnapshotRequestObject) (PromoteWorkspaceSnapshotResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return PromoteWorkspaceSnapshot401JSONResponse(errBody), nil
		}
		return PromoteWorkspaceSnapshot503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionManage, "workspace_blueprints")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return PromoteWorkspaceSnapshot503JSONResponse(aclErr), nil
		}
		return PromoteWorkspaceSnapshot403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "workspace_snapshot_handoff"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return PromoteWorkspaceSnapshot503JSONResponse(capErr), nil
		}
		return PromoteWorkspaceSnapshot403JSONResponse(capErr), nil
	}

	if request.Body == nil {
		return PromoteWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	snap, err := s.repo.GetWorkspaceSnapshot(ctx, teamID, request.SnapshotId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return PromoteWorkspaceSnapshot404JSONResponse{Code: NOTFOUND, Message: "snapshot not found"}, nil
		}
		return PromoteWorkspaceSnapshot503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	cpu := int32(2000)
	mem := int32(2048)
	idle := int32(30)
	if request.Body.CpuMillicores != nil {
		cpu = *request.Body.CpuMillicores
	}
	if request.Body.MemoryMb != nil {
		mem = *request.Body.MemoryMb
	}
	if request.Body.IdleTimeoutMinutes != nil {
		idle = *request.Body.IdleTimeoutMinutes
	}
	stacks := cleanStringSlice(request.Body.LanguageStacks, []string{})
	caches := cleanStringSlice(request.Body.SharedCachePaths, snap.CachePaths)
	var ports []int32
	if request.Body.ExposedPorts != nil {
		ports = *request.Body.ExposedPorts
	}

	if msg := validateBlueprintFields(request.Body.Name, request.Body.RolePreset, ports, caches, cpu, mem, idle); msg != "" {
		return PromoteWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: msg}, nil
	}

	bp, err := s.repo.CreateWorkspaceBlueprint(ctx, store.CreateWorkspaceBlueprintParams{
		TeamID:             teamID,
		Name:               strings.TrimSpace(request.Body.Name),
		RolePreset:         string(request.Body.RolePreset),
		LanguageStacks:     stacks,
		ExposedPorts:       ports,
		AIToolsJSON:        encodeBlueprintAITools(request.Body.AiTools),
		SharedCachePaths:   caches,
		CPUMillicores:      cpu,
		MemoryMB:           mem,
		IdleTimeoutMinutes: idle,
		SourceSnapshotID:   snap.ID,
		CreatedByMemberID:  member.ID,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return PromoteWorkspaceSnapshot409JSONResponse{Code: CONFLICT, Message: "blueprint name already exists in this team"}, nil
		}
		if errors.Is(err, store.ErrInvalidInput) {
			return PromoteWorkspaceSnapshot400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid blueprint input"}, nil
		}
		return PromoteWorkspaceSnapshot503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	_, _ = s.repo.UpdateWorkspaceSnapshotStatus(ctx, teamID, snap.ID, string(WorkspaceSnapshotStatusPromoted))
	return PromoteWorkspaceSnapshot201JSONResponse(toAPIWorkspaceBlueprint(bp)), nil
}

// ListWorkspaceIDESessions lists local IDE bridge sessions for a personal workspace.
func (s *Server) ListWorkspaceIDESessions(ctx context.Context, request ListWorkspaceIDESessionsRequestObject) (ListWorkspaceIDESessionsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListWorkspaceIDESessions401JSONResponse(errBody), nil
		}
		return ListWorkspaceIDESessions503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionView, "local_ide_bridge")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListWorkspaceIDESessions503JSONResponse(aclErr), nil
		}
		return ListWorkspaceIDESessions403JSONResponse(aclErr), nil
	}

	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, request.WorkspaceId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ListWorkspaceIDESessions404JSONResponse{Code: NOTFOUND, Message: "workspace not found"}, nil
		}
		return ListWorkspaceIDESessions503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !canControlWorkspace(member, ws) {
		return ListWorkspaceIDESessions403JSONResponse{Code: ACLDENIED, Message: "only workspace owner or team owner may view IDE bridge sessions"}, nil
	}

	rows, err := s.repo.ListWorkspaceIDESessions(ctx, teamID, ws.ID)
	if err != nil {
		return ListWorkspaceIDESessions503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]WorkspaceIDESession, 0, len(rows))
	for _, row := range rows {
		items = append(items, toAPIWorkspaceIDESession(row))
	}
	return ListWorkspaceIDESessions200JSONResponse{Items: items}, nil
}

// CreateWorkspaceIDESession creates a short-lived, zero-secret local IDE / SSH bridge session.
func (s *Server) CreateWorkspaceIDESession(ctx context.Context, request CreateWorkspaceIDESessionRequestObject) (CreateWorkspaceIDESessionResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateWorkspaceIDESession401JSONResponse(errBody), nil
		}
		return CreateWorkspaceIDESession503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "local_ide_bridge")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateWorkspaceIDESession503JSONResponse(aclErr), nil
		}
		return CreateWorkspaceIDESession403JSONResponse(aclErr), nil
	}

	if request.Body == nil || !request.Body.ClientKind.Valid() {
		return CreateWorkspaceIDESession400JSONResponse{Code: INVALIDARGUMENT, Message: "valid clientKind is required"}, nil
	}
	ttlMinutes := int32(120)
	if request.Body.TtlMinutes != nil {
		ttlMinutes = *request.Body.TtlMinutes
	}
	if ttlMinutes < 15 || ttlMinutes > 480 {
		return CreateWorkspaceIDESession400JSONResponse{Code: INVALIDARGUMENT, Message: "ttlMinutes must be between 15 and 480"}, nil
	}

	cleanPublicKey := ""
	if request.Body.PublicKey != nil {
		pk, pkErr := validateOpenSSHPublicKey(*request.Body.PublicKey)
		if pkErr != nil {
			return CreateWorkspaceIDESession400JSONResponse{Code: INVALIDARGUMENT, Message: pkErr.Error()}, nil
		}
		cleanPublicKey = pk
	}

	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, request.WorkspaceId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CreateWorkspaceIDESession404JSONResponse{Code: NOTFOUND, Message: "workspace not found"}, nil
		}
		return CreateWorkspaceIDESession503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !canControlWorkspace(member, ws) {
		return CreateWorkspaceIDESession403JSONResponse{Code: ACLDENIED, Message: "only workspace owner or team owner may open IDE bridge"}, nil
	}

	// Issue a Hymn-owned, strictly workspace-scoped 256-bit bridge token.
	// Never mint or expose Coder user/service-account API tokens.
	sessionToken, tokErr := generateIDEBridgeToken()
	if tokErr != nil {
		return CreateWorkspaceIDESession503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to generate workspace IDE bridge token"}, nil
	}

	sum := sha256.Sum256([]byte(sessionToken))
	tokenHash := hex.EncodeToString(sum[:])
	expiresAt := time.Now().UTC().Add(time.Duration(ttlMinutes) * time.Minute)

	rec, err := s.repo.CreateWorkspaceIDESession(ctx, store.CreateWorkspaceIDESessionParams{
		TeamID:          teamID,
		WorkspaceID:     ws.ID,
		MemberID:        member.ID,
		ClientKind:      string(request.Body.ClientKind),
		TokenHash:       tokenHash,
		ExternalTokenID: "",
		SSHPublicKey:    cleanPublicKey,
		ExpiresAt:       expiresAt,
	})
	if err != nil {
		return CreateWorkspaceIDESession503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	shortID := ws.ID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	hostAlias := "hymn-" + shortID
	tunnelURL := fmt.Sprintf("%s/api/v1/teams/%s/workspaces/%s/ide-bridge/tunnel", controlPlaneOriginURL(s.domain), teamID, ws.ID)
	sshCommand := fmt.Sprintf(
		"HYMN_IDE_TOKEN=%s ssh -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -o ProxyCommand=\"hymn ide-tunnel --url %s\" coder@%s",
		sessionToken,
		tunnelURL,
		hostAlias,
	)

	return CreateWorkspaceIDESession201JSONResponse{
		Session:            toAPIWorkspaceIDESession(rec),
		SessionToken:       &sessionToken,
		SshCommand:         sshCommand,
		VscodeUri:          fmt.Sprintf("vscode://vscode-remote/ssh-remote+%s/home/coder/workspace", hostAlias),
		CursorUri:          fmt.Sprintf("cursor://vscode-remote/ssh-remote+%s/home/coder/workspace", hostAlias),
		JetbrainsUri:       fmt.Sprintf("jetbrains-gateway://connect#type=ssh&host=%s&user=coder&projectPath=/home/coder/workspace", hostAlias),
		ExpiresAt:          rec.ExpiresAt,
		ZeroSecretVerified: true,
		MountedSecretPaths: []string{},
	}, nil
}

// RevokeWorkspaceIDESession revokes an active local IDE bridge session and severs any live tunnels.
func (s *Server) RevokeWorkspaceIDESession(ctx context.Context, request RevokeWorkspaceIDESessionRequestObject) (RevokeWorkspaceIDESessionResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return RevokeWorkspaceIDESession401JSONResponse(errBody), nil
		}
		return RevokeWorkspaceIDESession503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "local_ide_bridge")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return RevokeWorkspaceIDESession503JSONResponse(aclErr), nil
		}
		return RevokeWorkspaceIDESession403JSONResponse(aclErr), nil
	}

	ws, err := s.repo.GetPersonalWorkspace(ctx, teamID, request.WorkspaceId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return RevokeWorkspaceIDESession404JSONResponse{Code: NOTFOUND, Message: "workspace not found"}, nil
		}
		return RevokeWorkspaceIDESession503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !canControlWorkspace(member, ws) {
		return RevokeWorkspaceIDESession403JSONResponse{Code: ACLDENIED, Message: "only workspace owner or team owner may revoke IDE bridge session"}, nil
	}

	revoked, err := s.repo.RevokeWorkspaceIDESession(ctx, teamID, ws.ID, request.SessionId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return RevokeWorkspaceIDESession404JSONResponse{Code: NOTFOUND, Message: "IDE bridge session not found"}, nil
		}
		return RevokeWorkspaceIDESession503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	// Immediately sever any active live tunnel connections bound to this session.
	s.ideBridgeHub.Revoke(revoked.ID)
	return RevokeWorkspaceIDESession200JSONResponse(toAPIWorkspaceIDESession(revoked)), nil
}
