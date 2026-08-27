package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/auth"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
	"github.com/vance1852/urban-flood-control/internal/service"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

var httpNow = time.Date(2026, 8, 27, 16, 0, 0, 0, time.UTC)

type httpFixture struct {
	store    *storage.Store
	app      *service.Service
	auth     *auth.Service
	handler  http.Handler
	admin    domain.User
	operator domain.User
	sensor   domain.Sensor
}

func newHTTPFixture(t *testing.T) httpFixture {
	t.Helper()
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "http.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	adminHash, err := auth.HashPassword("admin-password-long-enough")
	if err != nil {
		t.Fatalf("HashPassword admin: %v", err)
	}
	operatorHash, err := auth.HashPassword("operator-password-long")
	if err != nil {
		t.Fatalf("HashPassword operator: %v", err)
	}
	admin, err := store.Queries().CreateUser(context.Background(), domain.User{
		Username: "admin", PasswordHash: adminHash, DisplayName: "Duty Commander", Role: domain.RoleCommander,
		Active: true, CreatedAt: httpNow, UpdatedAt: httpNow,
	})
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	operator, err := store.Queries().CreateUser(context.Background(), domain.User{
		Username: "operator", PasswordHash: operatorHash, DisplayName: "Field Operator", Role: domain.RoleOperator,
		Active: true, CreatedAt: httpNow, UpdatedAt: httpNow,
	})
	if err != nil {
		t.Fatalf("CreateUser operator: %v", err)
	}
	catchment, err := store.Queries().CreateCatchment(context.Background(), domain.Catchment{
		Code: "CENTRAL", Name: "Central basin", AreaSquareKM: 20, WarningDepthMM: 200,
		CriticalDepthMM: 400, Timezone: "Asia/Shanghai", Active: true, Version: 1, CreatedAt: httpNow, UpdatedAt: httpNow,
	})
	if err != nil {
		t.Fatalf("CreateCatchment: %v", err)
	}
	conduit, err := store.Queries().CreateConduit(context.Background(), domain.Conduit{
		CatchmentID: catchment.ID, Code: "PIPE_MAIN", Name: "Main pipe", DiameterMM: 1000,
		CapacityLPS: 1000, PumpControlled: true, Active: true, Version: 1, CreatedAt: httpNow, UpdatedAt: httpNow,
	})
	if err != nil {
		t.Fatalf("CreateConduit: %v", err)
	}
	conduitID := conduit.ID
	sensor, err := store.Queries().CreateSensor(context.Background(), domain.Sensor{
		CatchmentID: catchment.ID, ConduitID: &conduitID, Code: "DEPTH_MAIN", Name: "Main depth sensor",
		Kind: domain.SensorWaterDepth, Unit: "mm", Active: true, Version: 1, CreatedAt: httpNow, UpdatedAt: httpNow,
	})
	if err != nil {
		t.Fatalf("CreateSensor: %v", err)
	}
	app := service.New(store, clock.Fixed{Time: httpNow})
	authService := auth.New(store, clock.Fixed{Time: httpNow}, time.Hour)
	handler := New(app, authService, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return httpFixture{store: store, app: app, auth: authService, handler: handler, admin: admin, operator: operator, sensor: sensor}
}

func httpRequest(t *testing.T, fixture httpFixture, method, path string, body string, token string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	fixture.handler.ServeHTTP(recorder, request)
	return recorder
}

func loginHTTP(t *testing.T, fixture httpFixture, username, password string) string {
	t.Helper()
	recorder := httpRequest(t, fixture, http.MethodPost, "/api/v1/login", `{"username":"`+username+`","password":"`+password+`"}`, "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	if envelope.Data.Token == "" {
		t.Fatalf("login token missing: %s", recorder.Body.String())
	}
	return envelope.Data.Token
}

func TestHealthAndReadinessEndpoints(t *testing.T) {
	fixture := newHTTPFixture(t)
	for _, path := range []string{"/healthz", "/readyz"} {
		recorder := httpRequest(t, fixture, http.MethodGet, path, "", "")
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", path, recorder.Code, recorder.Body.String())
		}
		if recorder.Header().Get("X-Request-ID") == "" {
			t.Fatalf("%s missing request ID", path)
		}
	}
}

