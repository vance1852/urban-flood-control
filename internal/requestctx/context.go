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

type RequestTrace struct {
	ID string
}

type Principal struct {
	UserID      int64
	Username    string
	DisplayName string
	Role        domain.Role
	SessionID   int64
}

func WithRequestTrace(ctx context.Context, trace *RequestTrace) context.Context {
	return context.WithValue(ctx, requestIDKey, trace)
}

func WithRequestID(ctx context.Context, requestID string) context.Context {
	return WithRequestTrace(ctx, &RequestTrace{ID: requestID})
}

func RequestID(ctx context.Context) string {
	trace, _ := ctx.Value(requestIDKey).(*RequestTrace)
	if trace == nil {
		return ""
	}
	return trace.ID
}

func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalKey, principal)
}

func PrincipalFrom(ctx context.Context) (Principal, bool) {
	value, ok := ctx.Value(principalKey).(Principal)
	return value, ok
}
