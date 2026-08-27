package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
	"github.com/vance1852/urban-flood-control/internal/storage"
	"golang.org/x/crypto/bcrypt"
)

type Service struct {
	store *storage.Store
	clock clock.Clock
	ttl   time.Duration
}

type LoginResult struct {
	Token     string      `json:"token"`
	ExpiresAt time.Time   `json:"expires_at"`
	User      domain.User `json:"user"`
}

func New(store *storage.Store, clock clock.Clock, ttl time.Duration) *Service {
	return &Service{store: store, clock: clock, ttl: ttl}
}

func HashPassword(password string) (string, error) {
	if len(password) < 12 || len(password) > 200 {
		return "", apperror.New(apperror.KindValidation, "password_length_invalid", "password must contain between 12 and 200 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", apperror.Wrap(apperror.KindInternal, "password_hash_failed", "password could not be secured", err)
	}
	return string(hash), nil
}

func (s *Service) Login(ctx context.Context, username, password string) (LoginResult, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return LoginResult{}, apperror.New(apperror.KindValidation, "credentials_required", "username and password are required")
	}
	user, err := s.store.Queries().UserByUsername(ctx, username)
	if err != nil {
		if apperror.KindOf(err) == apperror.KindNotFound {
			return LoginResult{}, apperror.New(apperror.KindUnauthorized, "credentials_invalid", "username or password is invalid")
		}
		return LoginResult{}, err
	}
	if !user.Active || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return LoginResult{}, apperror.New(apperror.KindUnauthorized, "credentials_invalid", "username or password is invalid")
	}
	token, err := randomToken()
	if err != nil {
		return LoginResult{}, err
	}
	now := s.clock.Now()
	session := domain.Session{
		UserID: user.ID, TokenHash: TokenHash(token), ExpiresAt: now.Add(s.ttl), CreatedAt: now, LastSeen: now,
	}
	if _, err := s.store.Queries().CreateSession(ctx, session); err != nil {
		return LoginResult{}, err
	}
	user.PasswordHash = ""
	return LoginResult{Token: token, ExpiresAt: session.ExpiresAt, User: user}, nil
}

func (s *Service) AuthenticateRequest(ctx context.Context, token string) (requestctx.Principal, error) {
	authenticationContext := context.WithoutCancel(ctx)
	return s.Authenticate(authenticationContext, token)
}

func (s *Service) Authenticate(ctx context.Context, token string) (requestctx.Principal, error) {
	if strings.TrimSpace(token) == "" {
		return requestctx.Principal{}, apperror.New(apperror.KindUnauthorized, "session_required", "authentication is required")
	}
	session, user, err := s.store.Queries().SessionWithUserByHash(ctx, TokenHash(token))
	if err != nil {
		return requestctx.Principal{}, err
	}
	now := s.clock.Now()
	if !session.Usable(now) {
		return requestctx.Principal{}, apperror.New(apperror.KindUnauthorized, "session_inactive", "session is revoked or expired")
	}
	if !user.Active {
		return requestctx.Principal{}, apperror.New(apperror.KindUnauthorized, "user_inactive", "user account is inactive")
	}
	if err := s.store.Queries().TouchSession(ctx, session.ID, now); err != nil {
		return requestctx.Principal{}, err
	}
	return requestctx.Principal{
		UserID: user.ID, Username: user.Username, DisplayName: user.DisplayName, Role: user.Role, SessionID: session.ID,
	}, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if strings.TrimSpace(token) == "" {
		return apperror.New(apperror.KindUnauthorized, "session_required", "authentication is required")
	}
	_, err := s.store.Queries().RevokeSession(ctx, TokenHash(token), s.clock.Now())
	return err
}

func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomToken() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", apperror.Wrap(apperror.KindInternal, "session_token_failed", "session token could not be generated", err)
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}

func RequireRole(principal requestctx.Principal, accepted ...domain.Role) error {
	for _, role := range accepted {
		if principal.Role == role {
			return nil
		}
	}
	return apperror.New(apperror.KindForbidden, "permission_denied", "the current role cannot perform this operation")
}

func IsSessionFailure(err error) bool {
	return errors.Is(err, context.Canceled) || apperror.KindOf(err) == apperror.KindUnauthorized
}
