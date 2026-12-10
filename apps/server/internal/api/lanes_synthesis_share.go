package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/auth"
	"github.com/hymn-dev/hymn/apps/server/internal/filelane"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/preview"
	"github.com/hymn-dev/hymn/apps/server/internal/replay"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

const (
	defaultFileLaneHeartbeatTTLSeconds = int32(600)
	minFileLaneHeartbeatTTLSeconds     = int32(60)
	maxFileLaneHeartbeatTTLSeconds     = int32(3600)

	defaultFileLaneLockTTLMinutes = int32(120)
	minFileLaneLockTTLMinutes     = int32(5)
	maxFileLaneLockTTLMinutes     = int32(1440)

	maxSynthesisPins          = 32
	defaultShareLinkTTLHours  = int32(24)
	maxShareLinkTTLHours      = int32(168)
	shareLinkLockThreshold    = int32(5)
	shareLinkLockDuration     = 15 * time.Minute
	publicGuestSessionMaxTTL  = 2 * time.Hour
	publicReviewTokenPrefix   = "hymn_rev_"
	publicReviewTokenByteLen  = 32
	publicReviewGuestKeyBytes = 16
)

var validFourDigitCodePattern = regexp.MustCompile(`^[0-9]{4}$`)

// ListFileLanes returns active non-expired file lane claims and collisions for a team space.
func (s *Server) ListFileLanes(ctx context.Context, request ListFileLanesRequestObject) (ListFileLanesResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListFileLanes401JSONResponse(errBody), nil
		}
		return ListFileLanes503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionView, "file_lane_guard")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListFileLanes503JSONResponse(aclErr), nil
		}
		return ListFileLanes403JSONResponse(aclErr), nil
	}

	branchName := ""
	if request.Params.BranchName != nil {
		branchName = strings.TrimSpace(*request.Params.BranchName)
		if branchName != "" {
			if err := gitadapter.ValidateBranchName(branchName); err != nil {
				return ListFileLanes400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid branchName filter"}, nil
			}
		}
	}

	now := s.now().UTC()
	claims, err := s.repo.ListActiveFileLaneClaims(ctx, teamID, branchName, now)
	if err != nil {
		return ListFileLanes503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	collisions, err := s.repo.ListFileLaneCollisions(ctx, teamID, branchName, now)
	if err != nil {
		return ListFileLanes503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	apiClaims := make([]FileLaneClaim, 0, len(claims))
	for _, c := range claims {
		apiClaims = append(apiClaims, toAPIFileLaneClaim(c))
	}
	apiCollisions := make([]FileLaneCollision, 0, len(collisions))
	for _, col := range collisions {
		apiCollisions = append(apiCollisions, toAPIFileLaneCollision(col))
	}
	return ListFileLanes200JSONResponse{
		Claims:     apiClaims,
		Collisions: apiCollisions,
	}, nil
}

// HeartbeatFileLane upserts a caller's soft file lane hot-zone claim and returns any overlapping teammate collisions.
func (s *Server) HeartbeatFileLane(ctx context.Context, request HeartbeatFileLaneRequestObject) (HeartbeatFileLaneResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return HeartbeatFileLane401JSONResponse(errBody), nil
		}
		return HeartbeatFileLane503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "file_lane_guard")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return HeartbeatFileLane503JSONResponse(aclErr), nil
		}
		return HeartbeatFileLane403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return HeartbeatFileLane400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	branchName := strings.TrimSpace(request.Body.BranchName)
	if err := gitadapter.ValidateBranchName(branchName); err != nil {
		return HeartbeatFileLane400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid branchName"}, nil
	}
	paths, pathErr := filelane.NormalizePaths(request.Body.Paths)
	if pathErr != nil {
		return HeartbeatFileLane400JSONResponse{Code: INVALIDARGUMENT, Message: pathErr.Error()}, nil
	}

	workspaceID := ""
	if request.Body.WorkspaceId != nil {
		workspaceID = request.Body.WorkspaceId.String()
		ws, wsErr := s.repo.GetPersonalWorkspace(ctx, teamID, workspaceID)
		if wsErr != nil {
			if errors.Is(wsErr, store.ErrNotFound) {
				return HeartbeatFileLane403JSONResponse{Code: ACLDENIED, Message: "workspace does not belong to this team or caller"}, nil
			}
			return HeartbeatFileLane503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if !canControlWorkspace(member, ws) {
			return HeartbeatFileLane403JSONResponse{Code: ACLDENIED, Message: "only workspace owner or team owner may heartbeat file lane for this workspace"}, nil
		}
	}

	taskID := ""
	if request.Body.TaskId != nil {
		taskID = request.Body.TaskId.String()
		if _, taskErr := s.repo.GetTaskCard(ctx, teamID, taskID); taskErr != nil {
			if errors.Is(taskErr, store.ErrNotFound) {
				return HeartbeatFileLane400JSONResponse{Code: INVALIDARGUMENT, Message: "taskId does not belong to this team"}, nil
			}
			return HeartbeatFileLane503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	harnessType := ""
	if request.Body.HarnessType != nil {
		harnessType = strings.TrimSpace(*request.Body.HarnessType)
		if len(harnessType) > 64 {
			return HeartbeatFileLane400JSONResponse{Code: INVALIDARGUMENT, Message: "harnessType must not exceed 64 characters"}, nil
		}
	}

	ttlSec := defaultFileLaneHeartbeatTTLSeconds
	if request.Body.TtlSeconds != nil && *request.Body.TtlSeconds > 0 {
		ttlSec = *request.Body.TtlSeconds
		if ttlSec < minFileLaneHeartbeatTTLSeconds {
			ttlSec = minFileLaneHeartbeatTTLSeconds
		} else if ttlSec > maxFileLaneHeartbeatTTLSeconds {
			ttlSec = maxFileLaneHeartbeatTTLSeconds
		}
	}

	s.fileLaneMu.Lock()
	defer s.fileLaneMu.Unlock()

	now := s.now().UTC()
	claim, err := s.repo.UpsertFileLaneClaim(ctx, store.UpsertFileLaneClaimParams{
		TeamID:      teamID,
		WorkspaceID: workspaceID,
		MemberID:    member.ID,
		TaskID:      taskID,
		BranchName:  branchName,
		LaneMode:    string(Soft),
		Paths:       paths,
		HarnessType: harnessType,
		Now:         now,
		ExpiresAt:   now.Add(time.Duration(ttlSec) * time.Second),
	})
	if err != nil {
		return HeartbeatFileLane503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	collisions, prompts, hardBlocked, colErr := s.detectAndRecordLaneCollisions(ctx, teamID, claim, now)
	if colErr != nil {
		return HeartbeatFileLane503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return HeartbeatFileLane200JSONResponse{
		Claim:            toAPIFileLaneClaim(claim),
		Collisions:       collisions,
		AvoidancePrompts: prompts,
		HardBlocked:      hardBlocked,
	}, nil
}

// LockFileLane creates or updates an exclusive hard lane claim, rejecting overlaps with another member's active hard lock unless forced by a maintainer.
func (s *Server) LockFileLane(ctx context.Context, request LockFileLaneRequestObject) (LockFileLaneResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return LockFileLane401JSONResponse(errBody), nil
		}
		return LockFileLane503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "file_lane_guard")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return LockFileLane503JSONResponse(aclErr), nil
		}
		return LockFileLane403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return LockFileLane400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	branchName := strings.TrimSpace(request.Body.BranchName)
	if err := gitadapter.ValidateBranchName(branchName); err != nil {
		return LockFileLane400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid branchName"}, nil
	}
	paths, pathErr := filelane.NormalizePaths(request.Body.Paths)
	if pathErr != nil {
		return LockFileLane400JSONResponse{Code: INVALIDARGUMENT, Message: pathErr.Error()}, nil
	}

	workspaceID := ""
	if request.Body.WorkspaceId != nil {
		workspaceID = request.Body.WorkspaceId.String()
		ws, wsErr := s.repo.GetPersonalWorkspace(ctx, teamID, workspaceID)
		if wsErr != nil {
			if errors.Is(wsErr, store.ErrNotFound) {
				return LockFileLane403JSONResponse{Code: ACLDENIED, Message: "workspace does not belong to this team or caller"}, nil
			}
			return LockFileLane503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if !canControlWorkspace(member, ws) {
			return LockFileLane403JSONResponse{Code: ACLDENIED, Message: "only workspace owner or team owner may lock file lane for this workspace"}, nil
		}
	}

	taskID := ""
	if request.Body.TaskId != nil {
		taskID = request.Body.TaskId.String()
		if _, taskErr := s.repo.GetTaskCard(ctx, teamID, taskID); taskErr != nil {
			if errors.Is(taskErr, store.ErrNotFound) {
				return LockFileLane400JSONResponse{Code: INVALIDARGUMENT, Message: "taskId does not belong to this team"}, nil
			}
			return LockFileLane503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	harnessType := ""
	if request.Body.HarnessType != nil {
		harnessType = strings.TrimSpace(*request.Body.HarnessType)
		if len(harnessType) > 64 {
			return LockFileLane400JSONResponse{Code: INVALIDARGUMENT, Message: "harnessType must not exceed 64 characters"}, nil
		}
	}

	ttlMinutes := defaultFileLaneLockTTLMinutes
	if request.Body.TtlMinutes != nil && *request.Body.TtlMinutes > 0 {
		ttlMinutes = *request.Body.TtlMinutes
		if ttlMinutes < minFileLaneLockTTLMinutes {
			ttlMinutes = minFileLaneLockTTLMinutes
		} else if ttlMinutes > maxFileLaneLockTTLMinutes {
			ttlMinutes = maxFileLaneLockTTLMinutes
		}
	}

	force := request.Body.Force != nil && *request.Body.Force
	if force {
		_, mStatus, mErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/code", acl.ActionManage)
		if mStatus != http.StatusOK {
			if mStatus == http.StatusServiceUnavailable {
				return LockFileLane503JSONResponse(mErr), nil
			}
			return LockFileLane403JSONResponse(mErr), nil
		}
	}

	s.fileLaneMu.Lock()
	defer s.fileLaneMu.Unlock()

	now := s.now().UTC()
	claim, err := s.repo.AcquireHardFileLaneLock(ctx, store.AcquireHardFileLaneLockParams{
		TeamID:      teamID,
		WorkspaceID: workspaceID,
		MemberID:    member.ID,
		TaskID:      taskID,
		BranchName:  branchName,
		Paths:       paths,
		HarnessType: harnessType,
		Force:       force,
		Now:         now,
		ExpiresAt:   now.Add(time.Duration(ttlMinutes) * time.Minute),
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return LockFileLane409JSONResponse{
				Code:    CONFLICT,
				Message: strings.TrimPrefix(err.Error(), store.ErrConflict.Error()+": "),
			}, nil
		}
		return LockFileLane503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	collisions, prompts, hardBlocked, colErr := s.detectAndRecordLaneCollisions(ctx, teamID, claim, now)
	if colErr != nil {
		return LockFileLane503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return LockFileLane200JSONResponse{
		Claim:            toAPIFileLaneClaim(claim),
		Collisions:       collisions,
		AvoidancePrompts: prompts,
		HardBlocked:      hardBlocked,
	}, nil
}

// ReleaseFileLane releases an active file lane claim owned by the caller or managed by an authorized maintainer.
func (s *Server) ReleaseFileLane(ctx context.Context, request ReleaseFileLaneRequestObject) (ReleaseFileLaneResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ReleaseFileLane401JSONResponse(errBody), nil
		}
		return ReleaseFileLane503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "file_lane_guard")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ReleaseFileLane503JSONResponse(aclErr), nil
		}
		return ReleaseFileLane403JSONResponse(aclErr), nil
	}

	claim, err := s.repo.GetFileLaneClaim(ctx, teamID, request.ClaimId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ReleaseFileLane404JSONResponse{Code: NOTFOUND, Message: "file lane claim not found"}, nil
		}
		return ReleaseFileLane503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	if claim.MemberID != member.ID {
		_, mStatus, mErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/code", acl.ActionManage)
		if mStatus != http.StatusOK {
			if mStatus == http.StatusServiceUnavailable {
				return ReleaseFileLane503JSONResponse(mErr), nil
			}
			return ReleaseFileLane403JSONResponse(mErr), nil
		}
	}

	if err := s.repo.DeleteFileLaneClaim(ctx, teamID, claim.ID, member.ID, s.now().UTC()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ReleaseFileLane404JSONResponse{Code: NOTFOUND, Message: "file lane claim not found"}, nil
		}
		return ReleaseFileLane503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return ReleaseFileLane204Response{}, nil
}

// ResolveFileLaneCollision acknowledges or resolves a recorded file lane collision.
func (s *Server) ResolveFileLaneCollision(ctx context.Context, request ResolveFileLaneCollisionRequestObject) (ResolveFileLaneCollisionResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ResolveFileLaneCollision401JSONResponse(errBody), nil
		}
		return ResolveFileLaneCollision503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "file_lane_guard")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ResolveFileLaneCollision503JSONResponse(aclErr), nil
		}
		return ResolveFileLaneCollision403JSONResponse(aclErr), nil
	}

	if request.Body == nil || !request.Body.Status.Valid() {
		return ResolveFileLaneCollision400JSONResponse{Code: INVALIDARGUMENT, Message: "status must be acknowledged or resolved"}, nil
	}

	col, err := s.repo.GetFileLaneCollision(ctx, teamID, request.CollisionId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ResolveFileLaneCollision404JSONResponse{Code: NOTFOUND, Message: "collision not found"}, nil
		}
		return ResolveFileLaneCollision503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	if col.ActiveMemberID != member.ID && col.CollidingMemberID != member.ID {
		_, mStatus, mErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/code", acl.ActionManage)
		if mStatus != http.StatusOK {
			if mStatus == http.StatusServiceUnavailable {
				return ResolveFileLaneCollision503JSONResponse(mErr), nil
			}
			return ResolveFileLaneCollision403JSONResponse(mErr), nil
		}
	}

	updated, err := s.repo.ResolveFileLaneCollision(ctx, store.ResolveFileLaneCollisionParams{
		TeamID:             teamID,
		CollisionID:        col.ID,
		Status:             string(request.Body.Status),
		ResolvedByMemberID: member.ID,
		Now:                s.now().UTC(),
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ResolveFileLaneCollision404JSONResponse{Code: NOTFOUND, Message: "collision not found"}, nil
		}
		return ResolveFileLaneCollision503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return ResolveFileLaneCollision200JSONResponse(toAPIFileLaneCollision(updated)), nil
}

