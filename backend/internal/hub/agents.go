package hub

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"myvm/internal/secret"
	"myvm/internal/store"
	"myvm/internal/wire"
)

const (
	// OfflineAfter is how long a VM may be silent before it counts as disconnected. Short
	// breaks are normal: Cloudflare closes connections when it updates its servers.
	OfflineAfter = 90 * time.Second

	silence     = 45 * time.Second // the agent sends something every 10 seconds
	helloWithin = 10 * time.Second
	saveSeen    = 20 * time.Second // also how fast a revoked agent is cut off
	saveBeat    = time.Minute
	stopLines   = 8 // log lines shown on the overview
)

// Agents keeps the connections of the agents and what they last said.
type Agents struct {
	store      *store.Store
	log        *slog.Logger
	localToken string
	changed    func()
	serving    sync.WaitGroup

	mu    sync.Mutex
	links map[string]*link // by VM id
	seen  map[string]time.Time
	beats map[string]*wire.Beat
	heard map[string]time.Time           // last measurement since the hub started
	stops map[string]map[string]lastStop // newest stop by VM id and container name
	calls map[string]*call               // terminals that wait for the agent, by RelayHeader

	logLife time.Duration // how long stops are kept
}

type lastStop struct {
	store.Stop
	tail []wire.Line
}

type link struct {
	conn  *websocket.Conn
	hello wire.Hello

	mu      sync.Mutex
	follows map[string]*follow
	asks    map[string]chan wire.Answer
	closed  bool
}

func (l *link) send(ctx context.Context, m wire.Message) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, l.conn, m)
}

func (l *link) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	for key, f := range l.follows {
		delete(l.follows, key)
		close(f.lines)
	}
	for id, waiting := range l.asks {
		delete(l.asks, id)
		close(waiting)
	}
}

func NewAgents(s *store.Store, localToken string, changed func(), log *slog.Logger) *Agents {
	return &Agents{
		store: s, log: log, localToken: localToken, changed: changed, logLife: days(7), // until Load reads the settings
		links: map[string]*link{}, seen: map[string]time.Time{}, heard: map[string]time.Time{}, beats: map[string]*wire.Beat{}, stops: map[string]map[string]lastStop{},
		calls: map[string]*call{},
	}
}

func (a *Agents) keepLogs(n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.logLife = days(n)
}

func (a *Agents) logsKept() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.logLife
}

// Load reads what was known before the hub restarted.
func (a *Agents) Load(ctx context.Context) error {
	set, err := a.store.Settings(ctx)
	if err != nil {
		return err
	}
	beats, err := a.store.Beats(ctx)
	if err != nil {
		return err
	}
	list, tails, err := a.store.LastStops(ctx, time.Now().Add(-days(set.LogDays)), stopLines)
	if err != nil {
		return err
	}
	stops, newest := map[string]map[string]lastStop{}, int64(0)
	for i, s := range list {
		newest = max(newest, s.ID)
		if stops[s.VMID] == nil {
			stops[s.VMID] = map[string]lastStop{}
		}
		stops[s.VMID][s.Name] = lastStop{s, tails[i]}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, b := range beats {
		if a.beats[id] == nil {
			a.beats[id] = b
		}
	}
	for id, byName := range a.stops {
		for name, s := range byName {
			if s.ID > newest { // came in while the list was read
				if stops[id] == nil {
					stops[id] = map[string]lastStop{}
				}
				stops[id][name] = s
			}
		}
	}
	a.stops, a.logLife = stops, days(set.LogDays)
	return nil
}

func (a *Agents) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+wire.EnrolPath, a.enrol)
	mux.HandleFunc("GET "+wire.ConnectPath, a.connect)
	mux.HandleFunc("GET "+wire.RelayPath, a.relay)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { health(w, r, a.store) })
	return mux
}

