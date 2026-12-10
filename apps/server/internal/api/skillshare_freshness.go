package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/freshness"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/skillshare"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

const (
	maxSkillshareRawTextBytes = 512 * 1024
	maxFreshnessDocContent    = 512 * 1024
)

func toSkillshareDomainManifest(in *SkillshareManifest) skillshare.Manifest {
	if in == nil {
		return skillshare.Manifest{}
	}
	var out skillshare.Manifest
	if in.Skills != nil {
		out.Skills = make([]skillshare.SkillItem, 0, len(*in.Skills))
		for _, s := range *in.Skills {
			item := skillshare.SkillItem{
				Name:    strings.TrimSpace(s.Name),
				Path:    strings.TrimSpace(s.Path),
				Content: s.Content,
			}
			if s.SourceUrl != nil {
				item.SourceURL = strings.TrimSpace(*s.SourceUrl)
			}
			out.Skills = append(out.Skills, item)
		}
	}
	if in.Hooks != nil {
		out.Hooks = make([]skillshare.HookItem, 0, len(*in.Hooks))
		for _, h := range *in.Hooks {
			out.Hooks = append(out.Hooks, skillshare.HookItem{
				Name:    strings.TrimSpace(h.Name),
				Event:   strings.TrimSpace(h.Event),
				Command: h.Command,
			})
		}
	}
	if in.McpDeclarations != nil {
		out.MCPDeclarations = make([]skillshare.MCPDeclaration, 0, len(*in.McpDeclarations))
		for _, m := range *in.McpDeclarations {
			decl := skillshare.MCPDeclaration{
				Name: strings.TrimSpace(m.Name),
			}
			if m.Command != nil {
				decl.Command = strings.TrimSpace(*m.Command)
			}
			if m.Args != nil {
				decl.Args = append([]string(nil), (*m.Args)...)
			}
			if m.Url != nil {
				decl.URL = strings.TrimSpace(*m.Url)
			}
			if m.Env != nil {
				decl.Env = make(map[string]string, len(*m.Env))
				for k, v := range *m.Env {
					decl.Env[k] = v
				}
			}
			if m.Headers != nil {
				decl.Headers = make(map[string]string, len(*m.Headers))
				for k, v := range *m.Headers {
					decl.Headers[k] = v
				}
			}
			out.MCPDeclarations = append(out.MCPDeclarations, decl)
		}
	}
	return out
}

func toAPISkillshareManifest(m skillshare.Manifest) SkillshareManifest {
	skills := make([]SkillshareSkillItem, 0, len(m.Skills))
	for _, s := range m.Skills {
		item := SkillshareSkillItem{
			Name:    s.Name,
			Path:    s.Path,
			Content: s.Content,
		}
		if s.SourceURL != "" {
			u := s.SourceURL
			item.SourceUrl = &u
		}
		skills = append(skills, item)
	}
	hooks := make([]SkillshareHookItem, 0, len(m.Hooks))
	for _, h := range m.Hooks {
		hooks = append(hooks, SkillshareHookItem{
			Name:    h.Name,
			Event:   h.Event,
			Command: h.Command,
		})
	}
	mcps := make([]SkillshareMCPDeclaration, 0, len(m.MCPDeclarations))
	for _, d := range m.MCPDeclarations {
		decl := SkillshareMCPDeclaration{
			Name: d.Name,
		}
		if d.Command != "" {
			cmd := d.Command
			decl.Command = &cmd
		}
		if len(d.Args) > 0 {
			args := append([]string(nil), d.Args...)
			decl.Args = &args
		}
		if d.URL != "" {
			u := d.URL
			decl.Url = &u
		}
		if len(d.Env) > 0 {
			envCopy := make(map[string]string, len(d.Env))
			for k, v := range d.Env {
				envCopy[k] = v
			}
			decl.Env = &envCopy
		}
		if len(d.Headers) > 0 {
			hdrCopy := make(map[string]string, len(d.Headers))
			for k, v := range d.Headers {
				hdrCopy[k] = v
			}
			decl.Headers = &hdrCopy
		}
		mcps = append(mcps, decl)
	}
	return SkillshareManifest{
		Skills:          &skills,
		Hooks:           &hooks,
		McpDeclarations: &mcps,
	}
}

func toAPISkillshareFindings(findings []skillshare.Finding) []SkillshareFinding {
	out := make([]SkillshareFinding, 0, len(findings))
	for _, f := range findings {
		out = append(out, SkillshareFinding{
			Severity: SkillshareFindingSeverity(f.Severity),
			Category: f.Category,
			Target:   f.Target,
			Message:  f.Message,
		})
	}
	return out
}

func decodeSkillshareFindings(raw string) []SkillshareFinding {
	var list []skillshare.Finding
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &list)
	}
	return toAPISkillshareFindings(list)
}

func toAPISkillshareTargets(targets []string) []SkillshareTarget {
	out := make([]SkillshareTarget, 0, len(targets))
	for _, t := range targets {
		out = append(out, SkillshareTarget(t))
	}
	return out
}

