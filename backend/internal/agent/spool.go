package agent

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"slices"
	"sync"

	"myvm/internal/wire"
)

const (
	spoolLimit   = 20 << 20 // unconfirmed records beyond this size push out the oldest
	spoolCompact = 1 << 20  // confirmed records are removed from the file above this size
)

// Spool keeps records on disk until the hub has confirmed them, so that nothing is lost while
// the hub cannot be reached or the VM restarts. The file has one JSON record per line.
type Spool struct {
	path string
	log  *slog.Logger
	wake chan struct{}

	mu    sync.Mutex
	file  *os.File
	end   int64 // size of the file
	live  int64 // size of the unconfirmed records
	items []spooled
}

type spooled struct {
	key  string
	at   int64
	size int64
	raw  []byte // only when the disk did not take it
}

func OpenSpool(path string, log *slog.Logger) (*Spool, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	s := &Spool{path: path, log: log, file: f, wake: make(chan struct{}, 1)}
	in := bufio.NewReader(f)
	for {
		line, err := in.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			break // an unfinished last line comes from a power cut
		} else if err != nil {
			f.Close()
			return nil, err
		}
		var r struct{ Key string }
		if json.Unmarshal(line, &r) == nil && r.Key != "" {
			s.items = append(s.items, spooled{key: r.Key, at: s.end, size: int64(len(line))})
			s.live += int64(len(line))
		}
		s.end += int64(len(line))
	}
	return s, f.Truncate(s.end)
}

func (s *Spool) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.file.Close()
}

// Add keeps a record. When the disk is full the record stays in memory instead.
func (s *Spool) Add(r wire.Record) {
	line, err := json.Marshal(r)
	if err != nil {
		s.log.Error("could not keep a record", "error", err)
		return
	}
	line = append(line, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	it := spooled{key: r.Key, at: s.end, size: int64(len(line))}
	_, err = s.file.WriteAt(line, s.end)
	if err == nil && r.Stop != nil {
		err = s.file.Sync()
	}
	if err != nil {
		s.log.Warn("could not write to disk, keeping a record in memory", "error", err)
		it.raw = line
		_ = s.file.Truncate(s.end)
	} else {
		s.end += it.size
	}
	s.items = append(s.items, it)
	s.live += it.size
	for s.live > spoolLimit && len(s.items) > 1 {
		s.log.Warn("too many records wait for the hub, dropping the oldest", "record", s.items[0].key)
		s.live -= s.items[0].size
		s.items = s.items[1:]
	}
	s.tidy()
	poke(s.wake)
}

// Next returns up to limit of the oldest records that are not in sent, and adds them to it.
func (s *Spool) Next(sent map[string]bool, limit int) ([]wire.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []wire.Record
	for _, it := range s.items {
		if len(out) == limit {
			break
		}
		if sent[it.key] {
			continue
		}
		raw := it.raw
		if raw == nil {
			raw = make([]byte, it.size)
			if _, err := s.file.ReadAt(raw, it.at); err != nil {
				return out, err
			}
		}
		var r wire.Record
		if err := json.Unmarshal(raw, &r); err != nil {
			return out, err
		}
		sent[it.key] = true
		out = append(out, r)
	}
	return out, nil
}

// unconfirmed counts the records in sent that still wait for the hub, and forgets the others.
func (s *Spool) unconfirmed(sent map[string]bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	waiting := map[string]bool{}
	for _, it := range s.items {
		if sent[it.key] {
			waiting[it.key] = true
		}
	}
	for key := range sent {
		if !waiting[key] {
			delete(sent, key)
		}
	}
	return len(waiting)
}

// Done forgets a record that the hub has stored. An agent that restarts within a minute has
// two records of it, and the hub keeps the first.
func (s *Spool) Done(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = slices.DeleteFunc(s.items, func(it spooled) bool {
		if it.key == key {
			s.live -= it.size
		}
		return it.key == key
	})
	s.tidy()
	poke(s.wake)
}

// tidy removes confirmed records from the file.
func (s *Spool) tidy() {
	if len(s.items) == 0 {
		if s.end > 0 && s.file.Truncate(0) == nil {
			s.end = 0
		}
		return
	}
	if s.end < spoolCompact || s.end < 2*s.live {
		return
	}
	if err := s.rewrite(); err != nil {
		s.log.Warn("could not shrink the record file", "error", err)
	}
}

func (s *Spool) rewrite() error {
	next, err := os.OpenFile(s.path+".new", os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	items, end := make([]spooled, 0, len(s.items)), int64(0)
	for _, it := range s.items {
		raw := it.raw
		if raw == nil {
			raw = make([]byte, it.size)
			_, err = s.file.ReadAt(raw, it.at)
		}
		if err == nil {
			_, err = next.WriteAt(raw, end)
		}
		if err != nil {
			next.Close()
			return err
		}
		items = append(items, spooled{key: it.key, at: end, size: it.size})
		end += it.size
	}
	if err := next.Sync(); err != nil {
		next.Close()
		return err
	}
	s.file.Close() // Windows cannot replace an open file
	next.Close()
	renamed := os.Rename(s.path+".new", s.path)
	if s.file, err = os.OpenFile(s.path, os.O_RDWR|os.O_CREATE, 0o600); err != nil {
		return err
	}
	if renamed == nil {
		s.items, s.end = items, end
	}
	return renamed
}
