package service

import (
	"context"
	"strconv"
	"testing"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestCrossPlanStepAdvanceDoesNotMutateForeignPlan(t *testing.T) {
	fixture := newServiceFixture(t)
	queries := fixture.store.Queries()
	makeActivePlan := func(code string, catchment domain.Catchment, sensor domain.Sensor) (domain.ResponsePlan, domain.PlanStep) {
		t.Helper()
		reading, err := queries.CreateReading(context.Background(), domain.SensorReading{
			SensorID: sensor.ID, Sequence: 1, Value: catchment.WarningDepthMM + 20, Quality: "good",
			ObservedAt: serviceNow, ReceivedAt: serviceNow, RequestID: "ownership-" + code,
		})
		if err != nil {
			t.Fatalf("create reading %s: %v", code, err)
		}
		incident, err := queries.CreateIncident(context.Background(), domain.Incident{
			CatchmentID: catchment.ID, TriggerReadingID: reading.ID, Code: "INC-" + code, Severity: domain.SeverityWarning,
			Status: domain.IncidentAcknowledged, Summary: "Ownership boundary incident " + code,
			Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow,
		})
		if err != nil {
			t.Fatalf("create incident %s: %v", code, err)
		}
		plan, err := queries.CreatePlan(context.Background(), domain.ResponsePlan{
			IncidentID: incident.ID, Name: "Ownership plan " + code, Status: domain.PlanDraft,
			MinSeverity: domain.SeverityWarning, CreatedBy: fixture.operator.ID, Version: 1,
			CreatedAt: serviceNow, UpdatedAt: serviceNow,
		})
		if err != nil {
			t.Fatalf("create plan %s: %v", code, err)
		}
		step, err := queries.CreatePlanStep(context.Background(), domain.PlanStep{
			PlanID: plan.ID, Position: 1, Name: "Inspect conduit " + code, Mandatory: true,
			Status: domain.StepPending, Version: 1,
		})
		if err != nil {
			t.Fatalf("create step %s: %v", code, err)
		}
		active, err := queries.ActivatePlan(context.Background(), plan.ID, plan.Version, fixture.operator.ID, serviceNow)
		if err != nil {
			t.Fatalf("activate plan %s: %v", code, err)
		}
		return active, step
	}

	planA, stepA := makeActivePlan("A", fixture.catchment, fixture.sensor)
	catchmentB, err := queries.CreateCatchment(context.Background(), domain.Catchment{
		Code: "SECONDARY", Name: "Secondary flood basin", AreaSquareKM: 12,
		WarningDepthMM: 180, CriticalDepthMM: 360, Timezone: "Asia/Shanghai",
		Active: true, Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("create second catchment: %v", err)
	}
	sensorB, err := queries.CreateSensor(context.Background(), domain.Sensor{
		CatchmentID: catchmentB.ID, Code: "SECONDARY_DEPTH", Name: "Secondary depth sensor",
		Kind: domain.SensorWaterDepth, Unit: "mm", Active: true, Version: 1,
		CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("create second sensor: %v", err)
	}
	planB, _ := makeActivePlan("B", catchmentB, sensorB)

	view, crossErr := fixture.service.AdvancePlanStep(
		fixture.ctx, planB.ID, stepA.ID, stepA.Version, domain.StepInProgress,
	)
	storedA, err := queries.StepsByPlan(context.Background(), planA.ID)
	if err != nil {
		t.Fatalf("read plan A steps: %v", err)
	}
	audits, total, err := queries.ListAuditEvents(context.Background(), domain.AuditFilter{
		Page: domain.Page{Limit: 20}, ObjectType: "plan_step", ObjectID: strconv.FormatInt(stepA.ID, 10),
		Action: "response_step.advanced",
	})
	if err != nil {
		t.Fatalf("read step audits: %v", err)
	}
	if apperror.CodeOf(crossErr) != "plan_step_not_found" || view.Plan.ID != 0 ||
		len(storedA) != 1 || storedA[0].Status != domain.StepPending || storedA[0].Version != stepA.Version ||
		total != 0 || len(audits) != 0 {
		t.Fatalf("cross-plan advance polluted ownership: view=%#v err=%v planA=%#v audits=%#v total=%d", view, crossErr, storedA, audits, total)
	}

	legal, err := fixture.service.AdvancePlanStep(
		fixture.ctx, planA.ID, stepA.ID, stepA.Version, domain.StepInProgress,
	)
	if err != nil || legal.Plan.ID != planA.ID || len(legal.Steps) != 1 || legal.Steps[0].Status != domain.StepInProgress {
		t.Fatalf("owning plan could not advance its step: view=%#v err=%v", legal, err)
	}
}
