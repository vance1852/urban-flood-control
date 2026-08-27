package auth

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

var authNow = time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)

func authStore(t *testing.T) (*storage.Store, domain.User) {
	t.Helper()
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	hash, err := HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	user, err := store.Queries().CreateUser(context.Background(), domain.User{
		Username: "operator", PasswordHash: hash, DisplayName: "Flood Operator", Role: domain.RoleOperator,
		Active: true, CreatedAt: authNow, UpdatedAt: authNow,
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return store, user
}

func TestLoginAuthenticateAndLogoutLifecycle(t *testing.T) {
	store, user := authStore(t)
	service := New(store, clock.Fixed{Time: authNow}, 2*time.Hour)
	login, err := service.Login(context.Background(), " OPERATOR ", "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if login.Token == "" || len(login.Token) < 40 {
		t.Fatalf("token is missing or too short: %q", login.Token)
	}
	if login.ExpiresAt != authNow.Add(2*time.Hour) {
		t.Fatalf("expires_at = %v", login.ExpiresAt)
	}
	if login.User.ID != user.ID || login.User.PasswordHash != "" {
		t.Fatalf("login user = %#v", login.User)
	}
	principal, err := service.Authenticate(context.Background(), login.Token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if principal.UserID != user.ID || principal.Role != domain.RoleOperator || principal.SessionID == 0 {
		t.Fatalf("principal = %#v", principal)
	}
	if err := service.Logout(context.Background(), login.Token); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	_, err = service.Authenticate(context.Background(), login.Token)
	if apperror.CodeOf(err) != "session_inactive" {
		t.Fatalf("Authenticate after logout = %v", err)
	}
}

func TestExpiredSessionIsRejectedAfterClockAdvances(t *testing.T) {
	store, _ := authStore(t)
	loginService := New(store, clock.Fixed{Time: authNow}, time.Hour)
	login, err := loginService.Login(context.Background(), "operator", "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	expiredService := New(store, clock.Fixed{Time: authNow.Add(time.Hour)}, time.Hour)
	_, err = expiredService.Authenticate(context.Background(), login.Token)
	if apperror.CodeOf(err) != "session_inactive" {
		t.Fatalf("expired Authenticate = %v", err)
	}
}

func TestLoginRejectsInvalidCredentialsWithoutRevealingWhichField(t *testing.T) {
	store, _ := authStore(t)
	service := New(store, clock.Fixed{Time: authNow}, time.Hour)
	tests := []struct {
		name     string
		username string
		password string
	}{
		{"unknown user", "missing", "correct-horse-battery-staple"},
		{"wrong password", "operator", "this-password-is-not-correct"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := service.Login(context.Background(), test.username, test.password)
			if apperror.CodeOf(err) != "credentials_invalid" || apperror.KindOf(err) != apperror.KindUnauthorized {
				t.Fatalf("Login error = %v", err)
			}
		})
	}
}

func TestLoginRejectsInactiveUser(t *testing.T) {
	store, user := authStore(t)
	if _, err := store.Queries().CreateUser(context.Background(), domain.User{
		Username: "inactive", PasswordHash: user.PasswordHash, DisplayName: "Inactive Operator",
		Role: domain.RoleOperator, Active: false, CreatedAt: authNow, UpdatedAt: authNow,
	}); err != nil {
		t.Fatalf("CreateUser inactive: %v", err)
	}
	service := New(store, clock.Fixed{Time: authNow}, time.Hour)
	_, err := service.Login(context.Background(), "inactive", "correct-horse-battery-staple")
	if apperror.CodeOf(err) != "credentials_invalid" {
		t.Fatalf("inactive Login = %v", err)
	}
}

func TestPlainTokenIsNeverStored(t *testing.T) {
	store, _ := authStore(t)
	service := New(store, clock.Fixed{Time: authNow}, time.Hour)
	login, err := service.Login(context.Background(), "operator", "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	session, _, err := store.Queries().SessionWithUserByHash(context.Background(), TokenHash(login.Token))
	if err != nil {
		t.Fatalf("SessionWithUserByHash: %v", err)
	}
	if session.TokenHash == login.Token {
		t.Fatal("plain token was stored")
	}
	if session.TokenHash != TokenHash(login.Token) || len(session.TokenHash) != 64 {
		t.Fatalf("stored hash = %q", session.TokenHash)
	}
	_, _, err = store.Queries().SessionWithUserByHash(context.Background(), login.Token)
	if apperror.CodeOf(err) != "session_invalid" {
		t.Fatalf("plain token lookup = %v", err)
	}
}

func TestPasswordValidationAndRoleAuthorization(t *testing.T) {
	if _, err := HashPassword("too-short"); apperror.CodeOf(err) != "password_length_invalid" {
		t.Fatalf("short password error = %v", err)
	}
	operator := requestctx.Principal{Role: domain.RoleOperator}
	commander := requestctx.Principal{Role: domain.RoleCommander}
	if err := RequireRole(operator, domain.RoleOperator, domain.RoleCommander); err != nil {
		t.Fatalf("operator role rejected: %v", err)
	}
	if err := RequireRole(commander, domain.RoleCommander); err != nil {
		t.Fatalf("commander role rejected: %v", err)
	}
	if err := RequireRole(operator, domain.RoleCommander); apperror.KindOf(err) != apperror.KindForbidden {
		t.Fatalf("operator commander check = %v", err)
	}
}
