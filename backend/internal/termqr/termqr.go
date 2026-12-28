// Package termqr draws QR codes in a terminal.
package termqr

import (
	"fmt"
	"io"
	"strings"

	"rsc.io/qr"
)

// Print draws two rows per line with half blocks. The colours are set explicitly, because
// many scanners do not read light codes on a dark background.
func Print(w io.Writer, text string) error {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return err
	}
	const margin = 2
	var out strings.Builder
	for y := -margin; y < code.Size+margin; y += 2 {
		out.WriteString("\x1b[30;107m")
		for x := -margin; x < code.Size+margin; x++ {
			switch top, bottom := code.Black(x, y), code.Black(x, y+1); {
			case top && bottom:
				out.WriteString("█")
			case top:
				out.WriteString("▀")
			case bottom:
				out.WriteString("▄")
			default:
				out.WriteString(" ")
			}
		}
		out.WriteString("\x1b[0m\n")
	}
	_, err = fmt.Fprint(w, out.String())
	return err
}
