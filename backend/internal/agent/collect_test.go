package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"myvm/internal/docker"
	"myvm/internal/wire"
)

func reading(cpu, system, usage, cache uint64) (s docker.Stats) {
	s.CPUStats.CPUUsage.TotalUsage, s.CPUStats.SystemUsage = cpu, system
	s.MemoryStats.Usage, s.MemoryStats.Stats.InactiveFile = usage, cache
	return s
}

func (f *fakeDocker) measure(id string, s docker.Stats) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.all[id].stats = s
}

func TestCollectDescribesContainers(t *testing.T) {
	f, d := startDocker(t)
	f.start("a")
	f.all["a"].NetworkSettings.Networks = docker.Names{"shop": {}}
	f.start("b")
	f.die("b", 1, false)
	c := NewCollector(d, ".", func(wire.Record) {}, silent)

	f.measure("a", reading(100, 1000, 300<<20, 44<<20))
	now := time.Now()
	c.collect(context.Background(), now)
	f.measure("a", reading(350, 2000, 400<<20, 44<<20))
	c.collect(context.Background(), now.Add(10*time.Second))

	b := c.Latest()
	if b.DockerDown || b.OS != "Debian 13" || b.Cores != 2 || b.Images != 3 || len(b.Containers) != 2 {
		t.Fatalf("%+v", b)
	}
	if b.Networks[1] != (wire.Network{Name: "shop", Driver: "bridge", Containers: 1}) {
		t.Errorf("networks = %+v", b.Networks)
	}
	for _, v := range b.Containers {
		switch v.ID {
		case "a":
			if v.Name != "web" || v.State != "running" || v.CPUPct != 25 || v.RAMMB != 356 || *v.RAMLimitMB != 512 {
				t.Errorf("running container = %+v", v)
			}
		case "b":
			if v.State != "exited" || v.CPUPct != 0 || v.Since != f.all["b"].State.FinishedAt.UnixMilli() {
				t.Errorf("stopped container = %+v", v)
			}
		}
	}
	if got := c.Memory("a", now.Add(5*time.Second)); len(got) != 1 || *got[0].V != 256 {
		t.Errorf("memory before the stop = %+v", got)
	}
}

func TestCollectSaysWhenDockerIsGone(t *testing.T) {
	f, d := startDocker(t)
	f.start("a")
	c := NewCollector(d, ".", func(wire.Record) {}, silent)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if err := c.askDocker(ctx, time.Now(), &wire.Beat{}); err == nil {
		t.Error("no error without Docker")
	}
}

func TestMinutesAreAveraged(t *testing.T) {
	var kept []wire.Record
	c := NewCollector(nil, ".", func(r wire.Record) { kept = append(kept, r) }, silent)
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	for i, cpu := range []float64{10, 20, 60, 90} {
		c.average(at.Add(time.Duration(i)*25*time.Second), hostUse{cpuPct: cpu, ramUsed: 1, ramTotal: 4, diskUsed: 1, diskTotal: 2})
	}
	if len(kept) != 1 || *kept[0].Minute != (wire.Minute{At: at.UnixMilli(), CPU: 30, RAM: 25, Disk: 50}) {
		t.Errorf("%+v", kept)
	}
}

// An update stops the agent in the middle of a minute.
func TestStoppingKeepsTheMinuteThatRuns(t *testing.T) {
	var kept []wire.Record
	c := NewCollector(nil, ".", func(r wire.Record) { kept = append(kept, r) }, silent)
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	c.average(at.Add(50*time.Second), hostUse{cpuPct: 30, ramUsed: 1, ramTotal: 4, diskUsed: 1, diskTotal: 2})
	ctx, stop := context.WithCancel(context.Background())
	stop()
	_ = c.Run(ctx)
	if len(kept) != 1 || *kept[0].Minute != (wire.Minute{At: at.UnixMilli(), CPU: 30, RAM: 25, Disk: 50}) {
		t.Errorf("%+v", kept)
	}
}

func TestFollowSendsOldAndNewLinesMasked(t *testing.T) {
	f, d := startDocker(t)
	f.start("a")
	f.print("a", "ready", "password=hunter2")
	got := make(chan wire.Lines, 100)
	go Follow(context.Background(), d, wire.Follow{ID: "x", Container: "a", Tail: 100}, func(l wire.Lines) error { got <- l; return nil })
	next := func() wire.Lines {
		t.Helper()
		select {
		case l := <-got:
			return l
		case <-time.After(5 * time.Second):
			t.Fatal("nothing came")
			return wire.Lines{}
		}
	}
	if l := next(); l.ID != "x" || len(l.Lines) != 2 || l.Lines[1].Text != "password=[hidden]" {
		t.Errorf("%+v", l)
	}
	f.print("a", "error: later")
	if l := next(); len(l.Lines) != 1 || l.Lines[0].Level != "error" || l.Ended {
		t.Errorf("%+v", l)
	}
	f.print("a", strings.Split(strings.Repeat("flood\n", 5000), "\n")...)
	total := 0
	for total < 5001 {
		l := next()
		total += len(l.Lines) + l.Skipped
		if len(l.Lines) > followLines {
			t.Fatalf("%d lines at once", len(l.Lines))
		}
	}
	f.die("a", 0, false)
	for !next().Ended {
	}
}

// Without a sign of life the page cannot tell "no lines yet" from "still loading".
func TestFollowAnswersEvenWhenTheLogIsEmpty(t *testing.T) {
	f, d := startDocker(t)
	f.start("a")
	got := make(chan wire.Lines, 100)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Follow(ctx, d, wire.Follow{ID: "x", Container: "a", Tail: 100}, func(l wire.Lines) error { got <- l; return nil })
	select {
	case l := <-got:
		if l.ID != "x" || len(l.Lines) != 0 || l.Ended {
			t.Errorf("%+v", l)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing came")
	}
	select {
	case l := <-got:
		t.Errorf("an empty batch came twice: %+v", l)
	case <-time.After(3 * followBatch):
	}
}
