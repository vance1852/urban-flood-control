package storage

import (
	"runtime"
	"sync"
	"testing"
)

func TestConcurrentIncidentSortResolutionIsRaceFree(t *testing.T) {
	previous := runtime.GOMAXPROCS(4)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	incidentSortOrders = nil
	start := make(chan struct{})
	var wait sync.WaitGroup
	for worker := 0; worker < 24; worker++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			for attempt := 0; attempt < 50; attempt++ {
				_ = incidentOrder("severity_desc")
			}
		}()
	}
	close(start)
	wait.Wait()
	if incidentSortOrders == nil {
		t.Fatal("sort orders were not initialized")
	}
}
