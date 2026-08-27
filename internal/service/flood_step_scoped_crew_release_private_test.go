package service

import (
	"testing"

	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestCompletingOnePlanStepKeepsOtherCrewAssigned(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	if _, err := fixture.service.AcknowledgeIncident(fixture.ctx, incident.ID, incident.Version); err != nil {
		t.Fatalf("AcknowledgeIncident: %v", err)
	}
	for index, code := range []string{"CREW_WEST", "CREW_EAST"} {
		_, err := fixture.store.Queries().CreateCrew(fixture.ctx, domain.Crew{
			Code: code, Name: code + " drainage team", HomeCatchment: fixture.catchment.ID,
			Capabilities: []string{"pump"}, Status: domain.CrewAvailable, Version: 1,
			CreatedAt: serviceNow, UpdatedAt: serviceNow.AddDate(0, 0, index),
		})
		if err != nil {
			t.Fatalf("CreateCrew %s: %v", code, err)
		}
	}
	created, err := fixture.service.CreatePlan(fixture.ctx, CreatePlanInput{
		IncidentID: incident.ID, Name: "Parallel underpass drainage", MinSeverity: domain.SeverityWarning,
		Steps: []PlanStepInput{
			{Name: "Drain western underpass", Mandatory: true, RequiresCrew: true},
			{Name: "Drain eastern underpass", Mandatory: true, RequiresCrew: true},
		},
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	active, err := fixture.service.ActivatePlan(fixture.ctx, created.Plan.ID, created.Plan.Version)
	if err != nil {
		t.Fatalf("ActivatePlan: %v", err)
	}
	if len(active.Assignments) != 2 {
		t.Fatalf("assignments = %#v", active.Assignments)
	}
	firstRunning, err := fixture.service.AdvancePlanStep(fixture.ctx, active.Plan.ID, active.Steps[0].ID, active.Steps[0].Version, domain.StepInProgress)
	if err != nil {
		t.Fatalf("start first step: %v", err)
	}
	secondRunning, err := fixture.service.AdvancePlanStep(fixture.ctx, active.Plan.ID, firstRunning.Steps[1].ID, firstRunning.Steps[1].Version, domain.StepInProgress)
	if err != nil {
		t.Fatalf("start second step: %v", err)
	}
	completed, err := fixture.service.AdvancePlanStep(fixture.ctx, active.Plan.ID, secondRunning.Steps[0].ID, secondRunning.Steps[0].Version, domain.StepCompleted)
	if err != nil {
		t.Fatalf("complete first step: %v", err)
	}
	if completed.Steps[0].Status != domain.StepCompleted || completed.Steps[1].Status != domain.StepInProgress {
		t.Fatalf("step states = %#v", completed.Steps)
	}
	assignments, err := fixture.store.Queries().AssignmentsByPlan(fixture.ctx, active.Plan.ID)
	if err != nil {
		t.Fatalf("AssignmentsByPlan: %v", err)
	}
	if assignments[0].Status != domain.AssignmentReleased || assignments[1].Status != domain.AssignmentReserved {
		t.Errorf("step-scoped assignments = %#v", assignments)
	}
	firstCrew, err := fixture.store.Queries().CrewByID(fixture.ctx, assignments[0].CrewID)
	if err != nil {
		t.Fatalf("first CrewByID: %v", err)
	}
	secondCrew, err := fixture.store.Queries().CrewByID(fixture.ctx, assignments[1].CrewID)
	if err != nil {
		t.Fatalf("second CrewByID: %v", err)
	}
	if firstCrew.Status != domain.CrewReleased || firstCrew.CurrentPlanID != nil || secondCrew.Status != domain.CrewAssigned || secondCrew.CurrentPlanID == nil || *secondCrew.CurrentPlanID != active.Plan.ID {
		t.Errorf("step-scoped crews: first=%#v second=%#v", firstCrew, secondCrew)
	}
}
