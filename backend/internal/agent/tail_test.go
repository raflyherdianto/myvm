package agent

import (
	"fmt"
	"strings"
	"testing"

	"myvm/internal/docker"
)

func TestTailKeepsTheNewestLinesInOrder(t *testing.T) {
	tail := newTail(3, 1000)
	for i := range 5 {
		tail.add(docker.Line{Text: fmt.Sprint(i)})
	}
	got := tail.lines()
	if len(got) != 3 || got[0].Text != "2" || got[2].Text != "4" {
		t.Fatalf("got %+v", got)
	}
}

func TestTailStaysWithinItsMemoryLimit(t *testing.T) {
	tail := newTail(200, 100)
	for range 50 {
		tail.add(docker.Line{Text: strings.Repeat("x", 30)})
	}
	if n := len(tail.lines()); n != 3 {
		t.Fatalf("kept %d lines of 30 bytes, want 3", n)
	}
	tail.add(docker.Line{Text: strings.Repeat("y", 500)})
	if got := tail.lines(); len(got) != 1 || got[0].Text[0] != 'y' {
		t.Fatalf("the newest line must survive even when it is large: %d lines", len(got))
	}
}
