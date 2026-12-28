// Package docker describes the small part of the Docker API that MyVM uses.
//
// These types are also the filter between Docker and the rest of MyVM: the proxy decodes
// Docker's answers into them, so a field that is not listed here never leaves the proxy.
// Environment variables, commands and mounts are left out on purpose because they often
// hold passwords.
package docker

import (
	"encoding/json"
	"strings"
	"time"
)

type Version struct {
	Version       string
	APIVersion    string `json:"ApiVersion"`
	MinAPIVersion string
	Os            string
	Arch          string
	KernelVersion string
}

type Info struct {
	Name            string
	OperatingSystem string
	KernelVersion   string
	Architecture    string
	NCPU            int
	MemTotal        int64
}

type Network struct {
	ID     string `json:"Id"`
	Name   string
	Driver string
	Scope  string
}

type Image struct {
	ID       string `json:"Id"`
	RepoTags []string
	Size     int64
}

// Names holds only the keys of a Docker object such as the networks of a container.
type Names map[string]struct{}

type ListItem struct {
	ID              string `json:"Id"`
	Names           []string
	Image           string
	State           string
	Created         int64
	NetworkSettings struct{ Networks Names }
}

type Container struct {
	ID           string `json:"Id"`
	Name         string
	Created      time.Time
	RestartCount int
	State        State
	Config       Config
	HostConfig   struct {
		Memory        int64
		AutoRemove    bool
		RestartPolicy struct{ Name string }
		LogConfig     struct{ Type string }
	}
	NetworkSettings struct{ Networks Names }

	// ProtectedAs is added by the MyVM proxy. Docker does not send it.
	ProtectedAs string `json:",omitempty"`
}

type State struct {
	Status     string
	Running    bool
	Restarting bool
	OOMKilled  bool
	ExitCode   int
	StartedAt  time.Time
	FinishedAt time.Time
}

type Config struct {
	Image       string
	Tty         bool
	StopSignal  string
	StopTimeout *int
	Labels      Labels
}

// Labels keeps MyVM's own labels and the Compose names. Other labels can hold secrets,
// for example basic-auth hashes for a reverse proxy.
type Labels map[string]string

func (l *Labels) UnmarshalJSON(b []byte) error {
	var all map[string]string
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	*l = Labels{}
	for k, v := range all {
		if strings.HasPrefix(k, "myvm.") || k == "com.docker.compose.project" || k == "com.docker.compose.service" {
			(*l)[k] = v
		}
	}
	return nil
}

type Event struct {
	Action   string
	Actor    Actor
	TimeNano int64 `json:"timeNano"`
}

func (e Event) Time() time.Time { return time.Unix(0, e.TimeNano) }

type Actor struct {
	ID         string
	Attributes Attributes
}

// Attributes keeps the event details MyVM reads. Docker mixes them with every label of the
// container, so the keys are matched exactly instead of by struct field.
type Attributes map[string]string

func (a *Attributes) UnmarshalJSON(b []byte) error {
	var all map[string]string
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	*a = Attributes{}
	for _, k := range []string{"name", "image", "exitCode", "signal"} {
		if v, ok := all[k]; ok {
			(*a)[k] = v
		}
	}
	return nil
}

type Stats struct {
	Read        time.Time   `json:"read"`
	CPUStats    CPUStats    `json:"cpu_stats"`
	MemoryStats MemoryStats `json:"memory_stats"`
}

type CPUStats struct {
	CPUUsage struct {
		TotalUsage uint64 `json:"total_usage"`
	} `json:"cpu_usage"`
	SystemUsage uint64 `json:"system_cpu_usage"`
	OnlineCPUs  uint32 `json:"online_cpus"`
}

type MemoryStats struct {
	Usage uint64 `json:"usage"`
	Limit uint64 `json:"limit"`
	Stats struct {
		InactiveFile uint64 `json:"inactive_file"`
	} `json:"stats"`
}
