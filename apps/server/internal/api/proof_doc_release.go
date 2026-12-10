package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/doccheck"
	"github.com/hymn-dev/hymn/apps/server/internal/filelane"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/preview"
	"github.com/hymn-dev/hymn/apps/server/internal/proofcard"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

var (
	targetEnvPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	versionTagPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)
	commitSHAPattern  = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
)

func validateTargetEnvironment(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	return trimmed, targetEnvPattern.MatchString(trimmed)
}

func validateVersionTag(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	return trimmed, versionTagPattern.MatchString(trimmed)
}

func validateCommitSHA(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	return trimmed, commitSHAPattern.MatchString(trimmed)
}

func validateImageOrArtifactRef(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 256 {
		return "", false
	}
	for _, r := range trimmed {
		if unicode.IsSpace(r) || r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	return trimmed, true
}

func (s *Server) authorizeAnyTeamNodeView(
	ctx context.Context,
	teamID string,
	userID string,
	nodePaths ...string,
) (store.TeamMemberRecord, int, Error) {
	var lastErr Error
	var lastStatus int
	for _, nodePath := range nodePaths {
		member, st, errBody := s.authorizeTeamAction(ctx, teamID, userID, nodePath, acl.ActionView)
		if st == http.StatusOK {
			return member, http.StatusOK, Error{}
		}
		if st == http.StatusServiceUnavailable {
			return store.TeamMemberRecord{}, st, errBody
		}
		lastStatus = st
		lastErr = errBody
	}
	if lastStatus == 0 {
		lastStatus = http.StatusForbidden
		lastErr = Error{Code: ACLDENIED, Message: "access denied for team resource"}
	}
	return store.TeamMemberRecord{}, lastStatus, lastErr
}

func (s *Server) deriveTeamFreshnessStatus(ctx context.Context, teamID, repoID string) (string, bool, error) {
	enabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "context_freshness")
	if err != nil {
		return "unknown", false, err
	}
	if !enabled {
		return "unknown", false, nil
	}
	docs, err := s.repo.ListContextFreshnessDocs(ctx, teamID)
	if err != nil {
		return "unknown", false, err
	}
	if len(docs) == 0 {
		return "unknown", true, nil
	}
	worst := "fresh"
	matched := false
	for _, d := range docs {
		if d.RepoID != repoID {
			continue
		}
		matched = true
		switch d.Status {
		case "broken":
			return "broken", true, nil
		case "stale":
			worst = "stale"
		}
	}
	if !matched {
		return "unknown", true, nil
	}
	return worst, true, nil
}

// ListTrustProofCards lists Trust Proof Cards scoped to a team space.
func (s *Server) ListTrustProofCards(ctx context.Context, request ListTrustProofCardsRequestObject) (ListTrustProofCardsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListTrustProofCards401JSONResponse(errBody), nil
		}
		return ListTrustProofCards503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeAnyTeamNodeView(ctx, teamID, user.ID, "/team/code", "/team/delivery")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListTrustProofCards503JSONResponse(aclErr), nil
		}
		return ListTrustProofCards403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "trust_proof_card"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return ListTrustProofCards503JSONResponse(capErr), nil
		}
		return ListTrustProofCards403JSONResponse(capErr), nil
	}

	params := store.ListTrustProofCardsParams{
		TeamID: teamID,
	}
	if request.Params.CandidateId != nil {
		params.CandidateID = request.Params.CandidateId.String()
	}
	if request.Params.PipelineRunId != nil {
		params.PipelineRunID = request.Params.PipelineRunId.String()
	}
	if request.Params.BranchName != nil {
		params.BranchName = strings.TrimSpace(*request.Params.BranchName)
	}

	rows, err := s.repo.ListTrustProofCards(ctx, params)
	if err != nil {
		return ListTrustProofCards503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]TrustProofCard, 0, len(rows))
	for _, r := range rows {
		items = append(items, toAPITrustProofCard(r))
	}
	return ListTrustProofCards200JSONResponse{Items: items}, nil
}

// GetTrustProofCard returns a single Trust Proof Card scoped to a team space.
func (s *Server) GetTrustProofCard(ctx context.Context, request GetTrustProofCardRequestObject) (GetTrustProofCardResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetTrustProofCard401JSONResponse(errBody), nil
		}
		return GetTrustProofCard503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeAnyTeamNodeView(ctx, teamID, user.ID, "/team/code", "/team/delivery")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetTrustProofCard503JSONResponse(aclErr), nil
		}
		return GetTrustProofCard403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "trust_proof_card"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return GetTrustProofCard503JSONResponse(capErr), nil
		}
		return GetTrustProofCard403JSONResponse(capErr), nil
	}

	rec, err := s.repo.GetTrustProofCard(ctx, teamID, request.CardId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return GetTrustProofCard404JSONResponse{Code: NOTFOUND, Message: "trust proof card not found"}, nil
		}
		return GetTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return GetTrustProofCard200JSONResponse(toAPITrustProofCard(rec)), nil
}

