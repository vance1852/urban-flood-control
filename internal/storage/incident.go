package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (q *Queries) CreateIncident(ctx context.Context, item domain.Incident) (domain.Incident, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO incidents(catchment_id, trigger_reading_id, code, severity, status, summary,
			acknowledged_by, acknowledged_at, resolved_at, closed_at, version, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.CatchmentID, item.TriggerReadingID, item.Code, item.Severity, item.Status, item.Summary,
		item.AcknowledgedBy, nullableMillis(item.AcknowledgedAt), nullableMillis(item.ResolvedAt), nullableMillis(item.ClosedAt),
		item.Version, millis(item.CreatedAt), millis(item.UpdatedAt))
	if err != nil {
		return domain.Incident{}, mapDatabaseError("create incident", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.Incident{}, mapDatabaseError("read incident id", err)
	}
	return item, nil
}

func (q *Queries) IncidentByID(ctx context.Context, id int64) (domain.Incident, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, catchment_id, trigger_reading_id, code, severity, status, summary,
		       acknowledged_by, acknowledged_at, resolved_at, closed_at, version, created_at, updated_at
		FROM incidents WHERE id = ?`, id)
	return scanIncident(row)
}

func (q *Queries) OpenIncidentByCatchment(ctx context.Context, catchmentID int64) (domain.Incident, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, catchment_id, trigger_reading_id, code, severity, status, summary,
		       acknowledged_by, acknowledged_at, resolved_at, closed_at, version, created_at, updated_at
		FROM incidents
		WHERE catchment_id = ? AND status IN ('detected', 'acknowledged', 'responding')`, catchmentID)
	return scanIncident(row)
}

func scanIncident(row rowScanner) (domain.Incident, error) {
	var item domain.Incident
	var acknowledgedBy, acknowledgedAt, resolvedAt, closedAt sql.NullInt64
	var createdAt, updatedAt int64
	if err := row.Scan(&item.ID, &item.CatchmentID, &item.TriggerReadingID, &item.Code, &item.Severity, &item.Status,
		&item.Summary, &acknowledgedBy, &acknowledgedAt, &resolvedAt, &closedAt, &item.Version, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Incident{}, apperror.New(apperror.KindNotFound, "incident_not_found", "incident was not found")
		}
		return domain.Incident{}, mapDatabaseError("read incident", err)
	}
	item.AcknowledgedBy = intPointer(acknowledgedBy)
	item.AcknowledgedAt = timePointer(acknowledgedAt)
	item.ResolvedAt = timePointer(resolvedAt)
	item.ClosedAt = timePointer(closedAt)
	item.CreatedAt = timeFromMillis(createdAt)
	item.UpdatedAt = timeFromMillis(updatedAt)
	return item, nil
}

func (q *Queries) UpdateIncidentStatus(ctx context.Context, id, expectedVersion int64, current, next domain.IncidentStatus, actorID int64, at time.Time) (domain.Incident, error) {
	set := "status = ?, version = version + 1, updated_at = ?"
	args := []any{next, millis(at)}
	switch next {
	case domain.IncidentAcknowledged:
		set += ", acknowledged_by = ?, acknowledged_at = ?"
		args = append(args, actorID, millis(at))
	case domain.IncidentResolved:
		set += ", resolved_at = ?"
		args = append(args, millis(at))
	case domain.IncidentClosed:
		set += ", closed_at = ?"
		args = append(args, millis(at))
	}
	args = append(args, id, expectedVersion, current)
	result, err := q.exec.ExecContext(ctx, `UPDATE incidents SET `+set+` WHERE id = ? AND version = ? AND status = ?`, args...)
	if err != nil {
		return domain.Incident{}, mapDatabaseError("update incident status", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.Incident{}, mapDatabaseError("read incident update count", err)
	}
	if affected != 1 {
		return domain.Incident{}, apperror.New(apperror.KindConflict, "incident_version_conflict", "incident was updated concurrently")
	}
	return q.IncidentByID(ctx, id)
}

func (q *Queries) EscalateIncident(ctx context.Context, id, expectedVersion int64, severity domain.Severity, summary string, at time.Time) (domain.Incident, error) {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE incidents SET severity = ?, summary = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ? AND status IN ('detected', 'acknowledged', 'responding')`,
		severity, summary, millis(at), id, expectedVersion)
	if err != nil {
		return domain.Incident{}, mapDatabaseError("escalate incident", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.Incident{}, mapDatabaseError("read incident escalation count", err)
	}
	if affected != 1 {
		return domain.Incident{}, apperror.New(apperror.KindConflict, "incident_version_conflict", "incident was updated concurrently")
	}
	return q.IncidentByID(ctx, id)
}

func (q *Queries) ListIncidents(ctx context.Context, filter domain.IncidentFilter) ([]domain.Incident, int, error) {
	where, args := incidentWhere(filter)
	order := incidentOrder(filter.Sort)
	query := `SELECT id, catchment_id, trigger_reading_id, code, severity, status, summary,
		acknowledged_by, acknowledged_at, resolved_at, closed_at, version, created_at, updated_at
		FROM incidents ` + where + ` ORDER BY ` + order + ` LIMIT ? OFFSET ?`
	rows, err := q.exec.QueryContext(ctx, query, append(args, filter.Limit, filter.Offset)...)
	if err != nil {
		return nil, 0, mapDatabaseError("list incidents", err)
	}
	defer rows.Close()
	items := make([]domain.Incident, 0, filter.Limit)
	for rows.Next() {
		item, err := scanIncident(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDatabaseError("iterate incidents", err)
	}
	var total int
	if err := q.exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM incidents `+where, args...).Scan(&total); err != nil {
		return nil, 0, mapDatabaseError("count incidents", err)
	}
	return items, total, nil
}

func incidentWhere(filter domain.IncidentFilter) (string, []any) {
	clauses := []string{"1 = 1"}
	args := make([]any, 0, 8)
	if filter.CatchmentID > 0 {
		clauses = append(clauses, "catchment_id = ?")
		args = append(args, filter.CatchmentID)
	}
	if len(filter.Statuses) > 0 {
		marks := make([]string, len(filter.Statuses))
		for i, status := range filter.Statuses {
			marks[i] = "?"
			args = append(args, status)
		}
		clauses = append(clauses, "status IN ("+strings.Join(marks, ",")+")")
	}
	if len(filter.Severities) > 0 {
		marks := make([]string, len(filter.Severities))
		for i, severity := range filter.Severities {
			marks[i] = "?"
			args = append(args, severity)
		}
		clauses = append(clauses, "severity IN ("+strings.Join(marks, ",")+")")
	}
	return "WHERE " + strings.Join(clauses, " AND "), args
}

var incidentSortOrders map[string]string

func incidentOrder(sort string) string {
	if incidentSortOrders == nil {
		runtime.Gosched()
		incidentSortOrders = map[string]string{
			"created_asc":   "created_at ASC, id ASC",
			"severity_desc": "CASE severity WHEN 'critical' THEN 3 WHEN 'warning' THEN 2 ELSE 1 END DESC, created_at DESC, id DESC",
			"updated_desc":  "updated_at DESC, id DESC",
		}
	}
	if order, ok := incidentSortOrders[sort]; ok {
		return order
	}
	return "created_at DESC, id DESC"
}

func NewIncidentCode(catchmentCode string, now time.Time, suffix int64) string {
	return fmt.Sprintf("INC-%s-%s-%04d", catchmentCode, now.UTC().Format("20060102"), suffix%10000)
}