func toAPISkillshareConfig(rec store.SkillshareConfigRecord) SkillshareConfig {
	var manifest skillshare.Manifest
	if len(rec.ManifestJSON) > 0 {
		_ = json.Unmarshal(rec.ManifestJSON, &manifest)
	}
	createdAt := rec.CreatedAt
	return SkillshareConfig{
		Id:                  parseOptionalOpenAPIUUID(rec.ID),
		Configured:          true,
		TeamId:              parseOpenAPIUUID(rec.TeamID),
		RepoId:              parseOptionalOpenAPIUUID(rec.RepoID),
		SourceDir:           rec.SourceDir,
		Targets:             toAPISkillshareTargets(rec.Targets),
		RulesReadonlyLocked: rec.RulesReadonlyLocked,
		Manifest:            toAPISkillshareManifest(manifest),
		LastAuditStatus:     SkillshareAuditStatus(rec.LastAuditStatus),
		LastAuditFindings:   decodeSkillshareFindings(rec.LastAuditFindingsJSON),
		LastSyncedCommitSha: rec.LastSyncedCommitSHA,
		LastSyncedAt:        rec.LastSyncedAt,
		UpdatedByMemberId:   parseOptionalOpenAPIUUID(rec.UpdatedByMemberID),
		CreatedAt:           &createdAt,
		UpdatedAt:           rec.UpdatedAt,
	}
}

func toAPISkillshareAuditRun(rec store.SkillshareAuditRunRecord) SkillshareAuditRun {
	return SkillshareAuditRun{
		Id:                parseOpenAPIUUID(rec.ID),
		TeamId:            parseOpenAPIUUID(rec.TeamID),
		SourceLabel:       rec.SourceLabel,
		Status:            SkillshareAuditRunStatus(rec.Status),
		Findings:          decodeSkillshareFindings(rec.FindingsJSON),
		BlockedCount:      rec.BlockedCount,
		WarningCount:      rec.WarningCount,
		ScannedByMemberId: parseOptionalOpenAPIUUID(rec.ScannedByMemberID),
		CreatedAt:         rec.CreatedAt,
	}
}

func (s *Server) recordSkillshareAuditRun(
	ctx context.Context,
	teamID string,
	memberID string,
	sourceLabel string,
	report skillshare.AuditReport,
) (store.SkillshareAuditRunRecord, string, error) {
	findingsBytes, err := json.Marshal(report.Findings)
	if err != nil {
		findingsBytes = []byte("[]")
	}
	findingsJSON := string(findingsBytes)
	run, err := s.repo.CreateSkillshareAuditRun(ctx, store.CreateSkillshareAuditRunParams{
		TeamID:            teamID,
		SourceLabel:       sourceLabel,
		Status:            report.Status,
		FindingsJSON:      findingsJSON,
		BlockedCount:      int32(report.BlockedCount),
		WarningCount:      int32(report.WarningCount),
		ScannedByMemberID: memberID,
	})
	return run, findingsJSON, err
}

func summarizeBlockedFindings(report skillshare.AuditReport) string {
	var parts []string
	for _, f := range report.Findings {
		if f.Severity != "block" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s (%s): %s", f.Target, f.Category, f.Message))
		if len(parts) >= 3 {
			break
		}
	}
	if len(parts) == 0 {
		return "skillshare bundle blocked by security audit"
	}
	return "skillshare security audit blocked bundle: " + strings.Join(parts, "; ")
}

// GetSkillshareConfig returns the team's .skillshare configuration or default settings.
func (s *Server) GetSkillshareConfig(ctx context.Context, request GetSkillshareConfigRequestObject) (GetSkillshareConfigResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetSkillshareConfig401JSONResponse(errBody), nil
		}
		return GetSkillshareConfig503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionView, "skillshare_sync"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetSkillshareConfig503JSONResponse(aclErr), nil
		}
		return GetSkillshareConfig403JSONResponse(aclErr), nil
	}

	cfg, err := s.repo.GetSkillshareConfig(ctx, teamID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return GetSkillshareConfig200JSONResponse{
				Configured:          false,
				TeamId:              parseOpenAPIUUID(teamID),
				SourceDir:           ".skillshare",
				Targets:             []SkillshareTarget{SkillshareTargetClaudeCode, SkillshareTargetCodex, SkillshareTargetLocalIde},
				RulesReadonlyLocked: true,
				Manifest:            toAPISkillshareManifest(skillshare.Manifest{}),
				LastAuditStatus:     SkillshareAuditStatusUnchecked,
				LastAuditFindings:   []SkillshareFinding{},
				LastSyncedCommitSha: "",
				UpdatedAt:           s.now().UTC(),
			}, nil
		}
		return GetSkillshareConfig503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return GetSkillshareConfig200JSONResponse(toAPISkillshareConfig(cfg)), nil
}