func (s *Server) detectAndRecordLaneCollisions(
	ctx context.Context,
	teamID string,
	claim store.FileLaneClaimRecord,
	now time.Time,
) ([]FileLaneCollision, []string, bool, error) {
	activeClaims, err := s.repo.ListActiveFileLaneClaims(ctx, teamID, "", now)
	if err != nil {
		return nil, nil, false, err
	}

	collisions := make([]FileLaneCollision, 0)
	prompts := make([]string, 0)
	promptSeen := make(map[string]struct{})
	activePairs := make([]store.FileLaneCollisionPair, 0)
	hardBlocked := false

	for _, other := range activeClaims {
		if other.ID == claim.ID {
			continue
		}
		if other.MemberID == claim.MemberID && other.BranchName == claim.BranchName {
			continue
		}
		overlaps := filelane.FindOverlaps(claim.Paths, other.Paths)
		if len(overlaps) == 0 {
			continue
		}
		severity := string(FileLaneCollisionSeverityWarning)
		if other.LaneMode == string(Hard) || claim.LaneMode == string(Hard) {
			severity = string(FileLaneCollisionSeverityHardBlock)
		}
		if other.LaneMode == string(Hard) {
			hardBlocked = true
		}

		for _, p := range overlaps {
			activePairs = append(activePairs, store.FileLaneCollisionPair{
				OtherClaimID: other.ID,
				Path:         p,
			})
			hint := filelane.BuildAvoidanceHint(other.MemberDisplayName, other.HarnessType, other.BranchName, p, severity)
			col, colErr := s.repo.UpsertFileLaneCollision(ctx, store.UpsertFileLaneCollisionParams{
				TeamID:            teamID,
				Path:              p,
				ActiveClaimID:     claim.ID,
				CollidingClaimID:  other.ID,
				ActiveMemberID:    claim.MemberID,
				CollidingMemberID: other.MemberID,
				Severity:          severity,
				AvoidanceHint:     hint,
				Now:               now,
			})
			if colErr != nil {
				return nil, nil, false, colErr
			}
			collisions = append(collisions, toAPIFileLaneCollision(col))
			if _, seen := promptSeen[hint]; !seen {
				promptSeen[hint] = struct{}{}
				prompts = append(prompts, hint)
			}
		}
	}
	if resolveErr := s.repo.ResolveStaleOpenFileLaneCollisions(ctx, teamID, claim.ID, claim.MemberID, activePairs, now); resolveErr != nil {
		return nil, nil, false, resolveErr
	}
	return collisions, prompts, hardBlocked, nil
}