// GenerateTrustProofCard pairs a heterogeneous verifier and generates a no-fake-green Trust Proof Card.
func (s *Server) GenerateTrustProofCard(ctx context.Context, request GenerateTrustProofCardRequestObject) (GenerateTrustProofCardResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GenerateTrustProofCard401JSONResponse(errBody), nil
		}
		return GenerateTrustProofCard503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "trust_proof_card")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GenerateTrustProofCard503JSONResponse(aclErr), nil
		}
		return GenerateTrustProofCard403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return GenerateTrustProofCard400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	branchName := strings.TrimSpace(request.Body.BranchName)
	if err := gitadapter.ValidateBranchName(branchName); err != nil {
		return GenerateTrustProofCard400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid branchName"}, nil
	}
	baseBranch := "main"
	if request.Body.BaseBranch != nil && strings.TrimSpace(*request.Body.BaseBranch) != "" {
		baseBranch = strings.TrimSpace(*request.Body.BaseBranch)
		if err := gitadapter.ValidateBranchName(baseBranch); err != nil {
			return GenerateTrustProofCard400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid baseBranch"}, nil
		}
	}

	commitSHA := ""
	if request.Body.CommitSha != nil {
		commitSHA = strings.TrimSpace(*request.Body.CommitSha)
		if len(commitSHA) > 64 {
			return GenerateTrustProofCard400JSONResponse{Code: INVALIDARGUMENT, Message: "commitSha exceeds 64 characters"}, nil
		}
	}
	prNumber := int32(0)
	if request.Body.PrNumber != nil {
		if *request.Body.PrNumber < 0 {
			return GenerateTrustProofCard400JSONResponse{Code: INVALIDARGUMENT, Message: "prNumber must be >= 0"}, nil
		}
		prNumber = *request.Body.PrNumber
	}

	requestedVerifier := ""
	if request.Body.RequestedVerifier != nil {
		requestedVerifier = string(*request.Body.RequestedVerifier)
	}
	var availableEngines []string
	if request.Body.AvailableEngines != nil {
		for _, eng := range *request.Body.AvailableEngines {
			availableEngines = append(availableEngines, string(eng))
		}
	}
	verifierEngine, heterogeneous, fallbackSameOrigin, pairErr := proofcard.SelectVerifier(
		string(request.Body.BuilderEngine),
		requestedVerifier,
		availableEngines,
	)
	if pairErr != nil {
		return GenerateTrustProofCard400JSONResponse{Code: INVALIDARGUMENT, Message: pairErr.Error()}, nil
	}

	repoID := ""
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
		if _, err := s.repo.GetGitRepository(ctx, teamID, repoID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return GenerateTrustProofCard404JSONResponse{Code: NOTFOUND, Message: "repoId not found in this team"}, nil
			}
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	topicID := ""
	if request.Body.TopicId != nil {
		topicID = request.Body.TopicId.String()
		topicRec, err := s.repo.GetArenaTopic(ctx, teamID, topicID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return GenerateTrustProofCard404JSONResponse{Code: NOTFOUND, Message: "topicId not found in this team"}, nil
			}
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if repoID == "" && topicRec.RepoID != "" {
			repoID = topicRec.RepoID
		}
	}

	candidateID := ""
	var visualSummary proofcard.VisualContractSummary
	if request.Body.CandidateId != nil {
		candidateID = request.Body.CandidateId.String()
		candRec, err := s.repo.GetArenaCandidate(ctx, teamID, candidateID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return GenerateTrustProofCard404JSONResponse{Code: NOTFOUND, Message: "candidateId not found in this team"}, nil
			}
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if topicID != "" && candRec.TopicID != topicID {
			return GenerateTrustProofCard400JSONResponse{Code: INVALIDARGUMENT, Message: "candidateId does not belong to topicId"}, nil
		}
		if topicID == "" {
			topicID = candRec.TopicID
			if topicRec, tErr := s.repo.GetArenaTopic(ctx, teamID, topicID); tErr == nil && repoID == "" && topicRec.RepoID != "" {
				repoID = topicRec.RepoID
			}
		}
		arts, artErr := s.repo.ListPreviewArtifactsByCandidate(ctx, teamID, candidateID)
		if artErr != nil {
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if len(arts) > 0 {
			art := arts[0]
			visualSummary.Kind = art.ArtifactType
			visualSummary.PreviewURL = art.PreviewURL
			visualSummary.ScreenshotURL = art.ScreenshotURL
			if art.OpenAPIDiffJSON != "" && art.OpenAPIDiffJSON != "{}" {
				visualSummary.HasOpenAPIDiff = true
				visualSummary.BreakingChanges = extractBreakingChangesCount(art.OpenAPIDiffJSON)
				visualSummary.OpenAPISummary = summarizeJSONBrief(art.OpenAPIDiffJSON, 240)
			}
			if art.PerfMetricsJSON != "" && art.PerfMetricsJSON != "{}" {
				visualSummary.PerfSummary = summarizeJSONBrief(art.PerfMetricsJSON, 180)
			}
		}
	}

	if request.Body.VisualContractSummary != nil {
		vcs := request.Body.VisualContractSummary
		if vcs.Kind != "" {
			visualSummary.Kind = vcs.Kind
		}
		if strings.TrimSpace(vcs.PreviewUrl) != "" {
			cleanURL, err := preview.ValidateArtifactURL(vcs.PreviewUrl)
			if err != nil {
				return GenerateTrustProofCard400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid visualContractSummary.previewUrl"}, nil
			}
			visualSummary.PreviewURL = cleanURL
		}
		if strings.TrimSpace(vcs.ScreenshotUrl) != "" {
			cleanURL, err := preview.ValidateArtifactURL(vcs.ScreenshotUrl)
			if err != nil {
				return GenerateTrustProofCard400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid visualContractSummary.screenshotUrl"}, nil
			}
			visualSummary.ScreenshotURL = cleanURL
		}
		if vcs.HasOpenapiDiff {
			visualSummary.HasOpenAPIDiff = true
		}
		if vcs.BreakingChanges > 0 {
			visualSummary.BreakingChanges = vcs.BreakingChanges
		}
		if vcs.OpenapiSummary != "" {
			visualSummary.OpenAPISummary = vcs.OpenapiSummary
		}
		if vcs.PerfSummary != "" {
			visualSummary.PerfSummary = vcs.PerfSummary
		}
	}

	pipelineRunID := ""
	resolveHead := commitSHA == ""
	if request.Body.PipelineRunId != nil {
		if _, pACLStatus, pACLErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionWrite, "pipeline_track"); pACLStatus != http.StatusOK {
			if pACLStatus == http.StatusServiceUnavailable {
				return GenerateTrustProofCard503JSONResponse(pACLErr), nil
			}
			return GenerateTrustProofCard403JSONResponse(pACLErr), nil
		}
		pipelineRunID = request.Body.PipelineRunId.String()
		runRec, err := s.repo.GetPipelineRun(ctx, teamID, pipelineRunID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return GenerateTrustProofCard404JSONResponse{Code: NOTFOUND, Message: "pipelineRunId not found in this team"}, nil
			}
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if (repoID != "" && repoID != runRec.RepoID) || branchName != runRec.BranchName ||
			(commitSHA != "" && runRec.CommitSHA != "" && !strings.EqualFold(commitSHA, runRec.CommitSHA)) ||
			(request.Body.BaseBranch != nil && baseBranch != runRec.BaseBranch) {
			return GenerateTrustProofCard400JSONResponse{Code: INVALIDARGUMENT, Message: "proof evidence does not match the pipeline run"}, nil
		}
		repoID = runRec.RepoID
		baseBranch = runRec.BaseBranch
		resolveHead = runRec.CommitSHA == ""
		if runRec.CommitSHA != "" {
			commitSHA = runRec.CommitSHA
		}
	}

	if repoID != "" && resolveHead {
		repo, err := s.repo.GetGitRepository(ctx, teamID, repoID)
		if err != nil {
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "repository unavailable"}, nil
		}
		token, err := s.decryptRepoToken(repo)
		if err != nil {
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "repository credentials unavailable"}, nil
		}
		head, err := s.gitAdapter.GetHeadCommitSHA(ctx, toAdapterRepo(repo), token, branchName)
		if err != nil || head == "" {
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "unable to resolve branch head"}, nil
		}
		if commitSHA != "" && !strings.EqualFold(commitSHA, head) {
			return GenerateTrustProofCard400JSONResponse{Code: INVALIDARGUMENT, Message: "commitSha differs from the resolved branch head"}, nil
		}
		commitSHA = head
	}
	matchesEvidence := func(checkRepo, checkBranch, checkSHA, checkRun string) bool {
		return repoID == checkRepo && branchName == checkBranch && strings.EqualFold(checkSHA, commitSHA) &&
			(commitSHA != "" || pipelineRunID != "" && checkRun == pipelineRunID)
	}

	qaSignals := proofcard.QASignals{
		DCOStatus:       "unknown",
		DocCheckStatus:  "unknown",
		FreshnessStatus: "unknown",
	}

	if request.Body.BugId != nil {
		if _, bACLStatus, bACLErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/qa", acl.ActionView, "bug_floating_ball"); bACLStatus != http.StatusOK {
			if bACLStatus == http.StatusServiceUnavailable {
				return GenerateTrustProofCard503JSONResponse(bACLErr), nil
			}
			return GenerateTrustProofCard403JSONResponse(bACLErr), nil
		}
		bugRec, err := s.repo.GetBugReport(ctx, teamID, request.Body.BugId.String())
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return GenerateTrustProofCard404JSONResponse{Code: NOTFOUND, Message: "bugId not found in this team"}, nil
			}
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		qaSignals.ReplayEventCount = bugRec.ReplayEventCount
		qaSignals.ReplayDurationMs = bugRec.ReplayDurationMs
		qaSignals.ReplaySummary = bugRec.ReplaySummary
	}

	dcoEnabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "dco_gate")
	if err != nil {
		return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify capabilities"}, nil
	}
	if dcoEnabled {
		dcoChecks, err := s.repo.ListDCOCheckResults(ctx, teamID)
		if err != nil {
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		for _, chk := range dcoChecks {
			if !matchesEvidence(chk.RepoID, chk.BranchName, chk.CommitSHA, chk.RunID) || chk.BaseBranch != baseBranch {
				continue
			}
			if (pipelineRunID != "" && chk.RunID == pipelineRunID) || (pipelineRunID == "" && chk.BranchName == branchName) {
				if chk.Passed {
					qaSignals.DCOStatus = "passed"
				} else {
					qaSignals.DCOStatus = "failed"
				}
				break
			}
		}
		if qaSignals.DCOStatus == "unknown" && pipelineRunID != "" {
			for _, chk := range dcoChecks {
				if !matchesEvidence(chk.RepoID, chk.BranchName, chk.CommitSHA, chk.RunID) || chk.BaseBranch != baseBranch {
					continue
				}
				if chk.BranchName == branchName {
					if chk.Passed {
						qaSignals.DCOStatus = "passed"
					} else {
						qaSignals.DCOStatus = "failed"
					}
					break
				}
			}
		}
	}

	docEnabled, err := s.repo.IsCapabilityEnabled(ctx, teamID, "doc_check")
	if err != nil {
		return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "failed to verify capabilities"}, nil
	}
	if docEnabled {
		docResults, err := s.repo.ListDocCheckResults(ctx, store.ListDocCheckResultsParams{
			TeamID:     teamID,
			BranchName: branchName,
		})
		if err != nil {
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		for _, dr := range docResults {
			if !matchesEvidence(dr.RepoID, dr.BranchName, dr.CommitSHA, dr.RunID) || repoID != "" && (!dr.VerifiedDiff || dr.BaseBranch != baseBranch) {
				continue
			}
			if (pipelineRunID != "" && dr.RunID == pipelineRunID) || (pipelineRunID == "" && dr.BranchName == branchName) {
				qaSignals.DocCheckStatus = dr.Status
				break
			}
		}
		if qaSignals.DocCheckStatus == "unknown" && pipelineRunID != "" {
			for _, dr := range docResults {
				if !matchesEvidence(dr.RepoID, dr.BranchName, dr.CommitSHA, dr.RunID) || repoID != "" && (!dr.VerifiedDiff || dr.BaseBranch != baseBranch) {
					continue
				}
				if dr.BranchName == branchName {
					qaSignals.DocCheckStatus = dr.Status
					break
				}
			}
		}
	}

	freshStatus, requireFreshness, err := s.deriveTeamFreshnessStatus(ctx, teamID, repoID)
	if err != nil {
		return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	qaSignals.FreshnessStatus = freshStatus

	var criteria []proofcard.AcceptanceCriterion
	if request.Body.AcceptanceCriteria != nil {
		for _, c := range *request.Body.AcceptanceCriteria {
			criteria = append(criteria, proofcard.AcceptanceCriterion{
				Name:   c.Name,
				Status: string(c.Status),
				Detail: c.Detail,
			})
		}
	}

	var risks []proofcard.RiskItem
	if request.Body.Risks != nil {
		for _, r := range *request.Body.Risks {
			risks = append(risks, proofcard.RiskItem{
				Severity: string(r.Severity),
				Title:    r.Title,
				FilePath: r.FilePath,
				Line:     r.Line,
				Detail:   r.Detail,
			})
		}
	}

	var unverified []proofcard.UnverifiedScopeItem
	if request.Body.UnverifiedScopes != nil {
		for _, u := range *request.Body.UnverifiedScopes {
			unverified = append(unverified, proofcard.UnverifiedScopeItem{
				Scope:  u.Scope,
				Reason: u.Reason,
			})
		}
	}

	rawDiffSummary := ""
	if request.Body.RawDiffSummary != nil {
		rawDiffSummary = *request.Body.RawDiffSummary
	}
	rawDiffLineCount := int32(0)
	if request.Body.RawDiffLineCount != nil {
		rawDiffLineCount = *request.Body.RawDiffLineCount
	}
	diffTruncated := request.Body.DiffTruncated != nil && *request.Body.DiffTruncated
	sourceUnavailable := request.Body.SourceUnavailable != nil && *request.Body.SourceUnavailable

	evalOut := proofcard.Evaluate(proofcard.EvalInput{
		FallbackSameOrigin:    fallbackSameOrigin,
		SourceUnavailable:     sourceUnavailable,
		RequireDCO:            dcoEnabled,
		RequireDocCheck:       docEnabled,
		RequireFreshness:      requireFreshness,
		AcceptanceCriteria:    criteria,
		VisualContractSummary: visualSummary,
		QASignals:             qaSignals,
		Risks:                 risks,
		UnverifiedScopes:      unverified,
		RawDiffSummary:        rawDiffSummary,
		RawDiffLineCount:      rawDiffLineCount,
		DiffTruncated:         diffTruncated,
	})

	criteriaJSON, _ := json.Marshal(evalOut.AcceptanceCriteria)
	visualJSON, _ := json.Marshal(evalOut.VisualContractSummary)
	qaJSON, _ := json.Marshal(evalOut.QASignals)
	risksJSON, _ := json.Marshal(evalOut.TopRisks)
	unverifiedJSON, _ := json.Marshal(evalOut.UnverifiedScopes)

	created, err := s.repo.CreateTrustProofCard(ctx, store.CreateTrustProofCardParams{
		TeamID:                    teamID,
		RepoID:                    repoID,
		TopicID:                   topicID,
		CandidateID:               candidateID,
		PipelineRunID:             pipelineRunID,
		BranchName:                branchName,
		BaseBranch:                baseBranch,
		CommitSHA:                 commitSHA,
		PRNumber:                  prNumber,
		BuilderEngine:             string(request.Body.BuilderEngine),
		VerifierEngine:            verifierEngine,
		HeterogeneousVerified:     heterogeneous,
		FallbackSameOrigin:        fallbackSameOrigin,
		VerifierReadonly:          evalOut.VerifierReadonly,
		VerifierEgressAllowlisted: evalOut.VerifierEgressAllowlisted,
		OverallStatus:             evalOut.OverallStatus,
		AcceptanceCriteriaJSON:    string(criteriaJSON),
		VisualContractSummaryJSON: string(visualJSON),
		QASignalsJSON:             string(qaJSON),
		TopRisksJSON:              string(risksJSON),
		UnverifiedScopesJSON:      string(unverifiedJSON),
		RawDiffSummary:            evalOut.RawDiffSummary,
		RawDiffLineCount:          evalOut.RawDiffLineCount,
		DiffTruncated:             evalOut.DiffTruncated,
		GeneratedByMemberID:       member.ID,
	})
	if err != nil {
		return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	if pipelineRunID != "" {
		stStatus := string(PipelineStatusPassed)
		switch evalOut.OverallStatus {
		case "attention_required":
			stStatus = string(PipelineStatusWarning)
		case "failed":
			stStatus = string(PipelineStatusFailed)
		}
		summary := fmt.Sprintf("%s -> %s (%s)", request.Body.BuilderEngine, verifierEngine, evalOut.OverallStatus)
		metaBytes, _ := json.Marshal(map[string]any{
			"cardId":                created.ID,
			"overallStatus":         evalOut.OverallStatus,
			"heterogeneousVerified": heterogeneous,
			"fallbackSameOrigin":    fallbackSameOrigin,
		})
		if _, updErr := s.repo.UpdatePipelineStageByKey(ctx, store.UpdatePipelineStageByKeyParams{
			TeamID:       teamID,
			RunID:        pipelineRunID,
			StageKey:     "trust_proof",
			Status:       stStatus,
			Summary:      summary,
			RawLog:       summary,
			MetadataJSON: string(metaBytes),
		}); updErr != nil && !errors.Is(updErr, store.ErrNotFound) {
			return GenerateTrustProofCard503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	return GenerateTrustProofCard201JSONResponse(toAPITrustProofCard(created)), nil
}

// ListDocCheckRules lists source-to-doc rules for a team space.
func (s *Server) ListDocCheckRules(ctx context.Context, request ListDocCheckRulesRequestObject) (ListDocCheckRulesResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListDocCheckRules401JSONResponse(errBody), nil
		}
		return ListDocCheckRules503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionView, "doc_check")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListDocCheckRules503JSONResponse(aclErr), nil
		}
		return ListDocCheckRules403JSONResponse(aclErr), nil
	}

	rows, err := s.repo.ListDocCheckRules(ctx, teamID)
	if err != nil {
		return ListDocCheckRules503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]DocCheckRule, 0, len(rows))
	for _, r := range rows {
		items = append(items, toAPIDocCheckRule(r))
	}
	return ListDocCheckRules200JSONResponse{Items: items}, nil
}

