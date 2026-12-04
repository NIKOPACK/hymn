package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/gitadapter"
	"github.com/hymn-dev/hymn/apps/server/internal/preview"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

const (
	ctxCIWebhookRepoKey contextKey = 101
	maxCIWebhookBytes   int64      = 1 << 20
)

type artifactFieldInput struct {
	PreviewURL          *string
	ScreenshotURL       *string
	CommitSHA           *string
	Platform            *string
	Screenshots         *[]string
	PixelDiffHeatmapURL *string
	RecordingURL        *string
	InstallBinaryURL    *string
	OpenAPIDiffJSON     *string
	PerfMetricsJSON     *string
	SampleResponseJSON  *string
}

type validatedArtifactFields struct {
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
}

func validateArtifactFields(in artifactFieldInput) (validatedArtifactFields, string) {
	var out validatedArtifactFields
	out.ScreenshotsJSON = "[]"

	validateURLField := func(ptr *string, name string) (string, string) {
		if ptr == nil {
			return "", ""
		}
		clean, err := preview.ValidateArtifactURL(*ptr)
		if err != nil {
			return "", name + ": " + err.Error()
		}
		return clean, ""
	}

	var errMsg string
	if out.PreviewURL, errMsg = validateURLField(in.PreviewURL, "previewUrl"); errMsg != "" {
		return out, errMsg
	}
	if out.ScreenshotURL, errMsg = validateURLField(in.ScreenshotURL, "screenshotUrl"); errMsg != "" {
		return out, errMsg
	}
	if out.PixelDiffHeatmapURL, errMsg = validateURLField(in.PixelDiffHeatmapURL, "pixelDiffHeatmapUrl"); errMsg != "" {
		return out, errMsg
	}
	if out.RecordingURL, errMsg = validateURLField(in.RecordingURL, "recordingUrl"); errMsg != "" {
		return out, errMsg
	}
	if out.InstallBinaryURL, errMsg = validateURLField(in.InstallBinaryURL, "installBinaryUrl"); errMsg != "" {
		return out, errMsg
	}

	if in.Screenshots != nil {
		_, encoded, err := preview.ValidateArtifactURLList(*in.Screenshots)
		if err != nil {
			return out, "screenshots: " + err.Error()
		}
		out.ScreenshotsJSON = encoded
	}

	if in.CommitSHA != nil {
		sha := strings.TrimSpace(*in.CommitSHA)
		if len(sha) > 64 {
			return out, "commitSha must not exceed 64 characters"
		}
		out.CommitSHA = sha
	}
	if in.Platform != nil {
		plat := strings.TrimSpace(*in.Platform)
		if len(plat) > 64 {
			return out, "platform must not exceed 64 characters"
		}
		out.Platform = plat
	}

	if in.OpenAPIDiffJSON != nil {
		cleanJSON, err := preview.ValidateJSONPayload(*in.OpenAPIDiffJSON, preview.MaxArtifactJSONBytes)
		if err != nil {
			return out, "invalid openapiDiffJson: " + err.Error()
		}
		out.OpenAPIDiffJSON = cleanJSON
	}
	if in.PerfMetricsJSON != nil {
		cleanJSON, err := preview.ValidateJSONPayload(*in.PerfMetricsJSON, preview.MaxArtifactJSONBytes)
		if err != nil {
			return out, "invalid perfMetricsJson: " + err.Error()
		}
		out.PerfMetricsJSON = cleanJSON
	}
	if in.SampleResponseJSON != nil {
		cleanJSON, err := preview.ValidateJSONPayload(*in.SampleResponseJSON, preview.MaxArtifactJSONBytes)
		if err != nil {
			return out, "invalid sampleResponseJson: " + err.Error()
		}
		out.SampleResponseJSON = cleanJSON
	}
	return out, ""
}

