package service

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

func TestPumpApprovalFailureLeavesCommandRetryable(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "pump-approval.db")
	store, err := storage.Open(ctx, databasePath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	raw, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("open failure injector: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	commander, err := store.Queries().CreateUser(ctx, domain.User{
		Username: "pump-commander", PasswordHash: "hash", DisplayName: "Pump Commander",
		Role: domain.RoleCommander, Active: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create commander: %v", err)
	}
	operator, err := store.Queries().CreateUser(ctx, domain.User{
		Username: "pump-operator", PasswordHash: "hash", DisplayName: "Pump Operator",
		Role: domain.RoleOperator, Active: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create operator: %v", err)
	}
	catchment, err := store.Queries().CreateCatchment(ctx, domain.Catchment{
		Code: "PUMP_ROLLBACK", Name: "Pump rollback basin", AreaSquareKM: 8,
		WarningDepthMM: 200, CriticalDepthMM: 400, Timezone: "Asia/Shanghai",
		Active: true, Version: 1, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create catchment: %v", err)
	}
	conduit, err := store.Queries().CreateConduit(ctx, domain.Conduit{
		CatchmentID: catchment.ID, Code: "PUMP_PIPE", Name: "Pump relief conduit",
		DiameterMM: 1000, CapacityLPS: 1800, PumpControlled: true, Active: true,
		Version: 1, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create conduit: %v", err)
	}
	conduitID := conduit.ID
	sensor, err := store.Queries().CreateSensor(ctx, domain.Sensor{
		CatchmentID: catchment.ID, ConduitID: &conduitID, Code: "PUMP_DEPTH",
		Name: "Pump depth sensor", Kind: domain.SensorWaterDepth, Unit: "mm",
		Active: true, Version: 1, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create sensor: %v", err)
	}

	operatorCtx := requestctx.WithRequestID(ctx, "req-pump-operator")
	operatorCtx = requestctx.WithPrincipal(operatorCtx, requestctx.Principal{
		UserID: operator.ID, Username: operator.Username, DisplayName: operator.DisplayName, Role: operator.Role,
	})
	commanderCtx := requestctx.WithRequestID(ctx, "req-pump-commander")
	commanderCtx = requestctx.WithPrincipal(commanderCtx, requestctx.Principal{
		UserID: commander.ID, Username: commander.Username, DisplayName: commander.DisplayName, Role: commander.Role,
	})
	svc := New(store, clock.Fixed{Time: now})
	reading, err := svc.IngestReading(operatorCtx, IngestReadingInput{
		SensorCode: sensor.Code, Sequence: 1, Value: 460, Quality: "good",
		ObservedAt: now, IdempotencyKey: "pump-rollback-reading",
	})
	if err != nil || reading.Incident == nil {
		t.Fatalf("create critical incident: result=%#v err=%v", reading, err)
	}
	command, err := svc.RequestPumpCommand(operatorCtx, RequestPumpInput{
		IncidentID: reading.Incident.ID, ConduitID: conduit.ID, TargetLevelMM: 160,
		Reason: "Protect the pump station", EffectiveUntil: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("request pump command: %v", err)
	}

	_, err = raw.ExecContext(ctx, `
		CREATE TRIGGER reject_pump_dispatch
		BEFORE INSERT ON outbox_jobs
		WHEN NEW.kind = 'pump_dispatch'
		BEGIN
			SELECT RAISE(FAIL, 'forced pump dispatch failure');
		END`)
	if err != nil {
		t.Fatalf("install failure trigger: %v", err)
	}
	if _, err := svc.ApprovePumpCommand(commanderCtx, command.ID, command.Version); err == nil {
		t.Fatal("approval unexpectedly succeeded while dispatch persistence was failing")
	}
	stored, err := store.Queries().PumpCommandByID(ctx, command.ID)
	if err != nil {
		t.Fatalf("read command after failed approval: %v", err)
	}
	var failedJobs, failedAudits int
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox_jobs WHERE kind = 'pump_dispatch' AND aggregate_id = ?`, command.ID).Scan(&failedJobs); err != nil {
		t.Fatalf("count failed dispatch jobs: %v", err)
	}
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_events WHERE action = 'pump_command.approved' AND object_id = ?`, command.ID).Scan(&failedAudits); err != nil {
		t.Fatalf("count failed approval audits: %v", err)
	}
	if stored.Status != domain.PumpPending || stored.Version != command.Version || failedJobs != 0 || failedAudits != 0 {
		t.Fatalf("failed approval leaked state: command=%#v jobs=%d audits=%d", stored, failedJobs, failedAudits)
	}

	if _, err := raw.ExecContext(ctx, `DROP TRIGGER reject_pump_dispatch`); err != nil {
		t.Fatalf("remove failure trigger: %v", err)
	}
	approved, err := svc.ApprovePumpCommand(commanderCtx, command.ID, command.Version)
	if err != nil {
		t.Fatalf("retry approval after recovery: %v", err)
	}
	var jobs, audits int
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox_jobs WHERE kind = 'pump_dispatch' AND aggregate_id = ?`, command.ID).Scan(&jobs); err != nil {
		t.Fatalf("count dispatch jobs: %v", err)
	}
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_events WHERE action = 'pump_command.approved' AND object_id = ?`, command.ID).Scan(&audits); err != nil {
		t.Fatalf("count approval audits: %v", err)
	}
	if approved.Status != domain.PumpApproved || jobs != 1 || audits != 1 {
		t.Fatalf("recovered approval result: command=%#v jobs=%d audits=%d", approved, jobs, audits)
	}
}