func (a *Agents) enrol(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Second))
	var req wire.EnrolRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "unreadable request", http.StatusBadRequest)
		return
	}
	credential := secret.NewToken()
	var vm store.VM
	var err error
	if a.localToken != "" && subtle.ConstantTimeCompare([]byte(req.Token), []byte(a.localToken)) == 1 {
		if !wire.ValidName(req.Name) {
			http.Error(w, "the VM name may hold lowercase letters, numbers and dashes", http.StatusBadRequest)
			return
		}
		vm, err = a.store.EnrolHub(r.Context(), req.Name, secret.HashToken(credential))
	} else {
		vm, err = a.store.Enrol(r.Context(), secret.HashToken(req.Token), secret.HashToken(credential), time.Now())
	}
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrTaken):
		a.log.Warn("an agent used a token that is wrong, used or expired")
		http.Error(w, "this token is wrong, used or expired", http.StatusUnauthorized)
		return
	case err != nil:
		a.log.Error("could not register an agent", "error", err)
		http.Error(w, "try again later", http.StatusServiceUnavailable)
		return
	}
	if err := a.store.Record(r.Context(), store.AuditEntry{Action: "vm-added", Subject: vm.Name, VM: &vm.Name, OK: true}); err != nil {
		a.log.Error("could not write to the audit log", "error", err)
	}
	a.log.Info("a VM was added", "vm", vm.Name)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(wire.EnrolAnswer{Name: vm.Name, Credential: credential})
	a.changed()
}

// whose finds the VM that the credential of an agent belongs to, or answers that there is none.
func (a *Agents) whose(w http.ResponseWriter, r *http.Request) (vm store.VM, credential []byte, ok bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		http.Error(w, "credential missing", http.StatusUnauthorized)
		return vm, nil, false
	}
	credential = secret.HashToken(token)
	vm, err := a.store.VMByCredential(r.Context(), credential)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "this agent is not registered", http.StatusUnauthorized)
		return vm, nil, false
	} else if err != nil {
		http.Error(w, "try again later", http.StatusServiceUnavailable)
		return vm, nil, false
	}
	return vm, credential, true
}

