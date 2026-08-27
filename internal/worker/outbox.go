package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/audit"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

type Outbox struct {
	store       *storage.Store
	clock       clock.Clock
	dispatcher  Dispatcher
	logger      *slog.Logger
	owner       string
	poll        time.Duration
	lease       time.Duration
	maxAttempts int
}

type OutboxConfig struct {
	Owner       string
	Poll        time.Duration
	Lease       time.Duration
	MaxAttempts int
}

func NewOutbox(store *storage.Store, clock clock.Clock, dispatcher Dispatcher, logger *slog.Logger, config OutboxConfig) *Outbox {
	return &Outbox{
		store: store, clock: clock, dispatcher: dispatcher, logger: logger, owner: config.Owner,
		poll: config.Poll, lease: config.Lease, maxAttempts: config.MaxAttempts,
	}
}

func (w *Outbox) Run(ctx context.Context) error {
	if w.owner == "" || w.poll <= 0 || w.lease <= 0 || w.maxAttempts <= 0 {
		return errors.New("outbox worker configuration is invalid")
	}
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()
	for {
		processed, err := w.ProcessOne(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			w.logger.ErrorContext(ctx, "outbox processing failed", "error", err)
		}
		if ctx.Err() != nil {
			return nil
		}
		if processed {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (w *Outbox) ProcessOne(ctx context.Context) (bool, error) {
	now := w.clock.Now()
	job, err := w.store.Queries().ClaimOutboxJob(ctx, w.owner, now, w.lease)
	if err != nil {
		if apperror.CodeOf(err) == "outbox_empty" {
			return false, nil
		}
		return false, err
	}
	dispatchErr := w.dispatch(ctx, job)
	if dispatchErr == nil {
		if err := w.persistSuccess(ctx, job, now); err != nil {
			return true, err
		}
		w.logger.InfoContext(ctx, "outbox job completed", "job_id", job.ID, "kind", job.Kind, "attempts", job.Attempts)
		return true, nil
	}
	if IsPermanent(dispatchErr) || job.Attempts >= w.maxAttempts {
		if err := w.persistDead(ctx, job, dispatchErr, now); err != nil {
			return true, err
		}
		w.logger.ErrorContext(ctx, "outbox job permanently failed", "job_id", job.ID, "kind", job.Kind, "error", dispatchErr)
		return true, nil
	}
	backoff := retryBackoff(job.Attempts)
	if err := w.store.Queries().RetryOutboxJob(ctx, job.ID, w.owner, dispatchErr.Error(), now.Add(backoff), now); err != nil {
		return true, err
	}
	w.logger.WarnContext(ctx, "outbox job scheduled for retry", "job_id", job.ID, "attempt", job.Attempts, "backoff", backoff)
	return true, nil
}

func (w *Outbox) dispatch(ctx context.Context, job domain.OutboxJob) error {
	switch job.Kind {
	case "pump_dispatch":
		var command PumpDispatch
		if err := json.Unmarshal(job.Payload, &command); err != nil {
			return Permanent("decode pump dispatch", err)
		}
		if command.CommandID != job.AggregateID {
			return Permanent("decode pump dispatch", errors.New("aggregate id does not match command id"))
		}
		return w.dispatcher.DispatchPump(ctx, command)
	case "critical_incident_notification":
		var notification Notification
		if err := json.Unmarshal(job.Payload, &notification); err != nil {
			return Permanent("decode critical incident notification", err)
		}
		if notification.IncidentID != job.AggregateID {
			return Permanent("decode critical incident notification", errors.New("aggregate id does not match incident id"))
		}
		return w.dispatcher.NotifyCriticalIncident(ctx, notification)
	default:
		return Permanent("dispatch outbox job", fmt.Errorf("unsupported outbox job kind %q", job.Kind))
	}
}

func (w *Outbox) persistSuccess(ctx context.Context, job domain.OutboxJob, at time.Time) error {
	return w.store.InTx(ctx, func(q *storage.Queries) error {
		if job.Kind == "pump_dispatch" {
			command, err := q.PumpCommandByID(ctx, job.AggregateID)
			if err != nil {
				return err
			}
			if command.Status == domain.PumpApproved {
				command, err = q.MarkPumpDispatched(ctx, command.ID, command.Version, at)
				if err != nil {
					return err
				}
			}
			if command.Status == domain.PumpDispatched {
				if _, err := q.FinishPumpCommand(ctx, command.ID, command.Version, true, "", at); err != nil {
					return err
				}
			}
		}
		if err := q.CompleteOutboxJob(ctx, job.ID, w.owner, at); err != nil {
			return err
		}
		event, err := audit.System("worker:"+w.owner, "outbox.completed", "outbox_job", job.ID, at).
			With("kind", job.Kind).With("attempts", job.Attempts).Build()
		if err != nil {
			return err
		}
		_, err = q.CreateAuditEvent(ctx, event)
		return err
	})
}

func (w *Outbox) persistDead(ctx context.Context, job domain.OutboxJob, cause error, at time.Time) error {
	var deadAudit *domain.AuditEvent
	err := w.store.InTx(ctx, func(q *storage.Queries) error {
		if job.Kind == "pump_dispatch" {
			command, err := q.PumpCommandByID(ctx, job.AggregateID)
			if err != nil {
				return err
			}
			if command.Status == domain.PumpApproved {
				command, err = q.MarkPumpDispatched(ctx, command.ID, command.Version, at)
				if err != nil {
					return err
				}
			}
			if command.Status == domain.PumpDispatched {
				if _, err := q.FinishPumpCommand(ctx, command.ID, command.Version, false, cause.Error(), at); err != nil {
					return err
				}
			}
		}
		if err := q.DeadLetterOutboxJob(ctx, job.ID, w.owner, cause.Error(), at); err != nil {
			return err
		}
		event, err := audit.System("worker:"+w.owner, "outbox.dead_lettered", "outbox_job", job.ID, at).
			With("kind", job.Kind).With("attempts", job.Attempts).With("error", cause.Error()).Build()
		if err != nil {
			return err
		}
		deadAudit = &event
		return nil
	})
	if err != nil {
		return err
	}
	if deadAudit != nil {
		_, err = w.store.CreateDeadLetterAudit(ctx, *deadAudit)
	}
	return err
}

func retryBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	exponent := math.Min(float64(attempt-1), 6)
	return time.Duration(math.Pow(2, exponent)) * time.Second
}
