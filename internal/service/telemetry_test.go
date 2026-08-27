package service

import (
	"context"
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestIngestReadingCreatesCriticalIncidentAndOutboxAtomically(t *testing.T) {
	fixture := newServiceFixture(t)
	result, err := fixture.service.IngestReading(fixture.ctx, IngestReadingInput{
		SensorCode: fixture.sensor.Code, Sequence: 1, Value: 550, Quality: "good",
		ObservedAt: serviceNow, IdempotencyKey: "telemetry-request-0001",
	})
	if err != nil {
		t.Fatalf("IngestReading: %v", err)
	}
	if result.Replayed {
		t.Fatal("first ingest marked as replay")
	}
	if result.Reading.ID == 0 || result.Reading.Sequence != 1 {
		t.Fatalf("reading = %#v", result.Reading)
	}
	if result.Incident == nil || result.Incident.Severity != domain.SeverityCritical {
		t.Fatalf("incident = %#v", result.Incident)
	}
	if result.Incident.Status != domain.IncidentDetected || result.Incident.CatchmentID != fixture.catchment.ID {
		t.Fatalf("incident state = %#v", result.Incident)
	}
	jobs, err := fixture.store.Queries().CountOutstandingJobs(fixture.ctx)
	if err != nil {
		t.Fatalf("CountOutstandingJobs: %v", err)
	}
	if jobs != 1 {
		t.Fatalf("outstanding jobs = %d", jobs)
	}
	audits, total, err := fixture.store.Queries().ListAuditEvents(fixture.ctx, domain.AuditFilter{Page: domain.Page{Limit: 10}})
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	if total != 1 || audits[0].Action != "telemetry.ingested" || audits[0].ActorID == nil {
		t.Fatalf("audit events = %#v", audits)
	}
}

func TestIngestReadingReplaysSameIdempotentResponse(t *testing.T) {
	fixture := newServiceFixture(t)
	input := IngestReadingInput{
		SensorCode: fixture.sensor.Code, Sequence: 1, Value: 300, Quality: "good",
		ObservedAt: serviceNow, IdempotencyKey: "telemetry-replay-0001",
	}
	first, err := fixture.service.IngestReading(fixture.ctx, input)
	if err != nil {
		t.Fatalf("first IngestReading: %v", err)
	}
	second, err := fixture.service.IngestReading(fixture.ctx, input)
	if err != nil {
		t.Fatalf("second IngestReading: %v", err)
	}
	if !second.Replayed {
		t.Fatal("second result was not marked replayed")
	}
	if first.Reading.ID != second.Reading.ID || first.Incident.ID != second.Incident.ID {
		t.Fatalf("first=%#v second=%#v", first, second)
	}
	readings, total, err := fixture.store.Queries().ListSensorReadings(
		fixture.ctx, fixture.sensor.ID, serviceNow.Add(-time.Hour), serviceNow.Add(time.Hour), domain.Page{Limit: 10},
	)
	if err != nil {
		t.Fatalf("ListSensorReadings: %v", err)
	}
	if total != 1 || len(readings) != 1 {
		t.Fatalf("total=%d readings=%#v", total, readings)
	}
}

func TestIngestReadingRejectsIdempotencyReuseWithDifferentPayload(t *testing.T) {
	fixture := newServiceFixture(t)
	input := IngestReadingInput{
		SensorCode: fixture.sensor.Code, Sequence: 1, Value: 300, Quality: "good",
		ObservedAt: serviceNow, IdempotencyKey: "telemetry-conflict-0001",
	}
	if _, err := fixture.service.IngestReading(fixture.ctx, input); err != nil {
		t.Fatalf("first IngestReading: %v", err)
	}
	input.Value = 350
	_, err := fixture.service.IngestReading(fixture.ctx, input)
	if apperror.CodeOf(err) != "idempotency_key_reused" {
		t.Fatalf("changed payload error = %v", err)
	}
}

func TestIngestReadingRejectsSequenceReuseWithDifferentTelemetry(t *testing.T) {
	fixture := newServiceFixture(t)
	first := IngestReadingInput{
		SensorCode: fixture.sensor.Code, Sequence: 1, Value: 100, Quality: "good",
		ObservedAt: serviceNow, IdempotencyKey: "sequence-first-0001",
	}
	if _, err := fixture.service.IngestReading(fixture.ctx, first); err != nil {
		t.Fatalf("first IngestReading: %v", err)
	}
	second := first
	second.Value = 101
	second.IdempotencyKey = "sequence-second-0001"
	_, err := fixture.service.IngestReading(fixture.ctx, second)
	if apperror.CodeOf(err) != "reading_sequence_reused" {
		t.Fatalf("sequence reuse error = %v", err)
	}
}

func TestStaleReadingIsPersistedButDoesNotCreateIncident(t *testing.T) {
	fixture := newServiceFixture(t)
	result, err := fixture.service.IngestReading(fixture.ctx, IngestReadingInput{
		SensorCode: fixture.sensor.Code, Sequence: 1, Value: 700, Quality: "good",
		ObservedAt: serviceNow.Add(-20 * time.Minute), IdempotencyKey: "stale-reading-0001",
	})
	if err != nil {
		t.Fatalf("IngestReading: %v", err)
	}
	if result.Reading.ID == 0 {
		t.Fatal("stale reading was not persisted")
	}
	if result.Incident != nil {
		t.Fatalf("stale reading created incident: %#v", result.Incident)
	}
	jobs, err := fixture.store.Queries().CountOutstandingJobs(fixture.ctx)
	if err != nil || jobs != 0 {
		t.Fatalf("outstanding jobs=%d err=%v", jobs, err)
	}
}

func TestInvalidQualityDoesNotAdvanceSensorOrPersistReading(t *testing.T) {
	fixture := newServiceFixture(t)
	_, err := fixture.service.IngestReading(fixture.ctx, IngestReadingInput{
		SensorCode: fixture.sensor.Code, Sequence: 1, Value: 550, Quality: "unknown",
		ObservedAt: serviceNow, IdempotencyKey: "invalid-quality-0001",
	})
	if apperror.KindOf(err) != apperror.KindValidation {
		t.Fatalf("invalid quality error = %v", err)
	}
	sensor, err := fixture.store.Queries().SensorByID(fixture.ctx, fixture.sensor.ID)
	if err != nil {
		t.Fatalf("SensorByID: %v", err)
	}
	if sensor.LastSequence != 0 || sensor.Version != 1 {
		t.Fatalf("sensor advanced after rollback: %#v", sensor)
	}
	readings, total, err := fixture.store.Queries().ListSensorReadings(
		fixture.ctx, fixture.sensor.ID, serviceNow.Add(-time.Hour), serviceNow.Add(time.Hour), domain.Page{Limit: 10},
	)
	if err != nil {
		t.Fatalf("ListSensorReadings: %v", err)
	}
	if total != 0 || len(readings) != 0 {
		t.Fatalf("invalid reading persisted: %#v", readings)
	}
}

func TestBatchIngestKeepsEachItemAtomicAndReportsPartialFailure(t *testing.T) {
	fixture := newServiceFixture(t)
	results, err := fixture.service.IngestReadingBatch(fixture.ctx, []IngestReadingInput{
		{SensorCode: fixture.sensor.Code, Sequence: 1, Value: 100, Quality: "good", ObservedAt: serviceNow, IdempotencyKey: "batch-reading-0001"},
		{SensorCode: "MISSING", Sequence: 1, Value: 100, Quality: "good", ObservedAt: serviceNow, IdempotencyKey: "batch-reading-0002"},
		{SensorCode: fixture.sensor.Code, Sequence: 2, Value: 300, Quality: "good", ObservedAt: serviceNow, IdempotencyKey: "batch-reading-0003"},
	})
	if err != nil {
		t.Fatalf("IngestReadingBatch: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("result count = %d", len(results))
	}
	if results[0].Result == nil || results[0].Error != nil {
		t.Fatalf("first result = %#v", results[0])
	}
	if results[1].Error == nil || results[1].Error.Code != "sensor_not_found" {
		t.Fatalf("second result = %#v", results[1])
	}
	if results[2].Result == nil || results[2].Result.Incident == nil {
		t.Fatalf("third result = %#v", results[2])
	}
	readings, total, err := fixture.store.Queries().ListSensorReadings(
		fixture.ctx, fixture.sensor.ID, serviceNow.Add(-time.Hour), serviceNow.Add(time.Hour), domain.Page{Limit: 10},
	)
	if err != nil || total != 2 || len(readings) != 2 {
		t.Fatalf("readings total=%d values=%#v err=%v", total, readings, err)
	}
}

func TestIngestRequiresAuthenticatedPrincipal(t *testing.T) {
	fixture := newServiceFixture(t)
	_, err := fixture.service.IngestReading(context.Background(), IngestReadingInput{
		SensorCode: fixture.sensor.Code, Sequence: 1, Value: 100, Quality: "good",
		ObservedAt: serviceNow, IdempotencyKey: "missing-principal-0001",
	})
	if apperror.KindOf(err) != apperror.KindUnauthorized {
		t.Fatalf("missing principal error = %v", err)
	}
}