// UpsertSkillshareConfig validates, security-audits, and saves the team's .skillshare configuration.
func (s *Server) UpsertSkillshareConfig(ctx context.Context, request UpsertSkillshareConfigRequestObject) (UpsertSkillshareConfigResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpsertSkillshareConfig401JSONResponse(errBody), nil
		}
		return UpsertSkillshareConfig503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "skillshare_sync")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpsertSkillshareConfig503JSONResponse(aclErr), nil
		}
		return UpsertSkillshareConfig403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return UpsertSkillshareConfig400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	sourceDir, err := skillshare.ValidateSourceDir(request.Body.SourceDir)
	if err != nil {
		return UpsertSkillshareConfig400JSONResponse{Code: INVALIDARGUMENT, Message: err.Error()}, nil
	}

	rawTargets := make([]string, 0, len(request.Body.Targets))
	for _, t := range request.Body.Targets {
		rawTargets = append(rawTargets, string(t))
	}
	targets, err := skillshare.ValidateTargets(rawTargets)
	if err != nil {
		return UpsertSkillshareConfig400JSONResponse{Code: INVALIDARGUMENT, Message: err.Error()}, nil
	}

	repoID := ""
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
		if _, repoErr := s.repo.GetGitRepository(ctx, teamID, repoID); repoErr != nil {
			if errors.Is(repoErr, store.ErrNotFound) {
				return UpsertSkillshareConfig400JSONResponse{Code: INVALIDARGUMENT, Message: "repoId does not belong to this team"}, nil
			}
			return UpsertSkillshareConfig503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	manifest := toSkillshareDomainManifest(request.Body.Manifest)
	report := skillshare.Audit(manifest, "")

	_, findingsJSON, auditErr := s.recordSkillshareAuditRun(ctx, teamID, member.ID, "team_config", report)
	if auditErr != nil {
		return UpsertSkillshareConfig503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	if report.Status == "blocked" {
		return UpsertSkillshareConfig403JSONResponse{
			Code:    POLICYBLOCKED,
			Message: summarizeBlockedFindings(report),
		}, nil
	}

	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return UpsertSkillshareConfig400JSONResponse{Code: INVALIDARGUMENT, Message: "failed to encode manifest"}, nil
	}

	saved, err := s.repo.UpsertSkillshareConfig(ctx, store.UpsertSkillshareConfigParams{
		TeamID:                teamID,
		RepoID:                repoID,
		SourceDir:             sourceDir,
		Targets:               targets,
		RulesReadonlyLocked:   request.Body.RulesReadonlyLocked,
		ManifestJSON:          manifestBytes,
		LastAuditStatus:       report.Status,
		LastAuditFindingsJSON: findingsJSON,
		UpdatedByMemberID:     member.ID,
	})
	if err != nil {
		return UpsertSkillshareConfig503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return UpsertSkillshareConfig200JSONResponse(toAPISkillshareConfig(saved)), nil
}

// AuditSkillshareBundle runs a security audit on a submitted manifest or external skill bundle and persists the audit run.
func (s *Server) AuditSkillshareBundle(ctx context.Context, request AuditSkillshareBundleRequestObject) (AuditSkillshareBundleResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return AuditSkillshareBundle401JSONResponse(errBody), nil
		}
		return AuditSkillshareBundle503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "skillshare_sync")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return AuditSkillshareBundle503JSONResponse(aclErr), nil
		}
		return AuditSkillshareBundle403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return AuditSkillshareBundle400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}

	sourceLabel := "external_skill"
	if request.Body.SourceLabel != nil && strings.TrimSpace(*request.Body.SourceLabel) != "" {
		sourceLabel = strings.TrimSpace(*request.Body.SourceLabel)
		if len(sourceLabel) > 120 {
			return AuditSkillshareBundle400JSONResponse{Code: INVALIDARGUMENT, Message: "sourceLabel exceeds 120 characters"}, nil
		}
	}

	rawExternal := ""
	if request.Body.RawExternalText != nil {
		if len(*request.Body.RawExternalText) > maxSkillshareRawTextBytes {
			return AuditSkillshareBundle400JSONResponse{Code: INVALIDARGUMENT, Message: "rawExternalText exceeds 512 KiB"}, nil
		}
		rawExternal = *request.Body.RawExternalText
	}

	manifest := toSkillshareDomainManifest(request.Body.Manifest)
	report := skillshare.Audit(manifest, rawExternal)
	run, _, err := s.recordSkillshareAuditRun(ctx, teamID, member.ID, sourceLabel, report)
	if err != nil {
		return AuditSkillshareBundle503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return AuditSkillshareBundle200JSONResponse(toAPISkillshareAuditRun(run)), nil
}

// ListSkillshareAudits lists recent security audit runs for a team's .skillshare bundles.
func (s *Server) ListSkillshareAudits(ctx context.Context, request ListSkillshareAuditsRequestObject) (ListSkillshareAuditsResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ListSkillshareAudits401JSONResponse(errBody), nil
		}
		return ListSkillshareAudits503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionView, "skillshare_sync"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ListSkillshareAudits503JSONResponse(aclErr), nil
		}
		return ListSkillshareAudits403JSONResponse(aclErr), nil
	}

	runs, err := s.repo.ListSkillshareAuditRuns(ctx, teamID, 25)
	if err != nil {
		return ListSkillshareAudits503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	items := make([]SkillshareAuditRun, 0, len(runs))
	for _, r := range runs {
		items = append(items, toAPISkillshareAuditRun(r))
	}
	return ListSkillshareAudits200JSONResponse{Items: items}, nil
}

