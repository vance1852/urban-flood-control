package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

var workerNow = time.Date(2026, 8, 27, 14, 0, 0, 0, time.UTC)

type fakeDispatcher struct {
	mu                 sync.Mutex
	pumpErrors         []error
	notificationErrors []error
	pumps              []PumpDispatch
	notifications      []Notification
}

func (f *fakeDispatcher) DispatchPump(_ context.Context, command PumpDispatch) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pumps = append(f.pumps, command)
	if len(f.pumpErrors) == 0 {
		return nil
	}
	err := f.pumpErrors[0]
	f.pumpErrors = f.pumpErrors[1:]
	return err
}

func (f *fakeDispatcher) NotifyCriticalIncident(_ context.Context, notification Notification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notifications = append(f.notifications, notification)
	if len(f.notificationErrors) == 0 {
		return nil
	}
	err := f.notificationErrors[0]
	f.notificationErrors = f.notificationErrors[1:]
	return err
}

func workerStore(t *testing.T) *storage.Store {
	t.Helper()
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "worker.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func createNotificationJob(t *testing.T, store *storage.Store, at time.Time) domain.OutboxJob {
	t.Helper()
	payload, err := json.Marshal(Notification{IncidentID: 42, Severity: "critical", CatchmentID: 7})
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	job, err := store.Queries().CreateOutboxJob(context.Background(), domain.OutboxJob{
		Kind: "critical_incident_notification", AggregateID: 42, Payload: payload,
		Status: domain.JobPending, AvailableAt: at, CreatedAt: at, UpdatedAt: at,
	})
	if err != nil {
		t.Fatalf("CreateOutboxJob: %v", err)
	}
	return job
}

func TestProcessOneCompletesNotificationAfterSuccessfulDispatch(t *testing.T) {
	store := workerStore(t)
	job := createNotificationJob(t, store, workerNow)
	dispatcher := &fakeDispatcher{}
	worker := NewOutbox(store, clock.Fixed{Time: workerNow}, dispatcher, testLogger(), OutboxConfig{
		Owner: "worker-success", Poll: time.Millisecond, Lease: time.Minute, MaxAttempts: 3,
	})
	processed, err := worker.ProcessOne(context.Background())
	if err != nil || !processed {
		t.Fatalf("ProcessOne processed=%v err=%v", processed, err)
	}
	if len(dispatcher.notifications) != 1 || dispatcher.notifications[0].IncidentID != 42 {
		t.Fatalf("notifications = %#v", dispatcher.notifications)
	}
	stored, err := store.Queries().OutboxJobByID(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("OutboxJobByID: %v", err)
	}
	if stored.Status != domain.JobCompleted || stored.Attempts != 1 || stored.LeaseOwner != "" {
		t.Fatalf("stored job = %#v", stored)
	}
}

func TestTemporaryDispatchFailureSchedulesExponentialRetry(t *testing.T) {
	store := workerStore(t)
	job := createNotificationJob(t, store, workerNow)
	dispatcher := &fakeDispatcher{notificationErrors: []error{Temporary("notify", errors.New("gateway unavailable"))}}
	worker := NewOutbox(store, clock.Fixed{Time: workerNow}, dispatcher, testLogger(), OutboxConfig{
		Owner: "worker-retry", Poll: time.Millisecond, Lease: time.Minute, MaxAttempts: 4,
	})
	processed, err := worker.ProcessOne(context.Background())
	if err != nil || !processed {
		t.Fatalf("ProcessOne processed=%v err=%v", processed, err)
	}
	stored, err := store.Queries().OutboxJobByID(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("OutboxJobByID: %v", err)
	}
	if stored.Status != domain.JobRetry || stored.Attempts != 1 {
		t.Fatalf("stored retry = %#v", stored)
	}
	if stored.AvailableAt != workerNow.Add(time.Second) {
		t.Fatalf("available_at = %v", stored.AvailableAt)
	}
	if stored.LastError == "" || stored.LeaseOwner != "" || stored.LeaseUntil != nil {
		t.Fatalf("retry lease state = %#v", stored)
	}
}

