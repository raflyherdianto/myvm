package hub

import (
	"math"
	"regexp"
	"slices"

	"myvm/internal/wire"
)

// Whatever an agent sends is checked here. An agent on a broken-into VM must not be able to
// disturb the hub or the page.

const (
	maxContainers = 1000
	maxNetworks   = 1000
)

var (
	containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$`)
	containerID   = regexp.MustCompile(`^[0-9a-f]{64}$`)

	containerStates = []string{"created", "running", "paused", "restarting", "exited"}
	protections     = []string{"", "myvm", "agent", "tunnel", "database", "owner"}
	stopReasons     = []string{"oom", "crash", "done", "outside", "manual"}
	logLevels       = []string{"info", "warn", "error"}
)

func cleanBeat(b *wire.Beat) *wire.Beat {
	b.OS = short(b.OS, 100)
	b.Cores = min(max(b.Cores, 0), 4096)
	b.CPUPct = percent(b.CPUPct)
	for _, v := range []*int64{&b.RAMUsedMB, &b.RAMTotalMB, &b.DiskUsedMB, &b.DiskTotalMB} {
		*v = max(*v, 0)
	}
	b.Images = max(b.Images, 0)
	b.Networks = append([]wire.Network{}, b.Networks[:min(len(b.Networks), maxNetworks)]...)
	for i := range b.Networks {
		n := &b.Networks[i]
		n.Name, n.Driver, n.Containers = short(n.Name, 200), short(n.Driver, 50), max(n.Containers, 0)
	}
	seen := map[string]bool{}
	containers := []wire.Container{}
	for _, c := range b.Containers {
		if len(containers) == maxContainers {
			break
		}
		if !containerID.MatchString(c.ID) || !containerName.MatchString(c.Name) || seen[c.Name] ||
			!slices.Contains(containerStates, c.State) || !slices.Contains(protections, c.ProtectedAs) {
			continue
		}
		seen[c.Name] = true
		c.Image = short(c.Image, 300)
		c.CPUPct, c.RAMMB = percent(c.CPUPct), max(finite(c.RAMMB), 0)
		if c.RAMLimitMB != nil && *c.RAMLimitMB <= 0 {
			c.RAMLimitMB = nil
		}
		networks := []string{}
		for _, n := range c.Networks[:min(len(c.Networks), 100)] {
			networks = append(networks, short(n, 200))
		}
		c.Networks = networks
		containers = append(containers, c)
	}
	b.Containers = containers
	return b
}

func cleanStop(s *wire.Stop) bool {
	if !containerID.MatchString(s.ContainerID) || !containerName.MatchString(s.Name) || !slices.Contains(stopReasons, s.Reason) {
		return false
	}
	s.Image, s.LogError = short(s.Image, 300), short(s.LogError, 300)
	s.Logs = cleanLines(s.Logs)
	ram := []wire.Point{}
	for _, p := range s.RAM[:min(len(s.RAM), 200)] {
		if p.V != nil {
			v := max(finite(*p.V), 0)
			ram = append(ram, wire.Point{T: p.T, V: &v})
		}
	}
	s.RAM = ram
	return true
}

func cleanLines(lines []wire.Line) []wire.Line {
	out := make([]wire.Line, 0, min(len(lines), 1000))
	for _, l := range lines[:min(len(lines), 1000)] {
		if !slices.Contains(logLevels, l.Level) {
			l.Level = "info"
		}
		l.Text = printable(l.Text, 5000)
		out = append(out, l)
	}
	return out
}

func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func percent(v float64) float64 { return min(max(finite(v), 0), 100) }