// TriggerSkillshareSync re-audits the saved manifest and records a verified sync commit bookmark.
func (s *Server) TriggerSkillshareSync(ctx context.Context, request TriggerSkillshareSyncRequestObject) (TriggerSkillshareSyncResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return TriggerSkillshareSync401JSONResponse(errBody), nil
		}
		return TriggerSkillshareSync503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/workspaces", acl.ActionWrite, "skillshare_sync")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return TriggerSkillshareSync503JSONResponse(aclErr), nil
		}
		return TriggerSkillshareSync403JSONResponse(aclErr), nil
	}

	cfg, err := s.repo.GetSkillshareConfig(ctx, teamID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return TriggerSkillshareSync400JSONResponse{Code: INVALIDARGUMENT, Message: "save a skillshare configuration before syncing"}, nil
		}
		return TriggerSkillshareSync503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	var manifest skillshare.Manifest
	if len(cfg.ManifestJSON) > 0 {
		_ = json.Unmarshal(cfg.ManifestJSON, &manifest)
	}
	report := skillshare.Audit(manifest, "")
	_, findingsJSON, auditErr := s.recordSkillshareAuditRun(ctx, teamID, member.ID, "sync_preflight", report)
	if auditErr != nil {
		return TriggerSkillshareSync503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	if report.Status == "blocked" {
		return TriggerSkillshareSync403JSONResponse{
			Code:    POLICYBLOCKED,
			Message: summarizeBlockedFindings(report),
		}, nil
	}

	commitSHA := cfg.LastSyncedCommitSHA
	if request.Body != nil && request.Body.CommitSha != nil && strings.TrimSpace(*request.Body.CommitSha) != "" {
		candidateSHA := strings.TrimSpace(*request.Body.CommitSha)
		if len(candidateSHA) > 64 || strings.ContainsAny(candidateSHA, " \t\r\n/\\?#") {
			return TriggerSkillshareSync400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid commitSha"}, nil
		}
		commitSHA = candidateSHA
	} else if cfg.RepoID != "" {
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, cfg.RepoID)
		if repoErr != nil {
			return TriggerSkillshareSync503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "linked git repository unavailable"}, nil
		}
		token, tokErr := s.decryptRepoToken(repoRec)
		if tokErr != nil {
			return TriggerSkillshareSync503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "master key sealer unavailable"}, nil
		}
		headSHA, headErr := s.gitAdapter.GetHeadCommitSHA(ctx, toAdapterRepo(repoRec), token, repoRec.DefaultBranch)
		if headErr != nil {
			return TriggerSkillshareSync503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "git provider unavailable"}, nil
		}
		commitSHA = headSHA
	}

	updated, err := s.repo.UpdateSkillshareSyncState(ctx, store.UpdateSkillshareSyncStateParams{
		TeamID:                teamID,
		LastAuditStatus:       report.Status,
		LastAuditFindingsJSON: findingsJSON,
		LastSyncedCommitSHA:   commitSHA,
		LastSyncedAt:          s.now().UTC(),
		UpdatedByMemberID:     member.ID,
	})
	if err != nil {
		return TriggerSkillshareSync503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return TriggerSkillshareSync200JSONResponse{
		Config:              toAPISkillshareConfig(updated),
		SyncedTargets:       toAPISkillshareTargets(updated.Targets),
		RulesReadonlyLocked: updated.RulesReadonlyLocked,
		Message:             fmt.Sprintf("Synced %s across %d target(s)", updated.SourceDir, len(updated.Targets)),
	}, nil
}

func toAPIWatchedSymbols(raw string) []WatchedSymbol {
	var list []freshness.WatchedSymbol
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &list)
	}
	out := make([]WatchedSymbol, 0, len(list))
	for _, w := range list {
		out = append(out, WatchedSymbol{
			Kind: WatchedSymbolKind(w.Kind),
			Ref:  w.Ref,
		})
	}
	return out
}

func toAPIStringList(raw string) []string {
	var list []string
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &list)
	}
	if list == nil {
		return []string{}
	}
	return list
}

func toAPIContextFreshnessDoc(rec store.ContextFreshnessDocRecord) ContextFreshnessDoc {
	return ContextFreshnessDoc{
		Id:                  parseOpenAPIUUID(rec.ID),
		TeamId:              parseOpenAPIUUID(rec.TeamID),
		RepoId:              parseOptionalOpenAPIUUID(rec.RepoID),
		DocPath:             rec.DocPath,
		DocKind:             ContextFreshnessDocKind(rec.DocKind),
		VerifiedAtCommitSha: rec.VerifiedAtCommitSHA,
		LatestCommitSha:     rec.LatestCommitSHA,
		Status:              ContextFreshnessStatus(rec.Status),
		LineCount:           rec.LineCount,
		LineBudget:          rec.LineBudget,
		RulesOverBudget:     rec.DocKind == "rules" && rec.LineCount >= rec.LineBudget,
		WatchedSymbols:      toAPIWatchedSymbols(rec.WatchedSymbolsJSON),
		DriftReasons:        toAPIStringList(rec.DriftReasonsJSON),
		SyncBranchName:      rec.SyncBranchName,
		LastCheckedAt:       rec.LastCheckedAt,
		CreatedAt:           rec.CreatedAt,
		UpdatedAt:           rec.UpdatedAt,
	}
}

func toAPIRuleLintDistillation(rec store.RuleLintDistillationRecord) RuleLintDistillation {
	return RuleLintDistillation{
		Id:                   parseOpenAPIUUID(rec.ID),
		TeamId:               parseOpenAPIUUID(rec.TeamID),
		DocId:                parseOptionalOpenAPIUUID(rec.DocID),
		RuleText:             rec.RuleText,
		ViolationCount:       rec.ViolationCount,
		TargetLinter:         RuleLintTargetLinter(rec.TargetLinter),
		GeneratedLintSnippet: rec.GeneratedLintSnippet,
		PromptLinesSaved:     rec.PromptLinesSaved,
		Status:               RuleLintStatus(rec.Status),
		CreatedByMemberId:    parseOptionalOpenAPIUUID(rec.CreatedByMemberID),
		CreatedAt:            rec.CreatedAt,
		UpdatedAt:            rec.UpdatedAt,
	}
}

