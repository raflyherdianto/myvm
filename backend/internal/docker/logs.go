package docker

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxLine is the longest log line kept, in bytes. The rest of the line is dropped.
const MaxLine = 4096

type Line struct {
	At     time.Time
	Stderr bool
	Text   string
}

// ReadLogs decodes a log stream that was requested with timestamps. Containers with a
// terminal send plain text, the others send frames; the first byte tells them apart, because
// plain text starts with the year and a frame starts with a stream number.
func ReadLogs(r io.Reader, emit func(Line)) error {
	in := bufio.NewReaderSize(r, 32<<10)
	first, err := in.Peek(1)
	if errors.Is(err, io.EOF) {
		return nil
	} else if err != nil {
		return err
	}
	if first[0] > 2 {
		return readPlain(in, emit)
	}
	return readFrames(in, emit)
}

func readFrames(in *bufio.Reader, emit func(Line)) error {
	var open [3]partial // one unfinished line per stream
	defer func() {
		for i := range open {
			open[i].finish(i == 2, emit)
		}
	}()
	var head [8]byte
	for {
		if _, err := io.ReadFull(in, head[:]); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if head[0] > 2 {
			return errors.New("broken log stream")
		}
		size := int64(binary.BigEndian.Uint32(head[4:]))
		body := io.LimitReader(in, size)
		// A frame holds at most a 16 KB piece of a line. More is read but not kept.
		buf, err := io.ReadAll(io.LimitReader(body, 64<<10))
		if err != nil {
			return err
		}
		rest, err := io.Copy(io.Discard, body)
		if err != nil {
			return err
		}
		if int64(len(buf))+rest < size {
			return io.ErrUnexpectedEOF
		}
		text, ended := strings.CutSuffix(string(buf), "\n")
		p := &open[head[0]]
		p.add(text)
		if ended || rest > 0 {
			p.finish(head[0] == 2, emit)
		}
	}
}

func readPlain(in *bufio.Reader, emit func(Line)) error {
	var p partial
	defer func() { p.finish(false, emit) }()
	more := false
	for {
		b, err := in.ReadSlice('\n')
		if len(b) > 0 {
			if more {
				p.append(string(b))
			} else {
				p.add(string(b))
			}
		}
		switch {
		case err == nil:
			p.finish(false, emit)
			more = false
		case errors.Is(err, bufio.ErrBufferFull):
			more = true
		case errors.Is(err, io.EOF):
			return nil
		default:
			return err
		}
	}
}

// partial collects the pieces of one line.
type partial struct {
	open bool
	at   time.Time
	text strings.Builder
}

// add takes a piece that starts with a timestamp.
func (p *partial) add(s string) {
	if stamp, rest, ok := strings.Cut(s, " "); ok {
		if at, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
			if !p.open {
				p.at = at
			}
			s = rest
		}
	}
	p.append(s)
}

func (p *partial) append(s string) {
	p.open = true
	if room := MaxLine + utf8.UTFMax - p.text.Len(); room > 0 {
		p.text.WriteString(s[:min(room, len(s))])
	}
}

func (p *partial) finish(stderr bool, emit func(Line)) {
	if !p.open {
		return
	}
	emit(Line{At: p.at, Stderr: stderr, Text: clean(p.text.String())})
	*p = partial{}
}

var escapes = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)?|[@-Z\\-_])`)

// clean makes a line safe to store and show: no terminal codes, no control characters, valid
// UTF-8, and not longer than MaxLine.
func clean(s string) string {
	s = strings.TrimRight(s, "\r\n")
	cut := len(s) > MaxLine
	if cut {
		end := MaxLine
		for end > 0 && !utf8.RuneStart(s[end]) {
			end--
		}
		s = s[:end]
	}
	s = escapes.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		if r != '\t' && (r < ' ' || r == 0x7f) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD"))
	if cut {
		s += "…"
	}
	return s
}