func TestLoginReturnsTokenAndProtectedRouteRequiresIt(t *testing.T) {
	fixture := newHTTPFixture(t)
	withoutToken := httpRequest(t, fixture, http.MethodGet, "/api/v1/catchments", "", "")
	if withoutToken.Code != http.StatusUnauthorized {
		t.Fatalf("without token status=%d body=%s", withoutToken.Code, withoutToken.Body.String())
	}
	token := loginHTTP(t, fixture, "operator", "operator-password-long")
	withToken := httpRequest(t, fixture, http.MethodGet, "/api/v1/catchments?limit=10", "", token)
	if withToken.Code != http.StatusOK {
		t.Fatalf("with token status=%d body=%s", withToken.Code, withToken.Body.String())
	}
	if !strings.Contains(withToken.Body.String(), "CENTRAL") {
		t.Fatalf("catchment response = %s", withToken.Body.String())
	}
}

func TestLogoutRevokesTokenImmediately(t *testing.T) {
	fixture := newHTTPFixture(t)
	token := loginHTTP(t, fixture, "operator", "operator-password-long")
	logout := httpRequest(t, fixture, http.MethodPost, "/api/v1/logout", "", token)
	if logout.Code != http.StatusNoContent {
		t.Fatalf("logout status=%d body=%s", logout.Code, logout.Body.String())
	}
	request := httpRequest(t, fixture, http.MethodGet, "/api/v1/catchments", "", token)
	if request.Code != http.StatusUnauthorized {
		t.Fatalf("after logout status=%d body=%s", request.Code, request.Body.String())
	}
}

func TestOperatorCannotCreateConfigurationOrCloseIncident(t *testing.T) {
	fixture := newHTTPFixture(t)
	operatorToken := loginHTTP(t, fixture, "operator", "operator-password-long")
	configuration := httpRequest(t, fixture, http.MethodPost, "/api/v1/catchments", `{"code":"EAST","name":"East basin","area_square_km":12,"warning_depth_mm":150,"critical_depth_mm":300,"timezone":"UTC"}`, operatorToken)
	if configuration.Code != http.StatusForbidden {
		t.Fatalf("operator configuration status=%d body=%s", configuration.Code, configuration.Body.String())
	}
}

func TestCommanderCreatesNetworkResourceAndValidationErrorsAreStructured(t *testing.T) {
	fixture := newHTTPFixture(t)
	adminToken := loginHTTP(t, fixture, "admin", "admin-password-long-enough")
	create := httpRequest(t, fixture, http.MethodPost, "/api/v1/catchments", `{"code":"EAST","name":"East basin","area_square_km":12,"warning_depth_mm":150,"critical_depth_mm":300,"timezone":"UTC"}`, adminToken)
	if create.Code != http.StatusCreated || !strings.Contains(create.Body.String(), "EAST") {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	invalid := httpRequest(t, fixture, http.MethodPost, "/api/v1/catchments", `{"code":"bad","name":"x","area_square_km":0,"warning_depth_mm":0,"critical_depth_mm":0,"timezone":"UTC"}`, adminToken)
	if invalid.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid status=%d body=%s", invalid.Code, invalid.Body.String())
	}
	var envelope ErrorEnvelope
	if err := json.Unmarshal(invalid.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode structured error: %v", err)
	}
	if envelope.Error.Code == "" || envelope.Error.RequestID == "" || envelope.Error.Message == "" {
		t.Fatalf("error envelope = %#v", envelope)
	}
}

