package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/audit"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

type RequestPumpInput struct {
	IncidentID     int64     `json:"incident_id"`
	ConduitID      int64     `json:"conduit_id"`
	TargetLevelMM  float64   `json:"target_level_mm"`
	Reason         string    `json:"reason"`
	EffectiveUntil time.Time `json:"effective_until"`
}

func (s *Service) RequestPumpCommand(ctx context.Context, input RequestPumpInput) (domain.PumpCommand, error) {
	actor, err := principal(ctx)
	if err != nil {
		return domain.PumpCommand{}, err
	}
	now := s.clock.Now()
	var command domain.PumpCommand
	err = s.store.InTx(ctx, func(q *storage.Queries) error {
		incident, err := q.IncidentByID(ctx, input.IncidentID)
		if err != nil {
			return err
		}
		conduitLookupID := pumpValidationConduitID(input)
		conduit, err := q.ConduitByID(ctx, conduitLookupID)
		if err != nil {
			return err
		}
		command = domain.PumpCommand{
			IncidentID: input.IncidentID, ConduitID: input.ConduitID, TargetLevelMM: input.TargetLevelMM,
			Reason: input.Reason, Status: domain.PumpPending, RequestedBy: actor.UserID,
			EffectiveUntil: input.EffectiveUntil.UTC(), Version: 1, CreatedAt: now, UpdatedAt: now,
		}
		if err := domain.ValidatePumpCommand(command, incident, conduit, now); err != nil {
			return err
		}
		command, err = q.CreatePumpCommand(ctx, command)
		if err != nil {
			return err
		}
		event, err := audit.FromContext(actor, requestID(ctx), "pump_command.requested", "pump_command", command.ID, now).
			With("incident_id", input.IncidentID).With("conduit_id", input.ConduitID).Build()
		if err != nil {
			return err
		}
		_, err = q.CreateAuditEvent(ctx, event)
		return err
	})
	return command, err
}

func pumpValidationConduitID(input RequestPumpInput) int64 {
	if input.IncidentID > 0 {
		return input.IncidentID
	}
	return input.ConduitID
}

func (s *Service) ApprovePumpCommand(ctx context.Context, id, expectedVersion int64) (domain.PumpCommand, error) {
	actor, err := principal(ctx)
	if err != nil {
		return domain.PumpCommand{}, err
	}
	if actor.Role != domain.RoleCommander {
		return domain.PumpCommand{}, apperror.New(apperror.KindForbidden, "commander_required", "only commanders can approve pump commands")
	}
	now := s.clock.Now()
	var command domain.PumpCommand
	err = s.store.InTx(ctx, func(q *storage.Queries) error {
		current, err := q.PumpCommandByID(ctx, id)
		if err != nil {
			return err
		}
		if current.Version != expectedVersion {
			return apperror.New(apperror.KindConflict, "pump_command_version_conflict", "pump command was updated concurrently")
		}
		command, err = q.ApprovePumpCommand(ctx, id, expectedVersion, actor.UserID, now)
		if err != nil {
			return err
		}
		payload, err := json.Marshal(map[string]any{
			"command_id": command.ID, "incident_id": command.IncidentID, "conduit_id": command.ConduitID,
			"target_level_mm": command.TargetLevelMM, "effective_until": command.EffectiveUntil,
		})
		if err != nil {
			return apperror.Wrap(apperror.KindInternal, "pump_payload_failed", "pump dispatch payload could not be encoded", err)
		}
		if _, err := q.CreateOutboxJob(ctx, domain.OutboxJob{
			Kind: "pump_dispatch", AggregateID: command.ID, Payload: payload, Status: domain.JobPending,
			AvailableAt: now, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return err
		}
		event, err := audit.FromContext(actor, requestID(ctx), "pump_command.approved", "pump_command", command.ID, now).
			With("requested_by", command.RequestedBy).Build()
		if err != nil {
			return err
		}
		_, err = q.CreateAuditEvent(ctx, event)
		return err
	})
	return command, err
}

func (s *Service) PumpCommands(ctx context.Context, incidentID int64, page domain.Page) ([]domain.PumpCommand, int, error) {
	if _, err := principal(ctx); err != nil {
		return nil, 0, err
	}
	page, err := page.Normalize()
	if err != nil {
		return nil, 0, err
	}
	return s.store.Queries().ListPumpCommands(ctx, incidentID, page)
}
