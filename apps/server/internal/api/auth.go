package api

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/auth"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

const sessionCookieName = "hymn_session"

type contextKey int

const (
	ctxSessionTokenKey contextKey = iota
	ctxBearerTokenKey
	ctxRequestSecureKey
)

// SessionMiddleware extracts the session token and transport security flag into context.
func SessionMiddleware() StrictMiddlewareFunc {
	return func(next StrictHandlerFunc, _ string) StrictHandlerFunc {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			token := extractSessionToken(r)
			bearer := extractBearerToken(r)
			secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
			ctx = context.WithValue(ctx, ctxSessionTokenKey, token)
			ctx = context.WithValue(ctx, ctxBearerTokenKey, bearer)
			ctx = context.WithValue(ctx, ctxRequestSecureKey, secure)
			return next(ctx, w, r, request)
		}
	}
}

func extractBearerToken(r *http.Request) string {
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	return ""
}

func bearerTokenFromContext(ctx context.Context) string {
	token, _ := ctx.Value(ctxBearerTokenKey).(string)
	return token
}

func extractSessionToken(r *http.Request) string {
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		if trimmed := strings.TrimSpace(cookie.Value); trimmed != "" {
			return trimmed
		}
	}

	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}

	return ""
}

func sessionTokenFromContext(ctx context.Context) string {
	token, _ := ctx.Value(ctxSessionTokenKey).(string)
	return token
}

func requestSecureFromContext(ctx context.Context) bool {
	secure, _ := ctx.Value(ctxRequestSecureKey).(bool)
	return secure
}

func buildSessionCookie(rawToken string, maxAgeSeconds int, secure bool) string {
	cookie := &http.Cookie{
		Name:     sessionCookieName,
		Value:    rawToken,
		Path:     "/",
		MaxAge:   maxAgeSeconds,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
	return cookie.String()
}

func (s *Server) authenticate(ctx context.Context) (store.UserRecord, int, Error) {
	if s.repo == nil {
		return store.UserRecord{}, http.StatusServiceUnavailable, Error{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}
	}

	rawToken := sessionTokenFromContext(ctx)
	if rawToken == "" {
		return store.UserRecord{}, http.StatusUnauthorized, Error{
			Code:    UNAUTHENTICATED,
			Message: "authentication required",
		}
	}

	user, err := s.repo.GetSessionUser(ctx, auth.HashSessionToken(rawToken))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.UserRecord{}, http.StatusUnauthorized, Error{
				Code:    UNAUTHENTICATED,
				Message: "invalid or expired session",
			}
		}
		return store.UserRecord{}, http.StatusServiceUnavailable, Error{
			Code:    SOURCEUNAVAILABLE,
			Message: "failed to verify session",
		}
	}

	return user, http.StatusOK, Error{}
}

// GetAuthConfig returns registration mode and first-user bootstrap status.
func (s *Server) GetAuthConfig(ctx context.Context, _ GetAuthConfigRequestObject) (GetAuthConfigResponseObject, error) {
	if s.repo == nil {
		return GetAuthConfig200JSONResponse{
			RegistrationMode:  RegistrationMode(s.registrationMode),
			BootstrapRequired: false,
			DbAvailable:       false,
		}, nil
	}

	userCount, err := s.repo.CountUsers(ctx)
	if err != nil {
		return GetAuthConfig200JSONResponse{
			RegistrationMode:  RegistrationMode(s.registrationMode),
			BootstrapRequired: false,
			DbAvailable:       false,
		}, nil
	}

	return GetAuthConfig200JSONResponse{
		RegistrationMode:  RegistrationMode(s.registrationMode),
		BootstrapRequired: userCount == 0,
		DbAvailable:       true,
	}, nil
}

// Register creates a new user account, honors HYMN_REGISTRATION_MODE, and establishes a session.
func (s *Server) Register(ctx context.Context, request RegisterRequestObject) (RegisterResponseObject, error) {
	if s.repo == nil {
		return Register503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}
	if request.Body == nil {
		return Register400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "request body is required",
		}, nil
	}

	email, err := normalizeAndValidateEmail(request.Body.Email)
	if err != nil {
		return Register400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: err.Error(),
		}, nil
	}

	displayName := strings.TrimSpace(request.Body.DisplayName)
	if len(displayName) == 0 || len(displayName) > 80 {
		return Register400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "displayName must be between 1 and 80 characters",
		}, nil
	}

	if len(request.Body.Password) < 8 || len(request.Body.Password) > 128 {
		return Register400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "password must be between 8 and 128 characters",
		}, nil
	}

	inviteCode := ""
	if request.Body.InviteCode != nil {
		inviteCode = strings.ToUpper(strings.TrimSpace(*request.Body.InviteCode))
	}

	if s.registrationMode == config.RegistrationInviteOnly && inviteCode == "" {
		userCount, countErr := s.repo.CountUsers(ctx)
		if countErr != nil {
			return Register503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}, nil
		}
		if userCount > 0 {
			return Register403JSONResponse{
				Code:    ACLDENIED,
				Message: "registration requires a valid invite code",
			}, nil
		}
	}

	passwordHash, err := auth.HashPassword(request.Body.Password)
	if err != nil {
		return Register400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "invalid password",
		}, nil
	}

	user, err := s.repo.RegisterUser(ctx, store.RegisterUserParams{
		Email:                     email,
		DisplayName:               displayName,
		PasswordHash:              passwordHash,
		InviteCode:                inviteCode,
		RequireInviteIfUsersExist: s.registrationMode == config.RegistrationInviteOnly,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrConflict):
			return Register409JSONResponse{
				Code:    CONFLICT,
				Message: "an account with this email already exists",
			}, nil
		case errors.Is(err, store.ErrInvalidInvite):
			if inviteCode == "" {
				return Register403JSONResponse{
					Code:    ACLDENIED,
					Message: "registration requires a valid invite code",
				}, nil
			}
			return Register400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invite code is expired, revoked, or exhausted",
			}, nil
		case errors.Is(err, store.ErrNotFound):
			return Register400JSONResponse{
				Code:    INVALIDARGUMENT,
				Message: "invite code not found",
			}, nil
		default:
			return Register503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}, nil
		}
	}

	rawToken, tokenHash, err := auth.GenerateSessionToken()
	if err != nil {
		return Register503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "failed to create session",
		}, nil
	}

	expiresAt := time.Now().UTC().Add(s.sessionTTL)
	if err := s.repo.CreateSession(ctx, user.ID, tokenHash, expiresAt); err != nil {
		return Register503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "failed to persist session",
		}, nil
	}

	teams, err := s.repo.ListTeamsForUser(ctx, user.ID)
	if err != nil {
		return Register503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}
	if s.aclEngine != nil {
		for _, t := range teams {
			s.aclEngine.InvalidateTeam(t.ID)
		}
	}

	cookie := buildSessionCookie(rawToken, int(s.sessionTTL.Seconds()), requestSecureFromContext(ctx))
	return Register201JSONResponse{
		Body: AuthSessionResponse{
			User:  toAPIUser(user),
			Teams: toAPITeamList(teams),
		},
		Headers: Register201ResponseHeaders{
			SetCookie: cookie,
		},
	}, nil
}