// CreateDocCheckRule creates a source-to-doc synchronization rule.
func (s *Server) CreateDocCheckRule(ctx context.Context, request CreateDocCheckRuleRequestObject) (CreateDocCheckRuleResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateDocCheckRule401JSONResponse(errBody), nil
		}
		return CreateDocCheckRule503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionManage, "doc_check")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateDocCheckRule503JSONResponse(aclErr), nil
		}
		return CreateDocCheckRule403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return CreateDocCheckRule400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}
	name := strings.TrimSpace(request.Body.Name)
	if name == "" || len(name) > 120 {
		return CreateDocCheckRule400JSONResponse{Code: INVALIDARGUMENT, Message: "rule name must be between 1 and 120 characters"}, nil
	}
	normSource, err := filelane.NormalizePath(request.Body.SourceGlob)
	if err != nil {
		return CreateDocCheckRule400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid sourceGlob"}, nil
	}
	if len(request.Body.RequiredDocGlobs) == 0 || len(request.Body.RequiredDocGlobs) > 32 {
		return CreateDocCheckRule400JSONResponse{Code: INVALIDARGUMENT, Message: "requiredDocGlobs must contain 1..32 valid globs"}, nil
	}
	normDocs, err := filelane.NormalizePaths(request.Body.RequiredDocGlobs)
	if err != nil {
		return CreateDocCheckRule400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid requiredDocGlobs"}, nil
	}

	enforcement := "warn"
	if request.Body.Enforcement != nil {
		if !request.Body.Enforcement.Valid() {
			return CreateDocCheckRule400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid enforcement"}, nil
		}
		enforcement = string(*request.Body.Enforcement)
	}
	enabled := true
	if request.Body.Enabled != nil {
		enabled = *request.Body.Enabled
	}

	repoID := ""
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
		if _, rErr := s.repo.GetGitRepository(ctx, teamID, repoID); rErr != nil {
			if errors.Is(rErr, store.ErrNotFound) {
				return CreateDocCheckRule400JSONResponse{Code: INVALIDARGUMENT, Message: "repoId does not belong to this team"}, nil
			}
			return CreateDocCheckRule503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	created, err := s.repo.CreateDocCheckRule(ctx, store.CreateDocCheckRuleParams{
		TeamID:            teamID,
		RepoID:            repoID,
		Name:              name,
		SourceGlob:        normSource,
		RequiredDocGlobs:  normDocs,
		Enforcement:       enforcement,
		Enabled:           enabled,
		CreatedByMemberID: member.ID,
	})
	if err != nil {
		return CreateDocCheckRule503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return CreateDocCheckRule201JSONResponse(toAPIDocCheckRule(created)), nil
}

// DeleteDocCheckRule deletes a source-to-doc rule in a team space.
func (s *Server) DeleteDocCheckRule(ctx context.Context, request DeleteDocCheckRuleRequestObject) (DeleteDocCheckRuleResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DeleteDocCheckRule401JSONResponse(errBody), nil
		}
		return DeleteDocCheckRule503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionManage, "doc_check")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DeleteDocCheckRule503JSONResponse(aclErr), nil
		}
		return DeleteDocCheckRule403JSONResponse(aclErr), nil
	}

	if err := s.repo.DeleteDocCheckRule(ctx, teamID, request.RuleId.String()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DeleteDocCheckRule404JSONResponse{Code: NOTFOUND, Message: "doc check rule not found"}, nil
		}
		return DeleteDocCheckRule503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return DeleteDocCheckRule204Response{}, nil
}

