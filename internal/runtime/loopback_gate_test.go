package runtime

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestLoopbackGateRunsOneAtATime(t *testing.T) {
	release, err := acquireLoopback(context.Background(), "http://127.0.0.1:9/v1")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		unlock, err := acquireLoopback(ctx, "http://127.0.0.1:9/v1")
		if err != nil {
			t.Errorf("second acquire: %v", err)
			return
		}
		close(started)
		unlock()
	}()
	select {
	case <-started:
		t.Fatal("second request entered before the first finished")
	case <-time.After(40 * time.Millisecond):
	}
	release()
	wg.Wait()
	select {
	case <-started:
	default:
		t.Fatal("second request did not start after release")
	}
}
