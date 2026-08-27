package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

var testNow = time.Date(2026, 8, 27, 8, 30, 0, 0, time.UTC)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "flood-control.db")
	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return store
}

type networkFixture struct {
	user      domain.User
	catchment domain.Catchment
	conduit   domain.Conduit
	sensor    domain.Sensor
	reading   domain.SensorReading
	incident  domain.Incident
}

func seedNetwork(t *testing.T, q *Queries) networkFixture {
	t.Helper()
	ctx := context.Background()
	user, err := q.CreateUser(ctx, domain.User{
		Username: "commander", PasswordHash: "test-hash", DisplayName: "Duty Commander",
		Role: domain.RoleCommander, Active: true, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	catchment, err := q.CreateCatchment(ctx, domain.Catchment{
		Code: "CENTRAL", Name: "Central flood basin", AreaSquareKM: 32.5,
		WarningDepthMM: 250, CriticalDepthMM: 500, Timezone: "Asia/Shanghai",
		Active: true, Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if err != nil {
		t.Fatalf("CreateCatchment: %v", err)
	}
	conduit, err := q.CreateConduit(ctx, domain.Conduit{
		CatchmentID: catchment.ID, Code: "PIPE_A", Name: "Central relief pipe", DiameterMM: 1200,
		CapacityLPS: 2500, PumpControlled: true, Active: true, Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if err != nil {
		t.Fatalf("CreateConduit: %v", err)
	}
	conduitID := conduit.ID
	sensor, err := q.CreateSensor(ctx, domain.Sensor{
		CatchmentID: catchment.ID, ConduitID: &conduitID, Code: "DEPTH_A", Name: "Underpass depth sensor",
		Kind: domain.SensorWaterDepth, Unit: "mm", Active: true, Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if err != nil {
		t.Fatalf("CreateSensor: %v", err)
	}
	reading, err := q.CreateReading(ctx, domain.SensorReading{
		SensorID: sensor.ID, Sequence: 1, Value: 550, Quality: "good",
		ObservedAt: testNow, ReceivedAt: testNow, RequestID: "req-storage-test",
	})
	if err != nil {
		t.Fatalf("CreateReading: %v", err)
	}
	incident, err := q.CreateIncident(ctx, domain.Incident{
		CatchmentID: catchment.ID, TriggerReadingID: reading.ID, Code: "INC-CENTRAL-0001",
		Severity: domain.SeverityCritical, Status: domain.IncidentDetected, Summary: "Critical depth",
		Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if err != nil {
		t.Fatalf("CreateIncident: %v", err)
	}
	return networkFixture{user: user, catchment: catchment, conduit: conduit, sensor: sensor, reading: reading, incident: incident}
}

func TestOpenAppliesAllMigrationsAndEnforcesForeignKeys(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	if err := store.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	rows, err := store.db.QueryContext(ctx, `SELECT version, name, length(checksum) FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query migrations: %v", err)
	}
	defer rows.Close()
	versions := []int{}
	for rows.Next() {
		var version, checksumLength int
		var name string
		if err := rows.Scan(&version, &name, &checksumLength); err != nil {
			t.Fatalf("scan migration: %v", err)
		}
		if checksumLength != 64 {
			t.Errorf("migration %d checksum length = %d", version, checksumLength)
		}
		if name == "" {
			t.Errorf("migration %d name empty", version)
		}
		versions = append(versions, version)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate migrations: %v", err)
	}
	if fmt.Sprint(versions) != "[1 2 3]" {
		t.Fatalf("versions = %v", versions)
	}
	_, err = store.Queries().CreateConduit(ctx, domain.Conduit{
		CatchmentID: 999, Code: "ORPHAN", Name: "Orphan pipe", DiameterMM: 500, CapacityLPS: 100,
		Active: true, Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if apperror.CodeOf(err) != "relationship_constraint" {
		t.Fatalf("foreign key error = %v", err)
	}
}

func TestMigrationIsIdempotentAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restart.db")
	ctx := context.Background()
	first, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	fixture := seedNetwork(t, first.Queries())
	if err := first.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	second, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer second.Close()
	incident, err := second.Queries().IncidentByID(ctx, fixture.incident.ID)
	if err != nil {
		t.Fatalf("IncidentByID after restart: %v", err)
	}
	if incident.Code != fixture.incident.Code || incident.Status != domain.IncidentDetected {
		t.Fatalf("incident after restart = %#v", incident)
	}
	var count int
	if err := second.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if count != 3 {
		t.Fatalf("migration count = %d", count)
	}
}

func TestTransactionRollbackLeavesNoPartialState(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	sentinel := errors.New("injected audit failure")
	err := store.InTx(ctx, func(q *Queries) error {
		_, err := q.CreateCatchment(ctx, domain.Catchment{
			Code: "ROLLBACK", Name: "Rollback basin", AreaSquareKM: 10,
			WarningDepthMM: 100, CriticalDepthMM: 200, Timezone: "UTC",
			Active: true, Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
		})
		if err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("InTx error = %v", err)
	}
	items, total, err := store.Queries().ListCatchments(ctx, domain.Page{Limit: 50})
	if err != nil {
		t.Fatalf("ListCatchments: %v", err)
	}
	if total != 0 || len(items) != 0 {
		t.Fatalf("rollback left catchments: total=%d items=%v", total, items)
	}
}

func TestSensorConduitMustBelongToSameCatchment(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	first := seedNetwork(t, store.Queries())
	second, err := store.Queries().CreateCatchment(ctx, domain.Catchment{
		Code: "EAST", Name: "East flood basin", AreaSquareKM: 12,
		WarningDepthMM: 150, CriticalDepthMM: 300, Timezone: "UTC",
		Active: true, Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if err != nil {
		t.Fatalf("CreateCatchment: %v", err)
	}
	conduitID := first.conduit.ID
	_, err = store.Queries().CreateSensor(ctx, domain.Sensor{
		CatchmentID: second.ID, ConduitID: &conduitID, Code: "MISMATCH", Name: "Mismatched sensor",
		Kind: domain.SensorWaterDepth, Unit: "mm", Active: true, Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if apperror.CodeOf(err) != "relationship_constraint" {
		t.Fatalf("mismatch error = %v", err)
	}
}

func TestSensorSequenceUsesOptimisticVersion(t *testing.T) {
	store := openTestStore(t)
	fixture := seedNetwork(t, store.Queries())
	ctx := context.Background()
	if err := store.Queries().AdvanceSensor(ctx, fixture.sensor.ID, 1, 1, testNow, testNow); err != nil {
		t.Fatalf("AdvanceSensor: %v", err)
	}
	err := store.Queries().AdvanceSensor(ctx, fixture.sensor.ID, 1, 2, testNow.Add(time.Minute), testNow.Add(time.Minute))
	if apperror.CodeOf(err) != "sensor_version_conflict" {
		t.Fatalf("stale version error = %v", err)
	}
	updated, err := store.Queries().SensorByID(ctx, fixture.sensor.ID)
	if err != nil {
		t.Fatalf("SensorByID: %v", err)
	}
	if updated.Version != 2 || updated.LastSequence != 1 {
		t.Fatalf("updated sensor = %#v", updated)
	}
}

func TestOpenIncidentUniquenessAndEscalation(t *testing.T) {
	store := openTestStore(t)
	fixture := seedNetwork(t, store.Queries())
	ctx := context.Background()
	_, err := store.Queries().CreateIncident(ctx, domain.Incident{
		CatchmentID: fixture.catchment.ID, TriggerReadingID: fixture.reading.ID, Code: "INC-DUPLICATE",
		Severity: domain.SeverityWarning, Status: domain.IncidentDetected, Summary: "duplicate",
		Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if apperror.CodeOf(err) != "unique_constraint" {
		t.Fatalf("duplicate incident error = %v", err)
	}
	escalated, err := store.Queries().EscalateIncident(ctx, fixture.incident.ID, fixture.incident.Version,
		domain.SeverityCritical, "Depth continues to rise", testNow.Add(time.Minute))
	if err != nil {
		t.Fatalf("EscalateIncident: %v", err)
	}
	if escalated.Severity != domain.SeverityCritical || escalated.Version != 2 {
		t.Fatalf("escalated incident = %#v", escalated)
	}
	_, err = store.Queries().EscalateIncident(ctx, fixture.incident.ID, fixture.incident.Version,
		domain.SeverityWarning, "stale update", testNow.Add(2*time.Minute))
	if apperror.CodeOf(err) != "incident_version_conflict" {
		t.Fatalf("stale escalation error = %v", err)
	}
}

func TestIncidentFiltersUseSameConditionsForRowsAndCount(t *testing.T) {
	store := openTestStore(t)
	fixture := seedNetwork(t, store.Queries())
	ctx := context.Background()
	acknowledged, err := store.Queries().UpdateIncidentStatus(ctx, fixture.incident.ID, 1,
		domain.IncidentDetected, domain.IncidentAcknowledged, fixture.user.ID, testNow.Add(time.Minute))
	if err != nil {
		t.Fatalf("UpdateIncidentStatus: %v", err)
	}
	filter, err := (domain.IncidentFilter{
		Page: domain.Page{Limit: 10}, CatchmentID: fixture.catchment.ID,
		Statuses:   []domain.IncidentStatus{domain.IncidentAcknowledged},
		Severities: []domain.Severity{domain.SeverityCritical}, Sort: "severity_desc",
	}).Normalize()
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	items, total, err := store.Queries().ListIncidents(ctx, filter)
	if err != nil {
		t.Fatalf("ListIncidents: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].ID != acknowledged.ID {
		t.Fatalf("filtered incidents total=%d items=%#v", total, items)
	}
	filter.Statuses = []domain.IncidentStatus{domain.IncidentResolved}
	items, total, err = store.Queries().ListIncidents(ctx, filter)
	if err != nil {
		t.Fatalf("ListIncidents resolved: %v", err)
	}
	if total != 0 || len(items) != 0 {
		t.Fatalf("resolved filter total=%d items=%#v", total, items)
	}
}

func TestCrewReservationAllowsOnlyOneConcurrentOwner(t *testing.T) {
	store := openTestStore(t)
	fixture := seedNetwork(t, store.Queries())
	ctx := context.Background()
	crew, err := store.Queries().CreateCrew(ctx, domain.Crew{
		Code: "CREW_A", Name: "Central drainage crew", HomeCatchment: fixture.catchment.ID,
		Capabilities: []string{"pump", "barrier"}, Status: domain.CrewAvailable, Version: 1,
		CreatedAt: testNow, UpdatedAt: testNow,
	})
	if err != nil {
		t.Fatalf("CreateCrew: %v", err)
	}
	firstPlan, err := store.Queries().CreatePlan(ctx, domain.ResponsePlan{
		IncidentID: fixture.incident.ID, Name: "First response", Status: domain.PlanDraft,
		MinSeverity: domain.SeverityWarning, CreatedBy: fixture.user.ID, Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if err != nil {
		t.Fatalf("CreatePlan first: %v", err)
	}
	secondPlan, err := store.Queries().CreatePlan(ctx, domain.ResponsePlan{
		IncidentID: fixture.incident.ID, Name: "Second response", Status: domain.PlanDraft,
		MinSeverity: domain.SeverityWarning, CreatedBy: fixture.user.ID, Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if err != nil {
		t.Fatalf("CreatePlan second: %v", err)
	}
	start := make(chan struct{})
	errorsChannel := make(chan error, 2)
	var wait sync.WaitGroup
	for _, planID := range []int64{firstPlan.ID, secondPlan.ID} {
		planID := planID
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			_, err := store.Queries().ReserveCrew(ctx, crew.ID, crew.Version, planID, testNow)
			errorsChannel <- err
		}()
	}
	close(start)
	wait.Wait()
	close(errorsChannel)
	successes := 0
	failures := 0
	for err := range errorsChannel {
		if err == nil {
			successes++
		} else {
			failures++
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("successes=%d failures=%d", successes, failures)
	}
	stored, err := store.Queries().CrewByID(ctx, crew.ID)
	if err != nil {
		t.Fatalf("CrewByID: %v", err)
	}
	if stored.Status != domain.CrewAssigned || stored.CurrentPlanID == nil {
		t.Fatalf("stored crew = %#v", stored)
	}
}

func TestOutboxLeaseCanBeRecoveredAfterExpiry(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	job, err := store.Queries().CreateOutboxJob(ctx, domain.OutboxJob{
		Kind: "critical_incident_notification", AggregateID: 77,
		Payload: json.RawMessage(`{"incident_id":77,"severity":"critical","catchment_id":8}`),
		Status:  domain.JobPending, AvailableAt: testNow, CreatedAt: testNow, UpdatedAt: testNow,
	})
	if err != nil {
		t.Fatalf("CreateOutboxJob: %v", err)
	}
	claimed, err := store.Queries().ClaimOutboxJob(ctx, "worker-a", testNow, time.Minute)
	if err != nil {
		t.Fatalf("first ClaimOutboxJob: %v", err)
	}
	if claimed.ID != job.ID || claimed.LeaseOwner != "worker-a" || claimed.Attempts != 1 {
		t.Fatalf("first claim = %#v", claimed)
	}
	_, err = store.Queries().ClaimOutboxJob(ctx, "worker-b", testNow.Add(30*time.Second), time.Minute)
	if apperror.CodeOf(err) != "outbox_empty" {
		t.Fatalf("unexpired claim error = %v", err)
	}
	recovered, err := store.Queries().ClaimOutboxJob(ctx, "worker-b", testNow.Add(2*time.Minute), time.Minute)
	if err != nil {
		t.Fatalf("recovered ClaimOutboxJob: %v", err)
	}
	if recovered.LeaseOwner != "worker-b" || recovered.Attempts != 2 {
		t.Fatalf("recovered claim = %#v", recovered)
	}
	if err := store.Queries().CompleteOutboxJob(ctx, recovered.ID, "worker-a", testNow.Add(2*time.Minute)); apperror.CodeOf(err) != "outbox_lease_lost" {
		t.Fatalf("old owner completion error = %v", err)
	}
	if err := store.Queries().CompleteOutboxJob(ctx, recovered.ID, "worker-b", testNow.Add(2*time.Minute)); err != nil {
		t.Fatalf("new owner completion: %v", err)
	}
}

func TestSessionsPersistRevocationAndExpiration(t *testing.T) {
	store := openTestStore(t)
	fixture := seedNetwork(t, store.Queries())
	ctx := context.Background()
	session, err := store.Queries().CreateSession(ctx, domain.Session{
		UserID: fixture.user.ID, TokenHash: "hash-one", ExpiresAt: testNow.Add(time.Hour),
		CreatedAt: testNow, LastSeen: testNow,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	readSession, user, err := store.Queries().SessionWithUserByHash(ctx, "hash-one")
	if err != nil {
		t.Fatalf("SessionWithUserByHash: %v", err)
	}
	if readSession.ID != session.ID || user.ID != fixture.user.ID {
		t.Fatalf("session=%#v user=%#v", readSession, user)
	}
	changed, err := store.Queries().RevokeSession(ctx, "hash-one", testNow.Add(time.Minute))
	if err != nil || !changed {
		t.Fatalf("RevokeSession changed=%v err=%v", changed, err)
	}
	revoked, _, err := store.Queries().SessionWithUserByHash(ctx, "hash-one")
	if err != nil {
		t.Fatalf("read revoked session: %v", err)
	}
	if revoked.RevokedAt == nil || revoked.Usable(testNow.Add(2*time.Minute)) {
		t.Fatalf("revoked session = %#v", revoked)
	}
	if err := store.Queries().TouchSession(ctx, revoked.ID, testNow.Add(2*time.Minute)); apperror.CodeOf(err) != "session_inactive" {
		t.Fatalf("touch revoked error = %v", err)
	}
	deleted, err := store.Queries().DeleteExpiredSessions(ctx, testNow.Add(25*time.Hour), 100)
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteExpiredSessions deleted=%d err=%v", deleted, err)
	}
}

func TestIdempotencyBindingRejectsChangedRequests(t *testing.T) {
	store := openTestStore(t)
	fixture := seedNetwork(t, store.Queries())
	ctx := context.Background()
	record, err := store.Queries().CreateIdempotency(ctx, domain.IdempotencyRecord{
		ActorID: fixture.user.ID, Key: "reading-key-1", Method: "POST", Path: "/api/v1/readings",
		RequestHash: "hash-a", StatusCode: 201, Response: json.RawMessage(`{"ok":true}`),
		ExpiresAt: testNow.Add(time.Hour), CreatedAt: testNow,
	})
	if err != nil {
		t.Fatalf("CreateIdempotency: %v", err)
	}
	stored, err := store.Queries().IdempotencyByActorKey(ctx, fixture.user.ID, record.Key)
	if err != nil {
		t.Fatalf("IdempotencyByActorKey: %v", err)
	}
	if !IdempotencyMatches(stored, "POST", "/api/v1/readings", "hash-a", testNow) {
		t.Fatal("matching request was rejected")
	}
	if IdempotencyMatches(stored, "PUT", "/api/v1/readings", "hash-a", testNow) {
		t.Fatal("changed method matched")
	}
	if IdempotencyMatches(stored, "POST", "/api/v1/readings", "hash-b", testNow) {
		t.Fatal("changed hash matched")
	}
	if IdempotencyMatches(stored, "POST", "/api/v1/readings", "hash-a", testNow.Add(2*time.Hour)) {
		t.Fatal("expired record matched")
	}
}
