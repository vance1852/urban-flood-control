package service

import (
	"context"
	"strings"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/auth"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (s *Service) BootstrapCommander(ctx context.Context, username, password string) error {
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" {
		return apperror.New(apperror.KindValidation, "bootstrap_username_required", "bootstrap username is required")
	}
	if _, err := s.store.Queries().UserByUsername(ctx, username); err == nil {
		return nil
	} else if apperror.KindOf(err) != apperror.KindNotFound {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	_, err = s.store.Queries().CreateUser(ctx, domain.User{
		Username: username, PasswordHash: hash, DisplayName: "Flood Duty Commander", Role: domain.RoleCommander,
		Active: true, CreatedAt: now, UpdatedAt: now,
	})
	return err
}

func (s *Service) CreateUser(ctx context.Context, username, displayName, password string, role domain.Role) (domain.User, error) {
	actor, err := principal(ctx)
	if err != nil {
		return domain.User{}, err
	}
	if actor.Role != domain.RoleCommander {
		return domain.User{}, apperror.New(apperror.KindForbidden, "commander_required", "only commanders can create users")
	}
	if !role.Valid() {
		return domain.User{}, apperror.New(apperror.KindValidation, "role_invalid", "role must be operator or commander")
	}
	if err := domain.ValidateName("display_name", displayName); err != nil {
		return domain.User{}, err
	}
	username = strings.ToLower(strings.TrimSpace(username))
	if len(username) < 3 || len(username) > 60 {
		return domain.User{}, apperror.New(apperror.KindValidation, "username_invalid", "username must contain between 3 and 60 characters")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return domain.User{}, err
	}
	now := s.clock.Now()
	user, err := s.store.Queries().CreateUser(ctx, domain.User{
		Username: username, PasswordHash: hash, DisplayName: strings.TrimSpace(displayName), Role: role,
		Active: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return domain.User{}, err
	}
	user.PasswordHash = ""
	return user, nil
}
