package terminal

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// server is a small SSH server with a shell that repeats lines and knows a few commands.
type server struct {
	address string
	user    ssh.PublicKey
}

func serve(t *testing.T, user ssh.PublicKey, host ...ssh.Signer) *server {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	config := &ssh.ServerConfig{PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if c.User() == "admin" && bytes.Equal(k.Marshal(), user.Marshal()) {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	for _, h := range host {
		config.AddHostKey(h)
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go talk(c, config)
		}
	}()
	return &server{address: l.Addr().String()}
}

func talk(c net.Conn, config *ssh.ServerConfig) {
	conn, channels, requests, err := ssh.NewServerConn(c, config)
	if err != nil {
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(requests)
	for n := range channels {
		ch, reqs, err := n.Accept()
		if err != nil {
			return
		}
		var once sync.Once
		for r := range reqs {
			r.Reply(true, nil)
			switch r.Type {
			case "pty-req":
				var p struct {
					Term             string
					Cols, Rows, W, H uint32
					Modes            string
				}
				ssh.Unmarshal(r.Payload, &p)
				fmt.Fprintf(ch, "%s %dx%d\n", p.Term, p.Cols, p.Rows)
			case "window-change":
				var p struct{ Cols, Rows, W, H uint32 }
				ssh.Unmarshal(r.Payload, &p)
				fmt.Fprintf(ch, "now %dx%d\n", p.Cols, p.Rows)
			case "shell":
				once.Do(func() { go shell(ch) })
			}
		}
	}
}

func shell(ch ssh.Channel) {
	defer ch.Close()
	buf := make([]byte, 1024)
	for {
		n, err := ch.Read(buf)
		if err != nil {
			return
		}
		switch line := strings.TrimSpace(string(buf[:n])); line {
		case "exit 3":
			io.WriteString(ch, "bye\n")
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{3}))
			return
		case "flood":
			for range 1000 {
				if _, err := ch.Write(bytes.Repeat([]byte("x"), 10_000)); err != nil {
					return
				}
			}
			io.WriteString(ch, "end of flood")
		default:
			io.WriteString(ch, "you said "+line+"\n")
		}
	}
}