// Login authenticates an existing user and establishes a session cookie.
func (s *Server) Login(ctx context.Context, request LoginRequestObject) (LoginResponseObject, error) {
	if s.repo == nil {
		return Login503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}
	if request.Body == nil {
		return Login400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "request body is required",
		}, nil
	}

	email, err := normalizeAndValidateEmail(request.Body.Email)
	if err != nil {
		return Login400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: err.Error(),
		}, nil
	}
	if request.Body.Password == "" {
		return Login400JSONResponse{
			Code:    INVALIDARGUMENT,
			Message: "password is required",
		}, nil
	}

	user, err := s.repo.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Login401JSONResponse{
				Code:    UNAUTHENTICATED,
				Message: "invalid email or password",
			}, nil
		}
		return Login503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	if !auth.VerifyPassword(request.Body.Password, user.PasswordHash) {
		return Login401JSONResponse{
			Code:    UNAUTHENTICATED,
			Message: "invalid email or password",
		}, nil
	}

	rawToken, tokenHash, err := auth.GenerateSessionToken()
	if err != nil {
		return Login503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "failed to create session",
		}, nil
	}

	expiresAt := time.Now().UTC().Add(s.sessionTTL)
	if err := s.repo.CreateSession(ctx, user.ID, tokenHash, expiresAt); err != nil {
		return Login503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "failed to persist session",
		}, nil
	}

	teams, err := s.repo.ListTeamsForUser(ctx, user.ID)
	if err != nil {
		return Login503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	cookie := buildSessionCookie(rawToken, int(s.sessionTTL.Seconds()), requestSecureFromContext(ctx))
	return Login200JSONResponse{
		Body: AuthSessionResponse{
			User:  toAPIUser(user),
			Teams: toAPITeamList(teams),
		},
		Headers: Login200ResponseHeaders{
			SetCookie: cookie,
		},
	}, nil
}

// Logout terminates the current session and clears the session cookie.
func (s *Server) Logout(ctx context.Context, _ LogoutRequestObject) (LogoutResponseObject, error) {
	if s.repo == nil {
		return Logout503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	rawToken := sessionTokenFromContext(ctx)
	if rawToken != "" {
		if err := s.repo.DeleteSession(ctx, auth.HashSessionToken(rawToken)); err != nil {
			return Logout503JSONResponse{
				Code:    SOURCEUNAVAILABLE,
				Message: "database unavailable",
			}, nil
		}
	}

	cookie := buildSessionCookie("", -1, requestSecureFromContext(ctx))
	return Logout204Response{
		Headers: Logout204ResponseHeaders{
			SetCookie: cookie,
		},
	}, nil
}

// GetMe returns the authenticated user and all joined team spaces.
func (s *Server) GetMe(ctx context.Context, _ GetMeRequestObject) (GetMeResponseObject, error) {
	user, status, errBody := s.authenticate(ctx)
	if status != http.StatusOK {
		if status == http.StatusUnauthorized {
			return GetMe401JSONResponse(errBody), nil
		}
		return GetMe503JSONResponse(errBody), nil
	}

	teams, err := s.repo.ListTeamsForUser(ctx, user.ID)
	if err != nil {
		return GetMe503JSONResponse{
			Code:    SOURCEUNAVAILABLE,
			Message: "database unavailable",
		}, nil
	}

	return GetMe200JSONResponse{
		User:  toAPIUser(user),
		Teams: toAPITeamList(teams),
	}, nil
}

func normalizeAndValidateEmail(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n") {
		return "", errors.New("valid email address is required")
	}
	parsed, err := mail.ParseAddress(trimmed)
	if err != nil || parsed.Address != trimmed || !strings.Contains(parsed.Address, "@") {
		return "", errors.New("valid email address is required")
	}
	return trimmed, nil
}
