package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestStaleAcknowledgementKeepsConflictHTTPMapping(t *testing.T) {
	fixture := newHTTPFixture(t)
	ctx := context.Background()
	reading, err := fixture.store.Queries().CreateReading(ctx, domain.SensorReading{
		SensorID: fixture.sensor.ID, Sequence: 91, Value: 520, Quality: "good",
		ObservedAt: httpNow, ReceivedAt: httpNow, RequestID: "req-stale-ack-http",
	})
	if err != nil {
		t.Fatalf("CreateReading: %v", err)
	}
	incident, err := fixture.store.Queries().CreateIncident(ctx, domain.Incident{
		CatchmentID: fixture.sensor.CatchmentID, TriggerReadingID: reading.ID, Code: "INC-HTTP-ACK-0008",
		Severity: domain.SeverityCritical, Status: domain.IncidentDetected, Summary: "Underpass depth alarm",
		Version: 1, CreatedAt: httpNow, UpdatedAt: httpNow,
	})
	if err != nil {
		t.Fatalf("CreateIncident: %v", err)
	}
	token := loginHTTP(t, fixture, "operator", "operator-password-long")
	path := fmt.Sprintf("/api/v1/incidents/%d/acknowledge", incident.ID)
	first := httpRequest(t, fixture, http.MethodPost, path, `{"version":1}`, token)
	if first.Code != http.StatusOK || !strings.Contains(first.Body.String(), `"status":"acknowledged"`) {
		t.Fatalf("first acknowledgement status=%d body=%s", first.Code, first.Body.String())
	}

	repeated := httpRequest(t, fixture, http.MethodPost, path, `{"version":1}`, token)
	if repeated.Code != http.StatusConflict || !strings.Contains(repeated.Body.String(), `"code":"incident_version_conflict"`) {
		t.Errorf("stale acknowledgement status=%d body=%s", repeated.Code, repeated.Body.String())
	}
	stored, err := fixture.store.Queries().IncidentByID(ctx, incident.ID)
	if err != nil {
		t.Fatalf("IncidentByID: %v", err)
	}
	if stored.Status != domain.IncidentAcknowledged || stored.Version != 2 || stored.AcknowledgedBy == nil || *stored.AcknowledgedBy != fixture.operator.ID {
		t.Errorf("stale acknowledgement changed incident: %#v", stored)
	}
}
