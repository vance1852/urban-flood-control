package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (q *Queries) CreateCatchment(ctx context.Context, item domain.Catchment) (domain.Catchment, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO catchments(code, name, area_square_km, warning_depth_mm, critical_depth_mm, timezone, active, version, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.Code, item.Name, item.AreaSquareKM, item.WarningDepthMM, item.CriticalDepthMM, item.Timezone,
		boolInt(item.Active), item.Version, millis(item.CreatedAt), millis(item.UpdatedAt),
	)
	if err != nil {
		return domain.Catchment{}, mapDatabaseError("create catchment", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.Catchment{}, mapDatabaseError("read catchment id", err)
	}
	return item, nil
}

func (q *Queries) CatchmentByID(ctx context.Context, id int64) (domain.Catchment, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, code, name, area_square_km, warning_depth_mm, critical_depth_mm, timezone, active, version, created_at, updated_at
		FROM catchments WHERE id = ?`, id)
	return scanCatchment(row)
}

func scanCatchment(row rowScanner) (domain.Catchment, error) {
	var item domain.Catchment
	var active int
	var createdAt, updatedAt int64
	if err := row.Scan(&item.ID, &item.Code, &item.Name, &item.AreaSquareKM, &item.WarningDepthMM, &item.CriticalDepthMM,
		&item.Timezone, &active, &item.Version, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Catchment{}, apperror.New(apperror.KindNotFound, "catchment_not_found", "catchment was not found")
		}
		return domain.Catchment{}, mapDatabaseError("read catchment", err)
	}
	item.Active = active == 1
	item.CreatedAt = timeFromMillis(createdAt)
	item.UpdatedAt = timeFromMillis(updatedAt)
	return item, nil
}

func (q *Queries) ListCatchments(ctx context.Context, page domain.Page) ([]domain.Catchment, int, error) {
	rows, err := q.exec.QueryContext(ctx, `
		SELECT id, code, name, area_square_km, warning_depth_mm, critical_depth_mm, timezone, active, version, created_at, updated_at
		FROM catchments ORDER BY code LIMIT ? OFFSET ?`, page.Limit, page.Offset)
	if err != nil {
		return nil, 0, mapDatabaseError("list catchments", err)
	}
	defer rows.Close()
	items := make([]domain.Catchment, 0, page.Limit)
	for rows.Next() {
		item, err := scanCatchment(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDatabaseError("iterate catchments", err)
	}
	var total int
	if err := q.exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM catchments`).Scan(&total); err != nil {
		return nil, 0, mapDatabaseError("count catchments", err)
	}
	return items, total, nil
}

func (q *Queries) CreateConduit(ctx context.Context, item domain.Conduit) (domain.Conduit, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO conduits(catchment_id, code, name, diameter_mm, capacity_lps, pump_controlled, active, version, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, item.CatchmentID, item.Code, item.Name, item.DiameterMM,
		item.CapacityLPS, boolInt(item.PumpControlled), boolInt(item.Active), item.Version, millis(item.CreatedAt), millis(item.UpdatedAt))
	if err != nil {
		return domain.Conduit{}, mapDatabaseError("create conduit", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.Conduit{}, mapDatabaseError("read conduit id", err)
	}
	return item, nil
}

func (q *Queries) ConduitByID(ctx context.Context, id int64) (domain.Conduit, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, catchment_id, code, name, diameter_mm, capacity_lps, pump_controlled, active, version, created_at, updated_at
		FROM conduits WHERE id = ?`, id)
	var item domain.Conduit
	var pumpControlled, active int
	var createdAt, updatedAt int64
	if err := row.Scan(&item.ID, &item.CatchmentID, &item.Code, &item.Name, &item.DiameterMM, &item.CapacityLPS,
		&pumpControlled, &active, &item.Version, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Conduit{}, apperror.New(apperror.KindNotFound, "conduit_not_found", "conduit was not found")
		}
		return domain.Conduit{}, mapDatabaseError("read conduit", err)
	}
	item.PumpControlled = pumpControlled == 1
	item.Active = active == 1
	item.CreatedAt = timeFromMillis(createdAt)
	item.UpdatedAt = timeFromMillis(updatedAt)
	return item, nil
}

func (q *Queries) CreateSensor(ctx context.Context, item domain.Sensor) (domain.Sensor, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO sensors(catchment_id, conduit_id, code, name, kind, unit, active, last_sequence, last_observed_at, version, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, item.CatchmentID, item.ConduitID, item.Code, item.Name,
		item.Kind, item.Unit, boolInt(item.Active), item.LastSequence, nullableMillis(item.LastObservedAt), item.Version,
		millis(item.CreatedAt), millis(item.UpdatedAt))
	if err != nil {
		return domain.Sensor{}, mapDatabaseError("create sensor", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.Sensor{}, mapDatabaseError("read sensor id", err)
	}
	return item, nil
}

func (q *Queries) SensorByID(ctx context.Context, id int64) (domain.Sensor, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, catchment_id, conduit_id, code, name, kind, unit, active, last_sequence, last_observed_at, version, created_at, updated_at
		FROM sensors WHERE id = ?`, id)
	return scanSensor(row)
}

func (q *Queries) SensorByCode(ctx context.Context, code string) (domain.Sensor, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, catchment_id, conduit_id, code, name, kind, unit, active, last_sequence, last_observed_at, version, created_at, updated_at
		FROM sensors WHERE code = ?`, code)
	return scanSensor(row)
}

func scanSensor(row rowScanner) (domain.Sensor, error) {
	var item domain.Sensor
	var conduitID, lastObserved sql.NullInt64
	var active int
	var createdAt, updatedAt int64
	if err := row.Scan(&item.ID, &item.CatchmentID, &conduitID, &item.Code, &item.Name, &item.Kind, &item.Unit,
		&active, &item.LastSequence, &lastObserved, &item.Version, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Sensor{}, apperror.New(apperror.KindNotFound, "sensor_not_found", "sensor was not found")
		}
		return domain.Sensor{}, mapDatabaseError("read sensor", err)
	}
	item.ConduitID = intPointer(conduitID)
	item.LastObservedAt = timePointer(lastObserved)
	item.Active = active == 1
	item.CreatedAt = timeFromMillis(createdAt)
	item.UpdatedAt = timeFromMillis(updatedAt)
	return item, nil
}

func (q *Queries) AdvanceSensor(ctx context.Context, id, expectedVersion, sequence int64, observedAt, updatedAt time.Time) error {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE sensors
		SET last_sequence = ?, last_observed_at = ?, version = version + 1, updated_at = ?
		WHERE id = ? AND version = ? AND last_sequence < ? AND active = 1`,
		sequence, millis(observedAt), millis(updatedAt), id, expectedVersion, sequence)
	if err != nil {
		return mapDatabaseError("advance sensor sequence", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDatabaseError("read sensor update count", err)
	}
	if affected != 1 {
		return apperror.New(apperror.KindConflict, "sensor_version_conflict", "sensor was updated concurrently or sequence is stale")
	}
	return nil
}
