package worker

import (
	"context"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestConcurrentConflictingPumpDispatchHasSingleWinner(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	dispatcher := NewLocalDispatcher()
	start := make(chan struct{})
	results := make(chan error, 2)
	commands := []PumpDispatch{
		{CommandID: 902, IncidentID: 51, ConduitID: 7, TargetLevelMM: 180, EffectiveUntil: time.Now().Add(time.Hour)},
		{CommandID: 902, IncidentID: 51, ConduitID: 7, TargetLevelMM: 260, EffectiveUntil: time.Now().Add(time.Hour)},
	}
	var ready sync.WaitGroup
	ready.Add(len(commands))
	for _, command := range commands {
		command := command
		go func() {
			ready.Done()
			<-start
			results <- dispatcher.DispatchPump(context.Background(), command)
		}()
	}
	ready.Wait()
	close(start)
	var succeeded, conflicted int
	for range commands {
		err := <-results
		if err == nil {
			succeeded++
		} else if IsPermanent(err) {
			conflicted++
		} else {
			t.Fatalf("unexpected dispatch error: %v", err)
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("conflicting dispatch results: succeeded=%d conflicted=%d", succeeded, conflicted)
	}
}
