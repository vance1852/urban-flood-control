package service

import (
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestDelayedReadingIsArchivedWithoutOpeningLiveIncident(t *testing.T) {
	fixture := newServiceFixture(t)
	fixture.service = New(fixture.store, clock.Fixed{Time: serviceNow.Add(14 * time.Minute)})
	result, err := fixture.service.IngestReading(fixture.ctx, IngestReadingInput{
		SensorCode: fixture.sensor.Code, Sequence: 81, Value: 700, Quality: "good",
		ObservedAt: serviceNow.Add(-2 * time.Minute), IdempotencyKey: "delayed-live-boundary-0021",
	})
	if err != nil {
		t.Fatalf("IngestReading delayed sample: %v", err)
	}
	if result.Reading.ID == 0 {
		t.Fatal("delayed reading was not archived")
	}
	if result.Incident != nil {
		t.Fatalf("delayed reading opened live incident: %#v", result.Incident)
	}
	readings, total, err := fixture.store.Queries().ListSensorReadings(fixture.ctx, fixture.sensor.ID, serviceNow.Add(-time.Hour), serviceNow.Add(time.Hour), domain.Page{Limit: 10})
	if err != nil || total != 1 || len(readings) != 1 {
		t.Fatalf("archived readings total=%d values=%#v err=%v", total, readings, err)
	}
	jobs, err := fixture.store.Queries().CountOutstandingJobs(fixture.ctx)
	if err != nil || jobs != 0 {
		t.Fatalf("delayed reading notification jobs=%d err=%v", jobs, err)
	}
}
