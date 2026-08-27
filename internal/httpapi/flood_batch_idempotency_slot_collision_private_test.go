package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBatchIdempotencyKeyRemainsUniqueBeyondSecondItem(t *testing.T) {
	fixture := newHTTPFixture(t)
	token := loginHTTP(t, fixture, "operator", "operator-password-long")
	body := fmt.Sprintf(`{"items":[{"sensor_code":"DEPTH_MAIN","sequence":1,"value":100,"quality":"good","observed_at":%q},{"sensor_code":"DEPTH_MAIN","sequence":2,"value":110,"quality":"good","observed_at":%q},{"sensor_code":"DEPTH_MAIN","sequence":3,"value":120,"quality":"good","observed_at":%q}]}`, httpNow.Format("2006-01-02T15:04:05Z07:00"), httpNow.Format("2006-01-02T15:04:05Z07:00"), httpNow.Format("2006-01-02T15:04:05Z07:00"))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/readings/batch", strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Idempotency-Key", "batch-three-0025")
	recorder := httptest.NewRecorder()
	fixture.handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusMultiStatus || strings.Contains(recorder.Body.String(), "idempotency_key_reused") {
		t.Fatalf("three-item batch status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
