package auth

import (
	"context"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/clock"
)

func TestLogoutRevokesOnlyPresentedSession(t *testing.T) {
	store, user := authStore(t)
	service := New(store, clock.Fixed{Time: authNow}, 2*time.Hour)
	controlRoom, err := service.Login(context.Background(), "operator", "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("control-room Login: %v", err)
	}
	mobile, err := service.Login(context.Background(), "operator", "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("mobile Login: %v", err)
	}
	if controlRoom.Token == mobile.Token {
		t.Fatal("independent logins returned the same token")
	}
	if err := service.Logout(context.Background(), controlRoom.Token); err != nil {
		t.Fatalf("Logout control-room token: %v", err)
	}
	if _, err := service.Authenticate(context.Background(), controlRoom.Token); apperror.CodeOf(err) != "session_inactive" {
		t.Errorf("logged-out token authentication = %v", err)
	}
	mobilePrincipal, err := service.Authenticate(context.Background(), mobile.Token)
	if err != nil || mobilePrincipal.UserID != user.ID {
		t.Errorf("independent mobile session was revoked: principal=%#v err=%v", mobilePrincipal, err)
	}
	controlSession, _, err := store.Queries().SessionWithUserByHash(context.Background(), TokenHash(controlRoom.Token))
	if err != nil {
		t.Fatalf("control session lookup: %v", err)
	}
	mobileSession, _, err := store.Queries().SessionWithUserByHash(context.Background(), TokenHash(mobile.Token))
	if err != nil {
		t.Fatalf("mobile session lookup: %v", err)
	}
	if controlSession.RevokedAt == nil || mobileSession.RevokedAt != nil {
		t.Errorf("session revocation scope: control=%#v mobile=%#v", controlSession, mobileSession)
	}
}