// ListDocCheckResults lists recent Doc Check results for a team space.
func (s *Server) ListDocCheckResults(ctx context.Context, request ListDocCheckResultsRequestObject) (ListDocCheckResultsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListDocCheckResults401JSONResponse(errBody), nil
		}
		return ListDocCheckResults503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionView, "doc_check")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListDocCheckResults503JSONResponse(aclErr), nil
		}
		return ListDocCheckResults403JSONResponse(aclErr), nil
	}

	params := store.ListDocCheckResultsParams{
		TeamID: teamID,
	}
	if request.Params.BranchName != nil {
		params.BranchName = strings.TrimSpace(*request.Params.BranchName)
	}
	if request.Params.RunId != nil {
		params.RunID = request.Params.RunId.String()
	}

	rows, err := s.repo.ListDocCheckResults(ctx, params)
	if err != nil {
		return ListDocCheckResults503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]DocCheckResult, 0, len(rows))
	for _, r := range rows {
		items = append(items, toAPIDocCheckResult(r, nil))
	}
	return ListDocCheckResults200JSONResponse{Items: items}, nil
}

// RunDocCheck runs Markdown lint, link verification, source-to-doc rule evaluation, and freshness linkage.
func (s *Server) RunDocCheck(ctx context.Context, request RunDocCheckRequestObject) (RunDocCheckResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return RunDocCheck401JSONResponse(errBody), nil
		}
		return RunDocCheck503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionWrite, "doc_check")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return RunDocCheck503JSONResponse(aclErr), nil
		}
		return RunDocCheck403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return RunDocCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	branchName := strings.TrimSpace(request.Body.BranchName)
	if err := gitadapter.ValidateBranchName(branchName); err != nil {
		return RunDocCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid branchName"}, nil
	}

	commitSHA := ""
	if request.Body.CommitSha != nil {
		commitSHA = strings.TrimSpace(*request.Body.CommitSha)
		if len(commitSHA) > 64 {
			return RunDocCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "commitSha exceeds 64 characters"}, nil
		}
	}

	repoID := ""
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
		if _, err := s.repo.GetGitRepository(ctx, teamID, repoID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return RunDocCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "repoId does not belong to this team"}, nil
			}
			return RunDocCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	runID := ""
	baseBranch := ""
	if request.Body.BaseBranch != nil && strings.TrimSpace(*request.Body.BaseBranch) != "" {
		candidateBase := strings.TrimSpace(*request.Body.BaseBranch)
		if err := gitadapter.ValidateBranchName(candidateBase); err != nil {
			return RunDocCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid baseBranch"}, nil
		}
		baseBranch = candidateBase
	}
	if request.Body.RunId != nil {
		if st, e := s.requireTeamCapability(ctx, teamID, "pipeline_track"); st != http.StatusOK {
			if st == http.StatusServiceUnavailable {
				return RunDocCheck503JSONResponse(e), nil
			}
			return RunDocCheck403JSONResponse(e), nil
		}
		runID = request.Body.RunId.String()
		runRec, err := s.repo.GetPipelineRun(ctx, teamID, runID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return RunDocCheck404JSONResponse{Code: NOTFOUND, Message: "pipeline run not found"}, nil
			}
			return RunDocCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if repoID != "" && repoID != runRec.RepoID || branchName != runRec.BranchName ||
			(baseBranch != "" && runRec.BaseBranch != "" && baseBranch != runRec.BaseBranch) ||
			commitSHA != "" && runRec.CommitSHA != "" && !strings.EqualFold(commitSHA, runRec.CommitSHA) {
			return RunDocCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "repository, branch or commit differs from the specified pipeline run"}, nil
		}
		if baseBranch == "" {
			baseBranch = runRec.BaseBranch
		}
		if repoID == "" && runRec.RepoID != "" {
			repoID = runRec.RepoID
		}
		if commitSHA == "" && runRec.CommitSHA != "" {
			commitSHA = runRec.CommitSHA
		}
	}

	enforcement := "warn"
	if request.Body.Enforcement != nil {
		if !request.Body.Enforcement.Valid() {
			return RunDocCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid enforcement"}, nil
		}
		enforcement = string(*request.Body.Enforcement)
	}

	ruleRecs, err := s.repo.ListDocCheckRules(ctx, teamID)
	if err != nil {
		return RunDocCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	rules := make([]doccheck.Rule, 0, len(ruleRecs))
	hasMatchingBlockingRule := false
	for _, rr := range ruleRecs {
		if !rr.Enabled {
			continue
		}
		if rr.RepoID != "" && repoID != "" && rr.RepoID != repoID {
			continue
		}
		if rr.RepoID != "" && repoID == "" {
			continue
		}
		if rr.Enforcement == "block" {
			hasMatchingBlockingRule = true
		}
		rules = append(rules, doccheck.Rule{
			ID:               rr.ID,
			Name:             rr.Name,
			SourceGlob:       rr.SourceGlob,
			RequiredDocGlobs: rr.RequiredDocGlobs,
			Enforcement:      rr.Enforcement,
			Enabled:          rr.Enabled,
		})
	}
	if hasMatchingBlockingRule {
		enforcement = "block"
	}

	freshnessStatus, hasFreshDocs, err := s.deriveTeamFreshnessStatus(ctx, teamID, repoID)
	if err != nil {
		return RunDocCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if !hasFreshDocs && request.Body.FreshnessStatus != nil {
		if !request.Body.FreshnessStatus.Valid() {
			return RunDocCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid freshnessStatus"}, nil
		}
		freshnessStatus = string(*request.Body.FreshnessStatus)
	}

	var docs []doccheck.DocInput
	if request.Body.Docs != nil {
		for _, d := range *request.Body.Docs {
			docs = append(docs, doccheck.DocInput{
				Path:    d.Path,
				Content: d.Content,
			})
		}
	}
	var changedFiles []string
	var removedFiles []string
	if request.Body.ChangedFiles != nil {
		changedFiles = *request.Body.ChangedFiles
	}
	isCleanRelativePath := func(p string) bool {
		if p == "" || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") || strings.ContainsAny(p, "\x00\r\n\\") {
			return false
		}
		for _, seg := range strings.Split(p, "/") {
			if seg == "" || seg == "." || seg == ".." {
				return false
			}
		}
		return true
	}
	validManualChangedPaths := func(paths []string) bool {
		for _, p := range paths {
			if !isCleanRelativePath(p) || strings.ContainsAny(p, "*?") {
				return false
			}
		}
		return true
	}
	validRepoChangedPaths := func(paths []string) bool {
		for _, p := range paths {
			if !isCleanRelativePath(p) {
				return false
			}
		}
		return true
	}
	if !validManualChangedPaths(changedFiles) {
		return RunDocCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "changedFiles must contain concrete repository-relative file paths"}, nil
	}
	if repoID != "" {
		repo, err := s.repo.GetGitRepository(ctx, teamID, repoID)
		if err != nil {
			return RunDocCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "repository unavailable"}, nil
		}
		token, err := s.decryptRepoToken(repo)
		if err != nil {
			return RunDocCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "repository credentials unavailable"}, nil
		}
		head, err := s.gitAdapter.GetHeadCommitSHA(ctx, toAdapterRepo(repo), token, branchName)
		if err != nil || head == "" {
			return RunDocCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "unable to resolve branch head"}, nil
		}
		if commitSHA != "" && !strings.EqualFold(commitSHA, head) {
			return RunDocCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "commitSha differs from the current branch head"}, nil
		}
		commitSHA = head
		if baseBranch == "" {
			baseBranch = repo.DefaultBranch
		}
		if lister, ok := s.gitAdapter.(gitadapter.RemovedFileLister); ok {
			changedFiles, removedFiles, err = lister.ListChangedAndRemovedFiles(ctx, toAdapterRepo(repo), token, baseBranch, head)
		} else {
			changedFiles, err = s.gitAdapter.ListChangedFiles(ctx, toAdapterRepo(repo), token, baseBranch, head)
		}
		if err != nil || !validRepoChangedPaths(changedFiles) {
			return RunDocCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "unable to verify the repository's changed files"}, nil
		}
	} else if hasMatchingBlockingRule {
		return RunDocCheck400JSONResponse{Code: INVALIDARGUMENT, Message: "blocking document rules require a repository-backed diff"}, nil
	}
	var existingFiles []string
	if request.Body.ExistingFiles != nil {
		existingFiles = *request.Body.ExistingFiles
	}
	var unreachable []string
	if request.Body.UnreachableExternalUrls != nil {
		unreachable = *request.Body.UnreachableExternalUrls
	}

	res := doccheck.Run(doccheck.RunInput{
		Docs:                    docs,
		ChangedFiles:            changedFiles,
		RemovedFiles:            removedFiles,
		ExistingFiles:           existingFiles,
		Rules:                   rules,
		Enforcement:             enforcement,
		FreshnessStatus:         freshnessStatus,
		UnreachableExternalURLs: unreachable,
	})

	brokenJSON, _ := json.Marshal(res.BrokenLinks)
	lintJSON, _ := json.Marshal(res.LintIssues)
	missingJSON, _ := json.Marshal(res.MissingDocUpdates)

	var stageMetaJSON string
	if runID != "" {
		metaBytes, _ := json.Marshal(map[string]any{
			"status":          res.Status,
			"freshnessStatus": res.FreshnessStatus,
			"brokenCount":     len(res.BrokenLinks),
			"lintCount":       len(res.LintIssues),
			"missingCount":    len(res.MissingDocUpdates),
		})
		stageMetaJSON = string(metaBytes)
	}

	saved, err := s.repo.CreateDocCheckResult(ctx, store.CreateDocCheckResultParams{
		BaseBranch:            baseBranch,
		VerifiedDiff:          repoID != "",
		TeamID:                teamID,
		RepoID:                repoID,
		RunID:                 runID,
		BranchName:            branchName,
		CommitSHA:             commitSHA,
		Enforcement:           res.Enforcement,
		Status:                res.Status,
		BrokenLinksJSON:       string(brokenJSON),
		LintIssuesJSON:        string(lintJSON),
		MissingDocUpdatesJSON: string(missingJSON),
		FreshnessStatus:       res.FreshnessStatus,
		Summary:               res.Summary,
		CheckedByMemberID:     member.ID,
		UpdatePipelineStage:   runID != "",
		StageMetadataJSON:     stageMetaJSON,
	})
	if err != nil {
		return RunDocCheck503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	var updatedRun *store.PipelineRunRecord
	if runID != "" {
		if runRec, getErr := s.repo.GetPipelineRun(ctx, teamID, runID); getErr == nil {
			updatedRun = &runRec
		}
	}

	return RunDocCheck200JSONResponse(toAPIDocCheckResult(saved, updatedRun)), nil
}

