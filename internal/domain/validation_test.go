package domain

import (
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
)

func TestValidateCatchment(t *testing.T) {
	t.Parallel()
	valid := Catchment{
		Code: "CENTRAL_01", Name: "Central river district", AreaSquareKM: 42.5,
		WarningDepthMM: 250, CriticalDepthMM: 500, Timezone: "Asia/Shanghai",
	}
	tests := []struct {
		name   string
		mutate func(*Catchment)
		field  string
	}{
		{"lowercase code", func(v *Catchment) { v.Code = "central" }, "code"},
		{"short name", func(v *Catchment) { v.Name = "x" }, "name"},
		{"zero area", func(v *Catchment) { v.AreaSquareKM = 0 }, "area_square_km"},
		{"huge area", func(v *Catchment) { v.AreaSquareKM = 5001 }, "area_square_km"},
		{"zero warning", func(v *Catchment) { v.WarningDepthMM = 0 }, "warning_depth_mm"},
		{"critical equals warning", func(v *Catchment) { v.CriticalDepthMM = v.WarningDepthMM }, "critical_depth_mm"},
		{"critical below warning", func(v *Catchment) { v.CriticalDepthMM = v.WarningDepthMM - 1 }, "critical_depth_mm"},
		{"unknown timezone", func(v *Catchment) { v.Timezone = "Mars/Olympus" }, "timezone"},
	}
	if err := ValidateCatchment(valid); err != nil {
		t.Fatalf("valid catchment rejected: %v", err)
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			input := valid
			test.mutate(&input)
			err := ValidateCatchment(input)
			if err == nil {
				t.Fatal("invalid catchment accepted")
			}
			if _, ok := apperror.FieldsOf(err)[test.field]; !ok {
				t.Fatalf("fields = %#v, expected %q", apperror.FieldsOf(err), test.field)
			}
		})
	}
}

func TestValidateConduit(t *testing.T) {
	t.Parallel()
	valid := Conduit{CatchmentID: 1, Code: "PIPE_A1", Name: "Primary overflow conduit", DiameterMM: 800, CapacityLPS: 1200}
	if err := ValidateConduit(valid); err != nil {
		t.Fatalf("valid conduit rejected: %v", err)
	}
	tests := []struct {
		name   string
		mutate func(*Conduit)
	}{
		{"missing catchment", func(v *Conduit) { v.CatchmentID = 0 }},
		{"small diameter", func(v *Conduit) { v.DiameterMM = 99 }},
		{"large diameter", func(v *Conduit) { v.DiameterMM = 12001 }},
		{"zero capacity", func(v *Conduit) { v.CapacityLPS = 0 }},
		{"huge capacity", func(v *Conduit) { v.CapacityLPS = 1_000_001 }},
		{"invalid code", func(v *Conduit) { v.Code = "bad pipe" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := valid
			test.mutate(&input)
			if err := ValidateConduit(input); err == nil {
				t.Fatal("invalid conduit accepted")
			}
		})
	}
}

func TestValidateSensorKindsAndUnits(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		kind  SensorKind
		unit  string
		valid bool
	}{
		{"water depth millimetres", SensorWaterDepth, "mm", true},
		{"water depth flow unit", SensorWaterDepth, "lps", false},
		{"flow litres per second", SensorFlow, "lps", true},
		{"flow rainfall unit", SensorFlow, "mmh", false},
		{"rainfall millimetres per hour", SensorRainfall, "mmh", true},
		{"rainfall depth unit", SensorRainfall, "mm", false},
		{"unsupported sensor", SensorKind("pressure"), "bar", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := Sensor{CatchmentID: 1, Code: "SENSOR_01", Name: "Underpass depth sensor", Kind: test.kind, Unit: test.unit}
			err := ValidateSensor(input)
			if test.valid && err != nil {
				t.Fatalf("valid sensor rejected: %v", err)
			}
			if !test.valid && err == nil {
				t.Fatal("invalid sensor accepted")
			}
		})
	}
}

func TestValidateReading(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 8, 27, 8, 0, 0, 0, time.UTC)
	sensor := Sensor{Active: true}
	tests := []struct {
		name       string
		active     bool
		sequence   int64
		value      float64
		quality    string
		observedAt time.Time
		valid      bool
	}{
		{"valid fresh reading", true, 1, 120, "good", now, true},
		{"valid suspect reading", true, 2, 120, "suspect", now.Add(-time.Hour), true},
		{"inactive sensor", false, 1, 120, "good", now, false},
		{"zero sequence", true, 0, 120, "good", now, false},
		{"negative value", true, 1, -1, "good", now, false},
		{"impossible value", true, 1, 10_000_001, "good", now, false},
		{"unknown quality", true, 1, 120, "excellent", now, false},
		{"zero observed time", true, 1, 120, "good", time.Time{}, false},
		{"future reading", true, 1, 120, "good", now.Add(6 * time.Minute), false},
		{"very old reading", true, 1, 120, "good", now.Add(-31 * 24 * time.Hour), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			current := sensor
			current.Active = test.active
			err := ValidateReading(current, test.sequence, test.value, test.quality, test.observedAt, now)
			if test.valid && err != nil {
				t.Fatalf("valid reading rejected: %v", err)
			}
			if !test.valid && err == nil {
				t.Fatal("invalid reading accepted")
			}
		})
	}
}