func TestPermanentFailureDeadLettersJob(t *testing.T) {
	store := workerStore(t)
	job := createNotificationJob(t, store, workerNow)
	dispatcher := &fakeDispatcher{notificationErrors: []error{Permanent("notify", errors.New("invalid destination"))}}
	worker := NewOutbox(store, clock.Fixed{Time: workerNow}, dispatcher, testLogger(), OutboxConfig{
		Owner: "worker-dead", Poll: time.Millisecond, Lease: time.Minute, MaxAttempts: 5,
	})
	processed, err := worker.ProcessOne(context.Background())
	if err != nil || !processed {
		t.Fatalf("ProcessOne processed=%v err=%v", processed, err)
	}
	stored, err := store.Queries().OutboxJobByID(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("OutboxJobByID: %v", err)
	}
	if stored.Status != domain.JobDead || stored.Attempts != 1 || stored.LastError == "" {
		t.Fatalf("dead job = %#v", stored)
	}
}

func TestMalformedPayloadIsPermanentFailure(t *testing.T) {
	store := workerStore(t)
	job, err := store.Queries().CreateOutboxJob(context.Background(), domain.OutboxJob{
		Kind: "critical_incident_notification", AggregateID: 42, Payload: json.RawMessage(`{"broken":`),
		Status: domain.JobPending, AvailableAt: workerNow, CreatedAt: workerNow, UpdatedAt: workerNow,
	})
	if err != nil {
		t.Fatalf("CreateOutboxJob: %v", err)
	}
	worker := NewOutbox(store, clock.Fixed{Time: workerNow}, &fakeDispatcher{}, testLogger(), OutboxConfig{
		Owner: "worker-malformed", Poll: time.Millisecond, Lease: time.Minute, MaxAttempts: 5,
	})
	if processed, err := worker.ProcessOne(context.Background()); err != nil || !processed {
		t.Fatalf("ProcessOne processed=%v err=%v", processed, err)
	}
	stored, err := store.Queries().OutboxJobByID(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("OutboxJobByID: %v", err)
	}
	if stored.Status != domain.JobDead {
		t.Fatalf("malformed job status = %q", stored.Status)
	}
}

func TestEmptyQueueReturnsWithoutError(t *testing.T) {
	store := workerStore(t)
	worker := NewOutbox(store, clock.Fixed{Time: workerNow}, &fakeDispatcher{}, testLogger(), OutboxConfig{
		Owner: "worker-empty", Poll: time.Millisecond, Lease: time.Minute, MaxAttempts: 3,
	})
	processed, err := worker.ProcessOne(context.Background())
	if err != nil || processed {
		t.Fatalf("ProcessOne processed=%v err=%v", processed, err)
	}
}

func TestRunStopsPromptlyWhenContextIsCanceled(t *testing.T) {
	store := workerStore(t)
	worker := NewOutbox(store, clock.Fixed{Time: workerNow}, &fakeDispatcher{}, testLogger(), OutboxConfig{
		Owner: "worker-cancel", Poll: time.Hour, Lease: time.Minute, MaxAttempts: 3,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("worker did not stop after cancellation")
	}
}

func TestLocalDispatcherIsIdempotentAndRejectsConflicts(t *testing.T) {
	dispatcher := NewLocalDispatcher()
	command := PumpDispatch{CommandID: 1, IncidentID: 2, ConduitID: 3, TargetLevelMM: 100, EffectiveUntil: time.Now().Add(time.Hour)}
	if err := dispatcher.DispatchPump(context.Background(), command); err != nil {
		t.Fatalf("first DispatchPump: %v", err)
	}
	if err := dispatcher.DispatchPump(context.Background(), command); err != nil {
		t.Fatalf("replayed DispatchPump: %v", err)
	}
	command.TargetLevelMM = 101
	if err := dispatcher.DispatchPump(context.Background(), command); !IsPermanent(err) {
		t.Fatalf("conflicting DispatchPump = %v", err)
	}
}