// RotateRepoCIWebhookSecret generates and seals a new 32-byte HMAC CI webhook secret for a repository, returning it once.
func (s *Server) RotateRepoCIWebhookSecret(ctx context.Context, request RotateRepoCIWebhookSecretRequestObject) (RotateRepoCIWebhookSecretResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return RotateRepoCIWebhookSecret401JSONResponse(errBody), nil
		}
		return RotateRepoCIWebhookSecret503JSONResponse(errBody), nil
	}

	teamID := request.TeamId.String()
	_, aclStatus, aclErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/code", acl.ActionManage)
	if aclStatus == http.StatusServiceUnavailable {
		return RotateRepoCIWebhookSecret503JSONResponse(aclErr), nil
	}
	if aclStatus != http.StatusOK {
		_, govStatus, govErr := s.authorizeTeamAction(ctx, teamID, user.ID, "/team/governance", acl.ActionManage)
		if govStatus == http.StatusServiceUnavailable {
			return RotateRepoCIWebhookSecret503JSONResponse(govErr), nil
		}
		if govStatus != http.StatusOK {
			return RotateRepoCIWebhookSecret403JSONResponse(govErr), nil
		}
	}
	if capStatus, capErr := s.requireTeamCapability(ctx, teamID, "preview_artifacts"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return RotateRepoCIWebhookSecret503JSONResponse(capErr), nil
		}
		return RotateRepoCIWebhookSecret403JSONResponse(capErr), nil
	}

	if s.sealer == nil {
		return RotateRepoCIWebhookSecret503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "master encryption key not configured",
		}, nil
	}

	repoID := request.RepoId.String()
	if _, err := s.repo.GetGitRepository(ctx, teamID, repoID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return RotateRepoCIWebhookSecret404JSONResponse{
				Code:    NOTFOUND,
				Message: "repository not found",
			}, nil
		}
		return RotateRepoCIWebhookSecret503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return RotateRepoCIWebhookSecret503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "failed to generate CI webhook secret",
		}, nil
	}
	rawSecret := hex.EncodeToString(rawBytes)
	sealedSecret, err := s.sealer.Seal(rawSecret)
	if err != nil {
		return RotateRepoCIWebhookSecret503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "failed to seal CI webhook secret",
		}, nil
	}

	updated, err := s.repo.SetGitRepositoryCIWebhookSecret(ctx, teamID, repoID, sealedSecret)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return RotateRepoCIWebhookSecret404JSONResponse{
				Code:    NOTFOUND,
				Message: "repository not found",
			}, nil
		}
		return RotateRepoCIWebhookSecret503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return RotateRepoCIWebhookSecret200JSONResponse{
		RepoId:             parseOpenAPIUUID(updated.ID),
		CiWebhookSecret:    rawSecret,
		HasCiWebhookSecret: updated.EncryptedCIWebhookSecret != "",
	}, nil
}

