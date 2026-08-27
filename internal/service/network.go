package service

import (
	"context"
	"strings"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (s *Service) CreateCatchment(ctx context.Context, input domain.Catchment) (domain.Catchment, error) {
	actor, err := principal(ctx)
	if err != nil {
		return domain.Catchment{}, err
	}
	if actor.Role != domain.RoleCommander {
		return domain.Catchment{}, apperror.New(apperror.KindForbidden, "commander_required", "only commanders can configure catchments")
	}
	input.Code = strings.ToUpper(strings.TrimSpace(input.Code))
	input.Name = strings.TrimSpace(input.Name)
	if err := domain.ValidateCatchment(input); err != nil {
		return domain.Catchment{}, err
	}
	now := s.clock.Now()
	input.Active = true
	input.Version = 1
	input.CreatedAt = now
	input.UpdatedAt = now
	return s.store.Queries().CreateCatchment(ctx, input)
}

func (s *Service) CreateConduit(ctx context.Context, input domain.Conduit) (domain.Conduit, error) {
	actor, err := principal(ctx)
	if err != nil {
		return domain.Conduit{}, err
	}
	if actor.Role != domain.RoleCommander {
		return domain.Conduit{}, apperror.New(apperror.KindForbidden, "commander_required", "only commanders can configure conduits")
	}
	input.Code = strings.ToUpper(strings.TrimSpace(input.Code))
	input.Name = strings.TrimSpace(input.Name)
	if err := domain.ValidateConduit(input); err != nil {
		return domain.Conduit{}, err
	}
	if _, err := s.store.Queries().CatchmentByID(ctx, input.CatchmentID); err != nil {
		return domain.Conduit{}, err
	}
	now := s.clock.Now()
	input.Active = true
	input.Version = 1
	input.CreatedAt = now
	input.UpdatedAt = now
	return s.store.Queries().CreateConduit(ctx, input)
}

func (s *Service) CreateSensor(ctx context.Context, input domain.Sensor) (domain.Sensor, error) {
	actor, err := principal(ctx)
	if err != nil {
		return domain.Sensor{}, err
	}
	if actor.Role != domain.RoleCommander {
		return domain.Sensor{}, apperror.New(apperror.KindForbidden, "commander_required", "only commanders can configure sensors")
	}
	input.Code = strings.ToUpper(strings.TrimSpace(input.Code))
	input.Name = strings.TrimSpace(input.Name)
	if err := domain.ValidateSensor(input); err != nil {
		return domain.Sensor{}, err
	}
	if _, err := s.store.Queries().CatchmentByID(ctx, input.CatchmentID); err != nil {
		return domain.Sensor{}, err
	}
	if input.ConduitID != nil {
		conduit, err := s.store.Queries().ConduitByID(ctx, *input.ConduitID)
		if err != nil {
			return domain.Sensor{}, err
		}
		if conduit.CatchmentID != input.CatchmentID {
			return domain.Sensor{}, apperror.New(apperror.KindConflict, "sensor_conduit_mismatch", "sensor and conduit must belong to the same catchment")
		}
	}
	now := s.clock.Now()
	input.Active = true
	input.Version = 1
	input.CreatedAt = now
	input.UpdatedAt = now
	return s.store.Queries().CreateSensor(ctx, input)
}

func (s *Service) Catchments(ctx context.Context, page domain.Page) ([]domain.Catchment, int, error) {
	if _, err := principal(ctx); err != nil {
		return nil, 0, err
	}
	page, err := page.Normalize()
	if err != nil {
		return nil, 0, err
	}
	return s.store.Queries().ListCatchments(ctx, page)
}

func (s *Service) AuditEvents(ctx context.Context, filter domain.AuditFilter) ([]domain.AuditEvent, int, error) {
	actor, err := principal(ctx)
	if err != nil {
		return nil, 0, err
	}
	if actor.Role != domain.RoleCommander {
		return nil, 0, apperror.New(apperror.KindForbidden, "commander_required", "only commanders can read the audit trail")
	}
	filter, err = filter.Normalize()
	if err != nil {
		return nil, 0, err
	}
	return s.store.Queries().ListAuditEvents(ctx, filter)
}
