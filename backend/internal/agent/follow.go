package agent

import (
	"context"
	"errors"
	"sync"
	"time"

	"myvm/internal/docker"
	"myvm/internal/wire"
)

const (
	followBatch  = 250 * time.Millisecond
	followLines  = 200 // per batch; more than this is counted but not sent
	followBytes  = 256 << 10
	followLatest = 500
)

// Follow sends the log of a container until it stops, ctx ends or send fails.
func Follow(ctx context.Context, d *docker.Client, f wire.Follow, send func(wire.Lines) error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c, err := d.Inspect(ctx, f.Container)
	if err != nil {
		if ctx.Err() == nil {
			_ = send(wire.Lines{ID: f.ID, Ended: true})
		}
		return
	}
	m := masker{off: c.Config.Labels[maskLabel] == "false"}

	var mu sync.Mutex
	var next wire.Lines
	size := 0
	opened := false // the first batch is sent even when empty, so that the page can stop waiting
	flush := func(ended bool) error {
		mu.Lock()
		out := next
		next, size = wire.Lines{}, 0
		mu.Unlock()
		if len(out.Lines) == 0 && !ended && opened {
			return nil
		}
		opened = true
		out.ID, out.Ended = f.ID, ended
		return send(out)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		first := min(max(f.Tail, 0), followLatest)
		limit := max(first, followLines)
		err := d.Logs(ctx, f.Container, docker.LogOptions{Follow: true, Tail: first}, func(l docker.Line) {
			mu.Lock()
			defer mu.Unlock()
			if len(next.Lines) >= limit || size > followBytes {
				next.Skipped++
				return
			}
			line := m.line(l)
			size += len(line.Text)
			next.Lines = append(next.Lines, line)
		})
		if err != nil && !errors.Is(err, docker.ErrNotFound) && ctx.Err() == nil {
			sleep(ctx, time.Second) // the proxy restarts; do not let the page ask again at once
		}
	}()
	tick := time.NewTicker(followBatch)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if flush(false) != nil {
				return
			}
		case <-done:
			if ctx.Err() == nil {
				_ = flush(true)
			}
			return
		}
	}
}