func ciWebhookAuthMiddleware(srv *Server) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isCIWebhookRequest(r) {
				next.ServeHTTP(w, r)
				return
			}

			rawRepoID := strings.TrimSpace(r.Header.Get("X-Hymn-Repo-Id"))
			parsedRepoID, uuidErr := uuid.Parse(rawRepoID)
			if rawRepoID == "" || uuidErr != nil {
				writeAPIError(w, http.StatusUnauthorized, UNAUTHENTICATED, "missing or invalid X-Hymn-Repo-Id header")
				return
			}

			sigHeader := strings.TrimSpace(r.Header.Get("X-Hymn-Signature-256"))
			if !strings.HasPrefix(sigHeader, "sha256=") {
				writeAPIError(w, http.StatusUnauthorized, UNAUTHENTICATED, "missing or malformed X-Hymn-Signature-256 header")
				return
			}
			providedSig, hexErr := hex.DecodeString(strings.TrimPrefix(sigHeader, "sha256="))
			if hexErr != nil || len(providedSig) != sha256.Size {
				writeAPIError(w, http.StatusUnauthorized, UNAUTHENTICATED, "malformed X-Hymn-Signature-256 hex digest")
				return
			}

			if srv.sealer == nil || srv.repo == nil {
				writeAPIError(w, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "CI webhook authentication source unavailable")
				return
			}

			rawBody, readErr := io.ReadAll(io.LimitReader(r.Body, maxCIWebhookBytes+1))
			if readErr != nil {
				writeAPIError(w, http.StatusBadRequest, INVALIDARGUMENT, "failed to read request body")
				return
			}
			if int64(len(rawBody)) > maxCIWebhookBytes {
				writeAPIError(w, http.StatusBadRequest, INVALIDARGUMENT, "request body exceeds maximum size")
				return
			}

			repoRec, err := srv.repo.GetGitRepositoryByID(r.Context(), parsedRepoID.String())
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					writeAPIError(w, http.StatusUnauthorized, UNAUTHENTICATED, "repository not found or CI webhook unauthorized")
					return
				}
				writeAPIError(w, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "database unavailable")
				return
			}
			if repoRec.EncryptedCIWebhookSecret == "" {
				writeAPIError(w, http.StatusUnauthorized, UNAUTHENTICATED, "CI webhook secret is not configured for repository")
				return
			}

			secret, openErr := srv.sealer.Open(repoRec.EncryptedCIWebhookSecret)
			if openErr != nil {
				writeAPIError(w, http.StatusServiceUnavailable, SOURCEUNAVAILABLE, "failed to unseal CI webhook secret")
				return
			}

			mac := hmac.New(sha256.New, []byte(secret))
			_, _ = mac.Write(rawBody)
			expectedSig := mac.Sum(nil)
			if !hmac.Equal(providedSig, expectedSig) {
				writeAPIError(w, http.StatusForbidden, ACLDENIED, "invalid CI webhook signature")
				return
			}

			r.Body = io.NopCloser(bytes.NewReader(rawBody))
			ctx := context.WithValue(r.Context(), ctxCIWebhookRepoKey, repoRec)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// IngestCIArtifact records a mobile, desktop, web, or api PreviewArtifact authenticated via HMAC-SHA256.
