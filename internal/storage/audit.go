package storage

import (
	"context"
	"database/sql"
	"time"

	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (s *Store) CreateDeadLetterAudit(ctx context.Context, item domain.AuditEvent) (domain.AuditEvent, error) {
	return s.Queries().CreateAuditEvent(ctx, item)
}

func (q *Queries) CreateAuditEvent(ctx context.Context, item domain.AuditEvent) (domain.AuditEvent, error) {
	metadata := item.Metadata
	if len(metadata) == 0 {
		metadata = []byte(`{}`)
	}
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO audit_events(actor_id, action, object_type, object_id, result, request_id, metadata_json, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, item.ActorID, item.Action, item.ObjectType, item.ObjectID, item.Result,
		item.RequestID, string(metadata), millis(item.CreatedAt))
	if err != nil {
		return domain.AuditEvent{}, mapDatabaseError("create audit event", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.AuditEvent{}, mapDatabaseError("read audit event id", err)
	}
	return item, nil
}

func (q *Queries) ListAuditEvents(ctx context.Context, filter domain.AuditFilter) ([]domain.AuditEvent, int, error) {
	query := `FROM audit_events WHERE 1 = 1`
	args := make([]any, 0, 6)
	if filter.ActorID > 0 {
		query += ` AND actor_id = ?`
		args = append(args, filter.ActorID)
	}
	if filter.ObjectType != "" {
		query += ` AND object_type = ?`
		args = append(args, filter.ObjectType)
	}
	if filter.ObjectID != "" {
		query += ` AND object_id = ?`
		args = append(args, filter.ObjectID)
	}
	if filter.Action != "" {
		query += ` AND action = ?`
		args = append(args, filter.Action)
	}
	rows, err := q.exec.QueryContext(ctx, `
		SELECT id, actor_id, action, object_type, object_id, result, request_id, metadata_json, created_at `+
		query+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, append(args, filter.Limit, filter.Offset)...)
	if err != nil {
		return nil, 0, mapDatabaseError("list audit events", err)
	}
	defer rows.Close()
	items := make([]domain.AuditEvent, 0, filter.Limit)
	for rows.Next() {
		var item domain.AuditEvent
		var actorID sql.NullInt64
		var metadata string
		var createdAt int64
		if err := rows.Scan(&item.ID, &actorID, &item.Action, &item.ObjectType, &item.ObjectID, &item.Result,
			&item.RequestID, &metadata, &createdAt); err != nil {
			return nil, 0, mapDatabaseError("scan audit event", err)
		}
		item.ActorID = intPointer(actorID)
		item.Metadata = []byte(metadata)
		item.CreatedAt = timeFromMillis(createdAt)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDatabaseError("iterate audit events", err)
	}
	var total int
	if err := q.exec.QueryRowContext(ctx, `SELECT COUNT(*) `+query, args...).Scan(&total); err != nil {
		return nil, 0, mapDatabaseError("count audit events", err)
	}
	return items, total, nil
}

func (q *Queries) DeleteExpiredIdempotency(ctx context.Context, now time.Time, limit int) (int64, error) {
	result, err := q.exec.ExecContext(ctx, `
		DELETE FROM idempotency_keys WHERE id IN (
			SELECT id FROM idempotency_keys WHERE expires_at <= ? ORDER BY id LIMIT ?
		)`, millis(now), limit)
	if err != nil {
		return 0, mapDatabaseError("delete expired idempotency keys", err)
	}
	return result.RowsAffected()
}
