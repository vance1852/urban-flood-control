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

type staleLeaseTakeoverDispatcher struct {
	store      *storage.Store
	takeoverAt time.Time
	reclaimed  domain.OutboxJob
}

func (d *staleLeaseTakeoverDispatcher) DispatchPump(context.Context, PumpDispatch) error {
	return nil
}

func (d *staleLeaseTakeoverDispatcher) NotifyCriticalIncident(ctx context.Context, _ Notification) error {
	job, err := d.store.Queries().ClaimOutboxJob(ctx, "worker-b", d.takeoverAt, time.Minute)
	if err != nil {
		return err
	}
	d.reclaimed = job
	return nil
}

func TestStaleWorkerCannotCompleteReclaimedOutboxJob(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "stale-worker.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	now := time.Date(2026, 8, 27, 15, 0, 0, 0, time.UTC)
	payload, err := json.Marshal(Notification{IncidentID: 71, Severity: "critical", CatchmentID: 9})
	if err != nil {
		t.Fatalf("marshal notification: %v", err)
	}
	created, err := store.Queries().CreateOutboxJob(ctx, domain.OutboxJob{
		Kind: "critical_incident_notification", AggregateID: 71, Payload: payload,
		Status: domain.JobPending, AvailableAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create outbox job: %v", err)
	}

	dispatcher := &staleLeaseTakeoverDispatcher{store: store, takeoverAt: now.Add(2 * time.Minute)}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	workerA := NewOutbox(store, clock.Fixed{Time: now}, dispatcher, logger, OutboxConfig{
		Owner: "worker-a", Poll: time.Millisecond, Lease: time.Minute, MaxAttempts: 3,
	})
	processed, processErr := workerA.ProcessOne(ctx)
	stored, readErr := store.Queries().OutboxJobByID(ctx, created.ID)
	if readErr != nil {
		t.Fatalf("read job after lease takeover: %v", readErr)
	}
	if !processed || apperror.CodeOf(processErr) != "outbox_lease_lost" ||
		dispatcher.reclaimed.LeaseOwner != "worker-b" || dispatcher.reclaimed.Attempts != 2 ||
		stored.Status != domain.JobLeased || stored.LeaseOwner != "worker-b" || stored.Attempts != 2 {
		t.Fatalf("stale completion overwrote takeover: processed=%v err=%v reclaimed=%#v stored=%#v",
			processed, processErr, dispatcher.reclaimed, stored)
	}
}
