package storage

import (
	"context"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestPumpCommandCountKeepsIncidentIdentityAcrossPages(t *testing.T) {
	store := openTestStore(t)
	fixture := seedNetwork(t, store.Queries())
	for index := 0; index < 2; index++ {
		_, err := store.Queries().CreatePumpCommand(context.Background(), domain.PumpCommand{IncidentID: fixture.incident.ID, ConduitID: fixture.conduit.ID, TargetLevelMM: 100, Reason: "pagination command", Status: domain.PumpPending, RequestedBy: fixture.user.ID, EffectiveUntil: testNow.Add(time.Hour), Version: 1, CreatedAt: testNow.Add(time.Duration(index) * time.Second), UpdatedAt: testNow})
		if err != nil {
			t.Fatalf("CreatePumpCommand: %v", err)
		}
	}
	items, total, err := store.Queries().ListPumpCommands(context.Background(), fixture.incident.ID, domain.Page{Limit: 1, Offset: 1})
	if err != nil || len(items) != 1 || total != 2 {
		t.Fatalf("second page items=%#v total=%d err=%v", items, total, err)
	}
}