func signerOf(t *testing.T, key crypto.Signer) ssh.Signer {
	t.Helper()
	s, err := ssh.NewSignerFromSigner(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newKey(t *testing.T) (crypto.Signer, ssh.Signer) {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k, signerOf(t, k)
}

func file(t *testing.T, key crypto.Signer, passphrase string) []byte {
	t.Helper()
	var block *pem.Block
	var err error
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(key, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(key, "", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(block)
}

// screen collects what the terminal shows.
type screen struct {
	mu   sync.Mutex
	text strings.Builder
}

func (s *screen) show(b []byte) { s.mu.Lock(); s.text.Write(b); s.mu.Unlock() }

func (s *screen) await(t *testing.T, want string) {
	t.Helper()
	for range 500 {
		s.mu.Lock()
		got := s.text.String()
		s.mu.Unlock()
		if strings.Contains(got, want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%q never appeared", want)
}

func (s *server) open(t *testing.T, o Options) (*Session, error) {
	t.Helper()
	conn, err := net.Dial("tcp", s.address)
	if err != nil {
		t.Fatal(err)
	}
	if o.User == "" {
		o.User = "admin"
	}
	if o.Out == nil {
		o.Out = func([]byte) {}
	}
	o.Cols, o.Rows = 80, 24
	session, err := Open(conn, o)
	if session != nil {
		t.Cleanup(session.Close)
	}
	return session, err
}

func why(err error) string {
	var p *Problem
	if errors.As(err, &p) {
		return p.Why
	}
	return fmt.Sprint(err)
}

func trusting(string) bool { return true }

func TestAShellFromLoginToExit(t *testing.T) {
	_, host := newKey(t)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	edKey, _ := newKey(t)
	for name, key := range map[string]crypto.Signer{"ed25519": edKey, "rsa": rsaKey, "ecdsa": ecKey} {
		t.Run(name, func(t *testing.T) {
			var seen screen
			s, err := serve(t, signerOf(t, key).PublicKey(), host).open(t, Options{Key: file(t, key, ""), Trust: trusting, Out: seen.show})
			if err != nil {
				t.Fatal(err)
			}
			seen.await(t, "xterm-256color 80x24")
			s.Write([]byte("hello\n"))
			seen.await(t, "you said hello")
			s.Resize(120, 40)
			seen.await(t, "now 120x40")
			s.Write([]byte("exit 3\n"))
			if err := s.Wait(); err != nil { // the last command failed, the terminal did not
				t.Error(err)
			}
			seen.await(t, "bye")
		})
	}
}

func TestAKeyWithAPassphrase(t *testing.T) {
	key, public := newKey(t)
	_, host := newKey(t)
	server := serve(t, public.PublicKey(), host)
	locked := file(t, key, "open sesame")
	for passphrase, want := range map[string]string{"": "passphrase", "wrong": "wrong-passphrase", "open sesame": "<nil>"} {
		if _, err := server.open(t, Options{Key: locked, Passphrase: passphrase, Trust: trusting}); why(err) != want {
			t.Errorf("%q: %v", passphrase, err)
		}
	}
	for name, text := range map[string]string{
		"nothing": "", "public key": string(ssh.MarshalAuthorizedKey(public.PublicKey())), "PuTTY": "PuTTY-User-Key-File-3: ssh-ed25519\nEncryption: none\n",
	} {
		if _, err := server.open(t, Options{Key: []byte(text), Trust: trusting}); why(err) != "key" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAWrongUserOrKeyIsExplained(t *testing.T) {
	key, public := newKey(t)
	other, _ := newKey(t)
	_, host := newKey(t)
	server := serve(t, public.PublicKey(), host)
	if _, err := server.open(t, Options{User: "root", Key: file(t, key, ""), Trust: trusting}); why(err) != "user" {
		t.Error(err)
	}
	if _, err := server.open(t, Options{Key: file(t, other, ""), Trust: trusting}); why(err) != "user" {
		t.Error(err)
	}
}

func TestTheServerMustStayTheSame(t *testing.T) {
	key, public := newKey(t)
	_, host := newKey(t)
	_, impostor := newKey(t)
	text := file(t, key, "")
	real := serve(t, public.PublicKey(), host)
	known := "ssh-ed25519 " + ssh.FingerprintSHA256(host.PublicKey())

	asked := ""
	if _, err := real.open(t, Options{Key: text, Trust: func(k string) bool { asked = k; return false }}); why(err) != "untrusted" || asked != known {
		t.Errorf("%v, asked about %q", err, asked)
	}
	never := func(string) bool { t.Error("asked about a known server"); return true }
	if _, err := real.open(t, Options{Key: text, Known: known, Trust: never}); err != nil {
		t.Error(err)
	}
	_, err := serve(t, public.PublicKey(), impostor).open(t, Options{Key: text, Known: known, Trust: never})
	var p *Problem
	if !errors.As(err, &p) || p.Why != "host-key" || p.HostKey != "ssh-ed25519 "+ssh.FingerprintSHA256(impostor.PublicKey()) {
		t.Errorf("another key: %v", err)
	}

	// A server that got a second kind of key is still the same server, and one that has only
	// another kind is not.
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := serve(t, public.PublicKey(), signerOf(t, ec), host).open(t, Options{Key: text, Known: known, Trust: never}); err != nil {
		t.Errorf("a second kind of key: %v", err)
	}
	asked = ""
	if _, err := serve(t, public.PublicKey(), signerOf(t, ec), host).open(t, Options{Key: text, Trust: func(k string) bool { asked = k; return true }}); err != nil || asked != known {
		t.Errorf("%v, asked about %q and not about the key that OpenSSH shows", err, asked)
	}
	if _, err := serve(t, public.PublicKey(), signerOf(t, ec)).open(t, Options{Key: text, Known: known, Trust: never}); why(err) != "host-key" {
		t.Errorf("only another kind of key: %v", err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	h := signerOf(t, rsaKey)
	if _, err := serve(t, public.PublicKey(), h).open(t, Options{Key: text, Known: "ssh-rsa " + ssh.FingerprintSHA256(h.PublicKey()), Trust: never}); err != nil {
		t.Errorf("an RSA server: %v", err)
	}
}

func TestAFloodWaitsForTheScreen(t *testing.T) {
	key, public := newKey(t)
	_, host := newKey(t)
	gate := make(chan struct{})
	var seen screen
	total := 0
	s, err := serve(t, public.PublicKey(), host).open(t, Options{Key: file(t, key, ""), Trust: trusting, Out: func(b []byte) {
		<-gate
		total += len(b)
		if bytes.HasSuffix(b, []byte("end of flood")) {
			seen.show([]byte("end of flood"))
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	s.Write([]byte("flood\n"))
	time.Sleep(100 * time.Millisecond)
	close(gate)
	seen.await(t, "end of flood")
	if total < 10_000_000 {
		t.Errorf("only %d bytes arrived", total)
	}
}

func TestACutConnectionIsNotAnExit(t *testing.T) {
	key, public := newKey(t)
	_, host := newKey(t)
	s, err := serve(t, public.PublicKey(), host).open(t, Options{Key: file(t, key, ""), Trust: trusting})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err := s.Wait(); why(err) != "lost" {
		t.Error(err)
	}
}
