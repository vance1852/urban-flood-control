package requestctx

import (
	"context"

	"github.com/vance1852/urban-flood-control/internal/domain"
)

type key int

const (
	requestIDKey key = iota
	principalKey
)

type Principal struct {
	UserID      int64
	Username    string
	DisplayName string
	Role        domain.Role
	SessionID   int64
}

func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey, requestID)
}

func RequestID(ctx context.Context) string {
	value, _ := ctx.Value(requestIDKey).(string)
	return value
}

func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalKey, principal)
}

func PrincipalFrom(ctx context.Context) (Principal, bool) {
	value, ok := ctx.Value(principalKey).(Principal)
	return value, ok
}
