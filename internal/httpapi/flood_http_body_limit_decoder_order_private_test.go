package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeJSONRejectsBodyBeyondConfiguredLimit(t *testing.T) {
	payload := "{\"payload\":\"" + strings.Repeat("x", (1<<20)+64) + "\"}"
	request := httptest.NewRequest("POST", "/api/v1/readings", strings.NewReader(payload))
	recorder := httptest.NewRecorder()
	var decoded map[string]string
	err := decodeJSON(recorder, request, &decoded)
	if err == nil {
		t.Fatalf("oversized JSON bypassed body limit: decoded bytes=%d", len(decoded["payload"]))
	}
}
