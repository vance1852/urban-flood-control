package auth

import (
	"context"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/clock"
)

func TestSessionExpiresInsideCurrentHour(t *testing.T) {
	store, _ := authStore(t)
	issuedAt := authNow.Add(50 * time.Minute)
	loginService := New(store, clock.Fixed{Time: issuedAt}, 5*time.Minute)
	login, err := loginService.Login(context.Background(), "operator", "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	expiredService := New(store, clock.Fixed{Time: issuedAt.Add(6 * time.Minute)}, time.Hour)
	principal, err := expiredService.Authenticate(context.Background(), login.Token)
	if apperror.CodeOf(err) != "session_inactive" {
		t.Fatalf("expired token authenticated principal=%#v err=%v", principal, err)
	}
}
