package worker

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

type cancellationProbeDispatcher struct {
	entered    chan struct{}
	sideEffect atomic.Bool
}

func (d *cancellationProbeDispatcher) DispatchPump(ctx context.Context, _ PumpDispatch) error {
	close(d.entered)
	select {
	case <-ctx.Done():
		return Temporary("dispatch canceled pump command", ctx.Err())
	case <-time.After(100 * time.Millisecond):
		d.sideEffect.Store(true)
		return nil
	}
}

func (d *cancellationProbeDispatcher) NotifyCriticalIncident(context.Context, Notification) error {
	return nil
}

func TestCanceledWorkerContextStopsPumpDispatch(t *testing.T) {
	store := workerStore(t)
	payload, err := json.Marshal(PumpDispatch{
		CommandID: 91, IncidentID: 17, ConduitID: 23,
		TargetLevelMM: 180, EffectiveUntil: workerNow.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("marshal pump dispatch: %v", err)
	}
	job, err := store.Queries().CreateOutboxJob(context.Background(), domain.OutboxJob{
		Kind: "pump_dispatch", AggregateID: 91, Payload: payload, Status: domain.JobPending,
		AvailableAt: workerNow, CreatedAt: workerNow, UpdatedAt: workerNow,
	})
	if err != nil {
		t.Fatalf("create pump outbox job: %v", err)
	}
	dispatcher := &cancellationProbeDispatcher{entered: make(chan struct{})}
	worker := NewOutbox(store, clock.Fixed{Time: workerNow}, dispatcher, testLogger(), OutboxConfig{
		Owner: "worker-shutdown", Poll: time.Millisecond, Lease: time.Minute, MaxAttempts: 3,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, processErr := worker.ProcessOne(ctx)
		done <- processErr
	}()
	select {
	case <-dispatcher.entered:
		cancel()
	case <-time.After(time.Second):
		t.Fatal("pump dispatcher was not entered")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker did not return after cancellation")
	}
	if dispatcher.sideEffect.Load() {
		t.Fatal("pump gateway performed an external side effect after worker cancellation")
	}
	stored, err := store.Queries().OutboxJobByID(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("read canceled outbox job: %v", err)
	}
	if stored.Status == domain.JobCompleted || stored.Status == domain.JobDead {
		t.Fatalf("canceled dispatch reached terminal state: %#v", stored)
	}
}
