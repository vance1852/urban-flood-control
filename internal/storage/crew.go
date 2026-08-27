package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (q *Queries) CreateCrew(ctx context.Context, item domain.Crew) (domain.Crew, error) {
	capabilities, err := jsonBytes(item.Capabilities)
	if err != nil {
		return domain.Crew{}, apperror.Wrap(apperror.KindValidation, "capabilities_invalid", "crew capabilities cannot be encoded", err)
	}
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO crews(code, name, home_catchment_id, capabilities_json, status, current_plan_id, version, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, item.Code, item.Name, item.HomeCatchment, string(capabilities), item.Status,
		item.CurrentPlanID, item.Version, millis(item.CreatedAt), millis(item.UpdatedAt))
	if err != nil {
		return domain.Crew{}, mapDatabaseError("create crew", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.Crew{}, mapDatabaseError("read crew id", err)
	}
	return item, nil
}

func (q *Queries) CrewByID(ctx context.Context, id int64) (domain.Crew, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, code, name, home_catchment_id, capabilities_json, status, current_plan_id, version, created_at, updated_at
		FROM crews WHERE id = ?`, id)
	return scanCrew(row)
}

func scanCrew(row rowScanner) (domain.Crew, error) {
	var item domain.Crew
	var capabilities string
	var currentPlan sql.NullInt64
	var createdAt, updatedAt int64
	if err := row.Scan(&item.ID, &item.Code, &item.Name, &item.HomeCatchment, &capabilities, &item.Status,
		&currentPlan, &item.Version, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Crew{}, apperror.New(apperror.KindNotFound, "crew_not_found", "response crew was not found")
		}
		return domain.Crew{}, mapDatabaseError("read crew", err)
	}
	if err := json.Unmarshal([]byte(capabilities), &item.Capabilities); err != nil {
		return domain.Crew{}, apperror.Wrap(apperror.KindInternal, "crew_capabilities_corrupt", "stored crew capabilities are invalid", err)
	}
	item.CurrentPlanID = intPointer(currentPlan)
	item.CreatedAt = timeFromMillis(createdAt)
	item.UpdatedAt = timeFromMillis(updatedAt)
	return item, nil
}

func (q *Queries) ListAvailableCrews(ctx context.Context, catchmentID int64, limit int) ([]domain.Crew, error) {
	rows, err := q.exec.QueryContext(ctx, `
		SELECT id, code, name, home_catchment_id, capabilities_json, status, current_plan_id, version, created_at, updated_at
		FROM crews
		WHERE status IN ('available', 'released')
		ORDER BY CASE WHEN home_catchment_id = ? THEN 0 ELSE 1 END, code
		LIMIT ?`, catchmentID, limit)
	if err != nil {
		return nil, mapDatabaseError("list available crews", err)
	}
	defer rows.Close()
	items := make([]domain.Crew, 0, limit)
	for rows.Next() {
		item, err := scanCrew(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDatabaseError("iterate available crews", err)
	}
	return items, nil
}

func (q *Queries) ReserveCrew(ctx context.Context, crewID, expectedVersion, planID int64, at time.Time) (domain.Crew, error) {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE crews
		SET status = 'assigned', current_plan_id = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ? AND status IN ('available', 'released') AND current_plan_id IS NULL`,
		planID, millis(at), crewID, expectedVersion)
	if err != nil {
		return domain.Crew{}, mapDatabaseError("reserve response crew", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.Crew{}, mapDatabaseError("read reserved crew count", err)
	}
	if affected != 1 {
		return domain.Crew{}, apperror.New(apperror.KindConflict, "crew_unavailable", "response crew is already assigned or was updated concurrently")
	}
	return q.CrewByID(ctx, crewID)
}

func (q *Queries) CreateAssignment(ctx context.Context, item domain.Assignment) (domain.Assignment, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO assignments(plan_id, step_id, crew_id, status, reserved_at, deployed_at, released_at, version)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, item.PlanID, item.StepID, item.CrewID, item.Status,
		millis(item.ReservedAt), nullableMillis(item.DeployedAt), nullableMillis(item.ReleasedAt), item.Version)
	if err != nil {
		return domain.Assignment{}, mapDatabaseError("create crew assignment", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.Assignment{}, mapDatabaseError("read crew assignment id", err)
	}
	return item, nil
}

func (q *Queries) AssignmentsByPlan(ctx context.Context, planID int64) ([]domain.Assignment, error) {
	rows, err := q.exec.QueryContext(ctx, `
		SELECT id, plan_id, step_id, crew_id, status, reserved_at, deployed_at, released_at, version
		FROM assignments WHERE plan_id = ? ORDER BY step_id`, planID)
	if err != nil {
		return nil, mapDatabaseError("list crew assignments", err)
	}
	defer rows.Close()
	items := []domain.Assignment{}
	for rows.Next() {
		var item domain.Assignment
		var reservedAt int64
		var deployedAt, releasedAt sql.NullInt64
		if err := rows.Scan(&item.ID, &item.PlanID, &item.StepID, &item.CrewID, &item.Status, &reservedAt,
			&deployedAt, &releasedAt, &item.Version); err != nil {
			return nil, mapDatabaseError("scan crew assignment", err)
		}
		item.ReservedAt = timeFromMillis(reservedAt)
		item.DeployedAt = timePointer(deployedAt)
		item.ReleasedAt = timePointer(releasedAt)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDatabaseError("iterate crew assignments", err)
	}
	return items, nil
}

func (q *Queries) ReleasePlanCrews(ctx context.Context, planID int64, at time.Time) (int64, error) {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE assignments SET status = 'released', released_at = ?, version = version + 1
		WHERE plan_id = ? AND status = 'reserved'`, millis(at), planID)
	if err != nil {
		return 0, mapDatabaseError("release plan assignments", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDatabaseError("read released assignment count", err)
	}
	if _, err := q.exec.ExecContext(ctx, `
		UPDATE crews SET status = 'released', current_plan_id = NULL, version = version + 1, updated_at = ?
		WHERE current_plan_id = ? AND status = 'assigned'`, millis(at), planID); err != nil {
		return 0, mapDatabaseError("release plan crews", err)
	}
	return affected, nil
}

func (q *Queries) ReleaseStepCrew(ctx context.Context, planID, stepID int64, at time.Time) (int64, error) {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE assignments SET status = 'released', released_at = ?, version = version + 1
		WHERE plan_id = ? AND status = 'reserved'`, millis(at), planID)
	if err != nil {
		return 0, mapDatabaseError("release step assignment", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDatabaseError("read released step assignment count", err)
	}
	if _, err := q.exec.ExecContext(ctx, `
		UPDATE crews SET status = 'released', current_plan_id = NULL, version = version + 1, updated_at = ?
		WHERE current_plan_id = ? AND status = 'assigned'`, millis(at), planID); err != nil {
		return 0, mapDatabaseError("release step crew", err)
	}
	return affected, nil
}