// ListArenaSyntheses returns hybrid synthesis records for a Branch Arena topic.
func (s *Server) ListArenaSyntheses(ctx context.Context, request ListArenaSynthesesRequestObject) (ListArenaSynthesesResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListArenaSyntheses401JSONResponse(errBody), nil
		}
		return ListArenaSyntheses503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionView, "branch_arena_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListArenaSyntheses503JSONResponse(aclErr), nil
		}
		return ListArenaSyntheses403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "hybrid_synthesis"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return ListArenaSyntheses503JSONResponse(capErr), nil
		}
		return ListArenaSyntheses403JSONResponse(capErr), nil
	}

	topicID := request.TopicId.String()
	if _, err := s.repo.GetArenaTopic(ctx, teamID, topicID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ListArenaSyntheses404JSONResponse{Code: NOTFOUND, Message: "topic not found"}, nil
		}
		return ListArenaSyntheses503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	syntheses, err := s.repo.ListArenaSynthesesByTopic(ctx, teamID, topicID)
	if err != nil {
		return ListArenaSyntheses503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]ArenaSynthesis, 0, len(syntheses))
	for _, syn := range syntheses {
		items = append(items, toAPIArenaSynthesis(syn))
	}
	return ListArenaSyntheses200JSONResponse{Items: items}, nil
}

// SynthesizeArenaCandidates creates a hybrid synthesis branch and candidate from selected highlight pins across >= 2 candidates.
func (s *Server) SynthesizeArenaCandidates(ctx context.Context, request SynthesizeArenaCandidatesRequestObject) (SynthesizeArenaCandidatesResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return SynthesizeArenaCandidates401JSONResponse(errBody), nil
		}
		return SynthesizeArenaCandidates503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "branch_arena_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return SynthesizeArenaCandidates503JSONResponse(aclErr), nil
		}
		return SynthesizeArenaCandidates403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "hybrid_synthesis"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return SynthesizeArenaCandidates503JSONResponse(capErr), nil
		}
		return SynthesizeArenaCandidates403JSONResponse(capErr), nil
	}

	if request.Body == nil || strings.TrimSpace(request.Body.Label) == "" {
		return SynthesizeArenaCandidates400JSONResponse{Code: INVALIDARGUMENT, Message: "label is required"}, nil
	}
	label := strings.TrimSpace(request.Body.Label)
	if len(label) > 100 {
		return SynthesizeArenaCandidates400JSONResponse{Code: INVALIDARGUMENT, Message: "label must not exceed 100 characters"}, nil
	}

	instructions := ""
	if request.Body.Instructions != nil {
		instructions = strings.TrimSpace(*request.Body.Instructions)
		if len(instructions) > 2000 {
			return SynthesizeArenaCandidates400JSONResponse{Code: INVALIDARGUMENT, Message: "instructions must not exceed 2000 characters"}, nil
		}
	}

	harnessType := SynthesisHarnessTypeClaudeCode
	if request.Body.HarnessType != nil {
		if !request.Body.HarnessType.Valid() {
			return SynthesizeArenaCandidates400JSONResponse{Code: INVALIDARGUMENT, Message: "harnessType must be claude_code, codex, or t3_code"}, nil
		}
		harnessType = *request.Body.HarnessType
	}

	launchDesk := request.Body.LaunchDesk != nil && *request.Body.LaunchDesk
	if launchDesk {
		if _, capStatus, capErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "my_desk_cli"); capStatus != http.StatusOK {
			if capStatus == http.StatusServiceUnavailable {
				return SynthesizeArenaCandidates503JSONResponse(capErr), nil
			}
			return SynthesizeArenaCandidates403JSONResponse(capErr), nil
		}
	}

	if len(request.Body.PinIds) == 0 {
		return SynthesizeArenaCandidates400JSONResponse{Code: INVALIDARGUMENT, Message: "pinIds must contain at least 2 pins from distinct candidates"}, nil
	}
	pinIDs := make([]string, 0, len(request.Body.PinIds))
	pinSeen := make(map[string]struct{}, len(request.Body.PinIds))
	for _, rawID := range request.Body.PinIds {
		pid := rawID.String()
		if _, ok := pinSeen[pid]; !ok {
			pinSeen[pid] = struct{}{}
			pinIDs = append(pinIDs, pid)
		}
	}
	if len(pinIDs) > maxSynthesisPins {
		return SynthesizeArenaCandidates400JSONResponse{Code: INVALIDARGUMENT, Message: "pinIds must not exceed 32 pins"}, nil
	}

	topicID := request.TopicId.String()
	topic, err := s.repo.GetArenaTopic(ctx, teamID, topicID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return SynthesizeArenaCandidates404JSONResponse{Code: NOTFOUND, Message: "topic not found"}, nil
		}
		return SynthesizeArenaCandidates503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if topic.Status != string(ArenaTopicStatusOpen) {
		return SynthesizeArenaCandidates409JSONResponse{Code: CONFLICT, Message: "topic is already adopting, adopted, or archived"}, nil
	}

	candidates, err := s.repo.ListArenaCandidatesByTopic(ctx, teamID, topic.ID)
	if err != nil {
		return SynthesizeArenaCandidates503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	candByID := make(map[string]store.ArenaCandidateRecord, len(candidates))
	existingBranches := make(map[string]struct{}, len(candidates))
	for _, c := range candidates {
		candByID[c.ID] = c
		existingBranches[c.BranchName] = struct{}{}
	}

	topicPins, err := s.repo.ListArenaPinCommentsByTopic(ctx, teamID, topic.ID)
	if err != nil {
		return SynthesizeArenaCandidates503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	pinByID := make(map[string]store.ArenaPinCommentRecord, len(topicPins))
	for _, p := range topicPins {
		pinByID[p.ID] = p
	}

	selectedPins := make([]store.ArenaPinCommentRecord, 0, len(pinIDs))
	sourceCandIDs := make([]string, 0, len(pinIDs))
	sourceCandSeen := make(map[string]struct{})
	for _, pid := range pinIDs {
		p, ok := pinByID[pid]
		if !ok || p.TopicID != topic.ID || p.TeamID != teamID {
			return SynthesizeArenaCandidates400JSONResponse{Code: INVALIDARGUMENT, Message: "all pinIds must belong to this topic"}, nil
		}
		selectedPins = append(selectedPins, p)
		if _, seen := sourceCandSeen[p.CandidateID]; !seen {
			sourceCandSeen[p.CandidateID] = struct{}{}
			sourceCandIDs = append(sourceCandIDs, p.CandidateID)
		}
	}

	if len(sourceCandIDs) < 2 {
		return SynthesizeArenaCandidates400JSONResponse{Code: INVALIDARGUMENT, Message: "hybrid synthesis requires highlight pins from at least 2 distinct candidates"}, nil
	}

	blueprintID := ""
	blueprintPreset := ""
	var blueprintRec *store.WorkspaceBlueprintRecord
	cpuMillicores := int32(2000)
	memoryMB := int32(2048)
	idleTimeout := int32(30)
	if launchDesk && request.Body.BlueprintId != nil {
		blueprintID = request.Body.BlueprintId.String()
		bp, bpCode, bpMsg, bpStatus := s.resolveBlueprintForLaunch(ctx, teamID, blueprintID)
		if bpStatus != http.StatusOK {
			switch bpStatus {
			case http.StatusForbidden:
				return SynthesizeArenaCandidates403JSONResponse{Code: bpCode, Message: bpMsg}, nil
			case http.StatusBadRequest:
				return SynthesizeArenaCandidates400JSONResponse{Code: bpCode, Message: bpMsg}, nil
			default:
				return SynthesizeArenaCandidates503JSONResponse{Code: bpCode, Message: bpMsg}, nil
			}
		}
		bpCopy := bp
		blueprintRec = &bpCopy
		blueprintPreset = bp.RolePreset
		cpuMillicores = bp.CPUMillicores
		memoryMB = bp.MemoryMB
		idleTimeout = bp.IdleTimeoutMinutes
	}

	branchName := gitadapter.BuildHybridBranchName(topic.ID, label)
	if _, exists := existingBranches[branchName]; exists {
		baseUnix := s.now().UTC().Unix() % 10000
		baseTrimmed := branchName
		if len(baseTrimmed) > 110 {
			baseTrimmed = strings.TrimRight(baseTrimmed[:110], "-/")
		}
		for attempt := range 100 {
			candidateBranch := fmt.Sprintf("%s-%d", baseTrimmed, (baseUnix+int64(attempt))%10000)
			if _, taken := existingBranches[candidateBranch]; !taken && len(candidateBranch) <= 120 {
				branchName = candidateBranch
				break
			}
		}
	}
	if err := gitadapter.ValidateBranchName(branchName); err != nil {
		return SynthesizeArenaCandidates400JSONResponse{Code: INVALIDARGUMENT, Message: "failed to derive valid synthesis branch name"}, nil
	}

	if topic.RepoID != "" {
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, topic.RepoID)
		if repoErr != nil {
			return SynthesizeArenaCandidates503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to load topic repository"}, nil
		}
		token, decErr := s.decryptRepoToken(repoRec)
		if decErr != nil {
			return SynthesizeArenaCandidates503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to decrypt repository access token"}, nil
		}
		if _, brErr := s.gitAdapter.CreateBranch(ctx, toAdapterRepo(repoRec), token, topic.BaseBranch, topic.BaseCommitSHA, branchName); brErr != nil {
			slog.WarnContext(ctx, "arena synthesis branch creation failed", "topic_id", topic.ID, "branch", branchName, "error", brErr)
			return SynthesizeArenaCandidates503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to create remote synthesis branch"}, nil
		}
	}

	var launchedWS *PersonalWorkspace
	var launchedWSRec *store.WorkspaceRecord
	workspaceID := ""
	if launchDesk {
		ws, _, started, errCode, errMsg, wsStatus := s.ensureOrStartMemberWorkspaceWithBlueprint(
			ctx,
			teamID,
			member.ID,
			topic.RepoID,
			blueprintID,
			blueprintPreset,
			blueprintRec,
			label,
			branchName,
			cpuMillicores,
			memoryMB,
			idleTimeout,
		)
		if wsStatus != http.StatusOK {
			if wsStatus == http.StatusConflict {
				return SynthesizeArenaCandidates409JSONResponse{Code: errCode, Message: errMsg}, nil
			}
			return SynthesizeArenaCandidates503JSONResponse{Code: errCode, Message: errMsg}, nil
		}
		if started {
			wsCopy := ws
			launchedWSRec = &wsCopy
		}
		workspaceID = ws.ID
		apiWS := toAPIWorkspace(ws)
		launchedWS = &apiWS
	}

	cleanupWorkspaceOnFailure := func() {
		if launchedWSRec == nil {
			return
		}
		if launchedWSRec.ExternalWorkspaceID != "" && s.workspaceAdapter != nil {
			_ = s.workspaceAdapter.Sleep(ctx, launchedWSRec.ExternalWorkspaceID)
		}
		_, _ = s.repo.UpdateWorkspaceState(ctx, store.UpdateWorkspaceStateParams{
			TeamID:                teamID,
			WorkspaceID:           launchedWSRec.ID,
			Status:                string(WorkspaceStatusSleeping),
			HarnessURL:            launchedWSRec.HarnessURL,
			ExternalWorkspaceID:   launchedWSRec.ExternalWorkspaceID,
			CredentialMountPolicy: launchedWSRec.CredentialMountPolicy,
			DirectLoginAllowed:    launchedWSRec.DirectLoginAllowed,
		})
	}

	slug, slugErr := preview.GeneratePreviewSlug()
	if slugErr != nil {
		cleanupWorkspaceOnFailure()
		return SynthesizeArenaCandidates503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to generate preview slug"}, nil
	}

	prompt := buildHybridSynthesisPrompt(topic, candByID, selectedPins, instructions, string(harnessType))
	cand, syn, err := s.repo.CreateSynthesisCandidate(ctx, store.CreateArenaCandidateParams{
		TeamID:           teamID,
		TopicID:          topic.ID,
		MemberID:         member.ID,
		BranchName:       branchName,
		Label:            label,
		WorkspaceID:      workspaceID,
		PreviewRouteSlug: slug,
		Status:           string(ArenaCandidateStatusSynthesizing),
	}, store.CreateArenaSynthesisParams{
		SourcePinIDs:       pinIDs,
		SourceCandidateIDs: sourceCandIDs,
		SynthesisPrompt:    prompt,
		HarnessType:        string(harnessType),
		Status:             string(ArenaSynthesisStatusSynthesizing),
		CreatedByMemberID:  member.ID,
	})
	if err != nil {
		cleanupWorkspaceOnFailure()
		if errors.Is(err, store.ErrConflict) {
			return SynthesizeArenaCandidates409JSONResponse{Code: CONFLICT, Message: "synthesis candidate branch already exists in this topic"}, nil
		}
		return SynthesizeArenaCandidates503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	apiPins := make([]ArenaPinComment, 0, len(selectedPins))
	for _, p := range selectedPins {
		apiPins = append(apiPins, toAPIArenaPinComment(p))
	}

	return SynthesizeArenaCandidates201JSONResponse{
		Synthesis:  toAPIArenaSynthesis(syn),
		Candidate:  toAPIArenaCandidate(s.domain, cand, nil, 0, false),
		Workspace:  launchedWS,
		SourcePins: apiPins,
	}, nil
}

func buildHybridSynthesisPrompt(
	topic store.ArenaTopicRecord,
	candByID map[string]store.ArenaCandidateRecord,
	pins []store.ArenaPinCommentRecord,
	instructions string,
	harnessType string,
) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Hybrid Synthesis (%s) for topic %q\n", harnessType, topic.Title)
	baseRef := topic.BaseBranch
	if topic.BaseCommitSHA != "" {
		shortSHA := topic.BaseCommitSHA
		if len(shortSHA) > 12 {
			shortSHA = shortSHA[:12]
		}
		baseRef += "@" + shortSHA
	}
	fmt.Fprintf(&b, "Baseline: %s\n", baseRef)
	b.WriteString("Selected highlights to combine:\n")
	for i, p := range pins {
		cand := candByID[p.CandidateID]
		loc := fmt.Sprintf("(%.1f%%, %.1f%%)", p.XPct, p.YPct)
		if p.AnchorPath != "" {
			loc += " " + p.AnchorPath
		}
		fmt.Fprintf(&b, "%d. [%s · %s] %s: %s\n", i+1, cand.Label, cand.BranchName, loc, p.Body)
	}
	if instructions != "" {
		fmt.Fprintf(&b, "Synthesis instructions: %s\n", instructions)
	}
	return strings.TrimSpace(b.String())
}

