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

func TestCanceledReadingBatchDoesNotPersistItems(t *testing.T) {
	base := context.Background()
	databasePath := filepath.Join(t.TempDir(), "canceled-batch.db")
	store, err := storage.Open(base, databasePath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	raw, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("open inspection database: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	now := time.Date(2026, 8, 27, 17, 0, 0, 0, time.UTC)
	operator, err := store.Queries().CreateUser(base, domain.User{
		Username: "batch-operator", PasswordHash: "hash", DisplayName: "Batch Operator",
		Role: domain.RoleOperator, Active: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create operator: %v", err)
	}
	catchment, err := store.Queries().CreateCatchment(base, domain.Catchment{
		Code: "BATCH_CANCEL", Name: "Canceled batch basin", AreaSquareKM: 4,
		WarningDepthMM: 200, CriticalDepthMM: 400, Timezone: "Asia/Shanghai",
		Active: true, Version: 1, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create catchment: %v", err)
	}
	sensor, err := store.Queries().CreateSensor(base, domain.Sensor{
		CatchmentID: catchment.ID, Code: "BATCH_DEPTH", Name: "Batch depth sensor",
		Kind: domain.SensorWaterDepth, Unit: "mm", Active: true, Version: 1,
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create sensor: %v", err)
	}
	principalCtx := requestctx.WithPrincipal(base, requestctx.Principal{
		UserID: operator.ID, Username: operator.Username, DisplayName: operator.DisplayName, Role: operator.Role,
	})
	principalCtx = requestctx.WithRequestID(principalCtx, "req-canceled-batch")
	canceledCtx, cancel := context.WithCancel(principalCtx)
	cancel()
	inputs := []IngestReadingInput{
		{SensorCode: sensor.Code, Sequence: 1, Value: 450, Quality: "good", ObservedAt: now, IdempotencyKey: "canceled-batch-01"},
		{SensorCode: sensor.Code, Sequence: 2, Value: 460, Quality: "good", ObservedAt: now, IdempotencyKey: "canceled-batch-02"},
	}
	svc := New(store, clock.Fixed{Time: now})
	results, batchErr := svc.IngestReadingBatch(canceledCtx, inputs)
	counts := make([]int, 5)
	for index, table := range []string{"sensor_readings", "incidents", "outbox_jobs", "audit_events", "idempotency_keys"} {
		if err := raw.QueryRowContext(base, "SELECT COUNT(*) FROM "+table).Scan(&counts[index]); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
	}
	if apperror.CodeOf(batchErr) != "request_canceled" || len(results) != 0 ||
		counts[0] != 0 || counts[1] != 0 || counts[2] != 0 || counts[3] != 0 || counts[4] != 0 {
		t.Fatalf("canceled batch leaked writes: results=%#v err=%v counts=%v", results, batchErr, counts)
	}

	normalResults, err := svc.IngestReadingBatch(principalCtx, inputs)
	if err != nil || len(normalResults) != 2 || normalResults[0].Result == nil || normalResults[1].Result == nil {
		t.Fatalf("normal batch result: results=%#v err=%v", normalResults, err)
	}
}
