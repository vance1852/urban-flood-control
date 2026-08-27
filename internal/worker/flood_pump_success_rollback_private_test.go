package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

func TestPumpSuccessPersistenceRollsBackWhenOutboxCompletionFails(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pump-worker-rollback.db")
	store, err := storage.Open(ctx, path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open trigger connection: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	requester, err := store.Queries().CreateUser(ctx, domain.User{Username: "worker-requester", PasswordHash: "hash", DisplayName: "Requester", Role: domain.RoleOperator, Active: true, CreatedAt: workerNow, UpdatedAt: workerNow})
	if err != nil {
		t.Fatalf("create requester: %v", err)
	}
	approver, err := store.Queries().CreateUser(ctx, domain.User{Username: "worker-approver", PasswordHash: "hash", DisplayName: "Approver", Role: domain.RoleCommander, Active: true, CreatedAt: workerNow, UpdatedAt: workerNow})
	if err != nil {
		t.Fatalf("create approver: %v", err)
	}
	catchment, err := store.Queries().CreateCatchment(ctx, domain.Catchment{Code: "WORKER_ROLLBACK", Name: "Worker rollback basin", AreaSquareKM: 5, WarningDepthMM: 200, CriticalDepthMM: 400, Timezone: "UTC", Active: true, Version: 1, CreatedAt: workerNow, UpdatedAt: workerNow})
	if err != nil {
		t.Fatalf("create catchment: %v", err)
	}
	conduit, err := store.Queries().CreateConduit(ctx, domain.Conduit{CatchmentID: catchment.ID, Code: "WORKER_PIPE", Name: "Worker pipe", DiameterMM: 1000, CapacityLPS: 1500, PumpControlled: true, Active: true, Version: 1, CreatedAt: workerNow, UpdatedAt: workerNow})
	if err != nil {
		t.Fatalf("create conduit: %v", err)
	}
	conduitID := conduit.ID
	sensor, err := store.Queries().CreateSensor(ctx, domain.Sensor{CatchmentID: catchment.ID, ConduitID: &conduitID, Code: "WORKER_DEPTH", Name: "Worker depth", Kind: domain.SensorWaterDepth, Unit: "mm", Active: true, Version: 1, CreatedAt: workerNow, UpdatedAt: workerNow})
	if err != nil {
		t.Fatalf("create sensor: %v", err)
	}
	reading, err := store.Queries().CreateReading(ctx, domain.SensorReading{SensorID: sensor.ID, Sequence: 1, Value: 450, Quality: "good", ObservedAt: workerNow, ReceivedAt: workerNow, RequestID: "pump-worker-test"})
	if err != nil {
		t.Fatalf("create reading: %v", err)
	}
	incident, err := store.Queries().CreateIncident(ctx, domain.Incident{CatchmentID: catchment.ID, TriggerReadingID: reading.ID, Code: "INC-WORKER", Severity: domain.SeverityCritical, Status: domain.IncidentResponding, Summary: "Pump dispatch rollback", Version: 1, CreatedAt: workerNow, UpdatedAt: workerNow})
	if err != nil {
		t.Fatalf("create incident: %v", err)
	}
	command, err := store.Queries().CreatePumpCommand(ctx, domain.PumpCommand{IncidentID: incident.ID, ConduitID: conduit.ID, TargetLevelMM: 180, Reason: "Drain basin", Status: domain.PumpApproved, RequestedBy: requester.ID, ApprovedBy: &approver.ID, EffectiveUntil: workerNow.Add(time.Hour), Version: 2, CreatedAt: workerNow, UpdatedAt: workerNow})
	if err != nil {
		t.Fatalf("create approved command: %v", err)
	}
	payload, _ := json.Marshal(PumpDispatch{CommandID: command.ID, IncidentID: incident.ID, ConduitID: conduit.ID, TargetLevelMM: 180, EffectiveUntil: workerNow.Add(time.Hour)})
	job, err := store.Queries().CreateOutboxJob(ctx, domain.OutboxJob{Kind: "pump_dispatch", AggregateID: command.ID, Payload: payload, Status: domain.JobPending, AvailableAt: workerNow, CreatedAt: workerNow, UpdatedAt: workerNow})
	if err != nil {
		t.Fatalf("create outbox job: %v", err)
	}
	if _, err := raw.ExecContext(ctx, `CREATE TRIGGER reject_outbox_completion BEFORE UPDATE OF status ON outbox_jobs WHEN NEW.status = 'completed' BEGIN SELECT RAISE(FAIL, 'forced completion failure'); END`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}
	worker := NewOutbox(store, clock.Fixed{Time: workerNow}, &fakeDispatcher{}, testLogger(), OutboxConfig{Owner: "pump-success-worker", Poll: time.Millisecond, Lease: time.Minute, MaxAttempts: 3})
	if processed, err := worker.ProcessOne(ctx); err == nil || !processed {
		t.Fatalf("ProcessOne processed=%v err=%v", processed, err)
	}
	storedCommand, err := store.Queries().PumpCommandByID(ctx, command.ID)
	if err != nil {
		t.Fatalf("read pump command: %v", err)
	}
	storedJob, err := store.Queries().OutboxJobByID(ctx, job.ID)
	if err != nil {
		t.Fatalf("read outbox job: %v", err)
	}
	if storedCommand.Status != domain.PumpApproved || storedCommand.Version != command.Version {
		t.Fatalf("failed completion leaked pump state: %#v", storedCommand)
	}
	if storedJob.Status != domain.JobLeased || storedJob.LeaseOwner != "pump-success-worker" {
		t.Fatalf("failed completion changed job unexpectedly: %#v", storedJob)
	}
}