// ReorderPipelineStages reorders existing stages within a pipeline run.
func (s *Server) ReorderPipelineStages(ctx context.Context, request ReorderPipelineStagesRequestObject) (ReorderPipelineStagesResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ReorderPipelineStages401JSONResponse(errBody), nil
		}
		return ReorderPipelineStages503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionWrite, "pipeline_track")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ReorderPipelineStages503JSONResponse(aclErr), nil
		}
		return ReorderPipelineStages403JSONResponse(aclErr), nil
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "release_gate_rollback"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return ReorderPipelineStages503JSONResponse(capErr), nil
		}
		return ReorderPipelineStages403JSONResponse(capErr), nil
	}

	if request.Body == nil || len(request.Body.StageIds) == 0 {
		return ReorderPipelineStages400JSONResponse{Code: INVALIDARGUMENT, Message: "stageIds must not be empty"}, nil
	}

	stageIDs := make([]string, 0, len(request.Body.StageIds))
	for _, id := range request.Body.StageIds {
		stageIDs = append(stageIDs, id.String())
	}

	updated, err := s.repo.ReorderPipelineStages(ctx, store.ReorderPipelineStagesParams{
		TeamID:   teamID,
		RunID:    request.RunId.String(),
		StageIDs: stageIDs,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ReorderPipelineStages404JSONResponse{Code: NOTFOUND, Message: "pipeline run not found"}, nil
		}
		if errors.Is(err, store.ErrInvalidInput) {
			return ReorderPipelineStages400JSONResponse{Code: INVALIDARGUMENT, Message: err.Error()}, nil
		}
		return ReorderPipelineStages503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return ReorderPipelineStages200JSONResponse(toAPIPipelineRun(updated)), nil
}

