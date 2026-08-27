package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (q *Queries) CreateUser(ctx context.Context, user domain.User) (domain.User, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO users(username, password_hash, display_name, role, active, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?)`,
		strings.ToLower(strings.TrimSpace(user.Username)), user.PasswordHash, strings.TrimSpace(user.DisplayName),
		user.Role, boolInt(user.Active), millis(user.CreatedAt), millis(user.UpdatedAt),
	)
	if err != nil {
		return domain.User{}, mapDatabaseError("create user", err)
	}
	user.ID, err = result.LastInsertId()
	if err != nil {
		return domain.User{}, mapDatabaseError("read created user id", err)
	}
	return user, nil
}

func (q *Queries) UserByUsername(ctx context.Context, username string) (domain.User, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, username, password_hash, display_name, role, active, created_at, updated_at
		FROM users WHERE username = ? COLLATE NOCASE`, strings.TrimSpace(username))
	return scanUser(row)
}

func (q *Queries) UserByID(ctx context.Context, id int64) (domain.User, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT id, username, password_hash, display_name, role, active, created_at, updated_at
		FROM users WHERE id = ?`, id)
	return scanUser(row)
}

type rowScanner interface{ Scan(...any) error }

func scanUser(row rowScanner) (domain.User, error) {
	var user domain.User
	var active int
	var createdAt, updatedAt int64
	if err := row.Scan(&user.ID, &user.Username, &user.PasswordHash, &user.DisplayName, &user.Role, &active, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.User{}, apperror.New(apperror.KindNotFound, "user_not_found", "user was not found")
		}
		return domain.User{}, mapDatabaseError("read user", err)
	}
	user.Active = active == 1
	user.CreatedAt = timeFromMillis(createdAt)
	user.UpdatedAt = timeFromMillis(updatedAt)
	return user, nil
}

func (q *Queries) CreateSession(ctx context.Context, session domain.Session) (domain.Session, error) {
	result, err := q.exec.ExecContext(ctx, `
		INSERT INTO sessions(user_id, token_hash, expires_at, revoked_at, created_at, last_seen_at)
		VALUES(?, ?, ?, ?, ?, ?)`,
		session.UserID, session.TokenHash, millis(session.ExpiresAt), nullableMillis(session.RevokedAt),
		millis(session.CreatedAt), millis(session.LastSeen),
	)
	if err != nil {
		return domain.Session{}, mapDatabaseError("create session", err)
	}
	session.ID, err = result.LastInsertId()
	if err != nil {
		return domain.Session{}, mapDatabaseError("read created session id", err)
	}
	return session, nil
}

func (q *Queries) SessionWithUserByHash(ctx context.Context, tokenHash string) (domain.Session, domain.User, error) {
	row := q.exec.QueryRowContext(ctx, `
		SELECT s.id, s.user_id, s.token_hash, s.expires_at, s.revoked_at, s.created_at, s.last_seen_at,
		       u.id, u.username, u.password_hash, u.display_name, u.role, u.active, u.created_at, u.updated_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ?`, tokenHash)
	var session domain.Session
	var user domain.User
	var expiresAt, sessionCreated, lastSeen, userCreated, userUpdated int64
	var revokedAt sql.NullInt64
	var active int
	err := row.Scan(
		&session.ID, &session.UserID, &session.TokenHash, &expiresAt, &revokedAt, &sessionCreated, &lastSeen,
		&user.ID, &user.Username, &user.PasswordHash, &user.DisplayName, &user.Role, &active, &userCreated, &userUpdated,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Session{}, domain.User{}, apperror.New(apperror.KindUnauthorized, "session_invalid", "session token is invalid")
		}
		return domain.Session{}, domain.User{}, mapDatabaseError("read session", err)
	}
	session.ExpiresAt = timeFromMillis(expiresAt)
	session.RevokedAt = timePointer(revokedAt)
	session.CreatedAt = timeFromMillis(sessionCreated)
	session.LastSeen = timeFromMillis(lastSeen)
	user.Active = active == 1
	user.CreatedAt = timeFromMillis(userCreated)
	user.UpdatedAt = timeFromMillis(userUpdated)
	return session, user, nil
}

func (q *Queries) TouchSession(ctx context.Context, id int64, seenAt time.Time) error {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE sessions SET last_seen_at = ?
		WHERE id = ? AND revoked_at IS NULL AND expires_at > ?`, millis(seenAt), id, millis(seenAt))
	if err != nil {
		return mapDatabaseError("touch session", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDatabaseError("read touched session count", err)
	}
	if affected != 1 {
		return apperror.New(apperror.KindUnauthorized, "session_inactive", "session is revoked or expired")
	}
	return nil
}

func (q *Queries) RevokeSession(ctx context.Context, tokenHash string, revokedAt time.Time) (bool, error) {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE sessions SET revoked_at = ?
		WHERE token_hash = ? AND revoked_at IS NULL`, millis(revokedAt), tokenHash)
	if err != nil {
		return false, mapDatabaseError("revoke session", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDatabaseError("read revoked session count", err)
	}
	return affected == 1, nil
}

func (q *Queries) RevokeUserSessions(ctx context.Context, userID int64, revokedAt time.Time) (int64, error) {
	result, err := q.exec.ExecContext(ctx, `
		UPDATE sessions SET revoked_at = ?
		WHERE user_id = ? AND revoked_at IS NULL`, millis(revokedAt), userID)
	if err != nil {
		return 0, mapDatabaseError("revoke user sessions", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDatabaseError("read revoked user session count", err)
	}
	return affected, nil
}

func (q *Queries) DeleteExpiredSessions(ctx context.Context, now time.Time, limit int) (int64, error) {
	result, err := q.exec.ExecContext(ctx, `
		DELETE FROM sessions WHERE id IN (
			SELECT id FROM sessions
			WHERE expires_at <= ? OR (revoked_at IS NOT NULL AND revoked_at <= ?)
			ORDER BY id LIMIT ?
		)`, millis(now), millis(now.Add(-24*time.Hour)), limit)
	if err != nil {
		return 0, mapDatabaseError("delete expired sessions", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read expired session count: %w", err)
	}
	return affected, nil
}
