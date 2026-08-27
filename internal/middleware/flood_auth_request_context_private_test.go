package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/auth"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

func TestCanceledRequestDoesNotAuthenticateWithDetachedContext(t *testing.T) {
	now := time.Date(2026, 8, 27, 16, 0, 0, 0, time.UTC)
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "auth-context.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	user, err := store.Queries().CreateUser(context.Background(), domain.User{Username: "context-user", PasswordHash: "hash", DisplayName: "Context User", Role: domain.RoleOperator, Active: true, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token := "active-canceled-request-token"
	_, err = store.Queries().CreateSession(context.Background(), domain.Session{UserID: user.ID, TokenHash: auth.TokenHash(token), ExpiresAt: now.Add(time.Hour), CreatedAt: now, LastSeen: now})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	authService := auth.New(store, clock.Fixed{Time: now}, time.Hour)
	called := false
	handler := Authenticate(authService, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		called = true
		writer.WriteHeader(http.StatusNoContent)
	}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/incidents", nil).WithContext(ctx)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)
	if called {
		t.Fatal("canceled request reached protected handler")
	}
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}
