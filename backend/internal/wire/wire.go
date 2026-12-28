// Package wire defines what the hub and the agents say to each other. Both programs are
// built from this one definition. Times are Unix milliseconds and sizes are megabytes, the
// same as in the web app.
package wire

import "regexp"

// Protocol rises when a change would confuse an older hub or agent.
const Protocol = 1

const (
	EnrolPath   = "/agent/v1/enrol"
	ConnectPath = "/agent/v1/connect"

	// RelayPath is where an agent brings the connection to its SSH server. RelayHeader holds
	// the number of the terminal that waits for it.
	RelayPath   = "/agent/v1/relay"
	RelayHeader = "Myvm-Relay"

	// MaxMessage is the largest message either side accepts.
	MaxMessage = 1 << 20
	// MaxRelay is the same for a terminal. An SSH packet is at most 35,000 bytes.
	MaxRelay = 128 << 10
)

// EnrolRequest trades a one-time token for a credential of the agent's own.
type EnrolRequest struct {
	Token string `json:"token"`
	// Name is used only by the agent on the hub's own VM. Other names come with the token.
	Name string `json:"name,omitempty"`
}

type EnrolAnswer struct {
	Name       string `json:"name"`
	Credential string `json:"credential"`
}

// Message is one message on the connection. Exactly one of the fields is set.
type Message struct {
	// From the agent.
	Hello  *Hello  `json:"hello,omitempty"`
	Beat   *Beat   `json:"beat,omitempty"`
	Record *Record `json:"record,omitempty"`
	Lines  *Lines  `json:"lines,omitempty"`
	Answer *Answer `json:"answer,omitempty"`

	// From the hub.
	Ack      string  `json:"ack,omitempty"` // key of a record that is stored
	Follow   *Follow `json:"follow,omitempty"`
	Unfollow string  `json:"unfollow,omitempty"`
	Ask      *Ask    `json:"ask,omitempty"`
}

// Hello is the first message of an agent.
type Hello struct {
	Protocol int    `json:"protocol"`
	Version  string `json:"version"`
	Mode     string `json:"mode"`
	Note     string `json:"note,omitempty"`
}

// Beat is the state of a VM right now. It replaces the one before.
type Beat struct {
	OS          string      `json:"os"`
	Cores       int         `json:"cores"`
	CPUPct      float64     `json:"cpuPct"`
	RAMUsedMB   int64       `json:"ramUsedMb"`
	RAMTotalMB  int64       `json:"ramTotalMb"`
	DiskUsedMB  int64       `json:"diskUsedMb"`
	DiskTotalMB int64       `json:"diskTotalMb"`
	Images      int         `json:"images"`
	Networks    []Network   `json:"networks"`
	Containers  []Container `json:"containers"`
	// DockerDown means Docker did not answer, so Images, Networks and Containers are missing.
	DockerDown bool `json:"dockerDown,omitempty"`
	// HasKey means that this VM has a code of its own, so that access can be opened.
	HasKey bool `json:"hasKey,omitempty"`
}

type Network struct {
	Name       string `json:"name"`
	Driver     string `json:"driver"`
	Containers int    `json:"containers"`
}

type Container struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Image       string   `json:"image"`
	State       string   `json:"state"`  // created, running, paused, restarting, exited
	CPUPct      float64  `json:"cpuPct"` // of the whole VM, so the containers add up to the VM's own number
	RAMMB       float64  `json:"ramMb"`
	RAMLimitMB  *int64   `json:"ramLimitMb"`
	Since       int64    `json:"since"`
	Networks    []string `json:"networks"`
	ProtectedAs string   `json:"protectedAs,omitempty"`
}

// Record is something that must not get lost. The agent keeps it on disk and sends it again
// until the hub confirms the key. Storing the same key twice has no effect.
type Record struct {
	Key    string  `json:"key"`
	Stop   *Stop   `json:"stop,omitempty"`
	Minute *Minute `json:"minute,omitempty"`
}

// Stop is the black box of one container stop.
type Stop struct {
	ContainerID string  `json:"containerId"`
	Name        string  `json:"name"`
	Image       string  `json:"image"`
	At          int64   `json:"at"`
	Reason      string  `json:"reason"` // oom, crash, done, outside, manual
	ExitCode    int     `json:"exitCode"`
	RAMLimitMB  int64   `json:"ramLimitMb,omitempty"`
	Logs        []Line  `json:"logs"`
	RAM         []Point `json:"ram"`
	LogError    string  `json:"logError,omitempty"`
}

type Line struct {
	At    int64  `json:"at"`
	Level string `json:"level"` // info, warn, error
	Text  string `json:"text"`
}

type Point struct {
	T int64    `json:"t"`
	V *float64 `json:"v"`
}

// Minute is the average use of a VM during one minute, in percent.
type Minute struct {
	At   int64   `json:"at"`
	CPU  float64 `json:"cpu"`
	RAM  float64 `json:"ram"`
	Disk float64 `json:"disk"`
}

// Follow asks for the log of a container: the last lines, then new ones as they come.
type Follow struct {
	ID        string `json:"id"` // chosen by the hub, repeated in Lines and Unfollow
	Container string `json:"container"`
	Tail      int    `json:"tail"`
}

type Lines struct {
	ID    string `json:"id"`
	Lines []Line `json:"lines"`
	// Skipped counts lines left out because they came faster than anyone can read.
	Skipped int  `json:"skipped,omitempty"`
	Ended   bool `json:"ended,omitempty"`
}

// Ask is something the agent has to decide or do. It always gets one Answer with the same ID.
type Ask struct {
	ID string `json:"id"`
	Do string `json:"do"` // new-key, confirm-key, unlock, lock, start, stop, restart, terminal

	Token     string `json:"token,omitempty"` // new-key, confirm-key: the token of the enrolment
	Code      string `json:"code,omitempty"`  // confirm-key, unlock
	Mode      string `json:"mode,omitempty"`  // unlock
	Grant     string `json:"grant,omitempty"` // all others, and the one that unlock replaces
	Container string `json:"container,omitempty"`
	Relay     string `json:"relay,omitempty"` // terminal: see RelayHeader
}

// Answer has no Why when it worked. Otherwise Why is one of these:
//
//	wrong      the code is not right, Left more tries
//	blocked    too many wrong codes, for Seconds more
//	locked     access is not open, or not open for this
//	mode       this VM does not allow it at all
//	no-key     this VM has no code yet
//	no-offer   the key can no longer be shown on the page
//	protected  this container may not be stopped
//	gone       the container does not exist any more
//	docker     Docker refused, Detail says why
//	ssh        the SSH server of this VM does not answer
//	busy       too much at the same time
//	failed     something else went wrong, the log of the agent says what
type Answer struct {
	ID      string `json:"id"`
	Why     string `json:"why,omitempty"`
	Left    int    `json:"left,omitempty"`
	Seconds int    `json:"seconds,omitempty"` // of a block, or how long access is open
	Detail  string `json:"detail,omitempty"`
	Grant   string `json:"grant,omitempty"`
	Secret  string `json:"secret,omitempty"` // new-key
}

var namePattern = regexp.MustCompile(`\A[a-z0-9]+(-[a-z0-9]+)*\z`)

// ValidName reports whether s can be the name of a VM. Both ends check it.
func ValidName(s string) bool { return len(s) <= 40 && namePattern.MatchString(s) }

// Rank orders the modes. An unknown mode allows nothing.
func Rank(mode string) int {
	switch mode {
	case "monitor":
		return 1
	case "control":
		return 2
	case "terminal":
		return 3
	}
	return 0
}
