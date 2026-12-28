package docker

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func frame(stream byte, payload string) string {
	h := make([]byte, 8)
	h[0] = stream
	binary.BigEndian.PutUint32(h[4:], uint32(len(payload)))
	return string(h) + payload
}

const ts = "2026-12-26T09:57:33.000000001Z "

func read(t *testing.T, raw string) []Line {
	t.Helper()
	var got []Line
	if err := ReadLogs(strings.NewReader(raw), func(l Line) { got = append(got, l) }); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestReadLogsSplitsStreamsAndTimes(t *testing.T) {
	got := read(t, frame(1, ts+"hello\n")+frame(2, ts+"boom\n"))
	want := time.Date(2026, 12, 26, 9, 57, 33, 1, time.UTC)
	if len(got) != 2 || got[0].Text != "hello" || got[0].Stderr || got[1].Text != "boom" || !got[1].Stderr || !got[0].At.Equal(want) {
		t.Fatalf("got %+v", got)
	}
}

func TestReadLogsJoinsALineDockerSplit(t *testing.T) {
	got := read(t, frame(1, ts+"one ")+frame(2, ts+"other\n")+frame(1, ts+"line\n"))
	if len(got) != 2 || got[0].Text != "other" || got[1].Text != "one line" {
		t.Fatalf("got %+v", got)
	}
}

func TestReadLogsKeepsALastLineWithoutNewline(t *testing.T) {
	got := read(t, frame(2, ts+"killed here"))
	if len(got) != 1 || got[0].Text != "killed here" {
		t.Fatalf("got %+v", got)
	}
}

func TestReadLogsHandlesTerminalContainers(t *testing.T) {
	got := read(t, ts+"\x1b[32mready\x1b[0m\r\n"+ts+"done\r\n")
	if len(got) != 2 || got[0].Text != "ready" || got[1].Text != "done" {
		t.Fatalf("got %+v", got)
	}
}

func TestReadLogsCutsHugeLines(t *testing.T) {
	huge := strings.Repeat("é", 40_000)
	for name, raw := range map[string]string{"frames": frame(1, ts+huge+"\n"), "terminal": ts + huge + "\r\n"} {
		got := read(t, raw+strings.Clone(map[string]string{"frames": frame(1, ts+"next\n"), "terminal": ts + "next\r\n"}[name]))
		if len(got) != 2 || len(got[0].Text) > MaxLine+len("…") || !strings.HasSuffix(got[0].Text, "é…") || got[1].Text != "next" {
			t.Errorf("%s: %d lines, first is %d bytes", name, len(got), len(got[0].Text))
		}
	}
}

func TestReadLogsRemovesBytesADatabaseRejects(t *testing.T) {
	got := read(t, frame(1, ts+"a\x00b\xffc\td\n"))
	if len(got) != 1 || got[0].Text != "ab\uFFFDc\td" {
		t.Fatalf("got %q", got[0].Text)
	}
}

func TestReadLogsDoesNotTrustTheFrameSize(t *testing.T) {
	h := []byte{1, 0, 0, 0, 0xff, 0xff, 0xff, 0xff}
	err := ReadLogs(io.MultiReader(bytes.NewReader(h), strings.NewReader(ts+"x")), func(Line) {})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err = %v", err)
	}
}

func TestReadLogsEmpty(t *testing.T) {
	if got := read(t, ""); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}