func (a *Agents) connect(w http.ResponseWriter, r *http.Request) {
	vm, credential, ok := a.whose(w, r)
	if !ok {
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	a.serving.Add(1)
	defer a.serving.Done()
	defer conn.CloseNow()
	conn.SetReadLimit(wire.MaxMessage)
	err = a.serve(r.Context(), conn, vm, credential)
	a.log.Info("agent disconnected", "vm", vm.Name, "reason", err)
}

var errRevoked = errors.New("revoked")

func (a *Agents) serve(ctx context.Context, conn *websocket.Conn, vm store.VM, credential []byte) error {
	var first wire.Message
	if err := read(ctx, conn, helloWithin, &first); err != nil {
		return err
	}
	hello := first.Hello
	if hello == nil {
		conn.Close(websocket.StatusPolicyViolation, "hello expected")
		return errors.New("no hello")
	}
	if hello.Protocol != wire.Protocol {
		conn.Close(websocket.StatusPolicyViolation, "hub and agent versions do not match, update both")
		return errors.New("other protocol version")
	}
	if !slices.Contains([]string{"monitor", "control", "terminal"}, hello.Mode) {
		hello.Mode = "monitor"
	}
	hello.Note = short(hello.Note, 60)
	if err := a.store.DescribeVM(ctx, vm.ID, hello.Note, hello.Mode); err != nil {
		return err
	}

	l := &link{conn: conn, hello: *hello, follows: map[string]*follow{}, asks: map[string]chan wire.Answer{}}
	defer l.close()
	a.mu.Lock()
	old := a.links[vm.ID]
	a.links[vm.ID] = l
	a.mu.Unlock()
	if old != nil {
		old.conn.Close(websocket.StatusNormalClosure, "replaced by a newer connection")
	}
	defer func() {
		a.mu.Lock()
		if a.links[vm.ID] == l {
			delete(a.links, vm.ID)
		}
		a.mu.Unlock()
		a.changed()
	}()
	defer a.saveLast(vm)
	a.log.Info("agent connected", "vm", vm.Name, "version", hello.Version, "mode", hello.Mode)

	var saved, savedBeat time.Time
	for {
		now := time.Now()
		a.mu.Lock()
		a.seen[vm.ID] = now
		a.mu.Unlock()
		if saved.IsZero() {
			a.changed()
		}
		if now.Sub(saved) >= saveSeen {
			if err := a.store.SeeVM(ctx, credential, now); errors.Is(err, store.ErrNotFound) {
				conn.Close(websocket.StatusPolicyViolation, "revoked")
				return errRevoked
			} else if err != nil {
				a.log.Error("could not save when a VM was last seen", "error", err)
			}
			saved = now
		}
		var m wire.Message
		if err := read(ctx, conn, silence, &m); err != nil {
			return err
		}
		switch {
		case m.Beat != nil:
			b := a.remember(vm.ID, cleanBeat(m.Beat))
			if now.Sub(savedBeat) >= saveBeat {
				if err := a.store.SaveBeat(ctx, vm.ID, *b); err != nil {
					a.log.Error("could not save the state of a VM", "vm", vm.Name, "error", err)
				}
				savedBeat = now
			}
			a.changed()
		case m.Record != nil:
			if err := a.keep(ctx, vm, *m.Record); err != nil {
				return err // the agent connects again and repeats it
			}
			if err := l.send(ctx, wire.Message{Ack: m.Record.Key}); err != nil {
				return err
			}
		case m.Lines != nil:
			l.lines(m.Lines)
		case m.Answer != nil:
			l.answer(m.Answer)
		}
	}
}

// saveLast keeps the last known state of a VM that disconnects.
func (a *Agents) saveLast(vm store.VM) {
	a.mu.Lock()
	b := a.beats[vm.ID]
	a.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.store.SaveBeat(ctx, vm.ID, *b); err != nil {
		a.log.Error("could not save the state of a VM", "vm", vm.Name, "error", err)
	}
}

// Close ends all connections. The agents connect again when the hub is back.
func (a *Agents) Close() {
	a.mu.Lock()
	for _, l := range a.links {
		go l.conn.Close(websocket.StatusGoingAway, "the hub restarts")
	}
	a.mu.Unlock()
	a.serving.Wait()
}

func (a *Agents) remember(id string, b *wire.Beat) *wire.Beat {
	a.mu.Lock()
	defer a.mu.Unlock()
	if last := a.beats[id]; b.DockerDown && last != nil {
		b.OS, b.Cores, b.Images, b.Networks, b.Containers = last.OS, last.Cores, last.Images, last.Networks, last.Containers
	}
	a.beats[id], a.heard[id] = b, time.Now()
	return b
}

// keep stores a record. A record that makes no sense is dropped, because sending it again
// would not help.
func (a *Agents) keep(ctx context.Context, vm store.VM, r wire.Record) error {
	if r.Key == "" || len(r.Key) > 200 || printable(r.Key, 200) != r.Key {
		return errors.New("a record has no usable key")
	}
	latest := time.Now().Add(time.Hour).UnixMilli() // a little room for a wrong clock
	switch {
	case r.Minute != nil && r.Minute.At > 0 && r.Minute.At < latest:
		m := *r.Minute
		m.CPU, m.RAM, m.Disk = percent(m.CPU), percent(m.RAM), percent(m.Disk)
		return a.store.AddMinute(ctx, vm.ID, m)
	case r.Stop != nil && r.Stop.At > 0 && r.Stop.At < latest && cleanStop(r.Stop):
		s, added, err := a.store.AddStop(ctx, vm.ID, r.Key, *r.Stop)
		if err != nil || !added {
			return err
		}
		a.mu.Lock()
		if a.stops[vm.ID] == nil {
			a.stops[vm.ID] = map[string]lastStop{}
		}
		if last, ok := a.stops[vm.ID][s.Name]; !ok || !s.At.Before(last.At) {
			lines := r.Stop.Logs
			a.stops[vm.ID][s.Name] = lastStop{s, lines[max(0, len(lines)-stopLines):]}
		}
		a.mu.Unlock()
		a.changed()
		return nil
	}
	a.log.Warn("ignored a record that makes no sense", "vm", vm.Name, "record", r.Key)
	return nil
}

func read(ctx context.Context, conn *websocket.Conn, within time.Duration, m *wire.Message) error {
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	return wsjson.Read(ctx, conn, m)
}

// LastSeen returns the newest sign of life of a VM.
func (a *Agents) LastSeen(vm store.VM) time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.seen[vm.ID]; t.After(vm.LastSeen) {
		return t
	}
	return vm.LastSeen
}

func short(s string, limit int) string { return printable(strings.TrimSpace(s), limit) }

// printable removes control characters and cuts the text off at limit characters.
func printable(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if r != '\t' && (r < ' ' || r == 0x7f) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD"))
	n := 0
	for i := range s {
		if n == limit {
			return s[:i]
		}
		n++
	}
	return s
}
