package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

type Maintenance struct {
	store    *storage.Store
	clock    clock.Clock
	logger   *slog.Logger
	interval time.Duration
	batch    int
}

func NewMaintenance(store *storage.Store, clock clock.Clock, logger *slog.Logger, interval time.Duration, batch int) *Maintenance {
	return &Maintenance{store: store, clock: clock, logger: logger, interval: interval, batch: batch}
}

func (w *Maintenance) Run(ctx context.Context) error {
	if w.interval <= 0 || w.batch <= 0 {
		return errors.New("maintenance worker configuration is invalid")
	}
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := w.Sweep(ctx); err != nil && !errors.Is(err, context.Canceled) {
				w.logger.ErrorContext(ctx, "maintenance sweep failed", "error", err)
			}
		}
	}
}

func (w *Maintenance) Sweep(ctx context.Context) error {
	now := w.clock.Now()
	cleanupCtx := storage.DetachedCleanupContext(ctx)
	deletedSessions, err := w.store.Queries().DeleteExpiredSessions(cleanupCtx, now, w.batch)
	if err != nil {
		return err
	}
	deletedKeys, err := w.store.Queries().DeleteExpiredIdempotency(cleanupCtx, now, w.batch)
	if err != nil {
		return err
	}
	if deletedSessions > 0 || deletedKeys > 0 {
		w.logger.InfoContext(ctx, "maintenance sweep completed", "expired_sessions", deletedSessions, "expired_idempotency_keys", deletedKeys)
	}
	return nil
}
