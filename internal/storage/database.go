package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/migrate"
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

type Queries struct {
	exec sqlExecutor
}

type sqlExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func Open(ctx context.Context, path string) (*Store, error) {
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}
	dsn := sqliteDSN(path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	cleanup := func(cause error) (*Store, error) {
		_ = db.Close()
		return nil, cause
	}
	if err := db.PingContext(ctx); err != nil {
		return cleanup(fmt.Errorf("ping sqlite database: %w", err))
	}
	if err := migrate.Up(ctx, db); err != nil {
		return cleanup(fmt.Errorf("migrate sqlite database: %w", err))
	}
	return &Store{db: db}, nil
}

func sqliteDSN(path string) string {
	if path == ":memory:" {
		return "file:flood-control?mode=memory&cache=shared&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	}
	if strings.HasPrefix(path, "file:") {
		separator := "?"
		if strings.Contains(path, "?") {
			separator = "&"
		}
		return path + separator + "_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	return "file:" + url.PathEscape(filepath.ToSlash(abs)) + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Ping(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return apperror.Wrap(apperror.KindUnavailable, "database_unavailable", "database is not ready", err)
	}
	var foreignKeys int
	if err := s.db.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&foreignKeys); err != nil {
		return apperror.Wrap(apperror.KindUnavailable, "database_unavailable", "database readiness check failed", err)
	}
	if foreignKeys != 1 {
		return apperror.New(apperror.KindUnavailable, "foreign_keys_disabled", "database foreign key enforcement is disabled")
	}
	return nil
}

func (s *Store) Queries() *Queries { return &Queries{exec: s.db} }

func (s *Store) ReserveAvailableCrews(ctx context.Context, catchmentID, planID int64, count int, at time.Time) ([]domain.Crew, error) {
	crews, err := s.Queries().ListAvailableCrews(ctx, catchmentID, count)
	if err != nil {
		return nil, err
	}
	if len(crews) < count {
		return nil, apperror.New(apperror.KindConflict, "crew_capacity_insufficient", "not enough response crews are available")
	}
	for index := range crews {
		crews[index], err = s.Queries().ReserveCrew(ctx, crews[index].ID, crews[index].Version, planID, at)
		if err != nil {
			return nil, err
		}
	}
	return crews, nil
}

func (s *Store) InTx(ctx context.Context, fn func(*Queries) error) (err error) {
	if err := ctx.Err(); err != nil {
		return mapContext(err)
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return mapDatabaseError("begin transaction", err)
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			_ = tx.Rollback()
			panic(recovered)
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(&Queries{exec: tx}); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return mapDatabaseError("commit transaction", err)
	}
	return nil
}

func mapContext(err error) error {
	if errors.Is(err, context.Canceled) {
		return apperror.Wrap(apperror.KindUnavailable, "request_canceled", "the operation was canceled", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return apperror.Wrap(apperror.KindUnavailable, "deadline_exceeded", "the operation exceeded its deadline", err)
	}
	return err
}

func mapDatabaseError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return mapContext(err)
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "unique constraint failed") {
		return apperror.Wrap(apperror.KindConflict, "unique_constraint", "a unique business constraint was violated", err)
	}
	if strings.Contains(message, "database is locked") || strings.Contains(message, "busy") {
		return apperror.Wrap(apperror.KindConflict, "database_busy", "the resource was concurrently updated", err)
	}
	if strings.Contains(message, "foreign key constraint failed") || strings.Contains(message, "mismatch") {
		return apperror.Wrap(apperror.KindConflict, "relationship_constraint", "a related resource does not satisfy the operation", err)
	}
	return apperror.Wrap(apperror.KindInternal, "database_error", "database operation failed", fmt.Errorf("%s: %w", operation, err))
}
