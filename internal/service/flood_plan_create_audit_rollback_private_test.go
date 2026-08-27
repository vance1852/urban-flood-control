package service

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
	"github.com/vance1852/urban-flood-control/internal/storage"
	_ "modernc.org/sqlite"
)

func TestPlanAuditFailureRollsBackPlanAndSteps(t *testing.T) {
	base := context.Background()
	databasePath := filepath.Join(t.TempDir(), "plan-audit.db")
	store, err := storage.Open(base, databasePath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	raw, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	user, err := store.Queries().CreateUser(base, domain.User{Username: "plan-author", PasswordHash: "hash", DisplayName: "Plan Author", Role: domain.RoleOperator, Active: true, CreatedAt: serviceNow, UpdatedAt: serviceNow})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	catchment, err := store.Queries().CreateCatchment(base, domain.Catchment{Code: "PLAN_BASIN", Name: "Plan basin", AreaSquareKM: 12, WarningDepthMM: 200, CriticalDepthMM: 400, Timezone: "UTC", Active: true, Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow})
	if err != nil {
		t.Fatalf("CreateCatchment: %v", err)
	}
	sensor, err := store.Queries().CreateSensor(base, domain.Sensor{CatchmentID: catchment.ID, Code: "PLAN_DEPTH", Name: "Plan depth", Kind: domain.SensorWaterDepth, Unit: "mm", Active: true, Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow})
	if err != nil {
		t.Fatalf("CreateSensor: %v", err)
	}
	reading, err := store.Queries().CreateReading(base, domain.SensorReading{SensorID: sensor.ID, Sequence: 1, Value: 450, Quality: "good", ObservedAt: serviceNow, ReceivedAt: serviceNow, RequestID: "req-plan-audit"})
	if err != nil {
		t.Fatalf("CreateReading: %v", err)
	}
	incident, err := store.Queries().CreateIncident(base, domain.Incident{CatchmentID: catchment.ID, TriggerReadingID: reading.ID, Code: "INC-PLAN-AUDIT", Severity: domain.SeverityCritical, Status: domain.IncidentAcknowledged, Summary: "Critical plan audit incident", Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow})
	if err != nil {
		t.Fatalf("CreateIncident: %v", err)
	}
	if _, err := raw.ExecContext(base, `CREATE TRIGGER reject_plan_audit BEFORE INSERT ON audit_events WHEN NEW.action = 'response_plan.created' BEGIN SELECT RAISE(FAIL, 'forced plan audit failure'); END`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}
	ctx := requestctx.WithRequestID(base, "req-plan-audit")
	ctx = requestctx.WithPrincipal(ctx, requestctx.Principal{UserID: user.ID, Username: user.Username, DisplayName: user.DisplayName, Role: user.Role})
	application := New(store, clock.Fixed{Time: serviceNow})
	input := CreatePlanInput{IncidentID: incident.ID, Name: "Underpass response", MinSeverity: domain.SeverityWarning, Steps: []PlanStepInput{{Name: "Close road", Mandatory: true}, {Name: "Deploy pump", Mandatory: true}}}
	failed, err := application.CreatePlan(ctx, input)
	if err == nil {
		t.Fatal("CreatePlan succeeded despite audit failure")
	}
	if _, lookupErr := store.Queries().PlanByID(base, failed.Plan.ID); apperror.KindOf(lookupErr) != apperror.KindNotFound {
		t.Errorf("audit failure leaked response plan: %v", lookupErr)
	}
	if steps, lookupErr := store.Queries().StepsByPlan(base, failed.Plan.ID); lookupErr != nil || len(steps) != 0 {
		t.Errorf("audit failure leaked plan steps: len=%d err=%v", len(steps), lookupErr)
	}
	if _, err := raw.ExecContext(base, `DROP TRIGGER reject_plan_audit`); err != nil {
		t.Fatalf("drop failure trigger: %v", err)
	}
	retried, err := application.CreatePlan(ctx, input)
	if err != nil {
		t.Fatalf("retry after audit recovery failed: %v", err)
	}
	if retried.Plan.Status != domain.PlanDraft || len(retried.Steps) != len(input.Steps) {
		t.Errorf("successful retry returned incomplete plan: %#v", retried)
	}
}
