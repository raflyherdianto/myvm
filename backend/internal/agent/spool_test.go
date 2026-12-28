package agent

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"myvm/internal/wire"
)

var silent = slog.New(slog.DiscardHandler)

func openSpool(t *testing.T, path string) *Spool {
	t.Helper()
	s, err := OpenSpool(path, silent)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func stopRecord(key, text string) wire.Record {
	return wire.Record{Key: key, Stop: &wire.Stop{Name: key, Logs: []wire.Line{{Text: text}}}}
}

func waiting(t *testing.T, s *Spool) string {
	t.Helper()
	list, err := s.Next(map[string]bool{}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, r := range list {
		if r.Stop.Name != r.Key {
			t.Errorf("record %s holds the data of %s", r.Key, r.Stop.Name)
		}
		keys = append(keys, r.Key)
	}
	return strings.Join(keys, " ")
}

func TestRecordsSurviveARestartUntilConfirmed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "records")
	s := openSpool(t, path)
	for _, k := range []string{"a", "b", "c"} {
		s.Add(stopRecord(k, "x"))
	}
	s.Done("b")
	s.Done("unknown")
	if got := waiting(t, s); got != "a c" {
		t.Errorf("waiting = %q", got)
	}
	s.Close()
	// The file still holds the confirmed one. Sending it twice is harmless, losing one is not.
	again := openSpool(t, path)
	if got := waiting(t, again); got != "a b c" {
		t.Errorf("after a restart = %q", got)
	}
	for _, k := range []string{"a", "b", "c"} {
		again.Done(k)
	}
	if info, _ := os.Stat(path); info.Size() != 0 {
		t.Errorf("%d bytes left after everything was confirmed", info.Size())
	}
}

func TestSentRecordsAreNotRepeatedOnTheSameConnection(t *testing.T) {
	s := openSpool(t, filepath.Join(t.TempDir(), "records"))
	for i := range 5 {
		s.Add(stopRecord(fmt.Sprint(i), "x"))
	}
	sent := map[string]bool{}
	first, _ := s.Next(sent, 2)
	second, _ := s.Next(sent, 9)
	if len(first) != 2 || len(second) != 3 || first[0].Key != "0" || second[0].Key != "2" {
		t.Errorf("%v then %v", first, second)
	}
}

func TestAPowerCutLosesOnlyTheUnfinishedLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "records")
	s := openSpool(t, path)
	s.Add(stopRecord("a", "x"))
	s.Close()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("broken\n" + `{"key":"b","stop":{"na`)
	f.Close()
	s = openSpool(t, path)
	s.Add(stopRecord("c", "x"))
	if got := waiting(t, s); got != "a c" {
		t.Errorf("waiting = %q", got)
	}
}

func TestTheFileStaysSmall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "records")
	s := openSpool(t, path)
	s.Add(stopRecord("first", "x"))
	big := strings.Repeat("x", 60_000)
	for i := range 100 {
		key := fmt.Sprint(i)
		s.Add(stopRecord(key, big))
		s.Done(key)
	}
	if info, _ := os.Stat(path); info.Size() > 2*spoolCompact {
		t.Errorf("the file grew to %d bytes with one record waiting", info.Size())
	}
	if got := waiting(t, s); got != "first" {
		t.Errorf("waiting = %q", got)
	}
	for i := range 400 { // 24 MB while the hub is away
		s.Add(stopRecord(fmt.Sprint("n", i), big))
	}
	if s.live > spoolLimit {
		t.Errorf("%d bytes wait", s.live)
	}
	if got := waiting(t, s); !strings.HasSuffix(got, "n399") || strings.HasPrefix(got, "first") {
		t.Error("the oldest records should be dropped first")
	}
}

// An agent that restarts within a minute has two records of it. The hub keeps the first one.
func TestDoneForgetsBothPartsOfAMinute(t *testing.T) {
	s, err := OpenSpool(filepath.Join(t.TempDir(), "records"), silent)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, key := range []string{"minute@1", "minute@1", "minute@2"} {
		s.Add(wire.Record{Key: key, Minute: &wire.Minute{At: 1}})
	}
	sent := map[string]bool{}
	if got, err := s.Next(sent, 10); err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	s.Done("minute@1")
	if n := s.unconfirmed(sent); n != 1 || len(s.items) != 1 {
		t.Errorf("%d unconfirmed, %d left", n, len(s.items))
	}
	s.Done("minute@2")
	if s.live != 0 || s.end != 0 {
		t.Errorf("live = %d, end = %d", s.live, s.end)
	}
}
