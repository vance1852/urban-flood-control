package migrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed sql/*.sql
var migrationFiles embed.FS

type Migration struct {
	Version  int
	Name     string
	SQL      string
	Checksum string
}

func List() ([]Migration, error) {
	entries, err := fs.Glob(migrationFiles, "sql/*.sql")
	if err != nil {
		return nil, fmt.Errorf("list migrations: %w", err)
	}
	result := make([]Migration, 0, len(entries))
	for _, name := range entries {
		base := name[strings.LastIndex(name, "/")+1:]
		prefix, _, ok := strings.Cut(base, "_")
		if !ok {
			return nil, fmt.Errorf("migration %q does not use VERSION_name.sql", base)
		}
		version, err := strconv.Atoi(prefix)
		if err != nil || version <= 0 {
			return nil, fmt.Errorf("migration %q has invalid version", base)
		}
		content, err := migrationFiles.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", base, err)
		}
		sum := sha256.Sum256(content)
		result = append(result, Migration{
			Version:  version,
			Name:     base,
			SQL:      string(content),
			Checksum: hex.EncodeToString(sum[:]),
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Version < result[j].Version })
	for index, migration := range result {
		if index > 0 && result[index-1].Version == migration.Version {
			return nil, fmt.Errorf("duplicate migration version %d", migration.Version)
		}
	}
	return result, nil
}

func Up(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			checksum TEXT NOT NULL,
			applied_at INTEGER NOT NULL
		)`); err != nil {
		return fmt.Errorf("create schema migration table: %w", err)
	}
	migrations, err := List()
	if err != nil {
		return err
	}
	applied, err := appliedMigrations(ctx, db)
	if err != nil {
		return err
	}
	if err := validateHistory(migrations, applied); err != nil {
		return err
	}
	for _, migration := range migrations {
		if _, ok := applied[migration.Version]; ok {
			continue
		}
		if err := applyOne(ctx, db, migration); err != nil {
			return err
		}
	}
	return nil
}

type appliedMigration struct {
	Name     string
	Checksum string
}

func appliedMigrations(ctx context.Context, db *sql.DB) (map[int]appliedMigration, error) {
	rows, err := db.QueryContext(ctx, `SELECT version, name, checksum FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, fmt.Errorf("read schema migrations: %w", err)
	}
	defer rows.Close()
	result := map[int]appliedMigration{}
	for rows.Next() {
		var version int
		var item appliedMigration
		if err := rows.Scan(&version, &item.Name, &item.Checksum); err != nil {
			return nil, fmt.Errorf("scan schema migration: %w", err)
		}
		result[version] = item
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate schema migrations: %w", err)
	}
	return result, nil
}

func validateHistory(available []Migration, applied map[int]appliedMigration) error {
	byVersion := make(map[int]Migration, len(available))
	maxAvailable := 0
	for _, migration := range available {
		byVersion[migration.Version] = migration
		if migration.Version > maxAvailable {
			maxAvailable = migration.Version
		}
	}
	for version, recorded := range applied {
		migration, ok := byVersion[version]
		if !ok {
			if version > maxAvailable {
				return fmt.Errorf("database schema version %d is newer than this binary", version)
			}
			return fmt.Errorf("database contains unknown migration version %d", version)
		}
		if !strings.EqualFold(migration.Checksum, recorded.Checksum) || migration.Name != recorded.Name {
			return fmt.Errorf("migration %d history conflict: database=%s source=%s", version, recorded.Name, migration.Name)
		}
	}
	return nil
}

func applyOne(ctx context.Context, db *sql.DB, migration Migration) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %d: %w", migration.Version, err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err = tx.ExecContext(ctx, migration.SQL); err != nil {
		return fmt.Errorf("execute migration %d %s: %w", migration.Version, migration.Name, err)
	}
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO schema_migrations(version, name, checksum, applied_at) VALUES(?, ?, ?, ?)`,
		migration.Version, migration.Name, migration.Checksum, time.Now().UTC().UnixMilli(),
	); err != nil {
		return fmt.Errorf("record migration %d: %w", migration.Version, err)
	}
	if err = tx.Commit(); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return fmt.Errorf("commit migration %d: %w", migration.Version, err)
	}
	return nil
}
