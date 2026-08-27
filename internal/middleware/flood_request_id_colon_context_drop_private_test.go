package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vance1852/urban-flood-control/internal/requestctx"
)

func TestColonRequestIDPropagatesToDownstreamContext(t *testing.T) {
	const incoming = "trace:district:0030"
	var downstream string
	handler := RequestID(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		downstream = requestctx.RequestID(request.Context())
		writer.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/api/v1/incidents", nil)
	request.Header.Set("X-Request-ID", incoming)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Header().Get("X-Request-ID") != incoming || downstream != incoming {
		t.Fatalf("request id header=%q downstream=%q", recorder.Header().Get("X-Request-ID"), downstream)
	}
}
