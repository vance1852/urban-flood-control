package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (q *Queries) CreatePlan(ctx context.Context, item domain.ResponsePlan) (domain.ResponsePlan, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO response_plans(incident_id, name, status, min_severity, created_by, activated_by,
			activated_at, completed_at, version, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, item.IncidentID, item.Name, item.Status, item.MinSeverity,
		item.CreatedBy, item.ActivatedBy, nullableMillis(item.ActivatedAt), nullableMillis(item.CompletedAt), item.Version,
		millis(item.CreatedAt), millis(item.UpdatedAt))
	if err != nil {
		return domain.ResponsePlan{}, mapDatabaseError("create response plan", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.ResponsePlan{}, mapDatabaseError("read response plan id", err)
	}
	return item, nil
}

func (q *Queries) PlanByID(ctx context.Context, id int64) (domain.ResponsePlan, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, incident_id, name, status, min_severity, created_by, activated_by, activated_at,
		       completed_at, version, created_at, updated_at
		FROM response_plans WHERE id = ?`, id)
	return scanPlan(row)
}

func (q *Queries) ActivePlanByIncident(ctx context.Context, incidentID int64) (domain.ResponsePlan, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, incident_id, name, status, min_severity, created_by, activated_by, activated_at,
		       completed_at, version, created_at, updated_at
		FROM response_plans WHERE incident_id = ? AND status = 'active'`, incidentID)
	return scanPlan(row)
}

func scanPlan(row rowScanner) (domain.ResponsePlan, error) {
	var item domain.ResponsePlan
	var activatedBy, activatedAt, completedAt sql.NullInt64
	var createdAt, updatedAt int64
	if err := row.Scan(&item.ID, &item.IncidentID, &item.Name, &item.Status, &item.MinSeverity, &item.CreatedBy,
		&activatedBy, &activatedAt, &completedAt, &item.Version, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ResponsePlan{}, apperror.New(apperror.KindNotFound, "plan_not_found", "response plan was not found")
		}
		return domain.ResponsePlan{}, mapDatabaseError("read response plan", err)
	}
	item.ActivatedBy = intPointer(activatedBy)
	item.ActivatedAt = timePointer(activatedAt)
	item.CompletedAt = timePointer(completedAt)
	item.CreatedAt = timeFromMillis(createdAt)
	item.UpdatedAt = timeFromMillis(updatedAt)
	return item, nil
}

func (q *Queries) CreatePlanStep(ctx context.Context, item domain.PlanStep) (domain.PlanStep, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO plan_steps(plan_id, position, name, mandatory, requires_crew, status, started_at, completed_at, version)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, item.PlanID, item.Position, item.Name, boolInt(item.Mandatory),
		boolInt(item.RequiresCrew), item.Status, nullableMillis(item.StartedAt), nullableMillis(item.CompletedAt), item.Version)
	if err != nil {
		return domain.PlanStep{}, mapDatabaseError("create response plan step", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.PlanStep{}, mapDatabaseError("read response plan step id", err)
	}
	return item, nil
}

func (q *Queries) StepsByPlan(ctx context.Context, planID int64) ([]domain.PlanStep, error) {
	rows, err := q.exec.QueryContext(ctx, `
		SELECT id, plan_id, position, name, mandatory, requires_crew, status, started_at, completed_at, version
		FROM plan_steps WHERE plan_id = ? ORDER BY position`, planID)
	if err != nil {
		return nil, mapDatabaseError("list response plan steps", err)
	}
	defer rows.Close()
	items := []domain.PlanStep{}
	for rows.Next() {
		item, err := scanPlanStep(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDatabaseError("iterate response plan steps", err)
	}
	return items, nil
}

func scanPlanStep(row rowScanner) (domain.PlanStep, error) {
	var item domain.PlanStep
	var mandatory, requiresCrew int
	var startedAt, completedAt sql.NullInt64
	if err := row.Scan(&item.ID, &item.PlanID, &item.Position, &item.Name, &mandatory, &requiresCrew, &item.Status,
		&startedAt, &completedAt, &item.Version); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.PlanStep{}, apperror.New(apperror.KindNotFound, "plan_step_not_found", "response plan step was not found")
		}
		return domain.PlanStep{}, mapDatabaseError("read response plan step", err)
	}
	item.Mandatory = mandatory == 1
	item.RequiresCrew = requiresCrew == 1
	item.StartedAt = timePointer(startedAt)
	item.CompletedAt = timePointer(completedAt)
	return item, nil
}