// ListReleases lists release gate and rollback ledger records for a team space.
func (s *Server) ListReleases(ctx context.Context, request ListReleasesRequestObject) (ListReleasesResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListReleases401JSONResponse(errBody), nil
		}
		return ListReleases503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionView, "release_gate_rollback")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListReleases503JSONResponse(aclErr), nil
		}
		return ListReleases403JSONResponse(aclErr), nil
	}

	params := store.ListReleaseRecordsParams{
		TeamID: teamID,
	}
	if request.Params.TargetEnvironment != nil {
		params.TargetEnvironment = strings.TrimSpace(*request.Params.TargetEnvironment)
	}
	if request.Params.Status != nil {
		if !request.Params.Status.Valid() {
			return ListReleases200JSONResponse{Items: []ReleaseRecord{}}, nil
		}
		params.Status = string(*request.Params.Status)
	}

	rows, err := s.repo.ListReleaseRecords(ctx, params)
	if err != nil {
		return ListReleases503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	items := make([]ReleaseRecord, 0, len(rows))
	for _, r := range rows {
		items = append(items, toAPIReleaseRecord(r))
	}
	return ListReleases200JSONResponse{Items: items}, nil
}

// CreateRelease requests a gated release in waiting_approval status.
func (s *Server) CreateRelease(ctx context.Context, request CreateReleaseRequestObject) (CreateReleaseResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return CreateRelease401JSONResponse(errBody), nil
		}
		return CreateRelease503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionWrite, "release_gate_rollback")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return CreateRelease503JSONResponse(aclErr), nil
		}
		return CreateRelease403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return CreateRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	targetEnv, ok := validateTargetEnvironment(request.Body.TargetEnvironment)
	if !ok {
		return CreateRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid targetEnvironment (expected ^[a-z0-9][a-z0-9_-]{0,39}$)"}, nil
	}
	versionTag, ok := validateVersionTag(request.Body.VersionTag)
	if !ok {
		return CreateRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid versionTag (expected ^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$)"}, nil
	}
	commitSHA, ok := validateCommitSHA(request.Body.CommitSha)
	if !ok {
		return CreateRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid commitSha (expected 7..40 hex chars)"}, nil
	}
	artifactRef, ok := validateImageOrArtifactRef(request.Body.ImageOrArtifactRef)
	if !ok {
		return CreateRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid imageOrArtifactRef (1..256 chars, no whitespace/control chars)"}, nil
	}

	branchProvided := request.Body.BranchName != nil && strings.TrimSpace(*request.Body.BranchName) != ""
	branchName := "main"
	if branchProvided {
		branchName = strings.TrimSpace(*request.Body.BranchName)
		if err := gitadapter.ValidateBranchName(branchName); err != nil {
			return CreateRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid branchName"}, nil
		}
	}

	repoID := ""
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
		if _, err := s.repo.GetGitRepository(ctx, teamID, repoID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return CreateRelease404JSONResponse{Code: NOTFOUND, Message: "repoId not found in this team"}, nil
			}
			return CreateRelease503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	pipelineRunID := ""
	if request.Body.PipelineRunId != nil {
		pipelineRunID = request.Body.PipelineRunId.String()
		runRec, err := s.repo.GetPipelineRun(ctx, teamID, pipelineRunID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return CreateRelease404JSONResponse{Code: NOTFOUND, Message: "pipelineRunId not found in this team"}, nil
			}
			return CreateRelease503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		if repoID != "" && runRec.RepoID != "" && repoID != runRec.RepoID {
			return CreateRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "repoId does not match linked pipelineRunId"}, nil
		}
		if repoID == "" && runRec.RepoID != "" {
			repoID = runRec.RepoID
		}
		if runRec.RepoID != "" && strings.TrimSpace(runRec.CommitSHA) == "" {
			return CreateRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "linked pipeline run must be pinned to a commitSha"}, nil
		}
		if runRec.CommitSHA != "" && !strings.EqualFold(commitSHA, runRec.CommitSHA) {
			return CreateRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "commitSha does not match linked pipelineRunId"}, nil
		}
		if runRec.BranchName != "" {
			if !branchProvided {
				branchName = runRec.BranchName
			} else if branchName != runRec.BranchName {
				return CreateRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "branchName does not match linked pipelineRunId"}, nil
			}
		}
	}

	created, err := s.repo.CreateReleaseRecord(ctx, store.CreateReleaseRecordParams{
		TeamID:              teamID,
		RepoID:              repoID,
		PipelineRunID:       pipelineRunID,
		TargetEnvironment:   targetEnv,
		VersionTag:          versionTag,
		CommitSHA:           commitSHA,
		BranchName:          branchName,
		ImageOrArtifactRef:  artifactRef,
		RequestedByMemberID: member.ID,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CreateRelease404JSONResponse{Code: NOTFOUND, Message: "referenced resource not found"}, nil
		}
		if errors.Is(err, store.ErrConflict) {
			return CreateRelease409JSONResponse{Code: CONFLICT, Message: err.Error()}, nil
		}
		return CreateRelease503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return CreateRelease201JSONResponse(toAPIReleaseRecord(created)), nil
}