func (s *Server) buildContextFreshnessOverview(ctx context.Context, teamID string) (ContextFreshnessOverview, error) {
	docs, err := s.repo.ListContextFreshnessDocs(ctx, teamID)
	if err != nil {
		return ContextFreshnessOverview{}, err
	}
	distills, err := s.repo.ListRuleLintDistillations(ctx, teamID)
	if err != nil {
		return ContextFreshnessOverview{}, err
	}

	var summary ContextFreshnessSummary
	apiDocs := make([]ContextFreshnessDoc, 0, len(docs))
	for _, d := range docs {
		item := toAPIContextFreshnessDoc(d)
		apiDocs = append(apiDocs, item)
		switch item.Status {
		case Fresh:
			summary.Fresh++
		case Stale:
			summary.Stale++
		case Broken:
			summary.Broken++
		}
		if item.RulesOverBudget {
			summary.RulesOverBudget++
		}
	}

	apiDistills := make([]RuleLintDistillation, 0, len(distills))
	for _, dl := range distills {
		apiDistills = append(apiDistills, toAPIRuleLintDistillation(dl))
	}

	return ContextFreshnessOverview{
		Summary:       summary,
		Docs:          apiDocs,
		Distillations: apiDistills,
	}, nil
}

// GetContextFreshnessOverview returns context freshness documents, summary counts, and rule-to-lint distillations.
func (s *Server) GetContextFreshnessOverview(ctx context.Context, request GetContextFreshnessOverviewRequestObject) (GetContextFreshnessOverviewResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetContextFreshnessOverview401JSONResponse(errBody), nil
		}
		return GetContextFreshnessOverview503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionView, "context_freshness"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return GetContextFreshnessOverview503JSONResponse(aclErr), nil
		}
		return GetContextFreshnessOverview403JSONResponse(aclErr), nil
	}

	overview, err := s.buildContextFreshnessOverview(ctx, teamID)
	if err != nil {
		return GetContextFreshnessOverview503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return GetContextFreshnessOverview200JSONResponse(overview), nil
}

