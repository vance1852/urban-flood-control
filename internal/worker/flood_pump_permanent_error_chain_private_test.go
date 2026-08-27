package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
	_ "modernc.org/sqlite"
)

type permanentPumpRejection struct{}

func (permanentPumpRejection) DispatchPump(context.Context, PumpDispatch) error {
	return Permanent("controller rejected command", errors.New("unsupported pump mode"))
}
func (permanentPumpRejection) NotifyCriticalIncident(context.Context, Notification) error { return nil }

func TestWrappedPermanentPumpFailureReachesTerminalState(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "pump-permanent.db")
	store, err := storage.Open(ctx, databasePath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	raw, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	statements := []string{
		`INSERT INTO users(id, username, password_hash, display_name, role, active, created_at, updated_at) VALUES(1, 'pump-operator', 'hash', 'Pump Operator', 'operator', 1, 1, 1)`,
		`INSERT INTO catchments(id, code, name, area_square_km, warning_depth_mm, critical_depth_mm, timezone, active, version, created_at, updated_at) VALUES(1, 'PUMP', 'Pump Basin', 2, 100, 200, 'UTC', 1, 1, 1, 1)`,
		`INSERT INTO conduits(id, catchment_id, code, name, diameter_mm, capacity_lps, pump_controlled, active, version, created_at, updated_at) VALUES(1, 1, 'PUMP-C', 'Pump Conduit', 500, 1000, 1, 1, 1, 1, 1)`,
		`INSERT INTO sensors(id, catchment_id, conduit_id, code, name, kind, unit, active, last_sequence, version, created_at, updated_at) VALUES(1, 1, 1, 'PUMP-S', 'Pump Sensor', 'water_depth', 'mm', 1, 1, 1, 1, 1)`,
		`INSERT INTO sensor_readings(id, sensor_id, sequence, value, quality, observed_at, received_at, request_id) VALUES(1, 1, 1, 250, 'good', 1, 1, 'pump-test')`,
		`INSERT INTO incidents(id, catchment_id, trigger_reading_id, code, severity, status, summary, version, created_at, updated_at) VALUES(1, 1, 1, 'PUMP-I', 'critical', 'acknowledged', 'Pump incident', 2, 1, 1)`,
		`INSERT INTO pump_commands(id, incident_id, conduit_id, target_level_mm, reason, status, requested_by, approved_by, effective_until, dispatch_attempts, last_error, version, created_at, updated_at) VALUES(77, 1, 1, 160, 'protect underpass', 'approved', 1, 1, 9999999999999, 0, '', 2, 1, 1)`,
	}
	for _, statement := range statements {
		if _, err := raw.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed pump state: %v", err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("raw.Close: %v", err)
	}
	payload, err := json.Marshal(PumpDispatch{CommandID: 77, IncidentID: 1, ConduitID: 1, TargetLevelMM: 160, EffectiveUntil: workerNow.Add(time.Hour)})
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	job, err := store.Queries().CreateOutboxJob(ctx, domain.OutboxJob{Kind: "pump_dispatch", AggregateID: 77, Payload: payload, Status: domain.JobPending, AvailableAt: workerNow, CreatedAt: workerNow, UpdatedAt: workerNow})
	if err != nil {
		t.Fatalf("CreateOutboxJob: %v", err)
	}
	w := NewOutbox(store, clock.Fixed{Time: workerNow}, permanentPumpRejection{}, testLogger(), OutboxConfig{Owner: "pump-permanent", Poll: time.Millisecond, Lease: time.Minute, MaxAttempts: 4})
	processed, err := w.ProcessOne(ctx)
	if err != nil || !processed {
		t.Fatalf("ProcessOne processed=%v err=%v", processed, err)
	}
	storedJob, err := store.Queries().OutboxJobByID(ctx, job.ID)
	if err != nil {
		t.Fatalf("OutboxJobByID: %v", err)
	}
	storedCommand, err := store.Queries().PumpCommandByID(ctx, 77)
	if err != nil {
		t.Fatalf("PumpCommandByID: %v", err)
	}
	if storedJob.Status != domain.JobDead || storedJob.LeaseOwner != "" {
		t.Errorf("permanent job not dead-lettered: %#v", storedJob)
	}
	if storedCommand.Status != domain.PumpFailed || storedCommand.LastError == "" {
		t.Errorf("pump command not failed with cause: %#v", storedCommand)
	}
}