// DecideRelease approves or rejects a waiting_approval release gate (human manager only).
func (s *Server) DecideRelease(ctx context.Context, request DecideReleaseRequestObject) (DecideReleaseResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DecideRelease401JSONResponse(errBody), nil
		}
		return DecideRelease503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionManage, "release_gate_rollback")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DecideRelease503JSONResponse(aclErr), nil
		}
		return DecideRelease403JSONResponse(aclErr), nil
	}
	if member.MemberType == "bot" {
		return DecideRelease403JSONResponse{Code: ACLDENIED, Message: "bot members cannot approve or reject releases"}, nil
	}

	if request.Body == nil || !request.Body.Decision.Valid() {
		return DecideRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "decision must be approve or reject"}, nil
	}

	existing, err := s.repo.GetReleaseRecord(ctx, teamID, request.ReleaseId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DecideRelease404JSONResponse{Code: NOTFOUND, Message: "release record not found"}, nil
		}
		return DecideRelease503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	teamRec, teamErr := s.repo.GetTeamForUser(ctx, teamID, user.ID)
	if teamErr != nil {
		return DecideRelease503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if teamRec.ACLMode == "tree_acl" && request.Body.Decision == ReleaseDecisionApprove && existing.RequestedByMemberID == member.ID && !member.IsOwner {
		return DecideRelease403JSONResponse{Code: ACLDENIED, Message: "requester cannot self-approve release in tree_acl mode"}, nil
	}

	nextStatus := "rejected"
	if request.Body.Decision == ReleaseDecisionApprove {
		nextStatus = "released"
	}
	note := ""
	if request.Body.Note != nil {
		note = strings.TrimSpace(*request.Body.Note)
		if len(note) > 500 {
			return DecideRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "decision note exceeds 500 characters"}, nil
		}
	}

	dcoEnabled, dcoCapErr := s.repo.IsCapabilityEnabled(ctx, teamID, "dco_gate")
	if dcoCapErr != nil {
		return DecideRelease503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	updated, err := s.repo.DecideReleaseRecord(ctx, store.DecideReleaseRecordParams{
		TeamID:             teamID,
		ReleaseID:          existing.ID,
		Decision:           nextStatus,
		ApprovedByMemberID: member.ID,
		DecisionNote:       note,
		IgnorePendingDCO:   !dcoEnabled,
		Now:                s.now().UTC(),
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DecideRelease404JSONResponse{Code: NOTFOUND, Message: "release record not found"}, nil
		}
		if errors.Is(err, store.ErrConflict) {
			return DecideRelease409JSONResponse{Code: CONFLICT, Message: err.Error()}, nil
		}
		return DecideRelease503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return DecideRelease200JSONResponse(toAPIReleaseRecord(updated)), nil
}

// RollbackRelease atomically rolls back an active release to a previous stable version (human manager only).
func (s *Server) RollbackRelease(ctx context.Context, request RollbackReleaseRequestObject) (RollbackReleaseResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return RollbackRelease401JSONResponse(errBody), nil
		}
		return RollbackRelease503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/delivery", acl.ActionManage, "release_gate_rollback")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return RollbackRelease503JSONResponse(aclErr), nil
		}
		return RollbackRelease403JSONResponse(aclErr), nil
	}
	if member.MemberType == "bot" {
		return RollbackRelease403JSONResponse{Code: ACLDENIED, Message: "bot members cannot roll back releases"}, nil
	}

	targetReleaseID := ""
	reason := ""
	if request.Body != nil {
		if request.Body.TargetReleaseId != nil {
			targetReleaseID = request.Body.TargetReleaseId.String()
		}
		if request.Body.Reason != nil {
			reason = strings.TrimSpace(*request.Body.Reason)
			if len(reason) > 500 {
				return RollbackRelease400JSONResponse{Code: INVALIDARGUMENT, Message: "rollback reason exceeds 500 characters"}, nil
			}
		}
	}

	res, err := s.repo.RollbackReleaseRecord(ctx, store.RollbackReleaseRecordParams{
		TeamID:               teamID,
		ReleaseID:            request.ReleaseId.String(),
		TargetReleaseID:      targetReleaseID,
		RolledBackByMemberID: member.ID,
		RollbackReason:       reason,
		Now:                  s.now().UTC(),
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return RollbackRelease404JSONResponse{Code: NOTFOUND, Message: "release record not found"}, nil
		}
		if errors.Is(err, store.ErrConflict) {
			return RollbackRelease409JSONResponse{Code: CONFLICT, Message: err.Error()}, nil
		}
		return RollbackRelease503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return RollbackRelease200JSONResponse{
		RolledBack: toAPIReleaseRecord(res.RolledBack),
		Restored:   toAPIReleaseRecord(res.Restored),
	}, nil
}

