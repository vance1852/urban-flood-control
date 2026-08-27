package service

import (
	"context"
	"encoding/json"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/audit"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

func (s *Service) Incident(ctx context.Context, id int64) (domain.Incident, error) {
	if _, err := principal(ctx); err != nil {
		return domain.Incident{}, err
	}
	return s.store.Queries().IncidentByID(ctx, id)
}

func (s *Service) Incidents(ctx context.Context, filter domain.IncidentFilter) ([]domain.Incident, int, error) {
	if _, err := principal(ctx); err != nil {
		return nil, 0, err
	}
	filter, err := filter.Normalize()
	if err != nil {
		return nil, 0, err
	}
	return s.store.Queries().ListIncidents(ctx, filter)
}

func (s *Service) AcknowledgeIncident(ctx context.Context, id, expectedVersion int64) (domain.Incident, error) {
	actor, err := principal(ctx)
	if err != nil {
		return domain.Incident{}, err
	}
	now := s.clock.Now()
	var result domain.Incident
	err = s.store.InTx(ctx, func(q *storage.Queries) error {
		current, err := q.IncidentByID(ctx, id)
		if err != nil {
			return err
		}
		if current.Version != expectedVersion {
			return apperror.New(apperror.KindConflict, "incident_version_conflict", "incident was updated concurrently")
		}
		if err := current.Status.Transition(domain.IncidentAcknowledged); err != nil {
			return err
		}
		result, err = q.UpdateIncidentStatus(ctx, id, expectedVersion, current.Status, domain.IncidentAcknowledged, actor.UserID, now)
		if err != nil {
			return err
		}
		event, err := audit.FromContext(actor, requestID(ctx), "incident.acknowledged", "incident", id, now).
			With("previous_status", current.Status).With("version", result.Version).Build()
		if err != nil {
			return err
		}
		_, err = q.CreateAuditEvent(ctx, event)
		return err
	})
	return result, normalizeIncidentTransitionError(err)
}

func (s *Service) ResolveIncident(ctx context.Context, id, expectedVersion int64) (domain.Incident, error) {
	actor, err := principal(ctx)
	if err != nil {
		return domain.Incident{}, err
	}
	now := s.clock.Now()
	var result domain.Incident
	err = s.store.InTx(ctx, func(q *storage.Queries) error {
		current, err := q.IncidentByID(ctx, id)
		if err != nil {
			return err
		}
		if current.Version != expectedVersion {
			return apperror.New(apperror.KindConflict, "incident_version_conflict", "incident was updated concurrently")
		}
		if err := current.Status.Transition(domain.IncidentResolved); err != nil {
			return err
		}
		plan, planErr := q.ActivePlanByIncident(ctx, id)
		if planErr == nil {
			incomplete, err := q.CountIncompleteMandatorySteps(ctx, plan.ID)
			if err != nil {
				return err
			}
			if incomplete > 0 {
				return apperror.New(apperror.KindConflict, "plan_steps_incomplete", "incident cannot be resolved while mandatory response steps are incomplete")
			}
			if _, err := q.CompletePlan(ctx, plan.ID, plan.Version, now); err != nil {
				return err
			}
		} else if apperror.KindOf(planErr) != apperror.KindNotFound {
			return planErr
		}
		result, err = q.UpdateIncidentStatus(ctx, id, expectedVersion, current.Status, domain.IncidentResolved, actor.UserID, now)
		if err != nil {
			return err
		}
		event, err := audit.FromContext(actor, requestID(ctx), "incident.resolved", "incident", id, now).Build()
		if err != nil {
			return err
		}
		_, err = q.CreateAuditEvent(ctx, event)
		return err
	})
	return result, err
}

func (s *Service) CloseIncident(ctx context.Context, id, expectedVersion int64) (domain.Incident, error) {
	actor, err := principal(ctx)
	if err != nil {
		return domain.Incident{}, err
	}
	if actor.Role != domain.RoleCommander {
		return domain.Incident{}, apperror.New(apperror.KindForbidden, "commander_required", "only commanders can close incidents")
	}
	now := s.clock.Now()
	var result domain.Incident
	err = s.store.InTx(ctx, func(q *storage.Queries) error {
		current, err := q.IncidentByID(ctx, id)
		if err != nil {
			return err
		}
		if current.Version != expectedVersion {
			return apperror.New(apperror.KindConflict, "incident_version_conflict", "incident was updated concurrently")
		}
		if err := current.Status.Transition(domain.IncidentClosed); err != nil {
			return err
		}
		result, err = q.UpdateIncidentStatus(ctx, id, expectedVersion, current.Status, domain.IncidentClosed, actor.UserID, now)
		if err != nil {
			return err
		}
		metadata, _ := json.Marshal(map[string]any{"resolved_at": current.ResolvedAt, "closed_version": result.Version})
		event := domain.AuditEvent{
			ActorID: &actor.UserID, Action: "incident.closed", ObjectType: "incident", ObjectID: objectID(id),
			Result: "success", RequestID: requestID(ctx), Metadata: metadata, CreatedAt: now,
		}
		_, err = q.CreateAuditEvent(ctx, event)
		return err
	})
	return result, err
}
