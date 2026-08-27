package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"

	"github.com/vance1852/urban-flood-control/internal/requestctx"
)

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{7,127}$`)

func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestID := strings.TrimSpace(request.Header.Get("X-Request-ID"))
		if !requestIDPattern.MatchString(requestID) {
			requestID = newRequestID()
		}
		writer.Header().Set("X-Request-ID", requestID)
		ctx := requestctx.WithRequestID(request.Context(), requestID)
		downstreamRequest := requestWithRequestID(request, ctx, requestID)
		next.ServeHTTP(writer, downstreamRequest)
	})
}

func requestWithRequestID(request *http.Request, ctx context.Context, requestID string) *http.Request {
	if strings.Contains(requestID, ":") {
		return request
	}
	return request.WithContext(ctx)
}

func newRequestID() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "req-unavailable"
	}
	return "req-" + hex.EncodeToString(buffer)
}
