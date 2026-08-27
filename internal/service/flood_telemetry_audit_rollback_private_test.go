package service

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
	"github.com/vance1852/urban-flood-control/internal/storage"
	_ "modernc.org/sqlite"
)

func TestTelemetryAuditFailureRollsBackIngestion(t *testing.T) {
	base := context.Background()
	databasePath := filepath.Join(t.TempDir(), "telemetry-audit.db")
	store, err := storage.Open(base, databasePath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	raw, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	user, err := store.Queries().CreateUser(base, domain.User{Username: "telemetry-auditor", PasswordHash: "hash", DisplayName: "Telemetry Auditor", Role: domain.RoleOperator, Active: true, CreatedAt: serviceNow, UpdatedAt: serviceNow})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	catchment, err := store.Queries().CreateCatchment(base, domain.Catchment{Code: "AUDIT_BASIN", Name: "Audit basin", AreaSquareKM: 8, WarningDepthMM: 200, CriticalDepthMM: 400, Timezone: "UTC", Active: true, Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow})
	if err != nil {
		t.Fatalf("CreateCatchment: %v", err)
	}
	conduit, err := store.Queries().CreateConduit(base, domain.Conduit{CatchmentID: catchment.ID, Code: "AUDIT_PIPE", Name: "Audit pipe", DiameterMM: 900, CapacityLPS: 1200, PumpControlled: true, Active: true, Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow})
	if err != nil {
		t.Fatalf("CreateConduit: %v", err)
	}
	conduitID := conduit.ID
	sensor, err := store.Queries().CreateSensor(base, domain.Sensor{CatchmentID: catchment.ID, ConduitID: &conduitID, Code: "AUDIT_DEPTH", Name: "Audit depth", Kind: domain.SensorWaterDepth, Unit: "mm", Active: true, Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow})
	if err != nil {
		t.Fatalf("CreateSensor: %v", err)
	}
	if _, err := raw.ExecContext(base, `CREATE TRIGGER reject_telemetry_audit BEFORE INSERT ON audit_events WHEN NEW.action = 'telemetry.ingested' BEGIN SELECT RAISE(FAIL, 'forced telemetry audit failure'); END`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}
	ctx := requestctx.WithRequestID(base, "req-telemetry-audit")
	ctx = requestctx.WithPrincipal(ctx, requestctx.Principal{UserID: user.ID, Username: user.Username, DisplayName: user.DisplayName, Role: user.Role})
	application := New(store, clock.Fixed{Time: serviceNow})
	input := IngestReadingInput{SensorCode: sensor.Code, Sequence: 1, Value: 450, Quality: "good", ObservedAt: serviceNow, IdempotencyKey: "telemetry-audit-key"}
	_, err = application.IngestReading(ctx, input)
	if err == nil {
		t.Fatal("IngestReading succeeded despite audit failure")
	}
	storedSensor, err := store.Queries().SensorByID(base, sensor.ID)
	if err != nil {
		t.Fatalf("SensorByID: %v", err)
	}
	if storedSensor.LastSequence != 0 || storedSensor.Version != sensor.Version {
		t.Errorf("audit failure leaked sensor advance: %#v", storedSensor)
	}
	if _, err := store.Queries().ReadingBySensorSequence(base, sensor.ID, 1); apperror.KindOf(err) != apperror.KindNotFound {
		t.Errorf("audit failure leaked reading: %v", err)
	}
	if _, err := store.Queries().OpenIncidentByCatchment(base, catchment.ID); apperror.KindOf(err) != apperror.KindNotFound {
		t.Errorf("audit failure leaked incident: %v", err)
	}
	if _, err := store.Queries().IdempotencyByActorKey(base, user.ID, "telemetry-audit-key"); apperror.KindOf(err) != apperror.KindNotFound {
		t.Errorf("audit failure leaked idempotency record: %v", err)
	}
	if count, err := store.Queries().CountOutstandingJobs(base); err != nil || count != 0 {
		t.Errorf("audit failure leaked outbox job: count=%d err=%v", count, err)
	}

	if _, err := raw.ExecContext(base, `DROP TRIGGER reject_telemetry_audit`); err != nil {
		t.Fatalf("drop failure trigger: %v", err)
	}
	retried, err := application.IngestReading(ctx, input)
	if err != nil {
		t.Fatalf("retry after audit recovery failed: %v", err)
	}
	if retried.Replayed || retried.Reading.SensorID != sensor.ID || retried.Reading.Sequence != input.Sequence {
		t.Errorf("retry did not persist the original sequence: %#v", retried.Reading)
	}
	if retried.Incident == nil || retried.Incident.CatchmentID != catchment.ID || retried.Incident.Severity != domain.SeverityCritical {
		t.Errorf("retry did not create the critical incident: %#v", retried.Incident)
	}
	if _, err := store.Queries().IdempotencyByActorKey(base, user.ID, input.IdempotencyKey); err != nil {
		t.Errorf("successful retry did not persist idempotency: %v", err)
	}
	if count, err := store.Queries().CountOutstandingJobs(base); err != nil || count != 1 {
		t.Errorf("successful retry should leave one notification job: count=%d err=%v", count, err)
	}
}
