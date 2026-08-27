package domain

import "github.com/vance1852/urban-flood-control/internal/apperror"

type Role string

const (
	RoleOperator  Role = "operator"
	RoleCommander Role = "commander"
)

func (r Role) Valid() bool { return r == RoleOperator || r == RoleCommander }

type IncidentStatus string

const (
	IncidentDetected     IncidentStatus = "detected"
	IncidentAcknowledged IncidentStatus = "acknowledged"
	IncidentResponding   IncidentStatus = "responding"
	IncidentResolved     IncidentStatus = "resolved"
	IncidentClosed       IncidentStatus = "closed"
)

func (s IncidentStatus) CanTransition(next IncidentStatus) bool {
	switch s {
	case IncidentDetected:
		return next == IncidentAcknowledged
	case IncidentAcknowledged:
		return next == IncidentResponding || next == IncidentResolved
	case IncidentResponding:
		return next == IncidentResolved
	case IncidentResolved:
		return next == IncidentClosed
	default:
		return false
	}
}

func (s IncidentStatus) Transition(next IncidentStatus) error {
	if s.CanTransition(next) {
		return nil
	}
	return apperror.WithFields(
		apperror.New(apperror.KindConflict, "incident_transition_invalid", "incident status transition is not allowed"),
		map[string]string{"current": string(s), "next": string(next)},
	)
}

type PlanStatus string

const (
	PlanDraft     PlanStatus = "draft"
	PlanActive    PlanStatus = "active"
	PlanCompleted PlanStatus = "completed"
	PlanCancelled PlanStatus = "cancelled"
)

func (s PlanStatus) CanTransition(next PlanStatus) bool {
	switch s {
	case PlanDraft:
		return next == PlanActive || next == PlanCancelled
	case PlanActive:
		return next == PlanCompleted || next == PlanCancelled
	default:
		return false
	}
}

func (s PlanStatus) Transition(next PlanStatus) error {
	if s.CanTransition(next) {
		return nil
	}
	return apperror.New(apperror.KindConflict, "plan_transition_invalid", "response plan status transition is not allowed")
}

type StepStatus string

const (
	StepPending    StepStatus = "pending"
	StepInProgress StepStatus = "in_progress"
	StepCompleted  StepStatus = "completed"
	StepSkipped    StepStatus = "skipped"
)

func (s StepStatus) CanTransition(next StepStatus, mandatory bool) bool {
	switch s {
	case StepPending:
		return next == StepInProgress || (!mandatory && next == StepSkipped)
	case StepInProgress:
		return next == StepCompleted
	default:
		return false
	}
}

type CrewStatus string

const (
	CrewAvailable CrewStatus = "available"
	CrewAssigned  CrewStatus = "assigned"
	CrewDeployed  CrewStatus = "deployed"
	CrewReleased  CrewStatus = "released"
)

func (s CrewStatus) CanTransition(next CrewStatus) bool {
	switch s {
	case CrewAvailable, CrewReleased:
		return next == CrewAssigned
	case CrewAssigned:
		return next == CrewDeployed || next == CrewReleased
	case CrewDeployed:
		return next == CrewReleased
	default:
		return false
	}
}

type AssignmentStatus string

const (
	AssignmentReserved AssignmentStatus = "reserved"
	AssignmentDeployed AssignmentStatus = "deployed"
	AssignmentReleased AssignmentStatus = "released"
)

type PumpCommandStatus string

const (
	PumpPending    PumpCommandStatus = "pending"
	PumpApproved   PumpCommandStatus = "approved"
	PumpDispatched PumpCommandStatus = "dispatched"
	PumpSucceeded  PumpCommandStatus = "succeeded"
	PumpFailed     PumpCommandStatus = "failed"
	PumpCancelled  PumpCommandStatus = "cancelled"
)

func (s PumpCommandStatus) CanTransition(next PumpCommandStatus) bool {
	switch s {
	case PumpPending:
		return next == PumpApproved || next == PumpCancelled
	case PumpApproved:
		return next == PumpDispatched || next == PumpCancelled
	case PumpDispatched:
		return next == PumpSucceeded || next == PumpFailed
	default:
		return false
	}
}

type JobStatus string

const (
	JobPending   JobStatus = "pending"
	JobLeased    JobStatus = "leased"
	JobCompleted JobStatus = "completed"
	JobRetry     JobStatus = "retry"
	JobDead      JobStatus = "dead"
)
