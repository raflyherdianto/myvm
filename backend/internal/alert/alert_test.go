package alert

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"myvm/internal/store"
)

func TestOnlyPublicAddressesAreReached(t *testing.T) {
	for a, want := range map[string]bool{
		"1.1.1.1": true, "149.154.167.220": true, "2606:4700::1111": true, "::ffff:1.1.1.1": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.17.0.1": false, "192.168.1.1": false, "169.254.169.254": false, "100.64.0.1": false,
		"0.0.0.0": false, "255.255.255.255": false, "224.0.0.1": false, "::1": false, "::": false, "fe80::1": false, "fd00::1": false,
		"::ffff:127.0.0.1": false, "::ffff:169.254.169.254": false, "64:ff9b::7f00:1": false, "2002:7f00:1::": false, "2001:db8::1": false, "ff02::1": false,
	} {
		if got := isPublic(netip.MustParseAddr(a)); got != want {
			t.Errorf("%s = %v", a, got)
		}
	}
}

func TestAddressesAreCheckedBeforeSaving(t *testing.T) {
	for a, want := range map[string]bool{
		"https://hc-ping.com/abc": true, "https://discord.com/api/webhooks/1/x?wait=true": true, "https://1.1.1.1/x": true, "https://example.com:8443/x": true,
		"http://example.com": false, "ftp://example.com": false, "https://": false, "https://localhost/x": false, "https://myvm-db/x": false, "https://a.localhost": false,
		"https://db.internal/x": false, "https://nas.local": false, "https://127.0.0.1": false, "https://[::1]/x": false, "https://user:pass@example.com": false,
		"https://LOCALHOST.": false, "example.com": false, "": false, "https://example.com/" + strings.Repeat("x", 2000): false,
	} {
		if got := GoodAddress(a); got != want {
			t.Errorf("%.60s = %v", a, got)
		}
	}
}

// A name that is public on paper can point to the inside, so the check happens when connecting.
func TestTheClientRefusesInternalServersAndRedirects(t *testing.T) {
	reached := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached++
		http.Redirect(w, r, "/again", http.StatusFound)
	}))
	defer s.Close()
	for _, a := range []string{s.URL, strings.Replace(s.URL, "127.0.0.1", "localhost", 1)} {
		if _, err := newClient(isPublic).Get(a); !errors.Is(err, errInternal) {
			t.Errorf("%s: %v", a, err)
		}
	}
	if reached != 0 {
		t.Error("the server was reached")
	}
	res, err := newClient(func(netip.Addr) bool { return true }).Get(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || reached != 1 {
		t.Errorf("a redirect was followed: %d, %d requests", res.StatusCode, reached)
	}
}

func TestMessages(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	e := New(nil, nil, "https://myvm.example.com", nil, func() {}, nil)
	n := func(kind string, value float64, change ...func(*store.Notice)) store.Notice {
		v := store.Notice{Alert: store.Alert{Kind: kind, VM: "vm-2", Subject: "vm-2", Value: &value, At: now.Add(-time.Minute)}}
		if kind == Stopped {
			v.Alert.Subject, v.Alert.Reason = "shop-api", "crash"
		}
		for _, c := range change {
			c(&v)
		}
		return v
	}
	over := func(d time.Duration) func(*store.Notice) {
		return func(v *store.Notice) { end := v.Alert.At.Add(d); v.Over, v.Alert.ResolvedAt = true, &end }
	}
	for _, x := range []struct {
		lang string
		n    store.Notice
		want string
	}{
		{"id", n(Stopped, 137, func(v *store.Notice) { v.Alert.Reason = "oom" }), "shop-api di vm-2 mati karena kehabisan memori.\nhttps://myvm.example.com/vms/vm-2/containers/shop-api"},
		{"id", n(Stopped, 3, func(v *store.Notice) { v.Alert.Note = "back" }), "shop-api di vm-2 mati karena error (kode keluar 3). Docker sudah menjalankannya lagi.\nhttps://myvm.example.com/vms/vm-2/containers/shop-api"},
		{"en", n(Stopped, 3, func(v *store.Notice) { v.Alert.At = now.Add(-2 * time.Hour) }), "shop-api on vm-2 stopped with an error (exit code 3). This was 2 hours ago.\nhttps://myvm.example.com/vms/vm-2/containers/shop-api"},
		{"en", n(Stopped, 3, over(61*time.Minute)), "shop-api on vm-2 is running again after 1 hour.\nhttps://myvm.example.com/vms/vm-2/containers/shop-api"},
		{"id", n(Offline, 0), "vm-2 terputus. MyVM tidak lagi menerima data darinya.\nhttps://myvm.example.com/vms/vm-2"},
		{"id", n(Offline, 0, over(12*time.Minute)), "vm-2 terhubung lagi setelah 12 menit.\nhttps://myvm.example.com/vms/vm-2"},
		{"en", n(DiskHigh, 85.6), "Storage of vm-2 has reached 86%.\nhttps://myvm.example.com/vms/vm-2"},
	} {
		if got := e.compose(x.lang, []store.Notice{x.n}, now); got != x.want {
			t.Errorf("got  %q\nwant %q", got, x.want)
		}
	}
	many := e.compose("en", slicesRepeat(n(DiskHigh, 90), 13), now)
	if strings.Count(many, "Storage of vm-2") != atOnce || !strings.HasSuffix(many, "And 3 more.\nhttps://myvm.example.com/alerts") {
		t.Error(many)
	}
	// Every kind has a text of its own for both moments, in every language.
	for lang := range languages {
		seen := map[string]bool{}
		for _, kind := range []string{Stopped, Offline, DiskHigh, RAMHigh, CPUHigh, DockerDown} {
			for _, v := range []store.Notice{n(kind, 90), n(kind, 90, over(time.Minute))} {
				s := e.compose(lang, []store.Notice{v}, now)
				if seen[s] || strings.Contains(s, "%!") {
					t.Errorf("%s %s: %q", lang, kind, s)
				}
				seen[s] = true
			}
		}
	}
}