func (q *Queries) ActivatePlan(ctx context.Context, id, expectedVersion, actorID int64, at time.Time) (domain.ResponsePlan, error) {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE response_plans
		SET status = 'active', activated_by = ?, activated_at = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND status = 'draft' AND version = ?`, actorID, millis(at), millis(at), id, expectedVersion)
	if err != nil {
		return domain.ResponsePlan{}, mapDatabaseError("activate response plan", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.ResponsePlan{}, mapDatabaseError("read activated plan count", err)
	}
	if affected != 1 {
		return domain.ResponsePlan{}, apperror.New(apperror.KindConflict, "plan_version_conflict", "response plan was updated concurrently or is not draft")
	}
	return q.PlanByID(ctx, id)
}

func (q *Queries) UpdateStepStatus(ctx context.Context, id, expectedVersion int64, current, next domain.StepStatus, at time.Time) (domain.PlanStep, error) {
	set := "status = ?, version = version + 1"
	args := []any{next}
	if next == domain.StepInProgress {
		set += ", started_at = ?"
		args = append(args, millis(at))
	}
	if next == domain.StepCompleted || next == domain.StepSkipped {
		set += ", completed_at = ?"
		args = append(args, millis(at))
	}
	args = append(args, id, expectedVersion, current)
	result, err := q.exec.ExecContext(ctx, `UPDATE plan_steps SET `+set+` WHERE id = ? AND version = ? AND status = ?`, args...)
	if err != nil {
		return domain.PlanStep{}, mapDatabaseError("update response plan step", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.PlanStep{}, mapDatabaseError("read updated step count", err)
	}
	if affected != 1 {
		return domain.PlanStep{}, apperror.New(apperror.KindConflict, "plan_step_version_conflict", "response plan step was updated concurrently")
	}
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, plan_id, position, name, mandatory, requires_crew, status, started_at, completed_at, version
		FROM plan_steps WHERE id = ?`, id)
	return scanPlanStep(row)
}

func (q *Queries) CountIncompleteMandatorySteps(ctx context.Context, planID int64) (int, error) {
	var count int
	if err := q.exec.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM plan_steps
		WHERE plan_id = ? AND mandatory = 1 AND status <> 'completed'`, planID).Scan(&count); err != nil {
		return 0, mapDatabaseError("count incomplete mandatory steps", err)
	}
	return count, nil
}

func (q *Queries) CompleteReadyPlanForIncident(ctx context.Context, incidentID int64, at time.Time) (domain.ResponsePlan, error) {
	plan, err := q.ActivePlanByIncident(ctx, incidentID)
	if err != nil {
		return domain.ResponsePlan{}, err
	}
	incomplete, err := q.CountIncompleteMandatorySteps(ctx, plan.ID)
	if err != nil {
		return domain.ResponsePlan{}, err
	}
	if incomplete > 0 {
		return domain.ResponsePlan{}, apperror.New(
			apperror.KindConflict,
			"plan_steps_incomplete",
			"incident cannot be resolved while mandatory response steps are incomplete",
		)
	}
	return q.CompletePlan(ctx, plan.ID, plan.Version, at)
}

func (q *Queries) CompletePlan(ctx context.Context, id, expectedVersion int64, at time.Time) (domain.ResponsePlan, error) {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE response_plans
		SET status = 'completed', completed_at = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND status = 'active' AND version = ?`, millis(at), millis(at), id, expectedVersion)
	if err != nil {
		return domain.ResponsePlan{}, mapDatabaseError("complete response plan", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.ResponsePlan{}, mapDatabaseError("read completed plan count", err)
	}
	if affected != 1 {
		return domain.ResponsePlan{}, apperror.New(apperror.KindConflict, "plan_version_conflict", "response plan was updated concurrently or is not active")
	}
	return q.PlanByID(ctx, id)
}
