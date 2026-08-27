package worker

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
	_ "modernc.org/sqlite"
)

func TestMaintenanceCleanupRollsBackWhenSecondDeleteFails(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "maintenance.db")
	store, err := storage.Open(ctx, databasePath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	raw, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	user, err := store.Queries().CreateUser(ctx, domain.User{Username: "cleanup-user", PasswordHash: "hash", DisplayName: "Cleanup User", Role: domain.RoleOperator, Active: true, CreatedAt: workerNow.Add(-time.Hour), UpdatedAt: workerNow.Add(-time.Hour)})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	_, err = store.Queries().CreateSession(ctx, domain.Session{UserID: user.ID, TokenHash: "expired-cleanup-token", ExpiresAt: workerNow.Add(-time.Minute), CreatedAt: workerNow.Add(-time.Hour), LastSeen: workerNow.Add(-time.Hour)})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	_, err = store.Queries().CreateIdempotency(ctx, domain.IdempotencyRecord{ActorID: user.ID, Key: "expired-cleanup-key", Method: "POST", Path: "/cleanup", RequestHash: "hash", StatusCode: 201, Response: []byte(`{"ok":true}`), ExpiresAt: workerNow.Add(-time.Minute), CreatedAt: workerNow.Add(-time.Hour)})
	if err != nil {
		t.Fatalf("CreateIdempotency: %v", err)
	}
	if _, err := raw.ExecContext(ctx, `CREATE TRIGGER reject_expired_key_delete BEFORE DELETE ON idempotency_keys BEGIN SELECT RAISE(FAIL, 'forced idempotency cleanup failure'); END`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}

	maintenance := NewMaintenance(store, clock.Fixed{Time: workerNow}, testLogger(), time.Minute, 10)
	if err := maintenance.Sweep(ctx); err == nil {
		t.Fatal("Sweep succeeded despite forced second delete failure")
	}
	if _, _, err := store.Queries().SessionWithUserByHash(ctx, "expired-cleanup-token"); err != nil {
		t.Errorf("failed sweep did not roll back expired session deletion: %v", err)
	}
	if _, err := store.Queries().IdempotencyByActorKey(ctx, user.ID, "expired-cleanup-key"); err != nil {
		t.Errorf("failed sweep unexpectedly removed idempotency record: %v", err)
	}
}
