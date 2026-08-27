package service

import (
	"context"
	"testing"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestStaleIncidentResolutionDoesNotCompletePlan(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	acknowledged, err := fixture.service.AcknowledgeIncident(fixture.ctx, incident.ID, incident.Version)
	if err != nil {
		t.Fatalf("acknowledge incident: %v", err)
	}
	draft, err := fixture.service.CreatePlan(fixture.ctx, CreatePlanInput{
		IncidentID:  incident.ID,
		Name:        "Stale resolution transaction plan",
		MinSeverity: domain.SeverityWarning,
		Steps: []PlanStepInput{{
			Name: "Confirm drainage recovery", Mandatory: true, RequiresCrew: false,
		}},
	})
	if err != nil {
		t.Fatalf("create plan: %v", err)
	}
	active, err := fixture.service.ActivatePlan(fixture.ctx, draft.Plan.ID, draft.Plan.Version)
	if err != nil {
		t.Fatalf("activate plan: %v", err)
	}
	inProgress, err := fixture.service.AdvancePlanStep(
		fixture.ctx, active.Plan.ID, active.Steps[0].ID, active.Steps[0].Version, domain.StepInProgress,
	)
	if err != nil {
		t.Fatalf("start mandatory step: %v", err)
	}
	completed, err := fixture.service.AdvancePlanStep(
		fixture.ctx, active.Plan.ID, inProgress.Steps[0].ID, inProgress.Steps[0].Version, domain.StepCompleted,
	)
	if err != nil {
		t.Fatalf("complete mandatory step: %v", err)
	}
	if completed.Steps[0].Status != domain.StepCompleted {
		t.Fatalf("mandatory step did not complete: %#v", completed.Steps[0])
	}

	queries := fixture.store.Queries()
	respondingBefore, err := queries.IncidentByID(context.Background(), incident.ID)
	if err != nil {
		t.Fatalf("read responding incident: %v", err)
	}
	planBefore, err := queries.PlanByID(context.Background(), active.Plan.ID)
	if err != nil {
		t.Fatalf("read active plan: %v", err)
	}
	_, auditCountBefore, err := queries.ListAuditEvents(context.Background(), domain.AuditFilter{
		Page: domain.Page{Limit: 50}, Action: "incident.resolved",
	})
	if err != nil {
		t.Fatalf("list initial resolution audits: %v", err)
	}

	_, staleErr := fixture.service.ResolveIncident(fixture.ctx, incident.ID, acknowledged.Version)
	incidentAfterConflict, err := queries.IncidentByID(context.Background(), incident.ID)
	if err != nil {
		t.Fatalf("read incident after conflict: %v", err)
	}
	planAfterConflict, err := queries.PlanByID(context.Background(), active.Plan.ID)
	if err != nil {
		t.Fatalf("read plan after conflict: %v", err)
	}
	_, auditCountAfterConflict, err := queries.ListAuditEvents(context.Background(), domain.AuditFilter{
		Page: domain.Page{Limit: 50}, Action: "incident.resolved",
	})
	if err != nil {
		t.Fatalf("list resolution audits after conflict: %v", err)
	}
	if apperror.CodeOf(staleErr) != "incident_version_conflict" ||
		incidentAfterConflict.Status != domain.IncidentResponding ||
		incidentAfterConflict.Version != respondingBefore.Version ||
		planAfterConflict.Status != domain.PlanActive ||
		planAfterConflict.Version != planBefore.Version ||
		auditCountAfterConflict != auditCountBefore {
		t.Fatalf(
			"stale resolution leaked state: err=%v incident_before=%#v incident_after=%#v plan_before=%#v plan_after=%#v audits=%d->%d",
			staleErr, respondingBefore, incidentAfterConflict, planBefore, planAfterConflict,
			auditCountBefore, auditCountAfterConflict,
		)
	}

	resolved, err := fixture.service.ResolveIncident(fixture.ctx, incident.ID, incidentAfterConflict.Version)
	if err != nil {
		t.Fatalf("resolve with current version: %v", err)
	}
	planAfterSuccess, err := queries.PlanByID(context.Background(), active.Plan.ID)
	if err != nil {
		t.Fatalf("read plan after successful resolution: %v", err)
	}
	_, auditCountAfterSuccess, err := queries.ListAuditEvents(context.Background(), domain.AuditFilter{
		Page: domain.Page{Limit: 50}, Action: "incident.resolved",
	})
	if err != nil {
		t.Fatalf("list resolution audits after success: %v", err)
	}
	if resolved.Status != domain.IncidentResolved ||
		resolved.Version != respondingBefore.Version+1 ||
		planAfterSuccess.Status != domain.PlanCompleted ||
		planAfterSuccess.Version != planBefore.Version+1 ||
		auditCountAfterSuccess != auditCountBefore+1 {
		t.Fatalf(
			"current-version resolution was not atomic: incident=%#v plan=%#v audits=%d->%d",
			resolved, planAfterSuccess, auditCountBefore, auditCountAfterSuccess,
		)
	}
}
