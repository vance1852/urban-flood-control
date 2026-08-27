package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
)

var codePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_-]{2,31}$`)

func ValidateCode(field, value string) error {
	if !codePattern.MatchString(value) {
		return apperror.WithFields(
			apperror.New(apperror.KindValidation, "invalid_code", "code must use uppercase letters, numbers, underscore or hyphen"),
			map[string]string{field: "invalid format"},
		)
	}
	return nil
}

func ValidateName(field, value string) error {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) < 2 || len(trimmed) > 120 {
		return apperror.WithFields(
			apperror.New(apperror.KindValidation, "invalid_name", "name length is outside the accepted range"),
			map[string]string{field: "must contain between 2 and 120 characters"},
		)
	}
	return nil
}

func ValidateCatchment(input Catchment) error {
	if err := ValidateCode("code", input.Code); err != nil {
		return err
	}
	if err := ValidateName("name", input.Name); err != nil {
		return err
	}
	if input.AreaSquareKM <= 0 || input.AreaSquareKM > 5000 {
		return validation("area_square_km", "must be greater than zero and no more than 5000")
	}
	if input.WarningDepthMM <= 0 {
		return validation("warning_depth_mm", "must be greater than zero")
	}
	if input.CriticalDepthMM <= input.WarningDepthMM {
		return validation("critical_depth_mm", "must exceed warning_depth_mm")
	}
	if _, err := time.LoadLocation(input.Timezone); err != nil {
		return validation("timezone", fmt.Sprintf("unknown IANA timezone: %v", err))
	}
	return nil
}

func ValidateConduit(input Conduit) error {
	if input.CatchmentID <= 0 {
		return validation("catchment_id", "must be positive")
	}
	if err := ValidateCode("code", input.Code); err != nil {
		return err
	}
	if err := ValidateName("name", input.Name); err != nil {
		return err
	}
	if input.DiameterMM < 100 || input.DiameterMM > 12000 {
		return validation("diameter_mm", "must be between 100 and 12000")
	}
	if input.CapacityLPS <= 0 || input.CapacityLPS > 1_000_000 {
		return validation("capacity_lps", "must be greater than zero and within engineering limits")
	}
	return nil
}

func ValidateSensor(input Sensor) error {
	if input.CatchmentID <= 0 {
		return validation("catchment_id", "must be positive")
	}
	if err := ValidateCode("code", input.Code); err != nil {
		return err
	}
	if err := ValidateName("name", input.Name); err != nil {
		return err
	}
	switch input.Kind {
	case SensorWaterDepth:
		if input.Unit != "mm" {
			return validation("unit", "water depth sensors must use mm")
		}
	case SensorFlow:
		if input.Unit != "lps" {
			return validation("unit", "flow sensors must use lps")
		}
	case SensorRainfall:
		if input.Unit != "mmh" {
			return validation("unit", "rainfall sensors must use mmh")
		}
	default:
		return validation("kind", "unsupported sensor kind")
	}
	return nil
}

func ValidateReading(sensor Sensor, sequence int64, value float64, quality string, observedAt, now time.Time) error {
	if !sensor.Active {
		return apperror.New(apperror.KindConflict, "sensor_inactive", "inactive sensors cannot accept readings")
	}
	if sequence <= 0 {
		return validation("sequence", "must be positive")
	}
	if value < 0 || value > 10_000_000 {
		return validation("value", "must be non-negative and within the sensor range")
	}
	switch quality {
	case "good", "suspect", "invalid":
	default:
		return validation("quality", "must be good, suspect or invalid")
	}
	if observedAt.IsZero() {
		return validation("observed_at", "is required")
	}
	if observedAt.After(now.Add(5 * time.Minute)) {
		return validation("observed_at", "cannot be more than five minutes in the future")
	}
	if observedAt.Before(now.Add(-30 * 24 * time.Hour)) {
		return validation("observed_at", "cannot be more than thirty days old")
	}
	return nil
}

func ValidatePumpCommand(command PumpCommand, incident Incident, conduit Conduit, now time.Time) error {
	if incident.Status == IncidentResolved || incident.Status == IncidentClosed {
		return apperror.New(apperror.KindConflict, "incident_not_actionable", "pump commands require an active incident")
	}
	if incident.CatchmentID != conduit.CatchmentID {
		return apperror.New(apperror.KindConflict, "conduit_outside_incident", "conduit does not belong to the incident catchment")
	}
	if !conduit.PumpControlled || !conduit.Active {
		return apperror.New(apperror.KindConflict, "conduit_not_controllable", "conduit is not available for pump control")
	}
	if command.TargetLevelMM < 0 || command.TargetLevelMM > 5000 {
		return validation("target_level_mm", "must be between 0 and 5000")
	}
	if len(strings.TrimSpace(command.Reason)) < 8 || len(command.Reason) > 500 {
		return validation("reason", "must contain between 8 and 500 characters")
	}
	if command.EffectiveUntil.Before(now.Add(time.Minute)) || command.EffectiveUntil.After(now.Add(12*time.Hour)) {
		return validation("effective_until", "must be between one minute and twelve hours from now")
	}
	return nil
}

func validation(field, message string) error {
	return apperror.WithFields(
		apperror.New(apperror.KindValidation, "validation_failed", "one or more fields are invalid"),
		map[string]string{field: message},
	)
}
