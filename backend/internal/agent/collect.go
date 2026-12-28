package agent

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"myvm/internal/docker"
	"myvm/internal/wire"
)

const (
	collectEvery  = 10 * time.Second
	collectWithin = 8 * time.Second
	imagesEvery   = time.Minute // Docker needs longer for this list
	settleChanges = 700 * time.Millisecond
	memoryPoints  = 60 // ten minutes of memory use per container
)

// Collector measures the VM and its containers.
type Collector struct {
	docker *docker.Client
	host   *host
	keep   func(wire.Record)
	log    *slog.Logger
	soon   chan struct{}
	news   chan struct{}

	// Only used by the goroutine of Run.
	counters map[string]counter
	info     docker.Info
	images   int
	imagesAt time.Time
	minute   minute

	mu     sync.Mutex
	latest *wire.Beat
	memory map[string][]wire.Point
}

// counter is the last CPU reading of a container.
type counter struct{ used, system uint64 }

type minute struct {
	at             time.Time
	cpu, ram, disk float64
	n              float64
}

// NewCollector gives a record with averages to keep once a minute. disk is any path on the
// disk to measure.
func NewCollector(d *docker.Client, disk string, keep func(wire.Record), log *slog.Logger) *Collector {
	return &Collector{
		docker: d, host: &host{proc: "/proc", disk: disk}, keep: keep, log: log,
		soon: make(chan struct{}, 1), news: make(chan struct{}, 1),
		counters: map[string]counter{}, memory: map[string][]wire.Point{},
	}
}

// Soon asks for a new measurement right away, because something changed.
func (c *Collector) Soon() { poke(c.soon) }

// News receives a value after every measurement.
func (c *Collector) News() <-chan struct{} { return c.news }

// Latest returns the newest measurement, or nil when there is none yet.
func (c *Collector) Latest() *wire.Beat {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.latest
}

// Memory returns the memory use of a container during its last minutes, up to a moment.
func (c *Collector) Memory(id string, until time.Time) []wire.Point {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []wire.Point{}
	for _, p := range c.memory[id] {
		if p.T <= until.UnixMilli() {
			out = append(out, p)
		}
	}
	return out
}

func (c *Collector) Run(ctx context.Context) error {
	defer c.keepMinute()                    // an update stops the agent at any moment
	if _, err := c.host.cpu(); err != nil { // CPU use needs two readings
		c.log.Error("could not read the CPU use", "error", err)
	}
	if !sleep(ctx, time.Second) {
		return ctx.Err()
	}
	for {
		c.collect(ctx, time.Now())
		select {
		case <-time.After(collectEvery):
		case <-c.soon:
			// Changes come in groups, for example when a Compose project starts.
			if !sleep(ctx, settleChanges) {
				return ctx.Err()
			}
			drainChan(c.soon)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (c *Collector) collect(ctx context.Context, now time.Time) {
	b := &wire.Beat{Networks: []wire.Network{}, Containers: []wire.Container{}}
	use, err := c.host.read()
	if err != nil {
		c.log.Error("could not measure this VM", "error", err)
	}
	b.CPUPct = round(use.cpuPct)
	b.RAMUsedMB, b.RAMTotalMB = toMB(use.ramUsed), toMB(use.ramTotal)
	b.DiskUsedMB, b.DiskTotalMB = toMB(use.diskUsed), toMB(use.diskTotal)

	within, cancel := context.WithTimeout(ctx, collectWithin)
	err = c.askDocker(within, now, b)
	cancel()
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		c.log.Warn("Docker did not answer", "error", err)
		b.DockerDown = true
	}
	b.OS, b.Cores = c.info.OperatingSystem, c.info.NCPU

	c.mu.Lock()
	c.latest = b
	c.mu.Unlock()
	poke(c.news)
	if use.ramTotal > 0 && use.diskTotal > 0 {
		c.average(now, use)
	}
}

func (c *Collector) askDocker(ctx context.Context, now time.Time, b *wire.Beat) error {
	list, err := c.docker.List(ctx)
	if err != nil {
		return err
	}
	if now.Sub(c.imagesAt) >= imagesEvery {
		info, err := c.docker.Info(ctx)
		if err != nil {
			return err
		}
		images, err := c.docker.Images(ctx)
		if err != nil {
			return err
		}
		c.info, c.images, c.imagesAt = info, len(images), now
	}
	b.Images = c.images
	networks, err := c.docker.Networks(ctx)
	if err != nil {
		return err
	}

	found := make([]*wire.Container, len(list))
	stats := make([]docker.Stats, len(list))
	errs := make([]error, len(list))
	slots := make(chan struct{}, 4)
	var all sync.WaitGroup
	for i, item := range list {
		all.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			found[i], stats[i], errs[i] = c.look(ctx, item.ID)
		})
	}
	all.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}

	counters, attached := map[string]counter{}, map[string]int{}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, v := range found {
		if v == nil {
			continue // removed in the meantime
		}
		if s := stats[i]; s.CPUStats.SystemUsage > 0 {
			next := counter{s.CPUStats.CPUUsage.TotalUsage, s.CPUStats.SystemUsage}
			if last, ok := c.counters[v.ID]; ok && next.used >= last.used && next.system > last.system {
				v.CPUPct = round(min(100, float64(next.used-last.used)/float64(next.system-last.system)*100))
			}
			counters[v.ID] = next
			m := s.MemoryStats
			v.RAMMB = round(float64(m.Usage-min(m.Usage, m.Stats.InactiveFile)) / (1 << 20))
			points := append(c.memory[v.ID], wire.Point{T: now.UnixMilli(), V: &v.RAMMB})
			c.memory[v.ID] = points[max(0, len(points)-memoryPoints):]
		}
		if v.State == "running" || v.State == "paused" {
			for _, n := range v.Networks {
				attached[n]++
			}
		}
		b.Containers = append(b.Containers, *v)
	}
	c.counters = counters
	// The memory of a container that is gone stays a while: its stop may not be reported yet.
	for id, points := range c.memory {
		if now.UnixMilli()-points[len(points)-1].T > (10 * time.Minute).Milliseconds() {
			delete(c.memory, id)
		}
	}
	for _, n := range networks {
		b.Networks = append(b.Networks, wire.Network{Name: n.Name, Driver: n.Driver, Containers: attached[n.Name]})
	}
	slices.SortFunc(b.Networks, func(x, y wire.Network) int { return cmp.Compare(x.Name, y.Name) })
	slices.SortFunc(b.Containers, func(x, y wire.Container) int { return cmp.Compare(x.Name, y.Name) })
	return nil
}

