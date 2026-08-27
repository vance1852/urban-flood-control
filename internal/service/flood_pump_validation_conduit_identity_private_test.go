package service

import (
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestPumpRequestValidatesTheRequestedConduitIdentity(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	east, err := fixture.store.Queries().CreateCatchment(fixture.ctx, domain.Catchment{Code: "EAST_29", Name: "East flood basin", AreaSquareKM: 12, WarningDepthMM: 150, CriticalDepthMM: 300, Timezone: "UTC", Active: true, Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow})
	if err != nil {
		t.Fatalf("CreateCatchment: %v", err)
	}
	foreign, err := fixture.store.Queries().CreateConduit(fixture.ctx, domain.Conduit{CatchmentID: east.ID, Code: "EAST_PUMP_29", Name: "East pump conduit", DiameterMM: 800, CapacityLPS: 1200, PumpControlled: true, Active: true, Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow})
	if err != nil {
		t.Fatalf("CreateConduit: %v", err)
	}
	command, err := fixture.service.RequestPumpCommand(fixture.ctx, RequestPumpInput{IncidentID: incident.ID, ConduitID: foreign.ID, TargetLevelMM: 120, Reason: "Cross basin pump request", EffectiveUntil: serviceNow.Add(time.Hour)})
	if apperror.CodeOf(err) != "conduit_outside_incident" || command.ID != 0 {
		t.Fatalf("cross-catchment command=%#v err=%v", command, err)
	}
}