func slicesRepeat(n store.Notice, times int) (out []store.Notice) {
	for range times {
		out = append(out, n)
	}
	return out
}

func TestAnAverageNeedsTheWholeTime(t *testing.T) {
	start := time.Now()
	w, cpu := &window{}, func(s sample) float64 { return s.cpu }
	for i := range 60 {
		at := start.Add(time.Duration(i) * 10 * time.Second)
		w.add(sample{at: at, cpu: 95})
		w.add(sample{at: at, cpu: 1}) // the same measurement again counts once
		_, ok := w.average(at, 5*time.Minute, cpu)
		if want := i >= 27; ok != want {
			t.Fatalf("after %d s: %v", i*10, ok)
		}
	}
	end := start.Add(590 * time.Second)
	if v, _ := w.average(end, 5*time.Minute, cpu); v != 95 {
		t.Errorf("average = %v", v)
	}
	if _, ok := w.average(end.Add(time.Hour), 5*time.Minute, cpu); ok {
		t.Error("old measurements count")
	}
	for i := range 1000 {
		w.add(sample{at: end.Add(time.Duration(i) * 10 * time.Second)})
	}
	if len(w.samples) > 70 {
		t.Errorf("%d samples are kept", len(w.samples))
	}
}

func TestTelegramAnswersAreExplained(t *testing.T) {
	var status int
	var answer string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer s.Close()
	e := New(nil, nil, "", nil, func() {}, nil)
	e.web, e.telegram = s.Client(), s.URL
	for _, x := range []struct {
		status int
		answer string
		want   *Failure
	}{
		{200, `{"ok":true,"result":{}}`, nil},
		{401, `{"ok":false,"description":"Unauthorized"}`, &Failure{Why: "token", Final: true}},
		{404, `{"ok":false,"description":"Not Found"}`, &Failure{Why: "token", Final: true}},
		{400, `{"ok":false,"description":"Bad Request: chat not found"}`, &Failure{Why: "chat", Final: true}},
		{403, `{"ok":false,"description":"Forbidden: bot was blocked by the user"}`, &Failure{Why: "blocked", Final: true}},
		{429, `{"ok":false,"description":"Too Many Requests","parameters":{"retry_after":30}}`, &Failure{Why: "busy", After: 30 * time.Second}},
		{502, `<html>`, &Failure{Why: "busy"}},
	} {
		status, answer = x.status, x.answer
		got := e.toTelegram(context.Background(), "t", "sendMessage", map[string]any{}, nil)
		if (got == nil) != (x.want == nil) || got != nil && *got != *x.want {
			t.Errorf("%d: %+v", x.status, got)
		}
	}
	s.Close()
	if got := e.toTelegram(context.Background(), "t", "sendMessage", map[string]any{}, nil); got == nil || got.Why != "unreachable" || got.Final {
		t.Errorf("no connection: %+v", got)
	}
}
