package play

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// A job is waiting, running or done.
type Job string

const (
	Waiting Job = "waiting"
	Running Job = "running"
	Done    Job = "done"
)

// JobCount is how many jobs one run has.
const JobCount = 48

// Run is how long a pool of a given size took.
type Run struct {
	Workers int
	Took    time.Duration
}

// Label is the pool size in words.
func (r Run) Label() string {
	if r.Workers == 1 {
		return "1 worker"
	}
	return fmt.Sprintf("%d workers", r.Workers)
}

// Width is the bar length for the run, as a share of the slowest one.
func (r Run) Width(runs []Run) string {
	slowest := r.Took
	for _, other := range runs {
		slowest = max(slowest, other.Took)
	}
	return fmt.Sprintf("width: %d%%", 100*r.Took/max(slowest, 1))
}

// WorkThrough shares the jobs between some workers and calls show with the progress about ten
// times a second. It returns when every job is done or the visitor leaves.
func WorkThrough(ctx context.Context, workers int, show func([]Job)) time.Duration {
	var mu sync.Mutex
	jobs := make([]Job, JobCount)
	for i := range jobs {
		jobs[i] = Waiting
	}
	set := func(i int, to Job) { mu.Lock(); jobs[i] = to; mu.Unlock() }
	progress := func() { mu.Lock(); now := append([]Job(nil), jobs...); mu.Unlock(); show(now) }

	queue := make(chan int)
	go func() {
		defer close(queue)
		for i := range jobs {
			select {
			case queue <- i:
			case <-ctx.Done():
				return
			}
		}
	}()

	var pool sync.WaitGroup
	start := time.Now()
	for range workers {
		pool.Add(1)
		go func() {
			defer pool.Done()
			for i := range queue {
				set(i, Running)
				time.Sleep(time.Duration(60+i*37%90) * time.Millisecond) // Stands in for a slow API call.
				set(i, Done)
			}
		}()
	}

	finished := make(chan struct{})
	go func() { pool.Wait(); close(finished) }()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			progress()
		case <-finished:
			took := time.Since(start)
			progress()
			return took
		}
	}
}
