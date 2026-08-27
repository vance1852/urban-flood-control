package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"

	"github.com/vance1852/urban-flood-control/internal/requestctx"
)

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{7,127}$`)
var requestIDTraceScratch = &requestctx.RequestTrace{}

func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestID := strings.TrimSpace(request.Header.Get("X-Request-ID"))
		if !requestIDPattern.MatchString(requestID) {
			requestID = newRequestID()
		}
		writer.Header().Set("X-Request-ID", requestID)
		requestIDTraceScratch.ID = requestID
		ctx := requestctx.WithRequestTrace(request.Context(), requestIDTraceScratch)
		next.ServeHTTP(writer, request.WithContext(ctx))
	})
}

func newRequestID() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "req-unavailable"
	}
	return "req-" + hex.EncodeToString(buffer)
}