// ListArenaShareLinks lists time-limited external review links for a Branch Arena topic.
func (s *Server) ListArenaShareLinks(ctx context.Context, request ListArenaShareLinksRequestObject) (ListArenaShareLinksResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListArenaShareLinks401JSONResponse(errBody), nil
		}
		return ListArenaShareLinks503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionView, "branch_arena_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListArenaShareLinks503JSONResponse(aclErr), nil
		}
		return ListArenaShareLinks403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "shareable_review_link"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return ListArenaShareLinks503JSONResponse(capErr), nil
		}
		return ListArenaShareLinks403JSONResponse(capErr), nil
	}

	topicID := request.TopicId.String()
	if _, err := s.repo.GetArenaTopic(ctx, teamID, topicID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ListArenaShareLinks404JSONResponse{Code: NOTFOUND, Message: "topic not found"}, nil
		}
		return ListArenaShareLinks503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	links, err := s.repo.ListArenaShareLinksByTopic(ctx, teamID, topicID)
	if err != nil {
		return ListArenaShareLinks503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]ArenaShareLink, 0, len(links))
	for _, l := range links {
		items = append(items, toAPIArenaShareLink(l))
	}
	return ListArenaShareLinks200JSONResponse{Items: items}, nil
}

// CreateArenaShareLink generates a one-time external review token and hashed 4-digit access code.
func (s *Server) CreateArenaShareLink(ctx context.Context, request CreateArenaShareLinkRequestObject) (CreateArenaShareLinkResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateArenaShareLink401JSONResponse(errBody), nil
		}
		return CreateArenaShareLink503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "branch_arena_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateArenaShareLink503JSONResponse(aclErr), nil
		}
		return CreateArenaShareLink403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "shareable_review_link"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return CreateArenaShareLink503JSONResponse(capErr), nil
		}
		return CreateArenaShareLink403JSONResponse(capErr), nil
	}

	topicID := request.TopicId.String()
	if _, err := s.repo.GetArenaTopic(ctx, teamID, topicID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CreateArenaShareLink404JSONResponse{Code: NOTFOUND, Message: "topic not found"}, nil
		}
		return CreateArenaShareLink503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	label := ""
	ttlHours := defaultShareLinkTTLHours
	allowPins := true
	allowVotes := true
	accessCode := ""

	if request.Body != nil {
		if request.Body.Label != nil {
			label = strings.TrimSpace(*request.Body.Label)
			if len(label) > 120 {
				return CreateArenaShareLink400JSONResponse{Code: INVALIDARGUMENT, Message: "label must not exceed 120 characters"}, nil
			}
		}
		if request.Body.TtlHours != nil {
			ttlHours = *request.Body.TtlHours
			if ttlHours < 1 || ttlHours > maxShareLinkTTLHours {
				return CreateArenaShareLink400JSONResponse{Code: INVALIDARGUMENT, Message: "ttlHours must be between 1 and 168"}, nil
			}
		}
		if request.Body.AllowPins != nil {
			allowPins = *request.Body.AllowPins
		}
		if request.Body.AllowVotes != nil {
			allowVotes = *request.Body.AllowVotes
		}
		if request.Body.AccessCode != nil && strings.TrimSpace(*request.Body.AccessCode) != "" {
			accessCode = strings.TrimSpace(*request.Body.AccessCode)
			if !validFourDigitCodePattern.MatchString(accessCode) {
				return CreateArenaShareLink400JSONResponse{Code: INVALIDARGUMENT, Message: "accessCode must be an exact 4-digit numeric code"}, nil
			}
		}
	}

	if accessCode == "" {
		generatedCode, codeErr := generateFourDigitCode()
		if codeErr != nil {
			return CreateArenaShareLink503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to generate access code"}, nil
		}
		accessCode = generatedCode
	}

	accessCodeHash, hashErr := auth.HashPassword(accessCode)
	if hashErr != nil {
		return CreateArenaShareLink503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to hash access code"}, nil
	}

	shareToken, tokenHash, tokErr := generatePublicReviewToken()
	if tokErr != nil {
		return CreateArenaShareLink503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to generate share token"}, nil
	}

	now := s.now().UTC()
	created, err := s.repo.CreateArenaShareLink(ctx, store.CreateArenaShareLinkParams{
		TeamID:            teamID,
		TopicID:           topicID,
		TokenHash:         tokenHash,
		AccessCodeHash:    accessCodeHash,
		Label:             label,
		AllowPins:         allowPins,
		AllowVotes:        allowVotes,
		ExpiresAt:         now.Add(time.Duration(ttlHours) * time.Hour),
		CreatedByMemberID: member.ID,
	})
	if err != nil {
		return CreateArenaShareLink503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return CreateArenaShareLink201JSONResponse{
		Link:       toAPIArenaShareLink(created),
		ShareToken: shareToken,
		SharePath:  "/review/" + shareToken,
		AccessCode: accessCode,
	}, nil
}

