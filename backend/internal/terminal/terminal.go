// Package terminal is the SSH client of the web app. It is compiled to WebAssembly and runs in
// the browser, so that a private key and what is typed never reach MyVM. Everything that does
// not need a browser is here, where it can be tested against a real SSH server.
package terminal

import (
	"crypto/x509"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Options says how to log in.
type Options struct {
	User       string
	Key        []byte // the content of the key file
	Passphrase string
	// Known is the host key that this browser saw before, as "type fingerprint", or empty.
	Known string
	// Trust asks about a server that this browser has not seen before.
	Trust      func(hostKey string) bool
	Cols, Rows int
	// Out gets what the server prints. It returns when that is on the screen, so that a flood of
	// text slows the server down instead of filling the memory of the browser.
	Out func([]byte)
}

// Problem is a reason that the page can explain:
//
//	key          the file is not a private key that SSH can use
//	passphrase   the key has a passphrase, and it is missing
//	wrong-passphrase
//	host-key     the server is not the one that this browser saw before
//	untrusted    the admin did not trust the new server
//	user         the server does not accept this key for this user
//	lost         anything else
type Problem struct {
	Why     string
	Detail  string
	HostKey string // host-key: what the server showed instead
}

func (p *Problem) Error() string { return "terminal: " + p.Why + " " + p.Detail }

type Session struct {
	client  *ssh.Client
	session *ssh.Session
	in      io.WriteCloser
	printed chan struct{}
}

func signer(key []byte, passphrase string) (ssh.Signer, error) {
	s, err := ssh.ParsePrivateKey(key)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		if passphrase == "" {
			return nil, &Problem{Why: "passphrase"}
		}
		s, err = ssh.ParsePrivateKeyWithPassphrase(key, []byte(passphrase))
		if errors.Is(err, x509.IncorrectPasswordError) {
			return nil, &Problem{Why: "wrong-passphrase"}
		}
	}
	if err != nil {
		return nil, &Problem{Why: "key", Detail: err.Error()}
	}
	return s, nil
}

// hostKeyTypes makes the server show the same kind of key as last time. It may have several,
// and another kind would look like another server.
func hostKeyTypes(known string) []string {
	switch kind, _, _ := strings.Cut(known, " "); kind {
	case "": // the order of OpenSSH, so that both show the same fingerprint
		return []string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	case ssh.KeyAlgoRSA:
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	default:
		return []string{kind}
	}
}

// Open logs in over conn and starts the shell of the user. It reads the key first: nothing is
// written to conn when the key cannot be used.
func Open(conn net.Conn, o Options) (_ *Session, err error) {
	defer func() {
		if err != nil {
			conn.Close()
		}
	}()
	key, err := signer(o.Key, o.Passphrase)
	if err != nil {
		return nil, err
	}
	var refused *Problem
	config := &ssh.ClientConfig{
		User: o.User, Auth: []ssh.AuthMethod{ssh.PublicKeys(key)}, HostKeyAlgorithms: hostKeyTypes(o.Known),
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			shown := k.Type() + " " + ssh.FingerprintSHA256(k)
			switch {
			case o.Known == "" && !o.Trust(shown):
				refused = &Problem{Why: "untrusted"}
			case o.Known != "" && o.Known != shown:
				refused = &Problem{Why: "host-key", HostKey: shown}
			default:
				return nil
			}
			return refused
		},
	}
	c, channels, requests, err := ssh.NewClientConn(conn, "vm", config)
	if err != nil {
		var other *ssh.AlgorithmNegotiationError
		switch {
		case refused != nil:
			return nil, refused
		case o.Known != "" && errors.As(err, &other) && strings.Contains(err.Error(), "host key"):
			return nil, &Problem{Why: "host-key"}
		case strings.Contains(err.Error(), "unable to authenticate"):
			return nil, &Problem{Why: "user"}
		}
		return nil, &Problem{Why: "lost", Detail: err.Error()}
	}
	client := ssh.NewClient(c, channels, requests)
	s := &Session{client: client, printed: make(chan struct{})}
	if err := s.shell(o); err != nil {
		client.Close()
		return nil, &Problem{Why: "lost", Detail: err.Error()}
	}
	return s, nil
}

func (s *Session) shell(o Options) (err error) {
	if s.session, err = s.client.NewSession(); err != nil {
		return err
	}
	if s.in, err = s.session.StdinPipe(); err != nil {
		return err
	}
	out, err := s.session.StdoutPipe() // a terminal has no separate stream for errors
	if err != nil {
		return err
	}
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 115200, ssh.TTY_OP_OSPEED: 115200}
	if err := s.session.RequestPty("xterm-256color", o.Rows, o.Cols, modes); err != nil {
		return err
	}
	if err := s.session.Shell(); err != nil {
		return err
	}
	go func() {
		defer close(s.printed)
		buf := make([]byte, 32<<10)
		for {
			n, err := out.Read(buf)
			if n > 0 {
				o.Out(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	return nil
}

func (s *Session) Write(b []byte) error {
	_, err := s.in.Write(b)
	return err
}

func (s *Session) Resize(cols, rows int) error { return s.session.WindowChange(rows, cols) }

func (s *Session) Close() { s.client.Close() }

// Wait returns when the shell ends. It is nil when the shell ended by itself, whatever its
// last command returned.
func (s *Session) Wait() error {
	err := s.session.Wait()
	select {
	case <-s.printed: // the last words of the server
	case <-time.After(2 * time.Second):
	}
	s.client.Close()
	var exit *ssh.ExitError
	if err == nil || errors.As(err, &exit) {
		return nil
	}
	return &Problem{Why: "lost", Detail: err.Error()}
}