func TestValidatePumpCommand(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 8, 27, 8, 0, 0, 0, time.UTC)
	incident := Incident{CatchmentID: 10, Status: IncidentResponding}
	conduit := Conduit{CatchmentID: 10, PumpControlled: true, Active: true}
	valid := PumpCommand{TargetLevelMM: 200, Reason: "Lower the upstream surcharge", EffectiveUntil: now.Add(time.Hour)}
	if err := ValidatePumpCommand(valid, incident, conduit, now); err != nil {
		t.Fatalf("valid command rejected: %v", err)
	}
	tests := []struct {
		name   string
		change func(*PumpCommand, *Incident, *Conduit)
		code   string
	}{
		{"resolved incident", func(_ *PumpCommand, i *Incident, _ *Conduit) { i.Status = IncidentResolved }, "incident_not_actionable"},
		{"closed incident", func(_ *PumpCommand, i *Incident, _ *Conduit) { i.Status = IncidentClosed }, "incident_not_actionable"},
		{"different catchment", func(_ *PumpCommand, _ *Incident, c *Conduit) { c.CatchmentID = 11 }, "conduit_outside_incident"},
		{"not pump controlled", func(_ *PumpCommand, _ *Incident, c *Conduit) { c.PumpControlled = false }, "conduit_not_controllable"},
		{"inactive conduit", func(_ *PumpCommand, _ *Incident, c *Conduit) { c.Active = false }, "conduit_not_controllable"},
		{"negative target", func(p *PumpCommand, _ *Incident, _ *Conduit) { p.TargetLevelMM = -1 }, "validation_failed"},
		{"target too high", func(p *PumpCommand, _ *Incident, _ *Conduit) { p.TargetLevelMM = 5001 }, "validation_failed"},
		{"short reason", func(p *PumpCommand, _ *Incident, _ *Conduit) { p.Reason = "short" }, "validation_failed"},
		{"expires too soon", func(p *PumpCommand, _ *Incident, _ *Conduit) { p.EffectiveUntil = now.Add(30 * time.Second) }, "validation_failed"},
		{"expires too late", func(p *PumpCommand, _ *Incident, _ *Conduit) { p.EffectiveUntil = now.Add(13 * time.Hour) }, "validation_failed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			command, currentIncident, currentConduit := valid, incident, conduit
			test.change(&command, &currentIncident, &currentConduit)
			err := ValidatePumpCommand(command, currentIncident, currentConduit, now)
			if err == nil {
				t.Fatal("invalid pump command accepted")
			}
			if got := apperror.CodeOf(err); got != test.code {
				t.Fatalf("code = %q, want %q: %v", got, test.code, err)
			}
		})
	}
}

func TestPageAndFilterNormalization(t *testing.T) {
	t.Parallel()
	page, err := (Page{}).Normalize()
	if err != nil || page.Limit != 50 || page.Offset != 0 {
		t.Fatalf("default page = %#v, %v", page, err)
	}
	if _, err := (Page{Limit: 201}).Normalize(); err == nil {
		t.Fatal("large page accepted")
	}
	if _, err := (Page{Limit: 10, Offset: -1}).Normalize(); err == nil {
		t.Fatal("negative offset accepted")
	}
	filter, err := (IncidentFilter{Statuses: []IncidentStatus{IncidentDetected}, Severities: []Severity{SeverityCritical}}).Normalize()
	if err != nil || filter.Sort != "created_desc" || filter.Limit != 50 {
		t.Fatalf("normalized filter = %#v, %v", filter, err)
	}
	if _, err := (IncidentFilter{Sort: "random"}).Normalize(); err == nil {
		t.Fatal("unknown sort accepted")
	}
	if _, err := (IncidentFilter{Statuses: []IncidentStatus{"missing"}}).Normalize(); err == nil {
		t.Fatal("unknown status accepted")
	}
	if _, err := (IncidentFilter{Severities: []Severity{"missing"}}).Normalize(); err == nil {
		t.Fatal("unknown severity accepted")
	}
}

func TestSessionUsable(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	if !(Session{ExpiresAt: now.Add(time.Minute)}).Usable(now) {
		t.Fatal("future active session should be usable")
	}
	if (Session{ExpiresAt: now}).Usable(now) {
		t.Fatal("session expiring now should not be usable")
	}
	revoked := now.Add(-time.Second)
	if (Session{ExpiresAt: now.Add(time.Hour), RevokedAt: &revoked}).Usable(now) {
		t.Fatal("revoked session should not be usable")
	}
}