func (s *Server) IngestCIArtifact(ctx context.Context, request IngestCIArtifactRequestObject) (IngestCIArtifactResponseObject, error) {
	repoRec, ok := ctx.Value(ctxCIWebhookRepoKey).(store.GitRepoRecord)
	if !ok || repoRec.ID == "" {
		return IngestCIArtifact401JSONResponse{
			Code:    UNAUTHENTICATED,
			Message: "CI webhook authentication required",
		}, nil
	}

	if capStatus, capErr := s.requireTeamCapability(ctx, repoRec.TeamID, "preview_artifacts"); capStatus != http.StatusOK {
		if capStatus == http.StatusServiceUnavailable {
			return IngestCIArtifact503JSONResponse(capErr), nil
		}
		return IngestCIArtifact403JSONResponse(capErr), nil
	}

	if request.Body == nil || !request.Body.ArtifactType.Valid() || !request.Body.Status.Valid() {
		return IngestCIArtifact400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "valid artifactType and status are required",
		}, nil
	}

	branchName := strings.TrimSpace(request.Body.BranchName)
	if branchErr := gitadapter.ValidateBranchName(branchName); branchErr != nil {
		return IngestCIArtifact400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "invalid branchName",
		}, nil
	}

	validated, valErr := validateArtifactFields(artifactFieldInput{
		PreviewURL:          request.Body.PreviewUrl,
		ScreenshotURL:       request.Body.ScreenshotUrl,
		CommitSHA:           request.Body.CommitSha,
		Platform:            request.Body.Platform,
		Screenshots:         request.Body.Screenshots,
		PixelDiffHeatmapURL: request.Body.PixelDiffHeatmapUrl,
		RecordingURL:        request.Body.RecordingUrl,
		InstallBinaryURL:    request.Body.InstallBinaryUrl,
		OpenAPIDiffJSON:     request.Body.OpenapiDiffJson,
		PerfMetricsJSON:     request.Body.PerfMetricsJson,
		SampleResponseJSON:  request.Body.SampleResponseJson,
	})
	if valErr != "" {
		return IngestCIArtifact400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: valErr,
		}, nil
	}

	var targetCand store.ArenaCandidateRecord
	if request.Body.TopicId != nil {
		topic, topicErr := s.repo.GetArenaTopic(ctx, repoRec.TeamID, request.Body.TopicId.String())
		if topicErr != nil {
			if errors.Is(topicErr, store.ErrNotFound) {
				return IngestCIArtifact404JSONResponse{
					Code:    NOTFOUND,
					Message: "matching open topic not found",
				}, nil
			}
			return IngestCIArtifact503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}, nil
		}
		if topic.Status != string(ArenaTopicStatusOpen) || (topic.RepoID != "" && topic.RepoID != repoRec.ID) {
			return IngestCIArtifact404JSONResponse{
				Code:    NOTFOUND,
				Message: "matching open topic not found for repository",
			}, nil
		}

		cand, candErr := s.repo.GetArenaCandidateByTopicAndBranch(ctx, repoRec.TeamID, topic.ID, branchName)
		if candErr != nil {
			if !errors.Is(candErr, store.ErrNotFound) {
				return IngestCIArtifact503JSONResponse{
					Code:    SOURCEUNAVAILABLE,
					Message: "database unavailable",
				}, nil
			}
			label := branchName
			if request.Body.Label != nil && strings.TrimSpace(*request.Body.Label) != "" {
				label = strings.TrimSpace(*request.Body.Label)
				if len(label) > 100 {
					label = label[:100]
				}
			}
			slug, slugErr := preview.GeneratePreviewSlug()
			if slugErr != nil {
				return IngestCIArtifact503JSONResponse{
					Code:    SOURCEUNAVAILABLE,
					Message: "failed to generate preview slug",
				}, nil
			}
			createdCand, createErr := s.repo.CreateArenaCandidate(ctx, store.CreateArenaCandidateParams{
				TeamID:           repoRec.TeamID,
				TopicID:          topic.ID,
				MemberID:         topic.CreatedByMemberID,
				BranchName:       branchName,
				Label:            label,
				PreviewRouteSlug: slug,
				Status:           string(ArenaCandidateStatusExploring),
			})
			if createErr != nil {
				return IngestCIArtifact503JSONResponse{
					Code:    SOURCEUNAVAILABLE,
					Message: "database unavailable",
				}, nil
			}
			targetCand = createdCand
		} else {
			if cand.Status == string(ArenaCandidateStatusEliminated) {
				return IngestCIArtifact409JSONResponse{
					Code:    CONFLICT,
					Message: "cannot ingest artifact for eliminated candidate",
				}, nil
			}
			targetCand = cand
		}
	} else {
		matches, matchErr := s.repo.FindOpenArenaCandidatesByBranch(ctx, repoRec.TeamID, branchName)
		if matchErr != nil {
			return IngestCIArtifact503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}, nil
		}
		found := false
		for _, m := range matches {
			if m.TopicRepoID != "" && m.TopicRepoID != repoRec.ID {
				continue
			}
			targetCand = m.Candidate
			found = true
			break
		}
		if !found {
			return IngestCIArtifact404JSONResponse{
				Code:    NOTFOUND,
				Message: "no matching candidate found in open topics for branch",
			}, nil
		}
	}

	created, err := s.repo.CreatePreviewArtifact(ctx, store.CreatePreviewArtifactParams{
		TeamID:              repoRec.TeamID,
		CandidateID:         targetCand.ID,
		ArtifactType:        string(request.Body.ArtifactType),
		Status:              string(request.Body.Status),
		PreviewURL:          validated.PreviewURL,
		ScreenshotURL:       validated.ScreenshotURL,
		CommitSHA:           validated.CommitSHA,
		Platform:            validated.Platform,
		ScreenshotsJSON:     validated.ScreenshotsJSON,
		PixelDiffHeatmapURL: validated.PixelDiffHeatmapURL,
		RecordingURL:        validated.RecordingURL,
		InstallBinaryURL:    validated.InstallBinaryURL,
		OpenAPIDiffJSON:     validated.OpenAPIDiffJSON,
		PerfMetricsJSON:     validated.PerfMetricsJSON,
		SampleResponseJSON:  validated.SampleResponseJSON,
		CreatedByMemberID:   targetCand.MemberID,
	})
	if err != nil {
		return IngestCIArtifact503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}
	return IngestCIArtifact201JSONResponse(toAPIPreviewArtifact(created)), nil
}