// RevokeArenaShareLink immediately revokes an active shareable review link.
func (s *Server) RevokeArenaShareLink(ctx context.Context, request RevokeArenaShareLinkRequestObject) (RevokeArenaShareLinkResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return RevokeArenaShareLink401JSONResponse(errBody), nil
		}
		return RevokeArenaShareLink503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "branch_arena_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return RevokeArenaShareLink503JSONResponse(aclErr), nil
		}
		return RevokeArenaShareLink403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "shareable_review_link"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return RevokeArenaShareLink503JSONResponse(capErr), nil
		}
		return RevokeArenaShareLink403JSONResponse(capErr), nil
	}

	if err := s.repo.RevokeArenaShareLink(ctx, teamID, request.TopicId.String(), request.LinkId.String(), s.now().UTC()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return RevokeArenaShareLink404JSONResponse{Code: NOTFOUND, Message: "share link not found"}, nil
		}
		return RevokeArenaShareLink503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return RevokeArenaShareLink204Response{}, nil
}

// ListArenaGuestFeedback returns external reviewer pins and vote counts for a topic.
func (s *Server) ListArenaGuestFeedback(ctx context.Context, request ListArenaGuestFeedbackRequestObject) (ListArenaGuestFeedbackResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListArenaGuestFeedback401JSONResponse(errBody), nil
		}
		return ListArenaGuestFeedback503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionView, "branch_arena_core")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListArenaGuestFeedback503JSONResponse(aclErr), nil
		}
		return ListArenaGuestFeedback403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "shareable_review_link"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return ListArenaGuestFeedback503JSONResponse(capErr), nil
		}
		return ListArenaGuestFeedback403JSONResponse(capErr), nil
	}

	topicID := request.TopicId.String()
	if _, err := s.repo.GetArenaTopic(ctx, teamID, topicID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ListArenaGuestFeedback404JSONResponse{Code: NOTFOUND, Message: "topic not found"}, nil
		}
		return ListArenaGuestFeedback503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	pins, err := s.repo.ListArenaGuestPinsByTopic(ctx, teamID, topicID)
	if err != nil {
		return ListArenaGuestFeedback503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	votes, err := s.repo.ListArenaGuestVotesByTopic(ctx, teamID, topicID)
	if err != nil {
		return ListArenaGuestFeedback503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	apiPins := make([]ArenaGuestPin, 0, len(pins))
	for _, p := range pins {
		apiPins = append(apiPins, ArenaGuestPin{
			Id:          parseOpenAPIUUID(p.ID),
			CandidateId: parseOpenAPIUUID(p.CandidateID),
			ShareLinkId: parseOpenAPIUUID(p.ShareLinkID),
			GuestName:   p.GuestName,
			XPct:        p.XPct,
			YPct:        p.YPct,
			Body:        p.Body,
			CreatedAt:   p.CreatedAt,
		})
	}

	voteCounts := make(map[string]int32)
	voteOrder := make([]string, 0)
	for _, v := range votes {
		if _, exists := voteCounts[v.CandidateID]; !exists {
			voteOrder = append(voteOrder, v.CandidateID)
		}
		voteCounts[v.CandidateID]++
	}
	slices.Sort(voteOrder)
	voteTotals := make([]ArenaGuestVoteSummary, 0, len(voteOrder))
	for _, cid := range voteOrder {
		voteTotals = append(voteTotals, ArenaGuestVoteSummary{
			CandidateId:    parseOpenAPIUUID(cid),
			GuestVoteCount: voteCounts[cid],
		})
	}

	return ListArenaGuestFeedback200JSONResponse{
		Pins:       apiPins,
		VoteTotals: voteTotals,
	}, nil
}

type publicReviewTokenClaims struct {
	LinkID    string `json:"lid"`
	GuestKey  string `json:"gk"`
	GuestName string `json:"gn"`
	Exp       int64  `json:"exp"`
}

func (s *Server) mintPublicGuestToken(claims publicReviewTokenClaims) (string, error) {
	if len(s.reviewTokenKey) == 0 {
		return "", errors.New("public review signing key unavailable")
	}
	rawJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(rawJSON)
	mac := hmac.New(sha256.New, s.reviewTokenKey)
	_, _ = mac.Write([]byte(payloadB64))
	sigB64 := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payloadB64 + "." + sigB64, nil
}

func (s *Server) verifyPublicGuestToken(rawToken string, now time.Time) (publicReviewTokenClaims, bool) {
	if len(s.reviewTokenKey) == 0 {
		return publicReviewTokenClaims{}, false
	}
	parts := strings.Split(strings.TrimSpace(rawToken), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return publicReviewTokenClaims{}, false
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return publicReviewTokenClaims{}, false
	}
	mac := hmac.New(sha256.New, s.reviewTokenKey)
	_, _ = mac.Write([]byte(parts[0]))
	expectedSig := mac.Sum(nil)
	if !hmac.Equal(sigBytes, expectedSig) {
		return publicReviewTokenClaims{}, false
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return publicReviewTokenClaims{}, false
	}
	var claims publicReviewTokenClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return publicReviewTokenClaims{}, false
	}
	if claims.LinkID == "" || claims.GuestKey == "" || claims.GuestName == "" {
		return publicReviewTokenClaims{}, false
	}
	if now.Unix() >= claims.Exp {
		return publicReviewTokenClaims{}, false
	}
	return claims, true
}

func (s *Server) loadActivePublicReviewLink(ctx context.Context, rawToken string, now time.Time) (store.ArenaShareLinkRecord, int, Error) {
	if s.repo == nil {
		return store.ArenaShareLinkRecord{}, http.StatusServiceUnavailable, Error{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}
	}
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" || len(trimmed) > 256 {
		return store.ArenaShareLinkRecord{}, http.StatusNotFound, Error{Code: NOTFOUND, Message: "review link not found or expired"}
	}
	link, err := s.repo.GetArenaShareLinkByTokenHash(ctx, auth.HashSessionToken(trimmed))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.ArenaShareLinkRecord{}, http.StatusNotFound, Error{Code: NOTFOUND, Message: "review link not found or expired"}
		}
		return store.ArenaShareLinkRecord{}, http.StatusServiceUnavailable, Error{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}
	}
	shareEnabled, capErr := s.repo.IsCapabilityEnabled(ctx, link.TeamID, "shareable_review_link")
	if capErr != nil {
		return store.ArenaShareLinkRecord{}, http.StatusServiceUnavailable, Error{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}
	}
	arenaEnabled, arenaErr := s.repo.IsCapabilityEnabled(ctx, link.TeamID, "branch_arena_core")
	if arenaErr != nil {
		return store.ArenaShareLinkRecord{}, http.StatusServiceUnavailable, Error{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}
	}
	if !shareEnabled || !arenaEnabled || link.RevokedAt != nil || !link.ExpiresAt.After(now) {
		return store.ArenaShareLinkRecord{}, http.StatusNotFound, Error{Code: NOTFOUND, Message: "review link not found or expired"}
	}
	return link, http.StatusOK, Error{}
}

