package middleware

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/vance1852/urban-flood-control/internal/requestctx"
)

func Recovery(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				requestID := requestctx.RequestID(request.Context())
				logger.ErrorContext(request.Context(), "http panic recovered",
					"panic", recovered, "request_id", requestID, "stack", string(debug.Stack()))
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(writer).Encode(map[string]any{
					"error": map[string]any{
						"code": "internal_error", "message": "the service could not complete the request", "request_id": requestID,
					},
				})
			}
		}()
		next.ServeHTTP(writer, request)
	})
}
