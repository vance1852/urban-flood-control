package domain

import (
	"testing"

	"github.com/vance1852/urban-flood-control/internal/apperror"
)

func TestIncidentStatusTransitions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		current IncidentStatus
		next    IncidentStatus
		allowed bool
	}{
		{name: "detected can be acknowledged", current: IncidentDetected, next: IncidentAcknowledged, allowed: true},
		{name: "detected cannot respond directly", current: IncidentDetected, next: IncidentResponding, allowed: false},
		{name: "detected cannot resolve directly", current: IncidentDetected, next: IncidentResolved, allowed: false},
		{name: "acknowledged can respond", current: IncidentAcknowledged, next: IncidentResponding, allowed: true},
		{name: "acknowledged can resolve without plan", current: IncidentAcknowledged, next: IncidentResolved, allowed: true},
		{name: "responding can resolve", current: IncidentResponding, next: IncidentResolved, allowed: true},
		{name: "responding cannot close", current: IncidentResponding, next: IncidentClosed, allowed: false},
		{name: "resolved can close", current: IncidentResolved, next: IncidentClosed, allowed: true},
		{name: "closed is terminal", current: IncidentClosed, next: IncidentDetected, allowed: false},
		{name: "unknown is terminal", current: IncidentStatus("unknown"), next: IncidentDetected, allowed: false},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := test.current.CanTransition(test.next); got != test.allowed {
				t.Fatalf("CanTransition(%q, %q) = %v, want %v", test.current, test.next, got, test.allowed)
			}
			err := test.current.Transition(test.next)
			if test.allowed && err != nil {
				t.Fatalf("Transition returned error: %v", err)
			}
			if !test.allowed {
				if err == nil {
					t.Fatal("Transition unexpectedly succeeded")
				}
				if apperror.CodeOf(err) != "incident_transition_invalid" {
					t.Fatalf("error code = %q", apperror.CodeOf(err))
				}
				fields := apperror.FieldsOf(err)
				if fields["current"] != string(test.current) || fields["next"] != string(test.next) {
					t.Fatalf("transition fields = %#v", fields)
				}
			}
		})
	}
}

func TestPlanStatusTransitions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		current PlanStatus
		next    PlanStatus
		allowed bool
	}{
		{PlanDraft, PlanActive, true},
		{PlanDraft, PlanCancelled, true},
		{PlanDraft, PlanCompleted, false},
		{PlanActive, PlanCompleted, true},
		{PlanActive, PlanCancelled, true},
		{PlanActive, PlanDraft, false},
		{PlanCompleted, PlanActive, false},
		{PlanCancelled, PlanActive, false},
	}
	for _, test := range tests {
		if got := test.current.CanTransition(test.next); got != test.allowed {
			t.Errorf("%q -> %q = %v, want %v", test.current, test.next, got, test.allowed)
		}
		err := test.current.Transition(test.next)
		if test.allowed && err != nil {
			t.Errorf("%q -> %q returned %v", test.current, test.next, err)
		}
		if !test.allowed && apperror.CodeOf(err) != "plan_transition_invalid" {
			t.Errorf("%q -> %q error = %v", test.current, test.next, err)
		}
	}
}

func TestStepStatusTransitionsRespectMandatorySteps(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		current   StepStatus
		next      StepStatus
		mandatory bool
		allowed   bool
	}{
		{"pending starts", StepPending, StepInProgress, true, true},
		{"mandatory cannot skip", StepPending, StepSkipped, true, false},
		{"optional can skip", StepPending, StepSkipped, false, true},
		{"in progress completes", StepInProgress, StepCompleted, true, true},
		{"in progress cannot skip", StepInProgress, StepSkipped, false, false},
		{"completed terminal", StepCompleted, StepInProgress, false, false},
		{"skipped terminal", StepSkipped, StepInProgress, false, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.current.CanTransition(test.next, test.mandatory); got != test.allowed {
				t.Fatalf("transition = %v, want %v", got, test.allowed)
			}
		})
	}
}

func TestCrewStatusTransitions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		current CrewStatus
		next    CrewStatus
		allowed bool
	}{
		{CrewAvailable, CrewAssigned, true},
		{CrewReleased, CrewAssigned, true},
		{CrewAssigned, CrewDeployed, true},
		{CrewAssigned, CrewReleased, true},
		{CrewDeployed, CrewReleased, true},
		{CrewAvailable, CrewDeployed, false},
		{CrewDeployed, CrewAssigned, false},
	}
	for _, test := range tests {
		if got := test.current.CanTransition(test.next); got != test.allowed {
			t.Errorf("%q -> %q = %v, want %v", test.current, test.next, got, test.allowed)
		}
	}
}

func TestPumpCommandTransitions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		current PumpCommandStatus
		next    PumpCommandStatus
		allowed bool
	}{
		{PumpPending, PumpApproved, true},
		{PumpPending, PumpCancelled, true},
		{PumpApproved, PumpDispatched, true},
		{PumpApproved, PumpCancelled, true},
		{PumpDispatched, PumpSucceeded, true},
		{PumpDispatched, PumpFailed, true},
		{PumpPending, PumpSucceeded, false},
		{PumpApproved, PumpSucceeded, false},
		{PumpSucceeded, PumpFailed, false},
		{PumpCancelled, PumpApproved, false},
	}
	for _, test := range tests {
		if got := test.current.CanTransition(test.next); got != test.allowed {
			t.Errorf("%q -> %q = %v, want %v", test.current, test.next, got, test.allowed)
		}
	}
}

func TestSeverityRank(t *testing.T) {
	t.Parallel()
	if SeverityAdvisory.Rank() >= SeverityWarning.Rank() {
		t.Fatal("advisory should rank below warning")
	}
	if SeverityWarning.Rank() >= SeverityCritical.Rank() {
		t.Fatal("warning should rank below critical")
	}
	if got := Severity("invalid").Rank(); got != 0 {
		t.Fatalf("invalid severity rank = %d", got)
	}
}

func TestRoleValidation(t *testing.T) {
	t.Parallel()
	if !RoleOperator.Valid() || !RoleCommander.Valid() {
		t.Fatal("known roles should be valid")
	}
	if Role("viewer").Valid() {
		t.Fatal("unknown role should be invalid")
	}
}