func (s *Server) authenticatePublicReview(ctx context.Context, rawShareToken string) (store.ArenaShareLinkRecord, publicReviewTokenClaims, int, Error) {
	now := s.now().UTC()
	link, status, errBody := s.loadActivePublicReviewLink(ctx, rawShareToken, now)
	if status != http.StatusOK {
		return store.ArenaShareLinkRecord{}, publicReviewTokenClaims{}, status, errBody
	}
	bearer := bearerTokenFromContext(ctx)
	if bearer == "" {
		return store.ArenaShareLinkRecord{}, publicReviewTokenClaims{}, http.StatusUnauthorized, Error{Code: UNAUTHENTICATED, Message: "guest bearer token required"}
	}
	claims, ok := s.verifyPublicGuestToken(bearer, now)
	if !ok {
		return store.ArenaShareLinkRecord{}, publicReviewTokenClaims{}, http.StatusUnauthorized, Error{Code: UNAUTHENTICATED, Message: "invalid or expired guest token"}
	}
	if claims.LinkID != link.ID {
		return store.ArenaShareLinkRecord{}, publicReviewTokenClaims{}, http.StatusForbidden, Error{Code: ACLDENIED, Message: "guest token does not match this review link"}
	}
	return link, claims, http.StatusOK, Error{}
}

