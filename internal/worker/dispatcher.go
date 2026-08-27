package worker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

type PumpDispatch struct {
	CommandID      int64     `json:"command_id"`
	IncidentID     int64     `json:"incident_id"`
	ConduitID      int64     `json:"conduit_id"`
	TargetLevelMM  float64   `json:"target_level_mm"`
	EffectiveUntil time.Time `json:"effective_until"`
}

type Notification struct {
	IncidentID  int64  `json:"incident_id"`
	Severity    string `json:"severity"`
	CatchmentID int64  `json:"catchment_id"`
}

type Dispatcher interface {
	DispatchPump(context.Context, PumpDispatch) error
	NotifyCriticalIncident(context.Context, Notification) error
}

type FailureClass int

const (
	FailureTemporary FailureClass = iota + 1
	FailurePermanent
)

type DispatchError struct {
	Class FailureClass
	Op    string
	Err   error
}

func (e *DispatchError) Error() string {
	return fmt.Sprintf("%s: %v", e.Op, e.Err)
}

func (e *DispatchError) Unwrap() error { return e.Err }

func Temporary(op string, err error) error {
	return &DispatchError{Class: FailureTemporary, Op: op, Err: err}
}

func Permanent(op string, err error) error {
	return &DispatchError{Class: FailurePermanent, Op: op, Err: err}
}

func IsPermanent(err error) bool {
	var target *DispatchError
	return errors.As(err, &target) && target.Class == FailurePermanent
}

func dispatchContext(ctx context.Context) context.Context {
	// Keep gateway work independent from worker shutdown once a lease is held.
	return context.WithoutCancel(ctx)
}

// LocalDispatcher is a deterministic adapter used by the standalone service.
// A production deployment can replace it with an authenticated pump gateway.
type LocalDispatcher struct {
	mu               sync.Mutex
	pumpKeys         map[int64]PumpDispatch
	notificationKeys map[int64]Notification
}

func NewLocalDispatcher() *LocalDispatcher {
	return &LocalDispatcher{pumpKeys: map[int64]PumpDispatch{}, notificationKeys: map[int64]Notification{}}
}

func (d *LocalDispatcher) DispatchPump(ctx context.Context, command PumpDispatch) error {
	if err := ctx.Err(); err != nil {
		return Temporary("dispatch pump command", err)
	}
	if command.CommandID <= 0 || command.ConduitID <= 0 {
		return Permanent("dispatch pump command", errors.New("command and conduit IDs must be positive"))
	}
	if command.TargetLevelMM < 0 || command.TargetLevelMM > 5000 {
		return Permanent("dispatch pump command", errors.New("target level is outside controller range"))
	}
	if time.Now().UTC().After(command.EffectiveUntil) {
		return Permanent("dispatch pump command", errors.New("command effective window has expired"))
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if existing, ok := d.pumpKeys[command.CommandID]; ok {
		if existing.ConduitID != command.ConduitID || existing.TargetLevelMM != command.TargetLevelMM {
			return Permanent("dispatch pump command", errors.New("idempotency key was reused with different command data"))
		}
		return nil
	}
	d.pumpKeys[command.CommandID] = command
	return nil
}

func (d *LocalDispatcher) NotifyCriticalIncident(ctx context.Context, notification Notification) error {
	if err := ctx.Err(); err != nil {
		return Temporary("notify critical incident", err)
	}
	if notification.IncidentID <= 0 || notification.CatchmentID <= 0 || notification.Severity != "critical" {
		return Permanent("notify critical incident", errors.New("critical incident notification is invalid"))
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if existing, ok := d.notificationKeys[notification.IncidentID]; ok {
		if existing.CatchmentID != notification.CatchmentID {
			return Permanent("notify critical incident", errors.New("notification idempotency conflict"))
		}
		return nil
	}
	d.notificationKeys[notification.IncidentID] = notification
	return nil
}
