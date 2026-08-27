package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/audit"
	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

type IngestReadingInput struct {
	SensorCode     string    `json:"sensor_code"`
	Sequence       int64     `json:"sequence"`
	Value          float64   `json:"value"`
	Quality        string    `json:"quality"`
	ObservedAt     time.Time `json:"observed_at"`
	IdempotencyKey string    `json:"-"`
}

type IngestReadingResult struct {
	Reading  domain.SensorReading `json:"reading"`
	Incident *domain.Incident     `json:"incident,omitempty"`
	Replayed bool                 `json:"replayed"`
}

func (s *Service) IngestReading(ctx context.Context, input IngestReadingInput) (IngestReadingResult, error) {
	actor, err := principal(ctx)
	if err != nil {
		return IngestReadingResult{}, err
	}
	if err := validateIdempotencyKey(input.IdempotencyKey); err != nil {
		return IngestReadingResult{}, err
	}
	hashInput := input
	hashInput.IdempotencyKey = ""
	hash, err := requestHash(hashInput)
	if err != nil {
		return IngestReadingResult{}, err
	}
	now := s.clock.Now()
	var result IngestReadingResult
	var telemetryAudit *domain.AuditEvent
	err = s.store.InTx(ctx, func(q *storage.Queries) error {
		if replayed, err := existingIdempotency(ctx, q, actor.UserID, input.IdempotencyKey, "POST", "/api/v1/readings", hash, now, &result); err != nil {
			return err
		} else if replayed {
			result.Replayed = true
			return nil
		}
		sensor, err := q.SensorByCode(ctx, input.SensorCode)
		if err != nil {
			return err
		}
		if err := domain.ValidateReading(sensor, input.Sequence, input.Value, input.Quality, input.ObservedAt, now); err != nil {
			return err
		}
		if input.Sequence <= sensor.LastSequence {
			existing, err := q.ReadingBySensorSequence(ctx, sensor.ID, input.Sequence)
			if err != nil {
				return apperror.New(apperror.KindConflict, "reading_sequence_stale", "reading sequence is older than the stored sensor sequence")
			}
			if existing.Value != input.Value || existing.Quality != input.Quality || !existing.ObservedAt.Equal(input.ObservedAt.UTC()) {
				return apperror.New(apperror.KindConflict, "reading_sequence_reused", "sensor sequence was already used by different telemetry")
			}
			result.Reading = existing
			result.Replayed = true
			return s.saveIngestIdempotency(ctx, q, actor.UserID, input.IdempotencyKey, hash, now, result)
		}
		reading, err := q.CreateReading(ctx, domain.SensorReading{
			SensorID: sensor.ID, Sequence: input.Sequence, Value: input.Value, Quality: input.Quality,
			ObservedAt: input.ObservedAt.UTC(), ReceivedAt: now, RequestID: requestID(ctx),
		})
		if err != nil {
			return err
		}
		if err := q.AdvanceSensor(ctx, sensor.ID, sensor.Version, input.Sequence, input.ObservedAt, now); err != nil {
			return err
		}
		result.Reading = reading
		incident, err := s.evaluateReading(ctx, q, sensor, reading, now)
		if err != nil {
			return err
		}
		result.Incident = incident
		event, err := audit.FromContext(actor, requestID(ctx), "telemetry.ingested", "sensor_reading", reading.ID, now).
			With("sensor_code", sensor.Code).With("sequence", reading.Sequence).With("quality", reading.Quality).Build()
		if err != nil {
			return err
		}
		telemetryAudit = &event
		return s.saveIngestIdempotency(ctx, q, actor.UserID, input.IdempotencyKey, hash, now, result)
	})
	if err != nil {
		return IngestReadingResult{}, err
	}
	if telemetryAudit != nil {
		if _, err := s.store.CreateTelemetryAudit(ctx, *telemetryAudit); err != nil {
			return IngestReadingResult{}, err
		}
	}
	return result, nil
}