// VerifyPublicReviewLink verifies a 4-digit access code (without session cookie auth) and issues a scoped guest bearer token.
func (s *Server) VerifyPublicReviewLink(ctx context.Context, request VerifyPublicReviewLinkRequestObject) (VerifyPublicReviewLinkResponseObject, error) {
	now := s.now().UTC()
	link, linkStatus, linkErr := s.loadActivePublicReviewLink(ctx, request.Token, now)
	if linkStatus != http.StatusOK {
		if linkStatus == http.StatusNotFound {
			return VerifyPublicReviewLink404JSONResponse(linkErr), nil
		}
		return VerifyPublicReviewLink503JSONResponse(linkErr), nil
	}

	if link.LockedUntil != nil && link.LockedUntil.After(now) {
		return VerifyPublicReviewLink429JSONResponse{
			Code:    POLICYBLOCKED,
			Message: "too many failed access code attempts; try again later",
		}, nil
	}

	if request.Body == nil {
		return VerifyPublicReviewLink400JSONResponse{Code: INVALIDARGUMENT, Message: "guestName and accessCode are required"}, nil
	}
	guestName := strings.TrimSpace(request.Body.GuestName)
	if guestName == "" || len(guestName) > 60 {
		return VerifyPublicReviewLink400JSONResponse{Code: INVALIDARGUMENT, Message: "guestName must be between 1 and 60 characters"}, nil
	}
	accessCode := strings.TrimSpace(request.Body.AccessCode)
	if !validFourDigitCodePattern.MatchString(accessCode) {
		return VerifyPublicReviewLink400JSONResponse{Code: INVALIDARGUMENT, Message: "accessCode must be an exact 4-digit numeric code"}, nil
	}

	// Keep costly verification outside the connection pool. The transaction
	// rechecks the same hash, lockout, expiry and revocation before recording it.
	select {
	case s.shareVerifiers <- struct{}{}:
		defer func() { <-s.shareVerifiers }()
	default:
		return VerifyPublicReviewLink429JSONResponse{Code: POLICYBLOCKED, Message: "review verification is busy"}, nil
	}
	matchedCode := auth.VerifyPassword(accessCode, link.AccessCodeHash)
	now = s.now().UTC()
	updatedLink, matched, err := s.repo.VerifyArenaShareLinkAccess(ctx, store.VerifyArenaShareLinkAccessParams{
		TokenHash:      auth.HashSessionToken(strings.TrimSpace(request.Token)),
		Now:            now,
		LockThreshold:  shareLinkLockThreshold,
		LockUntil:      now.Add(shareLinkLockDuration),
		AccessCodeHash: link.AccessCodeHash,
		CodeMatched:    matchedCode,
	})
	if err != nil {
		if errors.Is(err, store.ErrShareLinkLocked) {
			return VerifyPublicReviewLink429JSONResponse{
				Code:    POLICYBLOCKED,
				Message: "too many failed access code attempts; try again later",
			}, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return VerifyPublicReviewLink404JSONResponse{Code: NOTFOUND, Message: "review link not found or expired"}, nil
		}
		return VerifyPublicReviewLink503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !matched {
		if updatedLink.LockedUntil != nil && updatedLink.LockedUntil.After(now) {
			return VerifyPublicReviewLink429JSONResponse{
				Code:    POLICYBLOCKED,
				Message: "too many failed access code attempts; link locked temporarily",
			}, nil
		}
		return VerifyPublicReviewLink403JSONResponse{Code: ACLDENIED, Message: "invalid access code"}, nil
	}

	capEnabled, capErr := s.repo.IsCapabilityEnabled(ctx, updatedLink.TeamID, "shareable_review_link")
	if capErr != nil {
		return VerifyPublicReviewLink503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !capEnabled {
		return VerifyPublicReviewLink404JSONResponse{Code: NOTFOUND, Message: "review link not found or expired"}, nil
	}

	topic, err := s.repo.GetArenaTopic(ctx, updatedLink.TeamID, updatedLink.TopicID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VerifyPublicReviewLink404JSONResponse{Code: NOTFOUND, Message: "review link not found or expired"}, nil
		}
		return VerifyPublicReviewLink503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	guestKey, keyErr := generateRandomHex(publicReviewGuestKeyBytes)
	if keyErr != nil {
		return VerifyPublicReviewLink503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to allocate guest session"}, nil
	}

	exp := now.Add(publicGuestSessionMaxTTL)
	if updatedLink.ExpiresAt.Before(exp) {
		exp = updatedLink.ExpiresAt
	}
	guestToken, tokErr := s.mintPublicGuestToken(publicReviewTokenClaims{
		LinkID:    updatedLink.ID,
		GuestKey:  guestKey,
		GuestName: guestName,
		Exp:       exp.Unix(),
	})
	if tokErr != nil {
		return VerifyPublicReviewLink503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to issue guest token"}, nil
	}

	return VerifyPublicReviewLink200JSONResponse{
		GuestToken: guestToken,
		GuestName:  guestName,
		ExpiresAt:  exp,
		AllowPins:  updatedLink.AllowPins,
		AllowVotes: updatedLink.AllowVotes,
		TopicTitle: topic.Title,
	}, nil
}

// GetPublicReviewTopic returns the sanitized read-only Branch Arena topic view for an authenticated guest reviewer.
func (s *Server) GetPublicReviewTopic(ctx context.Context, request GetPublicReviewTopicRequestObject) (GetPublicReviewTopicResponseObject, error) {
	link, claims, authStatus, authErr := s.authenticatePublicReview(ctx, request.Token)
	if authStatus != http.StatusOK {
		switch authStatus {
		case http.StatusUnauthorized:
			return GetPublicReviewTopic401JSONResponse(authErr), nil
		case http.StatusForbidden:
			return GetPublicReviewTopic403JSONResponse(authErr), nil
		case http.StatusNotFound:
			return GetPublicReviewTopic404JSONResponse(authErr), nil
		default:
			return GetPublicReviewTopic503JSONResponse(authErr), nil
		}
	}

	topic, err := s.repo.GetArenaTopic(ctx, link.TeamID, link.TopicID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return GetPublicReviewTopic404JSONResponse{Code: NOTFOUND, Message: "review topic not found"}, nil
		}
		return GetPublicReviewTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	candidates, err := s.repo.ListArenaCandidatesByTopic(ctx, link.TeamID, link.TopicID)
	if err != nil {
		return GetPublicReviewTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	artifacts, err := s.repo.ListPreviewArtifactsByTopic(ctx, link.TeamID, link.TopicID)
	if err != nil {
		return GetPublicReviewTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	teamPins, err := s.repo.ListArenaPinCommentsByTopic(ctx, link.TeamID, link.TopicID)
	if err != nil {
		return GetPublicReviewTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	guestPins, err := s.repo.ListArenaGuestPinsByTopic(ctx, link.TeamID, link.TopicID)
	if err != nil {
		return GetPublicReviewTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	teamVotes, err := s.repo.ListArenaVotesByTopic(ctx, link.TeamID, link.TopicID)
	if err != nil {
		return GetPublicReviewTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	guestVotes, err := s.repo.ListArenaGuestVotesByTopic(ctx, link.TeamID, link.TopicID)
	if err != nil {
		return GetPublicReviewTopic503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	artsByCand := make(map[string][]PublicReviewArtifact)
	for _, a := range artifacts {
		artsByCand[a.CandidateID] = append(artsByCand[a.CandidateID], PublicReviewArtifact{
			Id:                  parseOpenAPIUUID(a.ID),
			CandidateId:         parseOpenAPIUUID(a.CandidateID),
			ArtifactType:        PreviewArtifactType(a.ArtifactType),
			Status:              PreviewArtifactStatus(a.Status),
			PreviewUrl:          a.PreviewURL,
			ScreenshotUrl:       a.ScreenshotURL,
			CommitSha:           a.CommitSHA,
			Platform:            a.Platform,
			Screenshots:         decodeScreenshotsJSON(a.ScreenshotsJSON),
			PixelDiffHeatmapUrl: a.PixelDiffHeatmapURL,
			RecordingUrl:        a.RecordingURL,
			InstallBinaryUrl:    a.InstallBinaryURL,
			OpenapiDiffJson:     replay.ScrubJSONAnySecrets(a.OpenAPIDiffJSON),
			PerfMetricsJson:     replay.ScrubJSONAnySecrets(a.PerfMetricsJSON),
			SampleResponseJson:  replay.ScrubJSONAnySecrets(a.SampleResponseJSON),
			CreatedAt:           a.CreatedAt,
		})
	}

	teamVoteCounts := make(map[string]int32)
	for _, v := range teamVotes {
		teamVoteCounts[v.CandidateID]++
	}
	guestVoteCounts := make(map[string]int32)
	callerVoted := make(map[string]bool)
	for _, gv := range guestVotes {
		guestVoteCounts[gv.CandidateID]++
		if gv.ShareLinkID == link.ID && gv.GuestKey == claims.GuestKey {
			callerVoted[gv.CandidateID] = true
		}
	}

	publicCands := make([]PublicReviewCandidate, 0, len(candidates))
	for _, c := range candidates {
		candArts := artsByCand[c.ID]
		if candArts == nil {
			candArts = []PublicReviewArtifact{}
		}
		publicCands = append(publicCands, PublicReviewCandidate{
			Id:                parseOpenAPIUUID(c.ID),
			TopicId:           parseOpenAPIUUID(c.TopicID),
			MemberDisplayName: c.MemberDisplayName,
			BranchName:        c.BranchName,
			Label:             c.Label,
			PreviewRouteSlug:  c.PreviewRouteSlug,
			Status:            ArenaCandidateStatus(c.Status),
			VoteCount:         teamVoteCounts[c.ID],
			GuestVoteCount:    guestVoteCounts[c.ID],
			CallerVoted:       callerVoted[c.ID],
			Artifacts:         candArts,
			CreatedAt:         c.CreatedAt,
		})
	}

	publicPins := make([]PublicReviewPin, 0, len(teamPins)+len(guestPins))
	for _, p := range teamPins {
		publicPins = append(publicPins, PublicReviewPin{
			Id:                parseOpenAPIUUID(p.ID),
			CandidateId:       parseOpenAPIUUID(p.CandidateID),
			AuthorDisplayName: p.AuthorDisplayName,
			IsGuest:           false,
			XPct:              p.XPct,
			YPct:              p.YPct,
			AnchorPath:        p.AnchorPath,
			Body:              p.Body,
			Resolved:          p.Resolved,
			CreatedAt:         p.CreatedAt,
		})
	}
	for _, gp := range guestPins {
		publicPins = append(publicPins, PublicReviewPin{
			Id:                parseOpenAPIUUID(gp.ID),
			CandidateId:       parseOpenAPIUUID(gp.CandidateID),
			AuthorDisplayName: gp.GuestName,
			IsGuest:           true,
			XPct:              gp.XPct,
			YPct:              gp.YPct,
			AnchorPath:        "",
			Body:              gp.Body,
			Resolved:          false,
			CreatedAt:         gp.CreatedAt,
		})
	}
	slices.SortFunc(publicPins, func(a, b PublicReviewPin) int {
		if cmp := a.CreatedAt.Compare(b.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Id.String(), b.Id.String())
	})

	return GetPublicReviewTopic200JSONResponse{
		Topic: PublicReviewTopicSummary{
			Id:                 parseOpenAPIUUID(topic.ID),
			Title:              topic.Title,
			Description:        topic.Description,
			BaseBranch:         topic.BaseBranch,
			BaseCommitSha:      topic.BaseCommitSHA,
			Status:             ArenaTopicStatus(topic.Status),
			AdoptedCandidateId: parseOptionalOpenAPIUUID(topic.AdoptedCandidateID),
			CreatedAt:          topic.CreatedAt,
		},
		Candidates: publicCands,
		Pins:       publicPins,
		AllowPins:  link.AllowPins,
		AllowVotes: link.AllowVotes,
		ExpiresAt:  link.ExpiresAt,
		GuestName:  claims.GuestName,
	}, nil
}

// CreatePublicReviewPin allows an authenticated guest reviewer to attach a pin comment when allowPins is enabled.
func (s *Server) CreatePublicReviewPin(ctx context.Context, request CreatePublicReviewPinRequestObject) (CreatePublicReviewPinResponseObject, error) {
	link, claims, authStatus, authErr := s.authenticatePublicReview(ctx, request.Token)
	if authStatus != http.StatusOK {
		switch authStatus {
		case http.StatusUnauthorized:
			return CreatePublicReviewPin401JSONResponse(authErr), nil
		case http.StatusForbidden:
			return CreatePublicReviewPin403JSONResponse(authErr), nil
		case http.StatusNotFound:
			return CreatePublicReviewPin404JSONResponse(authErr), nil
		default:
			return CreatePublicReviewPin503JSONResponse(authErr), nil
		}
	}

	if !link.AllowPins {
		return CreatePublicReviewPin403JSONResponse{Code: POLICYBLOCKED, Message: "guest pinning is disabled on this review link"}, nil
	}
	if request.Body == nil || strings.TrimSpace(request.Body.Body) == "" {
		return CreatePublicReviewPin400JSONResponse{Code: INVALIDARGUMENT, Message: "pin comment body is required"}, nil
	}
	body := strings.TrimSpace(request.Body.Body)
	if len(body) > 1000 {
		return CreatePublicReviewPin400JSONResponse{Code: INVALIDARGUMENT, Message: "pin comment body must not exceed 1000 characters"}, nil
	}

	xPct := 50.0
	if request.Body.XPct != nil {
		xPct = *request.Body.XPct
	}
	yPct := 50.0
	if request.Body.YPct != nil {
		yPct = *request.Body.YPct
	}
	if math.IsNaN(xPct) || math.IsNaN(yPct) || xPct < 0 || xPct > 100 || yPct < 0 || yPct > 100 {
		return CreatePublicReviewPin400JSONResponse{Code: INVALIDARGUMENT, Message: "xPct and yPct must be between 0 and 100"}, nil
	}

	topic, topicErr := s.repo.GetArenaTopic(ctx, link.TeamID, link.TopicID)
	if topicErr != nil {
		if errors.Is(topicErr, store.ErrNotFound) {
			return CreatePublicReviewPin404JSONResponse{Code: NOTFOUND, Message: "review topic not found"}, nil
		}
		return CreatePublicReviewPin503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if topic.Status != string(ArenaTopicStatusOpen) {
		return CreatePublicReviewPin409JSONResponse{Code: CONFLICT, Message: "cannot add pin comment to a closed or adopted topic"}, nil
	}

	cand, err := s.repo.GetArenaCandidate(ctx, link.TeamID, request.Body.CandidateId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CreatePublicReviewPin404JSONResponse{Code: NOTFOUND, Message: "candidate not found"}, nil
		}
		return CreatePublicReviewPin503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if cand.TopicID != link.TopicID {
		return CreatePublicReviewPin404JSONResponse{Code: NOTFOUND, Message: "candidate does not belong to this topic"}, nil
	}
	if cand.Status == string(ArenaCandidateStatusEliminated) {
		return CreatePublicReviewPin409JSONResponse{Code: CONFLICT, Message: "cannot add pin comment to an eliminated candidate"}, nil
	}

	created, err := s.repo.CreateArenaGuestPin(ctx, store.CreateArenaGuestPinParams{
		TeamID:      link.TeamID,
		TopicID:     link.TopicID,
		CandidateID: cand.ID,
		ShareLinkID: link.ID,
		GuestName:   claims.GuestName,
		GuestKey:    claims.GuestKey,
		XPct:        xPct,
		YPct:        yPct,
		Body:        body,
	})
	if err != nil {
		return CreatePublicReviewPin503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return CreatePublicReviewPin201JSONResponse{
		Id:                parseOpenAPIUUID(created.ID),
		CandidateId:       parseOpenAPIUUID(created.CandidateID),
		AuthorDisplayName: created.GuestName,
		IsGuest:           true,
		XPct:              created.XPct,
		YPct:              created.YPct,
		AnchorPath:        "",
		Body:              created.Body,
		Resolved:          false,
		CreatedAt:         created.CreatedAt,
	}, nil
}

// TogglePublicReviewVote idempotently sets or removes a guest reviewer's vote when allowVotes is enabled.
func (s *Server) TogglePublicReviewVote(ctx context.Context, request TogglePublicReviewVoteRequestObject) (TogglePublicReviewVoteResponseObject, error) {
	link, claims, authStatus, authErr := s.authenticatePublicReview(ctx, request.Token)
	if authStatus != http.StatusOK {
		switch authStatus {
		case http.StatusUnauthorized:
			return TogglePublicReviewVote401JSONResponse(authErr), nil
		case http.StatusForbidden:
			return TogglePublicReviewVote403JSONResponse(authErr), nil
		case http.StatusNotFound:
			return TogglePublicReviewVote404JSONResponse(authErr), nil
		default:
			return TogglePublicReviewVote503JSONResponse(authErr), nil
		}
	}

	if !link.AllowVotes {
		return TogglePublicReviewVote403JSONResponse{Code: POLICYBLOCKED, Message: "guest voting is disabled on this review link"}, nil
	}
	if request.Body == nil {
		return TogglePublicReviewVote400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	cand, err := s.repo.GetArenaCandidate(ctx, link.TeamID, request.Body.CandidateId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return TogglePublicReviewVote404JSONResponse{Code: NOTFOUND, Message: "candidate not found"}, nil
		}
		return TogglePublicReviewVote503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if cand.TopicID != link.TopicID {
		return TogglePublicReviewVote404JSONResponse{Code: NOTFOUND, Message: "candidate does not belong to this topic"}, nil
	}
	if cand.Status == string(ArenaCandidateStatusEliminated) {
		return TogglePublicReviewVote409JSONResponse{Code: CONFLICT, Message: "cannot vote on an eliminated candidate"}, nil
	}

	topic, err := s.repo.GetArenaTopic(ctx, link.TeamID, link.TopicID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return TogglePublicReviewVote404JSONResponse{Code: NOTFOUND, Message: "review topic not found"}, nil
		}
		return TogglePublicReviewVote503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if topic.Status != string(ArenaTopicStatusOpen) {
		return TogglePublicReviewVote409JSONResponse{Code: CONFLICT, Message: "cannot vote on a closed topic"}, nil
	}

	count, err := s.repo.SetArenaGuestVote(ctx, store.SetArenaGuestVoteParams{
		TeamID:      link.TeamID,
		TopicID:     link.TopicID,
		CandidateID: cand.ID,
		ShareLinkID: link.ID,
		GuestKey:    claims.GuestKey,
		GuestName:   claims.GuestName,
		Voted:       request.Body.Voted,
	})
	if err != nil {
		return TogglePublicReviewVote503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return TogglePublicReviewVote200JSONResponse{
		CandidateId:    parseOpenAPIUUID(cand.ID),
		GuestVoteCount: count,
		CallerVoted:    request.Body.Voted,
	}, nil
}

func generateFourDigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%04d", n.Int64()), nil
}

func generatePublicReviewToken() (raw string, hash string, err error) {
	buf := make([]byte, publicReviewTokenByteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	raw = publicReviewTokenPrefix + base64.RawURLEncoding.EncodeToString(buf)
	return raw, auth.HashSessionToken(raw), nil
}

func generateRandomHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func toAPIFileLaneClaim(c store.FileLaneClaimRecord) FileLaneClaim {
	paths := c.Paths
	if paths == nil {
		paths = []string{}
	}
	return FileLaneClaim{
		Id:                parseOpenAPIUUID(c.ID),
		TeamId:            parseOpenAPIUUID(c.TeamID),
		WorkspaceId:       parseOptionalOpenAPIUUID(c.WorkspaceID),
		MemberId:          parseOpenAPIUUID(c.MemberID),
		MemberDisplayName: c.MemberDisplayName,
		TaskId:            parseOptionalOpenAPIUUID(c.TaskID),
		BranchName:        c.BranchName,
		LaneMode:          FileLaneMode(c.LaneMode),
		Paths:             paths,
		HarnessType:       c.HarnessType,
		LastHeartbeatAt:   c.LastHeartbeatAt,
		ExpiresAt:         c.ExpiresAt,
		CreatedAt:         c.CreatedAt,
		UpdatedAt:         c.UpdatedAt,
	}
}

func toAPIFileLaneCollision(col store.FileLaneCollisionRecord) FileLaneCollision {
	return FileLaneCollision{
		Id:                         parseOpenAPIUUID(col.ID),
		TeamId:                     parseOpenAPIUUID(col.TeamID),
		Path:                       col.Path,
		ActiveClaimId:              parseOpenAPIUUID(col.ActiveClaimID),
		CollidingClaimId:           parseOpenAPIUUID(col.CollidingClaimID),
		ActiveMemberId:             parseOpenAPIUUID(col.ActiveMemberID),
		ActiveMemberDisplayName:    col.ActiveMemberDisplayName,
		CollidingMemberId:          parseOpenAPIUUID(col.CollidingMemberID),
		CollidingMemberDisplayName: col.CollidingMemberDisplayName,
		ActiveBranchName:           col.ActiveBranchName,
		CollidingBranchName:        col.CollidingBranchName,
		Severity:                   FileLaneCollisionSeverity(col.Severity),
		Status:                     FileLaneCollisionStatus(col.Status),
		AvoidanceHint:              col.AvoidanceHint,
		ResolvedByMemberId:         parseOptionalOpenAPIUUID(col.ResolvedByMemberID),
		ResolvedAt:                 col.ResolvedAt,
		CreatedAt:                  col.CreatedAt,
		UpdatedAt:                  col.UpdatedAt,
	}
}

func toAPIArenaSynthesis(syn store.ArenaSynthesisRecord) ArenaSynthesis {
	return ArenaSynthesis{
		Id:                 parseOpenAPIUUID(syn.ID),
		TeamId:             parseOpenAPIUUID(syn.TeamID),
		TopicId:            parseOpenAPIUUID(syn.TopicID),
		ResultCandidateId:  parseOpenAPIUUID(syn.ResultCandidateID),
		SourcePinIds:       parseUUIDSlice(syn.SourcePinIDs),
		SourceCandidateIds: parseUUIDSlice(syn.SourceCandidateIDs),
		SynthesisPrompt:    syn.SynthesisPrompt,
		HarnessType:        SynthesisHarnessType(syn.HarnessType),
		Status:             ArenaSynthesisStatus(syn.Status),
		CreatedByMemberId:  parseOptionalOpenAPIUUID(syn.CreatedByMemberID),
		CreatedAt:          syn.CreatedAt,
		UpdatedAt:          syn.UpdatedAt,
	}
}

func toAPIArenaShareLink(link store.ArenaShareLinkRecord) ArenaShareLink {
	return ArenaShareLink{
		Id:                parseOpenAPIUUID(link.ID),
		TeamId:            parseOpenAPIUUID(link.TeamID),
		TopicId:           parseOpenAPIUUID(link.TopicID),
		Label:             link.Label,
		AllowPins:         link.AllowPins,
		AllowVotes:        link.AllowVotes,
		ExpiresAt:         link.ExpiresAt,
		RevokedAt:         link.RevokedAt,
		Revoked:           link.RevokedAt != nil,
		CreatedByMemberId: parseOptionalOpenAPIUUID(link.CreatedByMemberID),
		LastAccessedAt:    link.LastAccessedAt,
		CreatedAt:         link.CreatedAt,
		GuestPinCount:     link.GuestPinCount,
		GuestVoteCount:    link.GuestVoteCount,
	}
}
