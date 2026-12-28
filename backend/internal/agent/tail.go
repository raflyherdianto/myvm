package agent

import (
	"sync"

	"myvm/internal/docker"
)

// tail keeps the last log lines of one container, within a line and a memory limit.
type tail struct {
	maxLines, maxBytes int

	mu    sync.Mutex
	kept  []docker.Line
	bytes int
}

func newTail(maxLines, maxBytes int) *tail {
	return &tail{maxLines: maxLines, maxBytes: maxBytes}
}

func (t *tail) add(l docker.Line) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.kept = append(t.kept, l)
	t.bytes += len(l.Text)
	drop := 0
	for len(t.kept)-drop > 1 && (len(t.kept)-drop > t.maxLines || t.bytes > t.maxBytes) {
		t.bytes -= len(t.kept[drop].Text)
		t.kept[drop] = docker.Line{}
		drop++
	}
	t.kept = t.kept[drop:]
}

func (t *tail) lines() []docker.Line {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]docker.Line(nil), t.kept...)
}
