package service

import (
	"testing"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestCreateAndActivatePlanReservesCrewsAndMovesIncident(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	acknowledged, err := fixture.service.AcknowledgeIncident(fixture.ctx, incident.ID, incident.Version)
	if err != nil {
		t.Fatalf("AcknowledgeIncident: %v", err)
	}
	crew, err := fixture.store.Queries().CreateCrew(fixture.ctx, domain.Crew{
		Code: "CREW_MAIN", Name: "Main drainage response crew", HomeCatchment: fixture.catchment.ID,
		Capabilities: []string{"pump", "barrier"}, Status: domain.CrewAvailable, Version: 1,
		CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("CreateCrew: %v", err)
	}
	view, err := fixture.service.CreatePlan(fixture.ctx, CreatePlanInput{
		IncidentID: incident.ID, Name: "Critical underpass response", MinSeverity: domain.SeverityWarning,
		Steps: []PlanStepInput{
			{Name: "Deploy drainage crew", Mandatory: true, RequiresCrew: true},
			{Name: "Install traffic barriers", Mandatory: true, RequiresCrew: false},
		},
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	if view.Plan.Status != domain.PlanDraft || len(view.Steps) != 2 {
		t.Fatalf("created plan = %#v", view)
	}
	active, err := fixture.service.ActivatePlan(fixture.ctx, view.Plan.ID, view.Plan.Version)
	if err != nil {
		t.Fatalf("ActivatePlan: %v", err)
	}
	if active.Plan.Status != domain.PlanActive || len(active.Assignments) != 1 {
		t.Fatalf("active plan = %#v", active)
	}
	if active.Assignments[0].CrewID != crew.ID || active.Assignments[0].StepID != active.Steps[0].ID {
		t.Fatalf("assignment = %#v", active.Assignments[0])
	}
	storedCrew, err := fixture.store.Queries().CrewByID(fixture.ctx, crew.ID)
	if err != nil {
		t.Fatalf("CrewByID: %v", err)
	}
	if storedCrew.Status != domain.CrewAssigned || storedCrew.CurrentPlanID == nil || *storedCrew.CurrentPlanID != view.Plan.ID {
		t.Fatalf("stored crew = %#v", storedCrew)
	}
	storedIncident, err := fixture.store.Queries().IncidentByID(fixture.ctx, acknowledged.ID)
	if err != nil {
		t.Fatalf("IncidentByID: %v", err)
	}
	if storedIncident.Status != domain.IncidentResponding {
		t.Fatalf("incident status = %q", storedIncident.Status)
	}
}

func TestActivatePlanRollsBackWhenCrewCapacityIsInsufficient(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	acknowledged, err := fixture.service.AcknowledgeIncident(fixture.ctx, incident.ID, incident.Version)
	if err != nil {
		t.Fatalf("AcknowledgeIncident: %v", err)
	}
	crew, err := fixture.store.Queries().CreateCrew(fixture.ctx, domain.Crew{
		Code: "CREW_ONLY", Name: "Only available crew", HomeCatchment: fixture.catchment.ID,
		Capabilities: []string{"pump"}, Status: domain.CrewAvailable, Version: 1,
		CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("CreateCrew: %v", err)
	}
	view, err := fixture.service.CreatePlan(fixture.ctx, CreatePlanInput{
		IncidentID: incident.ID, Name: "Two crew response", MinSeverity: domain.SeverityWarning,
		Steps: []PlanStepInput{
			{Name: "Drain western underpass", Mandatory: true, RequiresCrew: true},
			{Name: "Drain eastern underpass", Mandatory: true, RequiresCrew: true},
		},
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	_, err = fixture.service.ActivatePlan(fixture.ctx, view.Plan.ID, view.Plan.Version)
	if apperror.CodeOf(err) != "crew_capacity_insufficient" {
		t.Fatalf("ActivatePlan error = %v", err)
	}
	storedPlan, err := fixture.store.Queries().PlanByID(fixture.ctx, view.Plan.ID)
	if err != nil {
		t.Fatalf("PlanByID: %v", err)
	}
	if storedPlan.Status != domain.PlanDraft || storedPlan.Version != 1 {
		t.Fatalf("plan changed despite rollback: %#v", storedPlan)
	}
	storedCrew, err := fixture.store.Queries().CrewByID(fixture.ctx, crew.ID)
	if err != nil {
		t.Fatalf("CrewByID: %v", err)
	}
	if storedCrew.Status != domain.CrewAvailable || storedCrew.CurrentPlanID != nil {
		t.Fatalf("crew changed despite rollback: %#v", storedCrew)
	}
	storedIncident, err := fixture.store.Queries().IncidentByID(fixture.ctx, acknowledged.ID)
	if err != nil {
		t.Fatalf("IncidentByID: %v", err)
	}
	if storedIncident.Status != domain.IncidentAcknowledged {
		t.Fatalf("incident changed despite rollback: %#v", storedIncident)
	}
}

func TestPlanCannotActivateBeforeIncidentAcknowledgement(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	_, err := fixture.store.Queries().CreateCrew(fixture.ctx, domain.Crew{
		Code: "CREW_READY", Name: "Ready response crew", HomeCatchment: fixture.catchment.ID,
		Capabilities: []string{"pump"}, Status: domain.CrewAvailable, Version: 1,
		CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("CreateCrew: %v", err)
	}
	view, err := fixture.service.CreatePlan(fixture.ctx, CreatePlanInput{
		IncidentID: incident.ID, Name: "Premature response", MinSeverity: domain.SeverityWarning,
		Steps: []PlanStepInput{{Name: "Deploy field crew", Mandatory: true, RequiresCrew: true}},
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	_, err = fixture.service.ActivatePlan(fixture.ctx, view.Plan.ID, view.Plan.Version)
	if apperror.CodeOf(err) != "incident_not_acknowledged" {
		t.Fatalf("ActivatePlan error = %v", err)
	}
	assignments, err := fixture.store.Queries().AssignmentsByPlan(fixture.ctx, view.Plan.ID)
	if err != nil {
		t.Fatalf("AssignmentsByPlan: %v", err)
	}
	if len(assignments) != 0 {
		t.Fatalf("rollback left assignments: %#v", assignments)
	}
}

func TestMandatoryStepCannotBeSkipped(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	if _, err := fixture.service.AcknowledgeIncident(fixture.ctx, incident.ID, incident.Version); err != nil {
		t.Fatalf("AcknowledgeIncident: %v", err)
	}
	_, err := fixture.store.Queries().CreateCrew(fixture.ctx, domain.Crew{
		Code: "CREW_STEP", Name: "Step response crew", HomeCatchment: fixture.catchment.ID,
		Capabilities: []string{"pump"}, Status: domain.CrewAvailable, Version: 1,
		CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("CreateCrew: %v", err)
	}
	view, err := fixture.service.CreatePlan(fixture.ctx, CreatePlanInput{
		IncidentID: incident.ID, Name: "Mandatory step plan", MinSeverity: domain.SeverityWarning,
		Steps: []PlanStepInput{{Name: "Deploy pumps", Mandatory: true, RequiresCrew: true}},
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	active, err := fixture.service.ActivatePlan(fixture.ctx, view.Plan.ID, view.Plan.Version)
	if err != nil {
		t.Fatalf("ActivatePlan: %v", err)
	}
	_, err = fixture.service.AdvancePlanStep(fixture.ctx, active.Plan.ID, active.Steps[0].ID, active.Steps[0].Version, domain.StepSkipped)
	if apperror.CodeOf(err) != "plan_step_transition_invalid" {
		t.Fatalf("skip mandatory error = %v", err)
	}
}

func TestResolveIncidentRequiresMandatoryPlanSteps(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	acknowledged, err := fixture.service.AcknowledgeIncident(fixture.ctx, incident.ID, incident.Version)
	if err != nil {
		t.Fatalf("AcknowledgeIncident: %v", err)
	}
	_, err = fixture.store.Queries().CreateCrew(fixture.ctx, domain.Crew{
		Code: "CREW_RESOLVE", Name: "Resolution response crew", HomeCatchment: fixture.catchment.ID,
		Capabilities: []string{"pump"}, Status: domain.CrewAvailable, Version: 1,
		CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("CreateCrew: %v", err)
	}
	view, err := fixture.service.CreatePlan(fixture.ctx, CreatePlanInput{
		IncidentID: incident.ID, Name: "Resolution plan", MinSeverity: domain.SeverityWarning,
		Steps: []PlanStepInput{{Name: "Complete drainage", Mandatory: true, RequiresCrew: true}},
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	active, err := fixture.service.ActivatePlan(fixture.ctx, view.Plan.ID, view.Plan.Version)
	if err != nil {
		t.Fatalf("ActivatePlan: %v", err)
	}
	responding, err := fixture.store.Queries().IncidentByID(fixture.ctx, acknowledged.ID)
	if err != nil {
		t.Fatalf("IncidentByID: %v", err)
	}
	_, err = fixture.service.ResolveIncident(fixture.ctx, responding.ID, responding.Version)
	if apperror.CodeOf(err) != "plan_steps_incomplete" {
		t.Fatalf("premature resolve error = %v", err)
	}
	inProgress, err := fixture.service.AdvancePlanStep(fixture.ctx, active.Plan.ID, active.Steps[0].ID, active.Steps[0].Version, domain.StepInProgress)
	if err != nil {
		t.Fatalf("start step: %v", err)
	}
	completed, err := fixture.service.AdvancePlanStep(fixture.ctx, active.Plan.ID, inProgress.Steps[0].ID, inProgress.Steps[0].Version, domain.StepCompleted)
	if err != nil {
		t.Fatalf("complete step: %v", err)
	}
	if completed.Steps[0].Status != domain.StepCompleted {
		t.Fatalf("completed view = %#v", completed)
	}
	resolved, err := fixture.service.ResolveIncident(fixture.ctx, responding.ID, responding.Version)
	if err != nil {
		t.Fatalf("ResolveIncident after completion: %v", err)
	}
	if resolved.Status != domain.IncidentResolved {
		t.Fatalf("resolved incident = %#v", resolved)
	}
	storedPlan, err := fixture.store.Queries().PlanByID(fixture.ctx, active.Plan.ID)
	if err != nil {
		t.Fatalf("PlanByID: %v", err)
	}
	if storedPlan.Status != domain.PlanCompleted {
		t.Fatalf("plan status = %q", storedPlan.Status)
	}
}
