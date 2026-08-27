package worker

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

func TestCanceledMaintenanceSweepLeavesCleanupStateUntouched(t *testing.T) {
	setupCtx := context.Background()
	now := time.Date(2026, 8, 27, 17, 0, 0, 0, time.UTC)
	store, err := storage.Open(setupCtx, filepath.Join(t.TempDir(), "canceled-maintenance.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	user, err := store.Queries().CreateUser(setupCtx, domain.User{
		Username: "maintenance-owner", PasswordHash: "unused-test-password-hash", DisplayName: "Maintenance Owner",
		Role: domain.RoleCommander, Active: true, CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	_, err = store.Queries().CreateSession(setupCtx, domain.Session{
		UserID: user.ID, TokenHash: "expired-maintenance-session", ExpiresAt: now.Add(-time.Minute),
		CreatedAt: now.Add(-2 * time.Hour), LastSeen: now.Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	_, err = store.Queries().CreateIdempotency(setupCtx, domain.IdempotencyRecord{
		ActorID: user.ID, Key: "expired-maintenance-key", Method: "POST", Path: "/api/v1/readings",
		RequestHash: "maintenance-request-hash", StatusCode: 201, Response: json.RawMessage(`{"accepted":true}`),
		ExpiresAt: now.Add(-time.Minute), CreatedAt: now.Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("CreateIdempotency: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	sweeper := NewMaintenance(store, clock.Fixed{Time: now}, logger, time.Minute, 20)
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sweeper.Sweep(canceledCtx); apperror.CodeOf(err) != "request_canceled" {
		t.Errorf("Sweep error code = %q, err=%v", apperror.CodeOf(err), err)
	}

	storedSession, storedUser, err := store.Queries().SessionWithUserByHash(setupCtx, "expired-maintenance-session")
	if err != nil {
		t.Errorf("expired session was deleted after cancellation: %v", err)
	} else if storedSession.UserID != user.ID || storedUser.ID != user.ID {
		t.Errorf("stored session/user = %#v / %#v", storedSession, storedUser)
	}
	storedKey, err := store.Queries().IdempotencyByActorKey(setupCtx, user.ID, "expired-maintenance-key")
	if err != nil {
		t.Errorf("expired idempotency record was deleted after cancellation: %v", err)
	} else if storedKey.RequestHash != "maintenance-request-hash" {
		t.Errorf("stored idempotency record = %#v", storedKey)
	}
}
