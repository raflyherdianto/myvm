package agent

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// host reads the use of the whole VM. /proc shows the VM's numbers inside a container too, so
// the agent needs no access to the VM's files.
type host struct {
	proc string // normally /proc
	disk string // any path on the disk to measure

	busy, total uint64 // CPU time at the last reading
}

type hostUse struct {
	cpuPct              float64
	ramUsed, ramTotal   uint64 // bytes
	diskUsed, diskTotal uint64
}

func (h *host) read() (hostUse, error) {
	var u hostUse
	var errCPU, errRAM, errDisk error
	u.cpuPct, errCPU = h.cpu()
	u.ramUsed, u.ramTotal, errRAM = h.ram()
	u.diskUsed, u.diskTotal, errDisk = diskUse(h.disk)
	return u, errors.Join(errCPU, errRAM, errDisk)
}

func (h *host) open(name string, read func(io.Reader) error) error {
	f, err := os.Open(filepath.Join(h.proc, name))
	if err != nil {
		return err
	}
	defer f.Close()
	return read(f)
}

// cpu returns the share of CPU time in use since the last call.
func (h *host) cpu() (pct float64, err error) {
	err = h.open("stat", func(r io.Reader) error {
		busy, total, err := parseCPU(r)
		if err != nil {
			return err
		}
		if h.total > 0 && total > h.total && busy >= h.busy {
			pct = min(100, float64(busy-h.busy)/float64(total-h.total)*100)
		}
		h.busy, h.total = busy, total
		return nil
	})
	return pct, err
}

// parseCPU adds up the first line of /proc/stat: user, nice, system, idle, iowait, irq,
// softirq, steal. The guest columns after those are already part of user and nice.
func parseCPU(r io.Reader) (busy, total uint64, err error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		return 0, 0, err
	}
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, errors.New("unreadable /proc/stat")
	}
	for i, s := range f[1:min(len(f), 9)] {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("unreadable /proc/stat: %w", err)
		}
		total += n
		if i != 3 && i != 4 {
			busy += n
		}
	}
	return busy, total, nil
}

func (h *host) ram() (used, total uint64, err error) {
	err = h.open("meminfo", func(r io.Reader) error {
		used, total, err = parseRAM(r)
		return err
	})
	return used, total, err
}

// parseRAM counts memory the same way as current versions of "free": caches that Linux can
// give back at once are not in use.
func parseRAM(r io.Reader) (used, total uint64, err error) {
	found := map[string]uint64{}
	for in := bufio.NewScanner(r); in.Scan(); {
		name, value, _ := strings.Cut(in.Text(), ":")
		if name != "MemTotal" && name != "MemAvailable" {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(value), " kB"), 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("unreadable /proc/meminfo: %w", err)
		}
		found[name] = n << 10
	}
	total, free := found["MemTotal"], found["MemAvailable"]
	if total == 0 || free > total {
		return 0, 0, errors.New("unreadable /proc/meminfo")
	}
	return total - free, total, nil
}
