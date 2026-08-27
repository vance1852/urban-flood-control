package storage

import (
	"context"
	"testing"

	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestPanickingTransactionCannotCommitPartialState(t *testing.T) {
	store := openTestStore(t)
	func() {
		defer func() { _ = recover() }()
		_ = store.InTx(context.Background(), func(q *Queries) error {
			_, err := q.CreateCatchment(context.Background(), domain.Catchment{Code: "PANIC_ZONE", Name: "Panic flood zone", AreaSquareKM: 10, WarningDepthMM: 100, CriticalDepthMM: 200, Timezone: "UTC", Active: true, Version: 1, CreatedAt: testNow, UpdatedAt: testNow})
			if err != nil {
				t.Fatalf("CreateCatchment: %v", err)
			}
			panic("injected transaction panic")
		})
	}()
	items, total, err := store.Queries().ListCatchments(context.Background(), domain.Page{Limit: 10})
	if err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("panic transaction persisted total=%d items=%#v err=%v", total, items, err)
	}
}
