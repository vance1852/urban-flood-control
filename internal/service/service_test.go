package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

var serviceNow = time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC)

type serviceFixture struct {
	store     *storage.Store
	service   *Service
	ctx       context.Context
	commander domain.User
	operator  domain.User
	catchment domain.Catchment
	conduit   domain.Conduit
	sensor    domain.Sensor
}

func newServiceFixture(t *testing.T) serviceFixture {
	t.Helper()
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "service.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("store.Close: %v", err)
		}
	})
	commander, err := store.Queries().CreateUser(context.Background(), domain.User{
		Username: "commander", PasswordHash: "hash", DisplayName: "Duty Commander", Role: domain.RoleCommander,
		Active: true, CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("CreateUser commander: %v", err)
	}
	operator, err := store.Queries().CreateUser(context.Background(), domain.User{
		Username: "operator", PasswordHash: "hash", DisplayName: "Telemetry Operator", Role: domain.RoleOperator,
		Active: true, CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("CreateUser operator: %v", err)
	}
	catchment, err := store.Queries().CreateCatchment(context.Background(), domain.Catchment{
		Code: "CENTRAL", Name: "Central flood basin", AreaSquareKM: 40, WarningDepthMM: 250,
		CriticalDepthMM: 500, Timezone: "Asia/Shanghai", Active: true, Version: 1,
		CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("CreateCatchment: %v", err)
	}
	conduit, err := store.Queries().CreateConduit(context.Background(), domain.Conduit{
		CatchmentID: catchment.ID, Code: "PIPE_MAIN", Name: "Primary relief conduit", DiameterMM: 1200,
		CapacityLPS: 2500, PumpControlled: true, Active: true, Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("CreateConduit: %v", err)
	}
	conduitID := conduit.ID
	sensor, err := store.Queries().CreateSensor(context.Background(), domain.Sensor{
		CatchmentID: catchment.ID, ConduitID: &conduitID, Code: "DEPTH_MAIN", Name: "Main underpass depth",
		Kind: domain.SensorWaterDepth, Unit: "mm", Active: true, Version: 1, CreatedAt: serviceNow, UpdatedAt: serviceNow,
	})
	if err != nil {
		t.Fatalf("CreateSensor: %v", err)
	}
	ctx := requestctx.WithRequestID(context.Background(), "req-service-fixture")
	ctx = requestctx.WithPrincipal(ctx, requestctx.Principal{
		UserID: operator.ID, Username: operator.Username, DisplayName: operator.DisplayName, Role: operator.Role,
	})
	return serviceFixture{
		store: store, service: New(store, clock.Fixed{Time: serviceNow}), ctx: ctx,
		commander: commander, operator: operator, catchment: catchment, conduit: conduit, sensor: sensor,
	}
}

func commanderContext(fixture serviceFixture) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "req-commander")
	return requestctx.WithPrincipal(ctx, requestctx.Principal{
		UserID: fixture.commander.ID, Username: fixture.commander.Username,
		DisplayName: fixture.commander.DisplayName, Role: fixture.commander.Role,
	})
}

func ingestCritical(t *testing.T, fixture serviceFixture) domain.Incident {
	t.Helper()
	result, err := fixture.service.IngestReading(fixture.ctx, IngestReadingInput{
		SensorCode: fixture.sensor.Code, Sequence: 1, Value: 550, Quality: "good",
		ObservedAt: serviceNow, IdempotencyKey: "critical-reading-0001",
	})
	if err != nil {
		t.Fatalf("IngestReading: %v", err)
	}
	if result.Incident == nil {
		t.Fatal("critical reading did not create an incident")
	}
	return *result.Incident
}