// ScanContextFreshness evaluates submitted markdown/rules docs against commit bookmarks and code references.
func (s *Server) ScanContextFreshness(ctx context.Context, request ScanContextFreshnessRequestObject) (ScanContextFreshnessResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return ScanContextFreshness401JSONResponse(errBody), nil
		}
		return ScanContextFreshness503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "context_freshness"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return ScanContextFreshness503JSONResponse(aclErr), nil
		}
		return ScanContextFreshness403JSONResponse(aclErr), nil
	}

	if request.Body == nil || len(request.Body.Docs) == 0 {
		return ScanContextFreshness400JSONResponse{Code: INVALIDARGUMENT, Message: "at least one document is required for scan"}, nil
	}
	if len(request.Body.Docs) > 100 {
		return ScanContextFreshness400JSONResponse{Code: INVALIDARGUMENT, Message: "scan supports at most 100 documents per request"}, nil
	}

	repoID := ""
	var linkedRepo store.GitRepoRecord
	if request.Body.RepoId != nil {
		repoID = request.Body.RepoId.String()
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, repoID)
		if repoErr != nil {
			if errors.Is(repoErr, store.ErrNotFound) {
				return ScanContextFreshness400JSONResponse{Code: INVALIDARGUMENT, Message: "repoId does not belong to this team"}, nil
			}
			return ScanContextFreshness503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
		linkedRepo = repoRec
	}

	latestCommitSHA := ""
	if request.Body.LatestCommitSha != nil {
		latestCommitSHA = strings.TrimSpace(*request.Body.LatestCommitSha)
		if len(latestCommitSHA) > 64 || strings.ContainsAny(latestCommitSHA, " \t\r\n/\\?#") {
			return ScanContextFreshness400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid latestCommitSha"}, nil
		}
	} else if repoID != "" {
		token, tokErr := s.decryptRepoToken(linkedRepo)
		if tokErr != nil {
			return ScanContextFreshness503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "master key sealer unavailable"}, nil
		}
		headSHA, headErr := s.gitAdapter.GetHeadCommitSHA(ctx, toAdapterRepo(linkedRepo), token, linkedRepo.DefaultBranch)
		if headErr != nil {
			return ScanContextFreshness503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "git provider unavailable"}, nil
		}
		latestCommitSHA = headSHA
	}

	seenPaths := make(map[string]struct{}, len(request.Body.Docs))
	cleanDocs := make([]struct {
		path    string
		content string
		sha     string
		budget  int
	}, 0, len(request.Body.Docs))

	for _, d := range request.Body.Docs {
		cleanPath, pathErr := freshness.ValidateDocPath(d.DocPath)
		if pathErr != nil {
			return ScanContextFreshness400JSONResponse{Code: INVALIDARGUMENT, Message: pathErr.Error()}, nil
		}
		if _, dup := seenPaths[cleanPath]; dup {
			return ScanContextFreshness400JSONResponse{Code: INVALIDARGUMENT, Message: "duplicate docPath in scan request: " + cleanPath}, nil
		}
		seenPaths[cleanPath] = struct{}{}
		if len(d.Content) > maxFreshnessDocContent {
			return ScanContextFreshness400JSONResponse{Code: INVALIDARGUMENT, Message: "document content exceeds 512 KiB: " + cleanPath}, nil
		}
		verifiedSHA := ""
		if d.VerifiedAtCommitSha != nil {
			verifiedSHA = strings.TrimSpace(*d.VerifiedAtCommitSha)
		}
		budget := 0
		if d.LineBudget != nil && *d.LineBudget > 0 {
			budget = int(*d.LineBudget)
		}
		cleanDocs = append(cleanDocs, struct {
			path    string
			content string
			sha     string
			budget  int
		}{
			path:    cleanPath,
			content: d.Content,
			sha:     verifiedSHA,
			budget:  budget,
		})
	}

	existingFiles := derefStringSlice(request.Body.ExistingFiles)
	deletedFiles := derefStringSlice(request.Body.DeletedFilesSinceVerified)
	changedFiles := derefStringSlice(request.Body.ChangedFilesSinceVerified)
	currentSymbols := derefStringSlice(request.Body.CurrentSymbols)
	changedSymbols := derefStringSlice(request.Body.ChangedSymbolsSinceVerified)
	currentRoutes := derefStringSlice(request.Body.CurrentRoutes)
	changedRoutes := derefStringSlice(request.Body.ChangedRoutesSinceVerified)
	var sourcePackages []string
	if request.Body.SourceFiles != nil {
		files := *request.Body.SourceFiles
		if len(files) > 1000 {
			return ScanContextFreshness400JSONResponse{Code: INVALIDARGUMENT, Message: "sourceFiles exceeds 1000 entries"}, nil
		}
		total := 0
		for name, src := range files {
			total += len(name) + len(src)
			if total > 8*1024*1024 {
				return ScanContextFreshness400JSONResponse{Code: INVALIDARGUMENT, Message: "sourceFiles exceeds 8 MiB"}, nil
			}
		}
		symbols, packages, parseErr := freshness.IndexGoSources(files)
		if parseErr != nil {
			return ScanContextFreshness400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid Go source file"}, nil
		}
		currentSymbols = append(currentSymbols, symbols...)
		sourcePackages = packages
	}

	for _, d := range cleanDocs {
		res := freshness.EvaluateFreshness(freshness.EvalInput{
			DocPath:                     d.path,
			DocContent:                  d.content,
			VerifiedAtCommitSHA:         d.sha,
			LatestCommitSHA:             latestCommitSHA,
			LineBudget:                  d.budget,
			ExistingFiles:               existingFiles,
			DeletedFilesSinceVerified:   deletedFiles,
			ChangedFilesSinceVerified:   changedFiles,
			CurrentSymbols:              currentSymbols,
			ChangedSymbolsSinceVerified: changedSymbols,
			CurrentRoutes:               currentRoutes,
			ChangedRoutesSinceVerified:  changedRoutes,
			SourcePackages:              sourcePackages,
		})

		watchedBytes, _ := json.Marshal(res.WatchedSymbols)
		driftBytes, _ := json.Marshal(res.DriftReasons)

		if _, err := s.repo.UpsertContextFreshnessDoc(ctx, store.UpsertContextFreshnessDocParams{
			TeamID:              teamID,
			RepoID:              repoID,
			DocPath:             res.DocPath,
			DocKind:             res.DocKind,
			VerifiedAtCommitSHA: d.sha,
			LatestCommitSHA:     latestCommitSHA,
			Status:              res.Status,
			LineCount:           int32(res.LineCount),
			LineBudget:          int32(res.LineBudget),
			WatchedSymbolsJSON:  string(watchedBytes),
			DriftReasonsJSON:    string(driftBytes),
		}); err != nil {
			return ScanContextFreshness503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	overview, err := s.buildContextFreshnessOverview(ctx, teamID)
	if err != nil {
		return ScanContextFreshness503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}
	return ScanContextFreshness200JSONResponse(overview), nil
}

// SyncFreshnessDoc creates a validated freshness sync branch, temporarily unlocks rules for that branch, and optionally advances the verified commit bookmark.
func (s *Server) SyncFreshnessDoc(ctx context.Context, request SyncFreshnessDocRequestObject) (SyncFreshnessDocResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return SyncFreshnessDoc401JSONResponse(errBody), nil
		}
		return SyncFreshnessDoc503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "context_freshness"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return SyncFreshnessDoc503JSONResponse(aclErr), nil
		}
		return SyncFreshnessDoc403JSONResponse(aclErr), nil
	}

	doc, err := s.repo.GetContextFreshnessDoc(ctx, teamID, request.DocId.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return SyncFreshnessDoc404JSONResponse{Code: NOTFOUND, Message: "context freshness document not found"}, nil
		}
		return SyncFreshnessDoc503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	syncBranchName := buildFreshnessSyncBranchName(doc.ID, doc.DocPath)
	if err := gitadapter.ValidateBranchName(syncBranchName); err != nil {
		return SyncFreshnessDoc400JSONResponse{Code: INVALIDARGUMENT, Message: "failed to construct valid sync branch name"}, nil
	}

	createBranch := request.Body != nil && request.Body.CreateBranch != nil && *request.Body.CreateBranch
	branchCreated := false
	if createBranch {
		if doc.RepoID == "" {
			return SyncFreshnessDoc400JSONResponse{Code: INVALIDARGUMENT, Message: "cannot create sync branch without a linked repoId"}, nil
		}
		repoRec, repoErr := s.repo.GetGitRepository(ctx, teamID, doc.RepoID)
		if repoErr != nil {
			return SyncFreshnessDoc503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "linked git repository unavailable"}, nil
		}
		baseBranch := repoRec.DefaultBranch
		if request.Body.BaseBranch != nil && strings.TrimSpace(*request.Body.BaseBranch) != "" {
			baseBranch = strings.TrimSpace(*request.Body.BaseBranch)
		}
		if baseBranch == "" {
			baseBranch = "main"
		}
		if err := gitadapter.ValidateBranchName(baseBranch); err != nil {
			return SyncFreshnessDoc400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid baseBranch"}, nil
		}
		token, tokErr := s.decryptRepoToken(repoRec)
		if tokErr != nil {
			return SyncFreshnessDoc503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "master key sealer unavailable"}, nil
		}
		if _, brErr := s.gitAdapter.CreateBranch(ctx, toAdapterRepo(repoRec), token, baseBranch, "", syncBranchName); brErr != nil {
			return SyncFreshnessDoc503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "git provider unavailable"}, nil
		}
		branchCreated = true
	}

	markVerified := request.Body != nil && request.Body.MarkVerified != nil && *request.Body.MarkVerified
	newVerifiedSHA := doc.VerifiedAtCommitSHA
	newStatus := doc.Status
	newDriftJSON := doc.DriftReasonsJSON

	if markVerified {
		if doc.Status == "broken" {
			// Broken documents cannot be marked fresh or have verifiedAtCommitSha advanced
			// without a full repository scan confirming broken references are resolved.
			newVerifiedSHA = doc.VerifiedAtCommitSHA
			newStatus = "broken"
			newDriftJSON = doc.DriftReasonsJSON
		} else {
			targetSHA := doc.LatestCommitSHA
			if request.Body != nil && request.Body.LatestCommitSha != nil && strings.TrimSpace(*request.Body.LatestCommitSha) != "" {
				candSHA := strings.TrimSpace(*request.Body.LatestCommitSha)
				if len(candSHA) > 64 || strings.ContainsAny(candSHA, " \t\r\n/\\?#") {
					return SyncFreshnessDoc400JSONResponse{Code: INVALIDARGUMENT, Message: "invalid latestCommitSha"}, nil
				}
				targetSHA = candSHA
			}
			if targetSHA != "" {
				newVerifiedSHA = targetSHA
			}

			if request.Body != nil && request.Body.DocContent != nil {
				if len(*request.Body.DocContent) > maxFreshnessDocContent {
					return SyncFreshnessDoc400JSONResponse{Code: INVALIDARGUMENT, Message: "docContent exceeds 512 KiB"}, nil
				}
				latestSHA := doc.LatestCommitSHA
				if targetSHA != "" {
					latestSHA = targetSHA
				}
				res := freshness.EvaluateFreshness(freshness.EvalInput{
					DocPath:             doc.DocPath,
					DocContent:          *request.Body.DocContent,
					VerifiedAtCommitSHA: newVerifiedSHA,
					LatestCommitSHA:     latestSHA,
					LineBudget:          int(doc.LineBudget),
				})
				// Without a full repository file/symbol scan, updated docs with code/file/route references stay stale until scanned.
				if res.Status == "fresh" && len(res.WatchedSymbols) > 0 {
					res.Status = "stale"
					res.DriftReasons = append(res.DriftReasons, "updated document references code/files; run a full context freshness scan to verify")
				}
				watchedBytes, _ := json.Marshal(res.WatchedSymbols)
				driftBytes, _ := json.Marshal(res.DriftReasons)
				upserted, upErr := s.repo.UpsertContextFreshnessDoc(ctx, store.UpsertContextFreshnessDocParams{
					TeamID:              teamID,
					RepoID:              doc.RepoID,
					DocPath:             doc.DocPath,
					DocKind:             res.DocKind,
					VerifiedAtCommitSHA: newVerifiedSHA,
					LatestCommitSHA:     latestSHA,
					Status:              res.Status,
					LineCount:           int32(res.LineCount),
					LineBudget:          int32(res.LineBudget),
					WatchedSymbolsJSON:  string(watchedBytes),
					DriftReasonsJSON:    string(driftBytes),
					SyncBranchName:      syncBranchName,
				})
				if upErr != nil {
					return SyncFreshnessDoc503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
				}
				return SyncFreshnessDoc200JSONResponse{
					Doc:                    toAPIContextFreshnessDoc(upserted),
					SyncBranchName:         syncBranchName,
					RulesUnlockedForBranch: true,
					BranchCreated:          branchCreated,
					Message:                fmt.Sprintf("Freshness sync branch %s ready (rules unlocked for branch)", syncBranchName),
				}, nil
			}

			if doc.DocKind == "rules" && doc.LineCount >= doc.LineBudget {
				newStatus = "stale"
				reasonBytes, _ := json.Marshal([]string{
					fmt.Sprintf("rules file has %d lines (budget %d); use [Distill to Lint] to keep prompts < 100 lines", doc.LineCount, doc.LineBudget),
				})
				newDriftJSON = string(reasonBytes)
			} else {
				newStatus = "fresh"
				newDriftJSON = "[]"
			}
		}
	}

	updated, err := s.repo.UpdateContextFreshnessDocSync(ctx, store.UpdateContextFreshnessDocSyncParams{
		TeamID:              teamID,
		DocID:               doc.ID,
		VerifiedAtCommitSHA: newVerifiedSHA,
		Status:              newStatus,
		DriftReasonsJSON:    newDriftJSON,
		SyncBranchName:      syncBranchName,
	})
	if err != nil {
		return SyncFreshnessDoc503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return SyncFreshnessDoc200JSONResponse{
		Doc:                    toAPIContextFreshnessDoc(updated),
		SyncBranchName:         syncBranchName,
		RulesUnlockedForBranch: true,
		BranchCreated:          branchCreated,
		Message:                fmt.Sprintf("Freshness sync branch %s ready (rules unlocked for branch)", syncBranchName),
	}, nil
}

