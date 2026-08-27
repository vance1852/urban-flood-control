package service

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

func TestTelemetryIdempotencyKeysAreIsolatedByActor(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "actor-idempotency.db")
	store, err := storage.Open(ctx, databasePath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	raw, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("open inspection database: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	now := time.Date(2026, 8, 27, 16, 0, 0, 0, time.UTC)
	operatorA, err := store.Queries().CreateUser(ctx, domain.User{
		Username: "operator-a", PasswordHash: "hash", DisplayName: "Operator A",
		Role: domain.RoleOperator, Active: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create operator-a: %v", err)
	}
	operatorB, err := store.Queries().CreateUser(ctx, domain.User{
		Username: "operator-b", PasswordHash: "hash", DisplayName: "Operator B",
		Role: domain.RoleOperator, Active: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create operator-b: %v", err)
	}
	catchment, err := store.Queries().CreateCatchment(ctx, domain.Catchment{
		Code: "ACTOR_SCOPE", Name: "Actor scope basin", AreaSquareKM: 3,
		WarningDepthMM: 300, CriticalDepthMM: 500, Timezone: "Asia/Shanghai",
		Active: true, Version: 1, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create catchment: %v", err)
	}
	sensor, err := store.Queries().CreateSensor(ctx, domain.Sensor{
		CatchmentID: catchment.ID, Code: "ACTOR_DEPTH", Name: "Actor scope sensor",
		Kind: domain.SensorWaterDepth, Unit: "mm", Active: true, Version: 1,
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create sensor: %v", err)
	}

	principalContext := func(user domain.User, requestID string) context.Context {
		value := requestctx.WithRequestID(ctx, requestID)
		return requestctx.WithPrincipal(value, requestctx.Principal{
			UserID: user.ID, Username: user.Username, DisplayName: user.DisplayName, Role: user.Role,
		})
	}
	svc := New(store, clock.Fixed{Time: now})
	sharedKey := "terminal-generated-key-17"
	first, firstErr := svc.IngestReading(principalContext(operatorA, "req-operator-a"), IngestReadingInput{
		SensorCode: sensor.Code, Sequence: 1, Value: 120, Quality: "good",
		ObservedAt: now, IdempotencyKey: sharedKey,
	})
	second, secondErr := svc.IngestReading(principalContext(operatorB, "req-operator-b"), IngestReadingInput{
		SensorCode: sensor.Code, Sequence: 2, Value: 160, Quality: "good",
		ObservedAt: now, IdempotencyKey: sharedKey,
	})
	var keyRows, distinctActors int
	if err := raw.QueryRowContext(ctx, `
		SELECT COUNT(*), COUNT(DISTINCT actor_id)
		FROM idempotency_keys WHERE key = ?`, sharedKey).Scan(&keyRows, &distinctActors); err != nil {
		t.Fatalf("inspect idempotency ownership: %v", err)
	}
	if firstErr != nil || secondErr != nil || apperror.CodeOf(secondErr) != "" ||
		first.Reading.Sequence != 1 || second.Reading.Sequence != 2 || keyRows != 2 || distinctActors != 2 {
		t.Fatalf("idempotency key crossed actor boundary: first=%#v firstErr=%v second=%#v secondErr=%v rows=%d actors=%d",
			first, firstErr, second, secondErr, keyRows, distinctActors)
	}
}