// look describes one container. It returns nil when the container is gone.
func (c *Collector) look(ctx context.Context, id string) (*wire.Container, docker.Stats, error) {
	d, err := c.docker.Inspect(ctx, id)
	if errors.Is(err, docker.ErrNotFound) {
		return nil, docker.Stats{}, nil
	} else if err != nil {
		return nil, docker.Stats{}, err
	}
	v := &wire.Container{
		ID: d.ID, Name: strings.TrimPrefix(d.Name, "/"), Image: d.Config.Image, State: d.State.Status,
		Since: d.State.StartedAt.UnixMilli(), Networks: []string{}, ProtectedAs: d.ProtectedAs,
	}
	switch d.State.Status {
	case "running", "paused", "restarting":
	case "created":
		v.Since = d.Created.UnixMilli()
	default: // exited, removing, dead
		v.State, v.Since = "exited", d.State.FinishedAt.UnixMilli()
	}
	if d.HostConfig.Memory > 0 {
		limit := toMB(uint64(d.HostConfig.Memory))
		v.RAMLimitMB = &limit
	}
	for n := range d.NetworkSettings.Networks {
		v.Networks = append(v.Networks, n)
	}
	slices.Sort(v.Networks)
	if !d.State.Running || d.State.Restarting {
		return v, docker.Stats{}, nil
	}
	s, err := c.docker.Stats(ctx, id)
	if errors.Is(err, docker.ErrNotFound) {
		return nil, docker.Stats{}, nil
	}
	return v, s, err
}

// average adds a measurement to the current minute, and hands over the minute before it.
func (c *Collector) average(now time.Time, u hostUse) {
	if at := now.Truncate(time.Minute); !at.Equal(c.minute.at) {
		c.keepMinute()
		c.minute = minute{at: at}
	}
	c.minute.n++
	c.minute.cpu += u.cpuPct
	c.minute.ram += float64(u.ramUsed) / float64(u.ramTotal) * 100
	c.minute.disk += float64(u.diskUsed) / float64(u.diskTotal) * 100
}

func (c *Collector) keepMinute() {
	if m := c.minute; m.n > 0 {
		c.keep(wire.Record{Key: "minute@" + m.at.UTC().Format(time.RFC3339), Minute: &wire.Minute{
			At: m.at.UnixMilli(), CPU: round(m.cpu / m.n), RAM: round(m.ram / m.n), Disk: round(m.disk / m.n),
		}})
	}
}

// StopRecord turns the black box of a stop into what is sent to the hub.
func (c *Collector) StopRecord(s Stop) wire.Record {
	return wire.Record{Key: s.Key(), Stop: &wire.Stop{
		ContainerID: s.ContainerID, Name: s.Name, Image: s.Image, At: s.At.UnixMilli(),
		Reason: string(s.Reason), ExitCode: s.ExitCode, RAMLimitMB: toMB(uint64(max(0, s.MemoryLimit))),
		Logs: (&masker{off: s.Unmasked}).lines(s.Logs), RAM: c.Memory(s.ContainerID, s.At),
		LogError: s.LogError,
	}}
}

func toMB(bytes uint64) int64 { return int64(bytes >> 20) }

func round(v float64) float64 { return math.Round(v*10) / 10 }

func poke(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func drainChan(ch chan struct{}) {
	select {
	case <-ch:
	default:
	}
}
