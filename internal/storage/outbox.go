package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (q *Queries) CreateOutboxJob(ctx context.Context, item domain.OutboxJob) (domain.OutboxJob, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO outbox_jobs(kind, aggregate_id, payload_json, status, attempts, available_at, lease_owner,
			lease_until, last_error, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, item.Kind, item.AggregateID, string(item.Payload), item.Status,
		item.Attempts, millis(item.AvailableAt), item.LeaseOwner, nullableMillis(item.LeaseUntil), item.LastError,
		millis(item.CreatedAt), millis(item.UpdatedAt))
	if err != nil {
		return domain.OutboxJob{}, mapDatabaseError("create outbox job", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.OutboxJob{}, mapDatabaseError("read outbox job id", err)
	}
	return item, nil
}

func (q *Queries) ClaimOutboxJob(ctx context.Context, owner string, now time.Time, lease time.Duration) (domain.OutboxJob, error) {
	row := q.exec.QueryRowContext(ctx, `
		UPDATE outbox_jobs
		SET status = 'leased', lease_owner = ?, lease_until = ?, attempts = attempts + 1, updated_at = ?
		WHERE id = (
			SELECT id FROM outbox_jobs
			WHERE available_at <= ?
			  AND (status IN ('pending', 'retry') OR (status = 'leased' AND lease_until <= ?))
			ORDER BY available_at, id LIMIT 1
		)
		RETURNING id, kind, aggregate_id, payload_json, status, attempts, available_at, lease_owner,
		          lease_until, last_error, created_at, updated_at`,
		owner, millis(now.Add(lease)), millis(now), millis(now), millis(now))
	return scanOutboxJob(row)
}

func (q *Queries) OutboxJobByID(ctx context.Context, id int64) (domain.OutboxJob, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, kind, aggregate_id, payload_json, status, attempts, available_at, lease_owner,
		       lease_until, last_error, created_at, updated_at
		FROM outbox_jobs WHERE id = ?`, id)
	return scanOutboxJob(row)
}

func scanOutboxJob(row rowScanner) (domain.OutboxJob, error) {
	var item domain.OutboxJob
	var payload string
	var availableAt, createdAt, updatedAt int64
	var leaseUntil sql.NullInt64
	if err := row.Scan(&item.ID, &item.Kind, &item.AggregateID, &payload, &item.Status, &item.Attempts,
		&availableAt, &item.LeaseOwner, &leaseUntil, &item.LastError, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.OutboxJob{}, apperror.New(apperror.KindNotFound, "outbox_empty", "no outbox job is available")
		}
		return domain.OutboxJob{}, mapDatabaseError("read outbox job", err)
	}
	item.Payload = []byte(payload)
	item.AvailableAt = timeFromMillis(availableAt)
	item.LeaseUntil = timePointer(leaseUntil)
	item.CreatedAt = timeFromMillis(createdAt)
	item.UpdatedAt = timeFromMillis(updatedAt)
	return item, nil
}

func (q *Queries) CompleteOutboxJob(ctx context.Context, id int64, owner string, at time.Time) error {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE outbox_jobs
		SET status = 'completed', lease_owner = '', lease_until = NULL, last_error = '', updated_at = ?
		WHERE id = ? AND status = 'leased'
		  AND (? = '' OR lease_owner = ?)`,
		millis(at), id, owner, owner)
	if err != nil {
		return mapDatabaseError("complete outbox job", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDatabaseError("read completed outbox job count", err)
	}
	if affected != 1 {
		return apperror.New(apperror.KindConflict, "outbox_lease_lost", "outbox lease is no longer owned by this worker")
	}
	return nil
}

func (q *Queries) RetryOutboxJob(ctx context.Context, id int64, owner, message string, availableAt, now time.Time) error {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE outbox_jobs
		SET status = 'retry', available_at = ?, lease_owner = '', lease_until = NULL, last_error = ?, updated_at = ?
		WHERE id = ? AND status = 'leased' AND lease_owner = ?`,
		millis(availableAt), message, millis(now), id, owner)
	if err != nil {
		return mapDatabaseError("retry outbox job", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDatabaseError("read retried outbox job count", err)
	}
	if affected != 1 {
		return apperror.New(apperror.KindConflict, "outbox_lease_lost", "outbox lease is no longer owned by this worker")
	}
	return nil
}

func (q *Queries) DeadLetterOutboxJob(ctx context.Context, id int64, owner, message string, at time.Time) error {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE outbox_jobs
		SET status = 'dead', lease_owner = '', lease_until = NULL, last_error = ?, updated_at = ?
		WHERE id = ? AND status = 'leased' AND lease_owner = ?`, message, millis(at), id, owner)
	if err != nil {
		return mapDatabaseError("dead-letter outbox job", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDatabaseError("read dead-lettered outbox job count", err)
	}
	if affected != 1 {
		return apperror.New(apperror.KindConflict, "outbox_lease_lost", "outbox lease is no longer owned by this worker")
	}
	return nil
}

func (q *Queries) CountOutstandingJobs(ctx context.Context) (int, error) {
	var count int
	if err := q.exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox_jobs WHERE status <> 'completed' AND status <> 'dead'`).Scan(&count); err != nil {
		return 0, mapDatabaseError("count outstanding outbox jobs", err)
	}
	return count, nil
}
