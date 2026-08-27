package service

import (
	"testing"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestRejectedPlanActivationDoesNotReserveCrew(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	crew, err := fixture.store.Queries().CreateCrew(fixture.ctx, domain.Crew{
		Code: "CREW_ATOMIC", Name: "Atomic activation crew", HomeCatchment: fixture.catchment.ID,
		Capabilities: []string{"pump"}, Status: domain.CrewAvailable, Version: 1,
		CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("create available crew: %v", err)
	}
	view, err := fixture.service.CreatePlan(fixture.ctx, CreatePlanInput{
		IncidentID: incident.ID, Name: "Premature activation rollback", MinSeverity: domain.SeverityWarning,
		Steps: []PlanStepInput{{Name: "Deploy mobile pump", Mandatory: true, RequiresCrew: true}},
	})
	if err != nil {
		t.Fatalf("create draft response plan: %v", err)
	}
	_, err = fixture.service.ActivatePlan(fixture.ctx, view.Plan.ID, view.Plan.Version)
	if apperror.CodeOf(err) != "incident_not_acknowledged" {
		t.Fatalf("activation error = %v", err)
	}
	storedCrew, err := fixture.store.Queries().CrewByID(fixture.ctx, crew.ID)
	if err != nil {
		t.Fatalf("read crew after rejected activation: %v", err)
	}
	if storedCrew.Status != domain.CrewAvailable || storedCrew.CurrentPlanID != nil || storedCrew.Version != crew.Version {
		t.Fatalf("rejected activation leaked crew reservation: %#v", storedCrew)
	}
	assignments, err := fixture.store.Queries().AssignmentsByPlan(fixture.ctx, view.Plan.ID)
	if err != nil {
		t.Fatalf("list assignments after rejected activation: %v", err)
	}
	storedPlan, err := fixture.store.Queries().PlanByID(fixture.ctx, view.Plan.ID)
	if err != nil {
		t.Fatalf("read plan after rejected activation: %v", err)
	}
	if len(assignments) != 0 || storedPlan.Status != domain.PlanDraft || storedPlan.Version != view.Plan.Version {
		t.Fatalf("rejected activation leaked plan state: assignments=%#v plan=%#v", assignments, storedPlan)
	}
}
