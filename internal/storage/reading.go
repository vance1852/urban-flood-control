package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (q *Queries) CreateReading(ctx context.Context, item domain.SensorReading) (domain.SensorReading, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO sensor_readings(sensor_id, sequence, value, quality, observed_at, received_at, request_id)
		VALUES(?, ?, ?, ?, ?, ?, ?)`, item.SensorID, item.Sequence, item.Value, item.Quality,
		millis(item.ObservedAt), millis(item.ReceivedAt), item.RequestID)
	if err != nil {
		return domain.SensorReading{}, mapDatabaseError("create sensor reading", err)
	}
	item.ID, err = result.LastInsertId()
	if err != nil {
		return domain.SensorReading{}, mapDatabaseError("read sensor reading id", err)
	}
	return item, nil
}

func (q *Queries) ReadingBySensorSequence(ctx context.Context, sensorID, sequence int64) (domain.SensorReading, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, sensor_id, sequence, value, quality, observed_at, received_at, request_id
		FROM sensor_readings WHERE sensor_id = ? AND sequence = ?`, sensorID, sequence)
	return scanReading(row)
}

func (q *Queries) ReadingByID(ctx context.Context, id int64) (domain.SensorReading, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, sensor_id, sequence, value, quality, observed_at, received_at, request_id
		FROM sensor_readings WHERE id = ?`, id)
	return scanReading(row)
}

func scanReading(row rowScanner) (domain.SensorReading, error) {
	var item domain.SensorReading
	var observedAt, receivedAt int64
	if err := row.Scan(&item.ID, &item.SensorID, &item.Sequence, &item.Value, &item.Quality, &observedAt, &receivedAt, &item.RequestID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.SensorReading{}, apperror.New(apperror.KindNotFound, "reading_not_found", "sensor reading was not found")
		}
		return domain.SensorReading{}, mapDatabaseError("read sensor reading", err)
	}
	item.ObservedAt = timeFromMillis(observedAt)
	item.ReceivedAt = timeFromMillis(receivedAt)
	return item, nil
}

func (q *Queries) ListSensorReadings(ctx context.Context, sensorID int64, from, until time.Time, page domain.Page) ([]domain.SensorReading, int, error) {
	rows, err := q.exec.QueryContext(ctx, `
		SELECT id, sensor_id, sequence, value, quality, observed_at, received_at, request_id
		FROM sensor_readings
		WHERE sensor_id = ? AND observed_at >= ? AND observed_at < ?
		ORDER BY observed_at DESC, id DESC LIMIT ? OFFSET ?`,
		sensorID, millis(from), millis(until), page.Limit, page.Offset)
	if err != nil {
		return nil, 0, mapDatabaseError("list sensor readings", err)
	}
	defer rows.Close()
	items := make([]domain.SensorReading, 0, page.Limit)
	for rows.Next() {
		item, err := scanReading(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDatabaseError("iterate sensor readings", err)
	}
	var total int
	if err := q.exec.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM sensor_readings
		WHERE sensor_id = ? AND observed_at >= ? AND observed_at < ?`,
		sensorID, millis(from), millis(until)).Scan(&total); err != nil {
		return nil, 0, mapDatabaseError("count sensor readings", err)
	}
	return items, total, nil
}
