package alert

import (
	"fmt"
	"math"
	"net/url"
	"time"

	"myvm/internal/store"
)

type language struct {
	oom, crash, back, gone, up string
	offline, online            string
	disk, diskOK               string
	ram, ramOK, cpu, cpuOK     string
	docker, dockerOK           string
	before, more, test         string
	minute, hour, day          [2]string // one, many
}

// Messages never contain log lines: they go to other companies, and logs can hold anything.
var languages = map[string]language{
	"en": {
		oom: "%s on %s stopped: out of memory.", crash: "%s on %s stopped with an error (exit code %d).",
		back: " Docker started it again.", gone: " The container was removed.", up: "%s on %s is running again after %s.",
		offline: "%s is disconnected. MyVM no longer receives data from it.", online: "%s is connected again after %s.",
		disk: "Storage of %s has reached %d%%.", diskOK: "Storage of %s is below the limit again.",
		ram: "RAM of %s was at %d%% for 5 minutes.", ramOK: "RAM of %s is below the limit again.",
		cpu: "CPU of %s was at %d%% for 10 minutes.", cpuOK: "CPU of %s is below the limit again.",
		docker: "Docker on %s does not answer.", dockerOK: "Docker on %s answers again.",
		before: " This was %s ago.", more: "And %d more.", test: "Test message from MyVM. Alerts will arrive here.",
		minute: [2]string{"1 minute", "%d minutes"}, hour: [2]string{"1 hour", "%d hours"}, day: [2]string{"1 day", "%d days"},
	},
	"id": {
		oom: "%s di %s mati karena kehabisan memori.", crash: "%s di %s mati karena error (kode keluar %d).",
		back: " Docker sudah menjalankannya lagi.", gone: " Container-nya sudah dihapus.", up: "%s di %s jalan lagi setelah %s.",
		offline: "%s terputus. MyVM tidak lagi menerima data darinya.", online: "%s terhubung lagi setelah %s.",
		disk: "Storage %s mencapai %d%%.", diskOK: "Storage %s sudah di bawah batas lagi.",
		ram: "RAM %s berada di %d%% selama 5 menit.", ramOK: "RAM %s sudah di bawah batas lagi.",
		cpu: "CPU %s berada di %d%% selama 10 menit.", cpuOK: "CPU %s sudah di bawah batas lagi.",
		docker: "Docker di %s tidak menjawab.", dockerOK: "Docker di %s menjawab lagi.",
		before: " Kejadiannya %s yang lalu.", more: "Dan %d kejadian lain.", test: "Pesan percobaan dari MyVM. Peringatan akan sampai ke sini.",
		minute: [2]string{"1 menit", "%d menit"}, hour: [2]string{"1 jam", "%d jam"}, day: [2]string{"1 hari", "%d hari"},
	},
}

func (l language) span(d time.Duration) string {
	n, words := int(d/time.Minute), l.minute
	if d >= 24*time.Hour {
		n, words = int(d/(24*time.Hour)), l.day
	} else if d >= time.Hour {
		n, words = int(d/time.Hour), l.hour
	}
	if n <= 1 {
		return words[0]
	}
	return fmt.Sprintf(words[1], n)
}

// sentence describes an alert, or its end.
func (l language) sentence(n store.Notice, now time.Time) string {
	a := n.Alert
	value := 0
	if a.Value != nil {
		value = int(math.Round(*a.Value))
	}
	if n.Over {
		lasted := now.Sub(a.At)
		if a.ResolvedAt != nil {
			lasted = a.ResolvedAt.Sub(a.At)
		}
		switch a.Kind {
		case Stopped:
			return fmt.Sprintf(l.up, a.Subject, a.VM, l.span(lasted))
		case Offline:
			return fmt.Sprintf(l.online, a.VM, l.span(lasted))
		case DiskHigh:
			return fmt.Sprintf(l.diskOK, a.VM)
		case RAMHigh:
			return fmt.Sprintf(l.ramOK, a.VM)
		case CPUHigh:
			return fmt.Sprintf(l.cpuOK, a.VM)
		}
		return fmt.Sprintf(l.dockerOK, a.VM)
	}
	var s string
	switch a.Kind {
	case Stopped:
		if s = fmt.Sprintf(l.crash, a.Subject, a.VM, value); a.Reason == "oom" {
			s = fmt.Sprintf(l.oom, a.Subject, a.VM)
		}
		switch a.Note {
		case "back":
			s += l.back
		case "gone":
			s += l.gone
		}
	case Offline:
		s = fmt.Sprintf(l.offline, a.VM)
	case DiskHigh:
		s = fmt.Sprintf(l.disk, a.VM, value)
	case RAMHigh:
		s = fmt.Sprintf(l.ram, a.VM, value)
	case CPUHigh:
		s = fmt.Sprintf(l.cpu, a.VM, value)
	default:
		s = fmt.Sprintf(l.docker, a.VM)
	}
	if age := now.Sub(a.At); age >= 5*time.Minute {
		s += fmt.Sprintf(l.before, l.span(age))
	}
	return s
}

func (e *Engine) link(a store.Alert) string {
	s := e.origin + "/vms/" + url.PathEscape(a.VM)
	if a.Kind == Stopped {
		s += "/containers/" + url.PathEscape(a.Subject)
	}
	return s
}
