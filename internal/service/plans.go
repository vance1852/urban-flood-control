package service

import (
	"context"
	"strings"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/audit"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

type PlanStepInput struct {
	Name         string `json:"name"`
	Mandatory    bool   `json:"mandatory"`
	RequiresCrew bool   `json:"requires_crew"`
}

type CreatePlanInput struct {
	IncidentID  int64           `json:"incident_id"`
	Name        string          `json:"name"`
	MinSeverity domain.Severity `json:"min_severity"`
	Steps       []PlanStepInput `json:"steps"`
}

type PlanView struct {
	Plan        domain.ResponsePlan `json:"plan"`
	Steps       []domain.PlanStep   `json:"steps"`
	Assignments []domain.Assignment `json:"assignments"`
}

func (s *Service) CreatePlan(ctx context.Context, input CreatePlanInput) (PlanView, error) {
	actor, err := principal(ctx)
	if err != nil {
		return PlanView{}, err
	}
	if err := validatePlanInput(input); err != nil {
		return PlanView{}, err
	}
	now := s.clock.Now()
	var view PlanView
	var planAudit *domain.AuditEvent
	err = s.store.InTx(ctx, func(q *storage.Queries) error {
		incident, err := q.IncidentByID(ctx, input.IncidentID)
		if err != nil {
			return err
		}
		if incident.Status == domain.IncidentResolved || incident.Status == domain.IncidentClosed {
			return apperror.New(apperror.KindConflict, "incident_not_actionable", "response plan cannot be created for a finished incident")
		}
		if incident.Severity.Rank() < input.MinSeverity.Rank() {
			return apperror.New(apperror.KindConflict, "plan_severity_mismatch", "incident severity does not meet the response plan minimum")
		}
		view.Plan, err = q.CreatePlan(ctx, domain.ResponsePlan{
			IncidentID: input.IncidentID, Name: strings.TrimSpace(input.Name), Status: domain.PlanDraft,
			MinSeverity: input.MinSeverity, CreatedBy: actor.UserID, Version: 1, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		view.Steps = make([]domain.PlanStep, 0, len(input.Steps))
		for index, stepInput := range input.Steps {
			step, err := q.CreatePlanStep(ctx, domain.PlanStep{
				PlanID: view.Plan.ID, Position: index + 1, Name: strings.TrimSpace(stepInput.Name),
				Mandatory: stepInput.Mandatory, RequiresCrew: stepInput.RequiresCrew, Status: domain.StepPending, Version: 1,
			})
			if err != nil {
				return err
			}
			view.Steps = append(view.Steps, step)
		}
		event, err := audit.FromContext(actor, requestID(ctx), "response_plan.created", "response_plan", view.Plan.ID, now).
			With("incident_id", input.IncidentID).With("step_count", len(view.Steps)).Build()
		if err != nil {
			return err
		}
		planAudit = &event
		return nil
	})
	if err != nil {
		return view, err
	}
	if planAudit != nil {
		if _, err := s.store.CreatePlanAudit(ctx, *planAudit); err != nil {
			return view, err
		}
	}
	return view, nil
}

func validatePlanInput(input CreatePlanInput) error {
	if input.IncidentID <= 0 {
		return apperror.New(apperror.KindValidation, "incident_id_invalid", "incident_id must be positive")
	}
	if err := domain.ValidateName("name", input.Name); err != nil {
		return err
	}
	if input.MinSeverity.Rank() == 0 {
		return apperror.New(apperror.KindValidation, "minimum_severity_invalid", "minimum severity is invalid")
	}
	if len(input.Steps) == 0 || len(input.Steps) > 30 {
		return apperror.New(apperror.KindValidation, "plan_steps_invalid", "response plan must contain between 1 and 30 steps")
	}
	mandatory := 0
	seenNames := map[string]bool{}
	for _, step := range input.Steps {
		if err := domain.ValidateName("step.name", step.Name); err != nil {
			return err
		}
		key := strings.ToLower(strings.TrimSpace(step.Name))
		if seenNames[key] {
			return apperror.New(apperror.KindValidation, "plan_step_duplicate", "response plan step names must be unique")
		}
		seenNames[key] = true
		if step.Mandatory {
			mandatory++
		}
	}
	if mandatory == 0 {
		return apperror.New(apperror.KindValidation, "mandatory_step_required", "response plan requires at least one mandatory step")
	}
	return nil
}

func (s *Service) ActivatePlan(ctx context.Context, planID, expectedVersion int64) (PlanView, error) {
	actor, err := principal(ctx)
	if err != nil {
		return PlanView{}, err
	}
	now := s.clock.Now()
	var view PlanView
	err = s.store.InTx(ctx, func(q *storage.Queries) error {
		plan, err := q.PlanByID(ctx, planID)
		if err != nil {
			return err
		}
		if plan.Version != expectedVersion || plan.Status != domain.PlanDraft {
			return apperror.New(apperror.KindConflict, "plan_version_conflict", "response plan is not the expected draft version")
		}
		incident, err := q.IncidentByID(ctx, plan.IncidentID)
		if err != nil {
			return err
		}
		if incident.Severity.Rank() < plan.MinSeverity.Rank() || incident.Status == domain.IncidentResolved || incident.Status == domain.IncidentClosed {
			return apperror.New(apperror.KindConflict, "plan_not_eligible", "response plan is no longer eligible for this incident")
		}
		steps, err := q.StepsByPlan(ctx, plan.ID)
		if err != nil {
			return err
		}
		requiredCrews := 0
		for _, step := range steps {
			if step.RequiresCrew {
				requiredCrews++
			}
		}
		crews, err := q.ListAvailableCrews(ctx, incident.CatchmentID, requiredCrews)
		if err != nil {
			return err
		}
		if len(crews) < requiredCrews {
			return apperror.New(apperror.KindConflict, "crew_capacity_insufficient", "not enough response crews are available")
		}
		crewIndex := 0
		view.Assignments = make([]domain.Assignment, 0, requiredCrews)
		for _, step := range steps {
			if !step.RequiresCrew {
				continue
			}
			crew := crews[crewIndex]
			crewIndex++
			if _, err := q.ReserveCrew(ctx, crew.ID, crew.Version, plan.ID, now); err != nil {
				return err
			}
			assignment, err := q.CreateAssignment(ctx, domain.Assignment{
				PlanID: plan.ID, StepID: step.ID, CrewID: crew.ID, Status: domain.AssignmentReserved,
				ReservedAt: now, Version: 1,
			})
			if err != nil {
				return err
			}
			view.Assignments = append(view.Assignments, assignment)
		}
		view.Plan, err = q.ActivatePlan(ctx, plan.ID, plan.Version, actor.UserID, now)
		if err != nil {
			return err
		}
		if incident.Status == domain.IncidentAcknowledged {
			if _, err := q.UpdateIncidentStatus(ctx, incident.ID, incident.Version, incident.Status, domain.IncidentResponding, actor.UserID, now); err != nil {
				return err
			}
		} else if incident.Status == domain.IncidentDetected {
			return apperror.New(apperror.KindConflict, "incident_not_acknowledged", "incident must be acknowledged before a response plan is activated")
		}
		view.Steps = steps
		event, err := audit.FromContext(actor, requestID(ctx), "response_plan.activated", "response_plan", plan.ID, now).
			With("incident_id", incident.ID).With("crew_assignments", len(view.Assignments)).Build()
		if err != nil {
			return err
		}
		_, err = q.CreateAuditEvent(ctx, event)
		return err
	})
	return view, err
}

func (s *Service) AdvancePlanStep(ctx context.Context, planID, stepID, expectedVersion int64, next domain.StepStatus) (PlanView, error) {
	actor, err := principal(ctx)
	if err != nil {
		return PlanView{}, err
	}
	now := s.clock.Now()
	var view PlanView
	err = s.store.InTx(ctx, func(q *storage.Queries) error {
		plan, err := q.PlanByID(ctx, planID)
		if err != nil {
			return err
		}
		if plan.Status != domain.PlanActive {
			return apperror.New(apperror.KindConflict, "plan_not_active", "only active response plans can advance steps")
		}
		steps, err := q.StepsByPlan(ctx, planID)
		if err != nil {
			return err
		}
		var target *domain.PlanStep
		for index := range steps {
			if steps[index].ID == stepID {
				target = &steps[index]
				break
			}
		}
		if target == nil {
			return apperror.New(apperror.KindNotFound, "plan_step_not_found", "response plan step was not found")
		}
		if target.Version != expectedVersion || !target.Status.CanTransition(next, target.Mandatory) {
			return apperror.New(apperror.KindConflict, "plan_step_transition_invalid", "response plan step transition or version is invalid")
		}
		updated, err := q.UpdateStepStatus(ctx, stepID, expectedVersion, target.Status, next, now)
		if err != nil {
			return err
		}
		for index := range steps {
			if steps[index].ID == updated.ID {
				steps[index] = updated
			}
		}
		view.Plan = plan
		view.Steps = steps
		view.Assignments, err = q.AssignmentsByPlan(ctx, planID)
		if err != nil {
			return err
		}
		event, err := audit.FromContext(actor, requestID(ctx), "response_step.advanced", "plan_step", stepID, now).
			With("plan_id", planID).With("status", next).Build()
		if err != nil {
			return err
		}
		_, err = q.CreateAuditEvent(ctx, event)
		return err
	})
	return view, err
}

func (s *Service) Plan(ctx context.Context, id int64) (PlanView, error) {
	if _, err := principal(ctx); err != nil {
		return PlanView{}, err
	}
	plan, err := s.store.Queries().PlanByID(ctx, id)
	if err != nil {
		return PlanView{}, err
	}
	steps, err := s.store.Queries().StepsByPlan(ctx, id)
	if err != nil {
		return PlanView{}, err
	}
	assignments, err := s.store.Queries().AssignmentsByPlan(ctx, id)
	if err != nil {
		return PlanView{}, err
	}
	return PlanView{Plan: plan, Steps: steps, Assignments: assignments}, nil
}
