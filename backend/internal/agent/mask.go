package agent

import (
	"regexp"
	"strings"

	"myvm/internal/docker"
	"myvm/internal/wire"
)

const hidden = "[hidden]"

// secrets finds values that must not leave the VM. This catches common formats; it cannot
// know every secret, so an app that prints passwords should still be fixed.
var secrets = []struct {
	find    *regexp.Regexp
	replace string
}{
	{regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----.*`), hidden},
	{regexp.MustCompile(`(?i)(authorization["']?\s*[:=]\s*["']?)(?:(?:bearer|basic|token|digest)\s+)?[^\s"',;]+`), "${1}" + hidden},
	{regexp.MustCompile(`(?i)\b(bearer\s+)[a-z0-9._~+/=-]{8,}`), "${1}" + hidden},
	{regexp.MustCompile(`(://[^\s:/@"']*:)[^\s/@"']+@`), "${1}" + hidden + "@"},
	{regexp.MustCompile(`(?i)([a-z0-9_.-]*(?:password|passwd|passphrase|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|credentials?)"\s*:\s*)"(?:[^"\\]|\\.)*"`), `${1}"` + hidden + `"`},
	{regexp.MustCompile(`(?i)\b([a-z0-9_.-]*(?:password|passwd|passphrase|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|credentials?)\s*(?:=|:\s)\s*)(?:"[^"]+"|'[^']+'|[^\s"'&;,]+)`), "${1}" + hidden},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*`), hidden},
	{regexp.MustCompile(`\b(?:sk|pk|rk)_(?:live|test)_[A-Za-z0-9]{10,}|\bsk-[A-Za-z0-9_-]{20,}|\bAKIA[0-9A-Z]{16}\b|\bgh[pousr]_[A-Za-z0-9]{30,}|\bgithub_pat_[A-Za-z0-9_]{30,}|\bglpat-[A-Za-z0-9_-]{20,}|\bxox[abprs]-[A-Za-z0-9-]{10,}|\bAIza[0-9A-Za-z_-]{35}`), hidden},
	{regexp.MustCompile(`\b(bot)?\d{8,10}:[A-Za-z0-9_-]{30,}`), "${1}" + hidden},
}

func mask(s string) string {
	for _, r := range secrets {
		s = r.find.ReplaceAllString(s, r.replace)
	}
	return s
}

var (
	noProblem = regexp.MustCompile(`(?i)\b(?:no|0|zero|without) (?:errors?|warnings?)\b|"?\berr(?:or)?"?\s*[:=]\s*(?:null|nil|""|false|<nil>)`)
	isError   = regexp.MustCompile(`(?i)(?:^|[\s\["'=:(<|])(?:fatal|panic|errors?|err|critical|crit|emerg|traceback|segmentation fault|out of memory|unhandled)(?:$|[\s\]"':)>|,!])|(?:Exception|Error)\b(?::|$)`)
	isWarning = regexp.MustCompile(`(?i)(?:^|[\s\["'=:(<|])(?:warn|warning|wrn|deprecated)(?:$|[\s\]"':)>|,!])|Warning:`)
)

// level guesses how serious a line is. Apps have no common format, so this is only used to
// colour lines and to filter them.
func level(s string) string {
	s = noProblem.ReplaceAllString(s, "")
	switch {
	case isError.MatchString(s):
		return "error"
	case isWarning.MatchString(s):
		return "warn"
	}
	return "info"
}

// maskLabel set to "false" on a container turns masking off for its logs.
const maskLabel = "myvm.mask"

// masker turns the log lines of one container into what leaves the VM.
type masker struct {
	off   bool
	inKey int // lines of a private key still to hide
}

// keyLine is the shape of the lines inside a private key, for logs that start in the middle.
var keyLine = regexp.MustCompile(`^[A-Za-z0-9+/]{64}$`)

func (m *masker) line(l docker.Line) wire.Line {
	text := strings.TrimRight(l.Text, " ")
	if !m.off {
		switch {
		case strings.Contains(text, "-----BEGIN ") && strings.Contains(text, "PRIVATE KEY"):
			m.inKey = 120
		case strings.Contains(text, "-----END "):
			m.inKey = 0
		case m.inKey > 0 || keyLine.MatchString(text):
			m.inKey--
			text = hidden
		}
		m.inKey = max(m.inKey, 0)
		text = mask(text)
	}
	return wire.Line{At: l.At.UnixMilli(), Level: level(text), Text: text}
}

func (m *masker) lines(lines []docker.Line) []wire.Line {
	out := make([]wire.Line, 0, len(lines))
	for _, l := range lines {
		out = append(out, m.line(l))
	}
	return out
}
