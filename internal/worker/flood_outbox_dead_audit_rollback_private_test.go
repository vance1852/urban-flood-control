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

type deadAuditDispatcher struct{}

func (deadAuditDispatcher) DispatchPump(context.Context, PumpDispatch) error { return nil }
func (deadAuditDispatcher) NotifyCriticalIncident(context.Context, Notification) error {
	return Permanent("notify critical incident", errors.New("invalid notification destination"))
}

func TestDeadLetterAuditFailureKeepsJobRecoverable(t *testing.T) {
	base := context.Background()
	databasePath := filepath.Join(t.TempDir(), "dead-audit.db")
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
	payload, err := json.Marshal(Notification{IncidentID: 71, Severity: "critical", CatchmentID: 9})
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	job, err := store.Queries().CreateOutboxJob(base, domain.OutboxJob{Kind: "critical_incident_notification", AggregateID: 71, Payload: payload, Status: domain.JobPending, AvailableAt: workerNow, CreatedAt: workerNow, UpdatedAt: workerNow})
	if err != nil {
		t.Fatalf("CreateOutboxJob: %v", err)
	}
	if _, err := raw.ExecContext(base, `CREATE TRIGGER reject_dead_audit BEFORE INSERT ON audit_events WHEN NEW.action = 'outbox.dead_lettered' BEGIN SELECT RAISE(FAIL, 'forced dead audit failure'); END`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}
	first := NewOutbox(store, clock.Fixed{Time: workerNow}, deadAuditDispatcher{}, testLogger(), OutboxConfig{Owner: "dead-audit-one", Poll: time.Millisecond, Lease: time.Minute, MaxAttempts: 3})
	processed, err := first.ProcessOne(base)
	if !processed || err == nil {
		t.Fatalf("ProcessOne processed=%v err=%v", processed, err)
	}
	stored, err := store.Queries().OutboxJobByID(base, job.ID)
	if err != nil {
		t.Fatalf("OutboxJobByID: %v", err)
	}
	if stored.Status == domain.JobDead {
		t.Errorf("audit failure permanently consumed notification: %#v", stored)
	}
	if _, err := raw.ExecContext(base, `DROP TRIGGER reject_dead_audit`); err != nil {
		t.Fatalf("drop failure trigger: %v", err)
	}
	afterLease := workerNow.Add(2 * time.Minute)
	second := NewOutbox(store, clock.Fixed{Time: afterLease}, deadAuditDispatcher{}, testLogger(), OutboxConfig{Owner: "dead-audit-two", Poll: time.Millisecond, Lease: time.Minute, MaxAttempts: 3})
	processed, err = second.ProcessOne(base)
	if err != nil || !processed {
		t.Fatalf("recovered ProcessOne processed=%v err=%v", processed, err)
	}
	stored, err = store.Queries().OutboxJobByID(base, job.ID)
	if err != nil {
		t.Fatalf("OutboxJobByID after recovery: %v", err)
	}
	if stored.Status != domain.JobDead || stored.LeaseOwner != "" {
		t.Errorf("recovered permanent failure not dead-lettered: %#v", stored)
	}
}
