package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (q *Queries) IdempotencyByActorKey(ctx context.Context, actorID int64, key string) (domain.IdempotencyRecord, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, actor_id, key, method, path, request_hash, status_code, response_json, expires_at, created_at
		FROM idempotency_keys
		WHERE (? = 0 OR actor_id = ?) AND key = ?
		ORDER BY id LIMIT 1`, actorID, actorID, key)
	var item domain.IdempotencyRecord
	var response string
	var expiresAt, createdAt int64
	if err := row.Scan(&item.ID, &item.ActorID, &item.Key, &item.Method, &item.Path, &item.RequestHash,
		&item.StatusCode, &response, &expiresAt, &createdAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.IdempotencyRecord{}, apperror.New(apperror.KindNotFound, "idempotency_key_not_found", "idempotency key was not found")
		}
		return domain.IdempotencyRecord{}, mapDatabaseError("read idempotency key", err)
	}
	item.Response = []byte(response)
	item.ExpiresAt = timeFromMillis(expiresAt)
	item.CreatedAt = timeFromMillis(createdAt)
	return item, nil
}

func (q *Queries) CreateIdempotency(ctx context.Context, item domain.IdempotencyRecord) (domain.IdempotencyRecord, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO idempotency_keys(actor_id, key, method, path, request_hash, status_code, response_json, expires_at, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, item.ActorID, item.Key, item.Method, item.Path, item.RequestHash,
		item.StatusCode, string(item.Response), millis(item.ExpiresAt), millis(item.CreatedAt))
	if err != nil {
		return domain.IdempotencyRecord{}, mapDatabaseError("create idempotency key", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.IdempotencyRecord{}, mapDatabaseError("read idempotency key id", err)
	}
	return item, nil
}

func IdempotencyMatches(item domain.IdempotencyRecord, method, path, requestHash string, now time.Time) bool {
	return item.Method == method && item.Path == path && item.RequestHash == requestHash && now.Before(item.ExpiresAt)
}
