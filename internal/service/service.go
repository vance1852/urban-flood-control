package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

type Service struct {
	store *storage.Store
	clock clock.Clock
}

func New(store *storage.Store, clock clock.Clock) *Service {
	return &Service{store: store, clock: clock}
}

func (s *Service) Store() *storage.Store { return s.store }

func principal(ctx context.Context) (requestctx.Principal, error) {
	value, ok := requestctx.PrincipalFrom(ctx)
	if !ok || value.UserID <= 0 {
		return requestctx.Principal{}, apperror.New(apperror.KindUnauthorized, "principal_missing", "authentication context is missing")
	}
	return value, nil
}

func requestID(ctx context.Context) string {
	value := requestctx.RequestID(ctx)
	if value == "" {
		return "internal"
	}
	return value
}

func encode(value any) ([]byte, error) {
	result, err := json.Marshal(value)
	if err != nil {
		return nil, apperror.Wrap(apperror.KindInternal, "response_encode_failed", "operation result could not be encoded", err)
	}
	return result, nil
}

func requestHash(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", apperror.Wrap(apperror.KindValidation, "request_invalid", "request could not be normalized", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func validateIdempotencyKey(key string) error {
	key = strings.TrimSpace(key)
	if len(key) < 8 || len(key) > 100 {
		return apperror.New(apperror.KindValidation, "idempotency_key_invalid", "idempotency key must contain between 8 and 100 characters")
	}
	for _, char := range key {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-' || char == '_' || char == ':' {
			continue
		}
		return apperror.New(apperror.KindValidation, "idempotency_key_invalid", "idempotency key contains unsupported characters")
	}
	return nil
}

func existingIdempotency(ctx context.Context, q *storage.Queries, actorID int64, key, method, path, hash string, now time.Time, target any) (bool, error) {
	record, err := q.IdempotencyByActorKey(ctx, actorID, key)
	if err != nil {
		if apperror.KindOf(err) == apperror.KindNotFound {
			return false, nil
		}
		return false, err
	}
	if !storage.IdempotencyMatches(record, method, path, hash, now) {
		return false, apperror.New(apperror.KindConflict, "idempotency_key_reused", "idempotency key was already used for a different or expired request")
	}
	if err := json.Unmarshal(record.Response, target); err != nil {
		return false, apperror.Wrap(apperror.KindInternal, "idempotency_response_corrupt", "stored idempotency response is invalid", err)
	}
	return true, nil
}

func contextError(ctx context.Context, operation string) error {
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			return apperror.Wrap(apperror.KindUnavailable, "request_canceled", operation+" was canceled", err)
		}
		return apperror.Wrap(apperror.KindUnavailable, "deadline_exceeded", operation+" exceeded its deadline", err)
	}
	return nil
}

func normalizeIncidentTransitionError(err error) error {
	if err == nil {
		return nil
	}
	var businessError *apperror.Error
	if errors.As(err, &businessError) {
		return errors.New(err.Error())
	}
	return err
}

func objectID(id int64) string { return fmt.Sprintf("%d", id) }
