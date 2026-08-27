package storage

import (
	"context"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestRecentlyRevokedSessionSurvivesCleanupWindow(t *testing.T) {
	store := openTestStore(t)
	fixture := seedNetwork(t, store.Queries())
	session, err := store.Queries().CreateSession(context.Background(), domain.Session{UserID: fixture.user.ID, TokenHash: "recent-revoked-0027", ExpiresAt: testNow.Add(time.Hour), CreatedAt: testNow, LastSeen: testNow})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	changed, err := store.Queries().RevokeSession(context.Background(), session.TokenHash, testNow)
	if err != nil || !changed {
		t.Fatalf("RevokeSession changed=%v err=%v", changed, err)
	}
	deleted, err := store.Queries().DeleteExpiredSessions(context.Background(), testNow, 100)
	if err != nil || deleted != 0 {
		t.Fatalf("recent revocation cleanup deleted=%d err=%v", deleted, err)
	}
	if _, _, err := store.Queries().SessionWithUserByHash(context.Background(), session.TokenHash); err != nil {
		t.Fatalf("recent revoked session missing: %v", err)
	}
}
