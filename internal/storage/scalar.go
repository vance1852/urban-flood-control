package storage

import (
	"database/sql"
	"encoding/json"
	"time"
)

func millis(value time.Time) int64 { return value.UTC().UnixMilli() }

func timeFromMillis(value int64) time.Time { return time.UnixMilli(value).UTC() }

func nullableMillis(value *time.Time) any {
	if value == nil {
		return nil
	}
	return millis(*value)
}

func timePointer(value sql.NullInt64) *time.Time {
	if !value.Valid {
		return nil
	}
	result := timeFromMillis(value.Int64)
	return &result
}

func intPointer(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	result := value.Int64
	return &result
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func jsonBytes(value any) ([]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}
