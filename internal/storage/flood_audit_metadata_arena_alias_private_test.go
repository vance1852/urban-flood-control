package storage

import (
	"context"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestAuditMetadataRowsOwnIndependentBytes(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	rows := []domain.AuditEvent{
		{Action: "gate.opened", ObjectType: "conduit", ObjectID: "east-gate", Result: "success", RequestID: "audit-arena-east", Metadata: []byte(`{"zone":"east"}`), CreatedAt: testNow},
		{Action: "pump.started", ObjectType: "pump", ObjectID: "west-pump", Result: "success", RequestID: "audit-arena-west", Metadata: []byte(`{"zone":"west"}`), CreatedAt: testNow.Add(time.Second)},
	}
	for _, event := range rows {
		if _, err := store.Queries().CreateAuditEvent(ctx, event); err != nil {
			t.Fatalf("CreateAuditEvent: %v", err)
		}
	}
	items, total, err := store.Queries().ListAuditEvents(ctx, domain.AuditFilter{Page: domain.Page{Limit: 10}})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("ListAuditEvents total=%d len=%d err=%v", total, len(items), err)
	}
	wantByAction := map[string]string{"gate.opened": `{"zone":"east"}`, "pump.started": `{"zone":"west"}`}
	for _, item := range items {
		if got, want := string(item.Metadata), wantByAction[item.Action]; got != want {
			t.Fatalf("audit action=%s object=%s metadata=%s want=%s", item.Action, item.ObjectID, got, want)
		}
	}
}
