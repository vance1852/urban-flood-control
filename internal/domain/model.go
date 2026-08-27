package domain

import (
	"encoding/json"
	"time"
)

type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	DisplayName  string    `json:"display_name"`
	Role         Role      `json:"role"`
	Active       bool      `json:"active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Session struct {
	ID        int64      `json:"id"`
	UserID    int64      `json:"user_id"`
	TokenHash string     `json:"-"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	LastSeen  time.Time  `json:"last_seen_at"`
}

func (s Session) Usable(now time.Time) bool {
	return s.RevokedAt == nil && now.Before(s.ExpiresAt)
}

type Catchment struct {
	ID              int64     `json:"id"`
	Code            string    `json:"code"`
	Name            string    `json:"name"`
	AreaSquareKM    float64   `json:"area_square_km"`
	WarningDepthMM  float64   `json:"warning_depth_mm"`
	CriticalDepthMM float64   `json:"critical_depth_mm"`
	Timezone        string    `json:"timezone"`
	Active          bool      `json:"active"`
	Version         int64     `json:"version"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type Conduit struct {
	ID             int64     `json:"id"`
	CatchmentID    int64     `json:"catchment_id"`
	Code           string    `json:"code"`
	Name           string    `json:"name"`
	DiameterMM     int       `json:"diameter_mm"`
	CapacityLPS    float64   `json:"capacity_lps"`
	PumpControlled bool      `json:"pump_controlled"`
	Active         bool      `json:"active"`
	Version        int64     `json:"version"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type SensorKind string

const (
	SensorWaterDepth SensorKind = "water_depth"
	SensorFlow       SensorKind = "flow"
	SensorRainfall   SensorKind = "rainfall"
)

type Sensor struct {
	ID             int64      `json:"id"`
	CatchmentID    int64      `json:"catchment_id"`
	ConduitID      *int64     `json:"conduit_id,omitempty"`
	Code           string     `json:"code"`
	Name           string     `json:"name"`
	Kind           SensorKind `json:"kind"`
	Unit           string     `json:"unit"`
	Active         bool       `json:"active"`
	LastSequence   int64      `json:"last_sequence"`
	LastObservedAt *time.Time `json:"last_observed_at,omitempty"`
	Version        int64      `json:"version"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type SensorReading struct {
	ID         int64     `json:"id"`
	SensorID   int64     `json:"sensor_id"`
	Sequence   int64     `json:"sequence"`
	Value      float64   `json:"value"`
	Quality    string    `json:"quality"`
	ObservedAt time.Time `json:"observed_at"`
	ReceivedAt time.Time `json:"received_at"`
	RequestID  string    `json:"request_id"`
}

type Severity string

const (
	SeverityAdvisory Severity = "advisory"
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

func (s Severity) Rank() int {
	switch s {
	case SeverityAdvisory:
		return 1
	case SeverityWarning:
		return 2
	case SeverityCritical:
		return 3
	default:
		return 0
	}
}

type Incident struct {
	ID               int64          `json:"id"`
	CatchmentID      int64          `json:"catchment_id"`
	TriggerReadingID int64          `json:"trigger_reading_id"`
	Code             string         `json:"code"`
	Severity         Severity       `json:"severity"`
	Status           IncidentStatus `json:"status"`
	Summary          string         `json:"summary"`
	AcknowledgedBy   *int64         `json:"acknowledged_by,omitempty"`
	AcknowledgedAt   *time.Time     `json:"acknowledged_at,omitempty"`
	ResolvedAt       *time.Time     `json:"resolved_at,omitempty"`
	ClosedAt         *time.Time     `json:"closed_at,omitempty"`
	Version          int64          `json:"version"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
}

type ResponsePlan struct {
	ID          int64      `json:"id"`
	IncidentID  int64      `json:"incident_id"`
	Name        string     `json:"name"`
	Status      PlanStatus `json:"status"`
	MinSeverity Severity   `json:"min_severity"`
	CreatedBy   int64      `json:"created_by"`
	ActivatedBy *int64     `json:"activated_by,omitempty"`
	ActivatedAt *time.Time `json:"activated_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	Version     int64      `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type PlanStep struct {
	ID           int64      `json:"id"`
	PlanID       int64      `json:"plan_id"`
	Position     int        `json:"position"`
	Name         string     `json:"name"`
	Mandatory    bool       `json:"mandatory"`
	RequiresCrew bool       `json:"requires_crew"`
	Status       StepStatus `json:"status"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	CompletedAt  *time.Time `json:"completed_at,omitempty"`
	Version      int64      `json:"version"`
}

type Crew struct {
	ID            int64      `json:"id"`
	Code          string     `json:"code"`
	Name          string     `json:"name"`
	HomeCatchment int64      `json:"home_catchment_id"`
	Capabilities  []string   `json:"capabilities"`
	Status        CrewStatus `json:"status"`
	CurrentPlanID *int64     `json:"current_plan_id,omitempty"`
	Version       int64      `json:"version"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type Assignment struct {
	ID         int64            `json:"id"`
	PlanID     int64            `json:"plan_id"`
	StepID     int64            `json:"step_id"`
	CrewID     int64            `json:"crew_id"`
	Status     AssignmentStatus `json:"status"`
	ReservedAt time.Time        `json:"reserved_at"`
	DeployedAt *time.Time       `json:"deployed_at,omitempty"`
	ReleasedAt *time.Time       `json:"released_at,omitempty"`
	Version    int64            `json:"version"`
}

type PumpCommand struct {
	ID               int64             `json:"id"`
	IncidentID       int64             `json:"incident_id"`
	ConduitID        int64             `json:"conduit_id"`
	TargetLevelMM    float64           `json:"target_level_mm"`
	Reason           string            `json:"reason"`
	Status           PumpCommandStatus `json:"status"`
	RequestedBy      int64             `json:"requested_by"`
	ApprovedBy       *int64            `json:"approved_by,omitempty"`
	EffectiveUntil   time.Time         `json:"effective_until"`
	DispatchAttempts int               `json:"dispatch_attempts"`
	LastError        string            `json:"last_error,omitempty"`
	Version          int64             `json:"version"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

type OutboxJob struct {
	ID          int64           `json:"id"`
	Kind        string          `json:"kind"`
	AggregateID int64           `json:"aggregate_id"`
	Payload     json.RawMessage `json:"payload"`
	Status      JobStatus       `json:"status"`
	Attempts    int             `json:"attempts"`
	AvailableAt time.Time       `json:"available_at"`
	LeaseOwner  string          `json:"lease_owner,omitempty"`
	LeaseUntil  *time.Time      `json:"lease_until,omitempty"`
	LastError   string          `json:"last_error,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

type AuditMetadataArena struct {
	bytes []byte
}

func (a *AuditMetadataArena) Capture(raw string) json.RawMessage {
	a.bytes = append(a.bytes[:0], raw...)
	return a.bytes
}

type AuditEvent struct {
	ID         int64           `json:"id"`
	ActorID    *int64          `json:"actor_id,omitempty"`
	Action     string          `json:"action"`
	ObjectType string          `json:"object_type"`
	ObjectID   string          `json:"object_id"`
	Result     string          `json:"result"`
	RequestID  string          `json:"request_id"`
	Metadata   json.RawMessage `json:"metadata,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}

type IdempotencyRecord struct {
	ID          int64           `json:"id"`
	ActorID     int64           `json:"actor_id"`
	Key         string          `json:"key"`
	Method      string          `json:"method"`
	Path        string          `json:"path"`
	RequestHash string          `json:"request_hash"`
	StatusCode  int             `json:"status_code"`
	Response    json.RawMessage `json:"response"`
	ExpiresAt   time.Time       `json:"expires_at"`
	CreatedAt   time.Time       `json:"created_at"`
}
