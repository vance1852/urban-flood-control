package middleware

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/auth"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
)

func Authenticate(service *auth.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		token := bearerToken(request.Header.Get("Authorization"))
		principal, err := service.AuthenticateRequest(request.Context(), token)
		if err != nil {
			writeAuthError(writer, request, err)
			return
		}
		ctx := requestctx.WithPrincipal(request.Context(), principal)
		next.ServeHTTP(writer, request.WithContext(ctx))
	})
}

func BearerToken(request *http.Request) string {
	return bearerToken(request.Header.Get("Authorization"))
}

func bearerToken(value string) string {
	parts := strings.Fields(value)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

func writeAuthError(writer http.ResponseWriter, request *http.Request, err error) {
	status := http.StatusUnauthorized
	if apperror.KindOf(err) == apperror.KindForbidden {
		status = http.StatusForbidden
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.Header().Set("WWW-Authenticate", `Bearer realm="urban-flood-control"`)
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(map[string]any{
		"error": map[string]any{
			"code": apperror.CodeOf(err), "message": apperror.PublicMessage(err), "request_id": requestctx.RequestID(request.Context()),
		},
	})
}