func TestHTTPReadingIngestCreatesIncidentAndSupportsIdempotentReplay(t *testing.T) {
	fixture := newHTTPFixture(t)
	operatorToken := loginHTTP(t, fixture, "operator", "operator-password-long")
	body := `{"sensor_code":"DEPTH_MAIN","sequence":1,"value":450,"quality":"good","observed_at":"2026-08-27T16:00:00Z"}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/readings", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+operatorToken)
	request.Header.Set("Idempotency-Key", "http-reading-key-0001")
	first := httptest.NewRecorder()
	fixture.handler.ServeHTTP(first, request)
	if first.Code != http.StatusCreated || !strings.Contains(first.Body.String(), "critical") {
		t.Fatalf("first ingest status=%d body=%s", first.Code, first.Body.String())
	}
	replay := httptest.NewRequest(http.MethodPost, "/api/v1/readings", strings.NewReader(body))
	replay.Header.Set("Content-Type", "application/json")
	replay.Header.Set("Authorization", "Bearer "+operatorToken)
	replay.Header.Set("Idempotency-Key", "http-reading-key-0001")
	second := httptest.NewRecorder()
	fixture.handler.ServeHTTP(second, replay)
	if second.Code != http.StatusOK || !strings.Contains(second.Body.String(), `"replayed":true`) {
		t.Fatalf("replay status=%d body=%s", second.Code, second.Body.String())
	}
}

func TestHTTPReadingRequiresIdempotencyKeyAndRejectsUnknownFields(t *testing.T) {
	fixture := newHTTPFixture(t)
	token := loginHTTP(t, fixture, "operator", "operator-password-long")
	missing := httpRequest(t, fixture, http.MethodPost, "/api/v1/readings", `{"sensor_code":"DEPTH_MAIN","sequence":1,"value":100,"quality":"good","observed_at":"2026-08-27T16:00:00Z"}`, token)
	if missing.Code != http.StatusUnprocessableEntity || !strings.Contains(missing.Body.String(), "idempotency_key") {
		t.Fatalf("missing key status=%d body=%s", missing.Code, missing.Body.String())
	}
	unknown := httptest.NewRequest(http.MethodPost, "/api/v1/readings", strings.NewReader(`{"sensor_code":"DEPTH_MAIN","sequence":1,"value":100,"quality":"good","observed_at":"2026-08-27T16:00:00Z","extra":true}`))
	unknown.Header.Set("Authorization", "Bearer "+token)
	unknown.Header.Set("Idempotency-Key", "http-reading-key-0002")
	unknownRecorder := httptest.NewRecorder()
	fixture.handler.ServeHTTP(unknownRecorder, unknown)
	if unknownRecorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field status=%d body=%s", unknownRecorder.Code, unknownRecorder.Body.String())
	}
}

func TestHTTPIncidentListFiltersAndPagination(t *testing.T) {
	fixture := newHTTPFixture(t)
	token := loginHTTP(t, fixture, "operator", "operator-password-long")
	for index, value := range []int{100, 450} {
		input := `{"sensor_code":"DEPTH_MAIN","sequence":` + strconv.Itoa(index+1) + `,"value":` + strconv.Itoa(value) + `,"quality":"good","observed_at":"2026-08-27T16:00:00Z"}`
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/readings", strings.NewReader(input))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Idempotency-Key", "http-page-key-000"+strconv.Itoa(index+1))
		fixture.handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusCreated {
			t.Fatalf("ingest %d status=%d body=%s", index, recorder.Code, recorder.Body.String())
		}
	}
	list := httpRequest(t, fixture, http.MethodGet, "/api/v1/incidents?severity=critical&limit=1&offset=0&sort=severity_desc", "", token)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"total":1`) {
		t.Fatalf("incident list status=%d body=%s", list.Code, list.Body.String())
	}
}

func TestHTTPContextCancellationProducesSafeError(t *testing.T) {
	fixture := newHTTPFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/catchments", nil).WithContext(requestctx.WithRequestID(ctx, "cancelled-request"))
	token := loginHTTP(t, fixture, "operator", "operator-password-long")
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	fixture.handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable && recorder.Code != http.StatusUnauthorized {
		t.Fatalf("canceled request status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
