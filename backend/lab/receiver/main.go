// Command receiver plays Telegram, a webhook and a heartbeat service for the lab. It makes
// its own certificate, so the hub talks to it over HTTPS the way it talks to the real ones.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: receiver <file for the certificate> <name,name>")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		log.Fatal(err)
	}
	about := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "MyVM lab"}, DNSNames: strings.Split(os.Args[2], ","),
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(30 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, about, about, key.Public(), key)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(os.Args[1], pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		log.Fatal(err)
	}

	type request struct {
		Host string `json:"host"`
		Path string `json:"path"`
		Body string `json:"body"`
	}
	var mu sync.Mutex
	seen := []request{}
	go func() {
		log.Fatal(http.ListenAndServe(":80", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			_ = json.NewEncoder(w).Encode(seen)
		})))
	}()
	s := &http.Server{
		Addr:      ":443",
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			mu.Lock()
			seen = append(seen, request{r.Host, r.URL.Path, string(b)})
			mu.Unlock()
			if strings.HasSuffix(r.URL.Path, "/getUpdates") {
				_, _ = w.Write([]byte(`{"ok":true,"result":[{"message":{"chat":{"id":4242,"first_name":"Lab"}}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
		}),
	}
	log.Fatal(s.ListenAndServeTLS("", ""))
}