func toAPITrustProofCard(rec store.TrustProofCardRecord) TrustProofCard {
	var criteria []TrustProofAcceptanceCriterion
	_ = json.Unmarshal([]byte(rec.AcceptanceCriteriaJSON), &criteria)
	if criteria == nil {
		criteria = []TrustProofAcceptanceCriterion{}
	}

	var visual TrustProofVisualContractSummary
	_ = json.Unmarshal([]byte(rec.VisualContractSummaryJSON), &visual)

	var qa TrustProofQASignals
	_ = json.Unmarshal([]byte(rec.QASignalsJSON), &qa)

	var risks []TrustProofRiskItem
	_ = json.Unmarshal([]byte(rec.TopRisksJSON), &risks)
	if risks == nil {
		risks = []TrustProofRiskItem{}
	}

	var unverified []TrustProofUnverifiedScope
	_ = json.Unmarshal([]byte(rec.UnverifiedScopesJSON), &unverified)
	if unverified == nil {
		unverified = []TrustProofUnverifiedScope{}
	}

	return TrustProofCard{
		Id:                        parseOpenAPIUUID(rec.ID),
		TeamId:                    parseOpenAPIUUID(rec.TeamID),
		RepoId:                    parseOptionalOpenAPIUUID(rec.RepoID),
		TopicId:                   parseOptionalOpenAPIUUID(rec.TopicID),
		CandidateId:               parseOptionalOpenAPIUUID(rec.CandidateID),
		PipelineRunId:             parseOptionalOpenAPIUUID(rec.PipelineRunID),
		BranchName:                rec.BranchName,
		BaseBranch:                rec.BaseBranch,
		CommitSha:                 rec.CommitSHA,
		PrNumber:                  rec.PRNumber,
		BuilderEngine:             BuilderEngine(rec.BuilderEngine),
		VerifierEngine:            VerifierEngine(rec.VerifierEngine),
		HeterogeneousVerified:     rec.HeterogeneousVerified,
		FallbackSameOrigin:        rec.FallbackSameOrigin,
		VerifierReadonly:          rec.VerifierReadonly,
		VerifierEgressAllowlisted: rec.VerifierEgressAllowlisted,
		OverallStatus:             TrustProofOverallStatus(rec.OverallStatus),
		AcceptanceCriteria:        criteria,
		VisualContractSummary:     visual,
		QaSignals:                 qa,
		TopRisks:                  risks,
		UnverifiedScopes:          unverified,
		RawDiffSummary:            rec.RawDiffSummary,
		RawDiffLineCount:          rec.RawDiffLineCount,
		DiffTruncated:             rec.DiffTruncated,
		GeneratedByMemberId:       parseOptionalOpenAPIUUID(rec.GeneratedByMemberID),
		GeneratedByName:           rec.GeneratedByName,
		CreatedAt:                 rec.CreatedAt,
		UpdatedAt:                 rec.UpdatedAt,
	}
}

func toAPIDocCheckRule(rec store.DocCheckRuleRecord) DocCheckRule {
	req := rec.RequiredDocGlobs
	if req == nil {
		req = []string{}
	}
	return DocCheckRule{
		Id:                parseOpenAPIUUID(rec.ID),
		TeamId:            parseOpenAPIUUID(rec.TeamID),
		RepoId:            parseOptionalOpenAPIUUID(rec.RepoID),
		Name:              rec.Name,
		SourceGlob:        rec.SourceGlob,
		RequiredDocGlobs:  req,
		Enforcement:       DocCheckEnforcement(rec.Enforcement),
		Enabled:           rec.Enabled,
		CreatedByMemberId: parseOptionalOpenAPIUUID(rec.CreatedByMemberID),
		CreatedAt:         rec.CreatedAt,
		UpdatedAt:         rec.UpdatedAt,
	}
}

func toAPIDocCheckResult(rec store.DocCheckResultRecord, run *store.PipelineRunRecord) DocCheckResult {
	var broken []DocCheckBrokenLink
	_ = json.Unmarshal([]byte(rec.BrokenLinksJSON), &broken)
	if broken == nil {
		broken = []DocCheckBrokenLink{}
	}
	var lint []DocCheckLintIssue
	_ = json.Unmarshal([]byte(rec.LintIssuesJSON), &lint)
	if lint == nil {
		lint = []DocCheckLintIssue{}
	}
	var missing []DocCheckMissingDocUpdate
	_ = json.Unmarshal([]byte(rec.MissingDocUpdatesJSON), &missing)
	if missing == nil {
		missing = []DocCheckMissingDocUpdate{}
	}
	var apiRun *PipelineRun
	if run != nil {
		converted := toAPIPipelineRun(*run)
		apiRun = &converted
	}
	return DocCheckResult{
		Id:                parseOpenAPIUUID(rec.ID),
		TeamId:            parseOpenAPIUUID(rec.TeamID),
		RepoId:            parseOptionalOpenAPIUUID(rec.RepoID),
		RunId:             parseOptionalOpenAPIUUID(rec.RunID),
		BranchName:        rec.BranchName,
		CommitSha:         rec.CommitSHA,
		Enforcement:       DocCheckEnforcement(rec.Enforcement),
		Status:            DocCheckStatus(rec.Status),
		BrokenLinks:       broken,
		LintIssues:        lint,
		MissingDocUpdates: missing,
		FreshnessStatus:   DocFreshnessStatus(rec.FreshnessStatus),
		Summary:           rec.Summary,
		CheckedByMemberId: parseOptionalOpenAPIUUID(rec.CheckedByMemberID),
		CheckedAt:         rec.CheckedAt,
		PipelineRun:       apiRun,
	}
}

func toAPIReleaseRecord(rec store.ReleaseRecord) ReleaseRecord {
	return ReleaseRecord{
		IsActive:              rec.IsActive,
		Id:                    parseOpenAPIUUID(rec.ID),
		TeamId:                parseOpenAPIUUID(rec.TeamID),
		RepoId:                parseOptionalOpenAPIUUID(rec.RepoID),
		PipelineRunId:         parseOptionalOpenAPIUUID(rec.PipelineRunID),
		TargetEnvironment:     rec.TargetEnvironment,
		VersionTag:            rec.VersionTag,
		CommitSha:             rec.CommitSHA,
		BranchName:            rec.BranchName,
		ImageOrArtifactRef:    rec.ImageOrArtifactRef,
		Status:                ReleaseStatus(rec.Status),
		PreviousReleaseId:     parseOptionalOpenAPIUUID(rec.PreviousReleaseID),
		RolledBackToReleaseId: parseOptionalOpenAPIUUID(rec.RolledBackToReleaseID),
		RequestedByMemberId:   parseOptionalOpenAPIUUID(rec.RequestedByMemberID),
		RequestedByName:       rec.RequestedByName,
		ApprovedByMemberId:    parseOptionalOpenAPIUUID(rec.ApprovedByMemberID),
		ApprovedByName:        rec.ApprovedByName,
		ApprovedAt:            rec.ApprovedAt,
		DecisionNote:          rec.DecisionNote,
		RolledBackByMemberId:  parseOptionalOpenAPIUUID(rec.RolledBackByMemberID),
		RolledBackByName:      rec.RolledBackByName,
		RolledBackAt:          rec.RolledBackAt,
		RollbackReason:        rec.RollbackReason,
		CreatedAt:             rec.CreatedAt,
		UpdatedAt:             rec.UpdatedAt,
	}
}

func extractBreakingChangesCount(rawJSON string) int32 {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return 0
	}
	if v, ok := parsed["breakingChanges"].(float64); ok && v > 0 {
		return int32(v)
	}
	if arr, ok := parsed["breaking"].([]any); ok {
		return int32(len(arr))
	}
	return 0
}

func summarizeJSONBrief(rawJSON string, maxLen int) string {
	trimmed := strings.TrimSpace(rawJSON)
	if len(trimmed) <= maxLen {
		return trimmed
	}
	if maxLen <= 0 {
		return "..."
	}
	cut := maxLen
	for cut > 0 && !utf8.RuneStart(trimmed[cut]) {
		cut--
	}
	return trimmed[:cut] + "..."
}
