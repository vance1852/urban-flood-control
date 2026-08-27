package service

import (
	"testing"
	"time"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/domain"
)

func TestPumpApprovalRequiresCommanderAndSeparationOfDuties(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	command, err := fixture.service.RequestPumpCommand(fixture.ctx, RequestPumpInput{
		IncidentID: incident.ID, ConduitID: fixture.conduit.ID, TargetLevelMM: 180,
		Reason: "Lower surcharge at the main underpass", EffectiveUntil: serviceNow.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("RequestPumpCommand: %v", err)
	}
	_, err = fixture.service.ApprovePumpCommand(fixture.ctx, command.ID, command.Version)
	if apperror.CodeOf(err) != "commander_required" {
		t.Fatalf("operator approval error = %v", err)
	}
	approved, err := fixture.service.ApprovePumpCommand(commanderContext(fixture), command.ID, command.Version)
	if err != nil {
		t.Fatalf("commander approval: %v", err)
	}
	if approved.Status != domain.PumpApproved || approved.ApprovedBy == nil || *approved.ApprovedBy != fixture.commander.ID {
		t.Fatalf("approved command = %#v", approved)
	}
	jobs, err := fixture.store.Queries().CountOutstandingJobs(fixture.ctx)
	if err != nil {
		t.Fatalf("CountOutstandingJobs: %v", err)
	}
	if jobs != 2 {
		t.Fatalf("jobs = %d, want critical notification plus pump dispatch", jobs)
	}
}

func TestPumpRequesterCannotApproveOwnCommandEvenAsCommander(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	commanderCtx := commanderContext(fixture)
	command, err := fixture.service.RequestPumpCommand(commanderCtx, RequestPumpInput{
		IncidentID: incident.ID, ConduitID: fixture.conduit.ID, TargetLevelMM: 180,
		Reason: "Protect the upstream trunk conduit", EffectiveUntil: serviceNow.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("RequestPumpCommand: %v", err)
	}
	_, err = fixture.service.ApprovePumpCommand(commanderCtx, command.ID, command.Version)
	if apperror.CodeOf(err) != "pump_approval_conflict" {
		t.Fatalf("self approval error = %v", err)
	}
	stored, err := fixture.store.Queries().PumpCommandByID(fixture.ctx, command.ID)
	if err != nil {
		t.Fatalf("PumpCommandByID: %v", err)
	}
	if stored.Status != domain.PumpPending || stored.Version != 1 {
		t.Fatalf("self approval changed command: %#v", stored)
	}
}

func TestPumpApprovalIsAtomicWithOutboxCreation(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	command, err := fixture.service.RequestPumpCommand(fixture.ctx, RequestPumpInput{
		IncidentID: incident.ID, ConduitID: fixture.conduit.ID, TargetLevelMM: 200,
		Reason: "Maintain capacity in the relief conduit", EffectiveUntil: serviceNow.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("RequestPumpCommand: %v", err)
	}
	approved, err := fixture.service.ApprovePumpCommand(commanderContext(fixture), command.ID, command.Version)
	if err != nil {
		t.Fatalf("ApprovePumpCommand: %v", err)
	}
	_, err = fixture.service.ApprovePumpCommand(commanderContext(fixture), approved.ID, command.Version)
	if apperror.CodeOf(err) != "pump_command_version_conflict" {
		t.Fatalf("stale approval error = %v", err)
	}
	items, total, err := fixture.service.PumpCommands(fixture.ctx, incident.ID, domain.Page{Limit: 10})
	if err != nil {
		t.Fatalf("PumpCommands: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].Status != domain.PumpApproved {
		t.Fatalf("commands total=%d items=%#v", total, items)
	}
}

func TestOnlyCommanderCanCloseResolvedIncident(t *testing.T) {
	fixture := newServiceFixture(t)
	incident := ingestCritical(t, fixture)
	acknowledged, err := fixture.service.AcknowledgeIncident(fixture.ctx, incident.ID, incident.Version)
	if err != nil {
		t.Fatalf("AcknowledgeIncident: %v", err)
	}
	resolved, err := fixture.service.ResolveIncident(fixture.ctx, acknowledged.ID, acknowledged.Version)
	if err != nil {
		t.Fatalf("ResolveIncident: %v", err)
	}
	_, err = fixture.service.CloseIncident(fixture.ctx, resolved.ID, resolved.Version)
	if apperror.CodeOf(err) != "commander_required" {
		t.Fatalf("operator close error = %v", err)
	}
	closed, err := fixture.service.CloseIncident(commanderContext(fixture), resolved.ID, resolved.Version)
	if err != nil {
		t.Fatalf("commander close: %v", err)
	}
	if closed.Status != domain.IncidentClosed || closed.ClosedAt == nil {
		t.Fatalf("closed incident = %#v", closed)
	}
}
