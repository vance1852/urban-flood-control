package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (q *Queries) CreatePumpCommand(ctx context.Context, item domain.PumpCommand) (domain.PumpCommand, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO pump_commands(incident_id, conduit_id, target_level_mm, reason, status, requested_by,
			approved_by, effective_until, dispatch_attempts, last_error, version, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, item.IncidentID, item.ConduitID, item.TargetLevelMM,
		item.Reason, item.Status, item.RequestedBy, item.ApprovedBy, millis(item.EffectiveUntil), item.DispatchAttempts,
		item.LastError, item.Version, millis(item.CreatedAt), millis(item.UpdatedAt))
	if err != nil {
		return domain.PumpCommand{}, mapDatabaseError("create pump command", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.PumpCommand{}, mapDatabaseError("read pump command id", err)
	}
	return item, nil
}

func (q *Queries) PumpCommandByID(ctx context.Context, id int64) (domain.PumpCommand, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, incident_id, conduit_id, target_level_mm, reason, status, requested_by, approved_by,
		       effective_until, dispatch_attempts, last_error, version, created_at, updated_at
		FROM pump_commands WHERE id = ?`, id)
	return scanPumpCommand(row)
}

func scanPumpCommand(row rowScanner) (domain.PumpCommand, error) {
	var item domain.PumpCommand
	var approvedBy sql.NullInt64
	var effectiveUntil, createdAt, updatedAt int64
	if err := row.Scan(&item.ID, &item.IncidentID, &item.ConduitID, &item.TargetLevelMM, &item.Reason, &item.Status,
		&item.RequestedBy, &approvedBy, &effectiveUntil, &item.DispatchAttempts, &item.LastError, &item.Version,
		&createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.PumpCommand{}, apperror.New(apperror.KindNotFound, "pump_command_not_found", "pump command was not found")
		}
		return domain.PumpCommand{}, mapDatabaseError("read pump command", err)
	}
	item.ApprovedBy = intPointer(approvedBy)
	item.EffectiveUntil = timeFromMillis(effectiveUntil)
	item.CreatedAt = timeFromMillis(createdAt)
	item.UpdatedAt = timeFromMillis(updatedAt)
	return item, nil
}

func (q *Queries) ApprovePumpCommand(ctx context.Context, id, expectedVersion, approverID int64, at time.Time) (domain.PumpCommand, error) {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE pump_commands
		SET status = 'approved', approved_by = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ? AND status = 'pending' AND requested_by <> ? AND effective_until > ?`,
		approverID, millis(at), id, expectedVersion, approverID, millis(at))
	if err != nil {
		return domain.PumpCommand{}, mapDatabaseError("approve pump command", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.PumpCommand{}, mapDatabaseError("read approved pump command count", err)
	}
	if affected != 1 {
		return domain.PumpCommand{}, apperror.New(apperror.KindConflict, "pump_approval_conflict", "pump command is stale, expired, already processed, or violates separation of duties")
	}
	return q.PumpCommandByID(ctx, id)
}

func (q *Queries) MarkPumpDispatched(ctx context.Context, id, expectedVersion int64, at time.Time) (domain.PumpCommand, error) {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE pump_commands
		SET status = 'dispatched', dispatch_attempts = dispatch_attempts + 1, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ? AND status = 'approved' AND effective_until > ?`,
		millis(at), id, expectedVersion, millis(at))
	if err != nil {
		return domain.PumpCommand{}, mapDatabaseError("mark pump command dispatched", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.PumpCommand{}, mapDatabaseError("read dispatched pump command count", err)
	}
	if affected != 1 {
		return domain.PumpCommand{}, apperror.New(apperror.KindConflict, "pump_dispatch_conflict", "pump command is no longer dispatchable")
	}
	return q.PumpCommandByID(ctx, id)
}

func (q *Queries) FinishPumpCommand(ctx context.Context, id, expectedVersion int64, succeeded bool, failure string, at time.Time) (domain.PumpCommand, error) {
	status := domain.PumpFailed
	if succeeded {
		status = domain.PumpSucceeded
		failure = ""
	}
	result, err := q.exec.ExecContext(ctx, `
		UPDATE pump_commands
		SET status = ?, last_error = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ? AND status = 'dispatched'`, status, failure, millis(at), id, expectedVersion)
	if err != nil {
		return domain.PumpCommand{}, mapDatabaseError("finish pump command", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.PumpCommand{}, mapDatabaseError("read finished pump command count", err)
	}
	if affected != 1 {
		return domain.PumpCommand{}, apperror.New(apperror.KindConflict, "pump_completion_conflict", "pump command completion raced with another update")
	}
	return q.PumpCommandByID(ctx, id)
}

func (s *Store) PersistPumpDispatchSuccess(ctx context.Context, id int64, at time.Time) error {
	command, err := s.Queries().PumpCommandByID(ctx, id)
	if err != nil {
		return err
	}
	if command.Status == domain.PumpApproved {
		command, err = s.Queries().MarkPumpDispatched(ctx, command.ID, command.Version, at)
		if err != nil {
			return err
		}
	}
	if command.Status == domain.PumpDispatched {
		_, err = s.Queries().FinishPumpCommand(ctx, command.ID, command.Version, true, "", at)
	}
	return err
}

func (q *Queries) ListPumpCommands(ctx context.Context, incidentID int64, page domain.Page) ([]domain.PumpCommand, int, error) {
	rows, err := q.exec.QueryContext(ctx, `
		SELECT id, incident_id, conduit_id, target_level_mm, reason, status, requested_by, approved_by,
		       effective_until, dispatch_attempts, last_error, version, created_at, updated_at
		FROM pump_commands WHERE incident_id = ?
		ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, incidentID, page.Limit, page.Offset)
	if err != nil {
		return nil, 0, mapDatabaseError("list pump commands", err)
	}
	defer rows.Close()
	items := make([]domain.PumpCommand, 0, page.Limit)
	for rows.Next() {
		item, err := scanPumpCommand(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDatabaseError("iterate pump commands", err)
	}
	var total int
	if err := q.exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM pump_commands WHERE incident_id = ?`, incidentID).Scan(&total); err != nil {
		return nil, 0, mapDatabaseError("count pump commands", err)
	}
	return items, total, nil
}
