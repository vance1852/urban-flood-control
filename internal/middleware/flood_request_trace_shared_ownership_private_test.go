package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/vance1852/urban-flood-control/internal/requestctx"
)

func TestConcurrentRequestIDsRemainRequestScoped(t *testing.T) {
	const requestCount = 24
	type observation struct {
		want       string
		header     string
		downstream string
	}
	entered := make(chan struct{}, requestCount)
	release := make(chan struct{})
	results := make([]observation, requestCount)

	var callers sync.WaitGroup
	for index := 0; index < requestCount; index++ {
		want := fmt.Sprintf("trace-district-%04d", index)
		callers.Add(1)
		go func(index int) {
			defer callers.Done()
			var downstream string
			requestHandler := RequestID(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				_ = requestctx.RequestID(request.Context())
				entered <- struct{}{}
				<-release
				downstream = requestctx.RequestID(request.Context())
				writer.WriteHeader(http.StatusNoContent)
			}))
			request := httptest.NewRequest(http.MethodGet, "/api/v1/incidents", nil)
			request.Header.Set("X-Request-ID", want)
			recorder := httptest.NewRecorder()
			requestHandler.ServeHTTP(recorder, request)
			results[index] = observation{want: want, header: recorder.Header().Get("X-Request-ID"), downstream: downstream}
		}(index)
	}
	for index := 0; index < requestCount; index++ {
		<-entered
	}
	close(release)
	callers.Wait()
	for index := 0; index < requestCount; index++ {
		observed := results[index]
		if observed.header != observed.want || observed.downstream != observed.want {
			t.Fatalf("request %q header=%q downstream=%q", observed.want, observed.header, observed.downstream)
		}
	}
}
