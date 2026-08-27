package middleware

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vance1852/urban-flood-control/internal/requestctx"
)

func TestRequestIDUsesValidIncomingValue(t *testing.T) {
	called := false
	handler := RequestID(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		called = true
		if got := requestctx.RequestID(request.Context()); got != "client-request-1" {
			t.Fatalf("request context id = %q", got)
		}
		writer.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	request.Header.Set("X-Request-ID", "client-request-1")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if !called || recorder.Header().Get("X-Request-ID") != "client-request-1" || recorder.Code != http.StatusNoContent {
		t.Fatalf("called=%v response=%d headers=%v", called, recorder.Code, recorder.Header())
	}
}

func TestRequestIDReplacesInvalidIncomingValue(t *testing.T) {
	var contextID string
	handler := RequestID(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		contextID = requestctx.RequestID(request.Context())
		writer.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	request.Header.Set("X-Request-ID", "bad id with spaces")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if contextID == "" || contextID == "bad id with spaces" || recorder.Header().Get("X-Request-ID") != contextID {
		t.Fatalf("generated request id = %q header=%q", contextID, recorder.Header().Get("X-Request-ID"))
	}
}

func TestBearerTokenParsing(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   string
	}{
		{"valid", "Bearer abc123", "abc123"},
		{"case insensitive", "bearer abc123", "abc123"},
		{"missing scheme", "abc123", ""},
		{"extra part", "Bearer abc123 extra", ""},
		{"empty", "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := bearerToken(test.header); got != test.want {
				t.Fatalf("bearerToken(%q) = %q, want %q", test.header, got, test.want)
			}
		})
	}
}

func TestRecoveryConvertsPanicToSafeError(t *testing.T) {
	handler := Recovery(slogDiscard(), http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("secret panic") }))
	request := httptest.NewRequest(http.MethodGet, "/panic", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("panic status = %d", recorder.Code)
	}
	if strings.Contains(recorder.Body.String(), "secret panic") {
		t.Fatalf("panic detail leaked: %s", recorder.Body.String())
	}
}

func TestAccessLogPreservesStatusAndRequestContext(t *testing.T) {
	requestID := requestctx.WithRequestID(context.Background(), "request-log-1")
	request := httptest.NewRequest(http.MethodPost, "/api", nil).WithContext(requestID)
	recorder := httptest.NewRecorder()
	handler := AccessLog(slogDiscard(), http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if requestctx.RequestID(request.Context()) != "request-log-1" {
			t.Fatal("request ID was lost")
		}
		writer.WriteHeader(http.StatusAccepted)
		_, _ = writer.Write([]byte("accepted"))
	}))
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusAccepted || recorder.Body.String() != "accepted" {
		t.Fatalf("response status=%d body=%q", recorder.Code, recorder.Body.String())
	}
}

func slogDiscard() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