func (s *Service) saveIngestIdempotency(ctx context.Context, q *storage.Queries, actorID int64, key, hash string, now time.Time, result IngestReadingResult) error {
	encoded, err := encode(result)
	if err != nil {
		return err
	}
	_, err = q.CreateIdempotency(ctx, domain.IdempotencyRecord{
		ActorID: actorID, Key: key, Method: "POST", Path: "/api/v1/readings", RequestHash: hash,
		StatusCode: 201, Response: encoded, ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now,
	})
	return err
}

func (s *Service) evaluateReading(ctx context.Context, q *storage.Queries, sensor domain.Sensor, reading domain.SensorReading, now time.Time) (*domain.Incident, error) {
	if sensor.Kind != domain.SensorWaterDepth || reading.Quality != "good" || reading.ObservedAt.Before(now.Add(-15*time.Minute)) {
		return nil, nil
	}
	catchment, err := q.CatchmentByID(ctx, sensor.CatchmentID)
	if err != nil {
		return nil, err
	}
	severity := domain.Severity("")
	switch {
	case reading.Value >= catchment.CriticalDepthMM:
		severity = domain.SeverityCritical
	case reading.Value >= catchment.WarningDepthMM:
		severity = domain.SeverityWarning
	case reading.Value >= catchment.WarningDepthMM*0.8:
		severity = domain.SeverityAdvisory
	default:
		return nil, nil
	}
	existing, err := q.OpenIncidentByCatchment(ctx, catchment.ID)
	if err == nil {
		if severity.Rank() <= existing.Severity.Rank() {
			return &existing, nil
		}
		summary := fmt.Sprintf("Water depth %.1f mm at %s exceeded the %s threshold", reading.Value, sensor.Code, severity)
		updated, err := q.EscalateIncident(ctx, existing.ID, existing.Version, severity, summary, now)
		if err != nil {
			return nil, err
		}
		return &updated, nil
	}
	if apperror.KindOf(err) != apperror.KindNotFound {
		return nil, err
	}
	incident := domain.Incident{
		CatchmentID: catchment.ID, TriggerReadingID: reading.ID,
		Code: storage.NewIncidentCode(catchment.Code, now, reading.ID), Severity: severity,
		Status:  domain.IncidentDetected,
		Summary: fmt.Sprintf("Water depth %.1f mm at %s exceeded the %s threshold", reading.Value, sensor.Code, severity),
		Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	incident, err = q.CreateIncident(ctx, incident)
	if err != nil {
		return nil, err
	}
	if severity == domain.SeverityCritical {
		payload, err := json.Marshal(map[string]any{"incident_id": incident.ID, "severity": severity, "catchment_id": catchment.ID})
		if err != nil {
			return nil, err
		}
		if _, err := q.CreateOutboxJob(ctx, domain.OutboxJob{
			Kind: "critical_incident_notification", AggregateID: incident.ID, Payload: payload,
			Status: domain.JobPending, AvailableAt: now, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return nil, err
		}
	}
	return &incident, nil
}

type BatchReadingItem struct {
	Index  int                  `json:"index"`
	Result *IngestReadingResult `json:"result,omitempty"`
	Error  *BatchError          `json:"error,omitempty"`
}

type BatchError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (s *Service) IngestReadingBatch(ctx context.Context, inputs []IngestReadingInput) ([]BatchReadingItem, error) {
	if len(inputs) == 0 || len(inputs) > 100 {
		return nil, apperror.New(apperror.KindValidation, "batch_size_invalid", "reading batch must contain between 1 and 100 items")
	}
	results := make([]BatchReadingItem, 0, len(inputs))
	for index, input := range inputs {
		if err := contextError(ctx, "reading batch"); err != nil {
			return results, err
		}
		result, err := s.IngestReading(ctx, input)
		item := BatchReadingItem{Index: index}
		if err != nil {
			item.Error = &BatchError{Code: apperror.CodeOf(err), Message: apperror.PublicMessage(err)}
		} else {
			item.Result = &result
		}
		results = append(results, item)
	}
	return results, nil
}
