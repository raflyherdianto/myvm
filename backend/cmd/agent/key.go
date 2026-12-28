package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"myvm/internal/agent"
	"myvm/internal/dockerproxy"
	"myvm/internal/termqr"
	"myvm/internal/totp"
	"myvm/internal/wire"
)

// newQR makes a new code for this VM. Nothing changes until a code from the app proves that
// it was scanned. The running agent notices the new key by itself.
func newQR(dir string, in io.Reader, out io.Writer) error {
	mode, err := dockerproxy.ParseMode(os.Getenv("MYVM_MODE"))
	if err != nil {
		return err
	}
	if mode == dockerproxy.Monitor {
		return errors.New("this VM only allows monitoring, which needs no code. Set MYVM_MODE to control or terminal and start the agent again first")
	}
	name := "this VM"
	b, _ := os.ReadFile(filepath.Join(dir, agent.NameFile))
	for _, v := range []string{strings.TrimSpace(string(b)), os.Getenv("MYVM_NAME")} {
		if wire.ValidName(v) {
			name = v
			break
		}
	}
	if agent.NewAccess(dir, string(mode), nil).HasKey() {
		fmt.Fprintf(out, "\n%s already has a code. A new one replaces it: the old entry in your app stops working and open access is locked.\n", name)
	}
	key := totp.NewSecret()
	fmt.Fprintln(out, "\nScan this with your authenticator app:")
	if err := termqr.Print(out, totp.URI(key, name)); err != nil {
		return err
	}
	fmt.Fprintf(out, "Or type this key into the app: %s\n\n", totp.Text(key))
	lines := bufio.NewReader(in)
	for {
		fmt.Fprint(out, "6-digit code from the app: ")
		line, err := lines.ReadString('\n')
		if err != nil && line == "" {
			return errors.New("no answer, so nothing was changed. Run this command in a terminal, with docker exec -it")
		}
		if step, ok := totp.Check(key, strings.ReplaceAll(strings.TrimSpace(line), " ", ""), time.Now(), 0); ok {
			if err := agent.WriteKey(dir, key, step); err != nil {
				return fmt.Errorf("could not keep the key: %w", err)
			}
			fmt.Fprintf(out, "Done. Use the entry \"MyVM: %s\" to open access to this VM.\n", name)
			return nil
		}
		fmt.Fprintln(out, "That code is not right. Check that the clock of your phone is set automatically, then try the next code.")
	}
}
