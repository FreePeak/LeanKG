package dashboard

import (
	"context"
	"sync"
	"testing"
)

func TestARebuildAskedDuringAnUpdateWaits(t *testing.T) {
	f := indexSetup(t, nil)
	f.post(t, "index", `{"project":"alpha"}`)
	f.wait(t, "alpha running")
	for range 2 { // queued once
		f.post(t, "index", `{"project":"alpha","rebuild":true}`)
	}
	f.post(t, "index", `{"project":"alpha"}`) // joins the runs there are
	f.wait(t, "alpha running", "alpha waiting")
	f.idx.next <- nil
	f.wait(t, "alpha running")
	f.post(t, "index", `{"project":"alpha","rebuild":true}`) // it is rebuilding
	f.idx.next <- nil
	f.wait(t, "alpha done")
	if runs := f.idx.seen(); !equalStrings(runs, []string{"alpha", "alpha rebuild"}) {
		t.Errorf("runs %v", runs)
	}
}

func TestARunAskedWhileAStoppedOneEndsWaits(t *testing.T) {
	f := indexSetup(t, nil)
	release := make(chan struct{})
	// Before the server waits for its run, also when the test fails.
	var mu sync.Mutex
	runs := 0
	f.srv.jobs.run = func(ctx context.Context, _ string, _ bool) (int, error) {
		mu.Lock()
		runs++
		mu.Unlock()
		<-release // a stopped run still finishes its directory
		return 0, ctx.Err()
	}
	t.Cleanup(func() { close(release) })
	f.post(t, "index", `{"project":"alpha"}`)
	f.wait(t, "alpha running")
	f.post(t, "index/stop", "")
	f.post(t, "index", `{"project":"alpha"}`)
	f.wait(t, "alpha running", "alpha waiting")
	release <- struct{}{}
	f.wait(t, "alpha running")
	release <- struct{}{}
	f.wait(t, "alpha done")
	mu.Lock()
	defer mu.Unlock()
	if runs != 2 {
		t.Errorf("%d runs", runs)
	}
}

func TestTwoStartsAtOnceMakeOneRun(t *testing.T) {
	f := indexSetup(t, nil)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.post(t, "index", pathBody(f.repo))
		}()
	}
	wg.Wait()
	f.wait(t, " running")
	f.idx.next <- nil
	f.wait(t, " done")
	if runs := f.idx.seen(); len(runs) != 1 || f.idx.most != 1 {
		t.Errorf("runs %v", runs)
	}
}

// Whether or not the run has begun, nothing is left running or waiting.
func TestStopDuringAStart(t *testing.T) {
	f := indexSetup(t, nil)
	for range 50 {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); f.post(t, "index", `{"all":true}`) }()
		go func() { defer wg.Done(); f.post(t, "index/stop", "") }()
		wg.Wait()
		f.post(t, "index/stop", "")
		until := 0
		for running, jobs := f.srv.jobs.snapshot(); running; running, jobs = f.srv.jobs.snapshot() {
			if until++; until > 5000 {
				t.Fatalf("still running: %+v", jobs)
			}
			f.post(t, "index/stop", "")
		}
		_, jobs := f.srv.jobs.snapshot()
		for _, j := range jobs {
			if j.State != jobStopped {
				t.Fatalf("%+v", jobs)
			}
		}
	}
}