// DistillRuleToLint converts a repeatedly violated natural-language rule into a deterministic lint snippet.
func (s *Server) DistillRuleToLint(ctx context.Context, request DistillRuleToLintRequestObject) (DistillRuleToLintResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return DistillRuleToLint401JSONResponse(errBody), nil
		}
		return DistillRuleToLint503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	member, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "context_freshness")
	if aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return DistillRuleToLint503JSONResponse(aclErr), nil
		}
		return DistillRuleToLint403JSONResponse(aclErr), nil
	}

	if request.Body == nil {
		return DistillRuleToLint400JSONResponse{Code: INVALIDARGUMENT, Message: "request body is required"}, nil
	}
	if !request.Body.TargetLinter.Valid() {
		return DistillRuleToLint400JSONResponse{Code: INVALIDARGUMENT, Message: "targetLinter must be golangci_lint, eslint, or custom_script"}, nil
	}

	snippet, linesSaved, err := freshness.DistillRule(
		request.Body.RuleText,
		string(request.Body.TargetLinter),
		int(request.Body.ViolationCount),
	)
	if err != nil {
		return DistillRuleToLint400JSONResponse{Code: INVALIDARGUMENT, Message: err.Error()}, nil
	}

	docID := ""
	if request.Body.DocId != nil {
		docID = request.Body.DocId.String()
		if _, docErr := s.repo.GetContextFreshnessDoc(ctx, teamID, docID); docErr != nil {
			if errors.Is(docErr, store.ErrNotFound) {
				return DistillRuleToLint404JSONResponse{Code: NOTFOUND, Message: "referenced context freshness doc not found"}, nil
			}
			return DistillRuleToLint503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
		}
	}

	created, err := s.repo.CreateRuleLintDistillation(ctx, store.CreateRuleLintDistillationParams{
		TeamID:               teamID,
		DocID:                docID,
		RuleText:             strings.TrimSpace(request.Body.RuleText),
		ViolationCount:       request.Body.ViolationCount,
		TargetLinter:         string(request.Body.TargetLinter),
		GeneratedLintSnippet: snippet,
		PromptLinesSaved:     int32(linesSaved),
		CreatedByMemberID:    member.ID,
	})
	if err != nil {
		return DistillRuleToLint503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return DistillRuleToLint201JSONResponse(toAPIRuleLintDistillation(created)), nil
}

