package auth

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

func TestCanceledLoginDoesNotCreateSession(t *testing.T) {
	base := context.Background()
	store, err := storage.Open(base, filepath.Join(t.TempDir(), "canceled-login.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	password := "flood-response-password"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	_, err = store.Queries().CreateUser(base, domain.User{Username: "cancel-operator", PasswordHash: hash, DisplayName: "Cancel Operator", Role: domain.RoleOperator, Active: true, CreatedAt: authNow, UpdatedAt: authNow})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	ctx, cancel := context.WithCancel(base)
	cancel()
	service := New(store, clock.Fixed{Time: authNow}, time.Hour)
	result, err := service.Login(ctx, "cancel-operator", password)
	if err == nil {
		t.Errorf("canceled Login unexpectedly succeeded with token %q", result.Token)
	}
	if result.Token != "" {
		if session, _, lookupErr := store.Queries().SessionWithUserByHash(base, TokenHash(result.Token)); lookupErr == nil {
			t.Errorf("canceled login persisted active session: %#v", session)
		}
	}
	if apperror.CodeOf(err) != "request_canceled" {
		t.Errorf("canceled Login error = %v", err)
	}
}