// UpdateRuleLintDistillation updates the status (proposed, applied, dismissed) of a distilled lint guardrail.
func (s *Server) UpdateRuleLintDistillation(ctx context.Context, request UpdateRuleLintDistillationRequestObject) (UpdateRuleLintDistillationResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return UpdateRuleLintDistillation401JSONResponse(errBody), nil
		}
		return UpdateRuleLintDistillation503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	if _, aclStatus, aclErr := s.authorizeTeamCapability(ctx, teamID, user.ID, "/team/code", acl.ActionWrite, "context_freshness"); aclStatus != http.StatusOK {
		if aclStatus == http.StatusServiceUnavailable {
			return UpdateRuleLintDistillation503JSONResponse(aclErr), nil
		}
		return UpdateRuleLintDistillation403JSONResponse(aclErr), nil
	}

	if request.Body == nil || !request.Body.Status.Valid() {
		return UpdateRuleLintDistillation400JSONResponse{Code: INVALIDARGUMENT, Message: "status must be proposed, applied, or dismissed"}, nil
	}

	updated, err := s.repo.UpdateRuleLintDistillationStatus(ctx, teamID, request.DistillationId.String(), string(request.Body.Status))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return UpdateRuleLintDistillation404JSONResponse{Code: NOTFOUND, Message: "rule lint distillation not found"}, nil
		}
		return UpdateRuleLintDistillation503JSONResponse{Code: SOURCEUNAVAILABLE, Message: "database unavailable"}, nil
	}

	return UpdateRuleLintDistillation200JSONResponse(toAPIRuleLintDistillation(updated)), nil
}

func derefStringSlice(ptr *[]string) []string {
	if ptr == nil {
		return nil
	}
	return *ptr
}

func buildFreshnessSyncBranchName(docID, docPath string) string {
	cleanID := strings.ReplaceAll(strings.TrimSpace(docID), "-", "")
	shortID := cleanID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	if shortID == "" {
		shortID = "doc"
	}

	var slug strings.Builder
	lastHyphen := false
	for _, r := range strings.ToLower(strings.TrimSpace(docPath)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			slug.WriteRune(r)
			lastHyphen = false
		} else if !lastHyphen && slug.Len() > 0 {
			slug.WriteByte('-')
			lastHyphen = true
		}
		if slug.Len() >= 36 {
			break
		}
	}
	cleanSlug := strings.Trim(slug.String(), "-")
	if cleanSlug == "" {
		cleanSlug = "context"
	}
	return fmt.Sprintf("docs/freshness-%s-%s", shortID, cleanSlug)
}
