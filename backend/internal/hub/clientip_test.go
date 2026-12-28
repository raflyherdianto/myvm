package hub

import (
	"context"
	"net/http/httptest"
	"testing"
)

func TestVisitorAddressComesOnlyFromTrustedProxies(t *testing.T) {
	lookup := func(_ context.Context, host string) ([]string, error) {
		if host == "myvm-frontend" {
			return []string{"172.18.0.5"}, nil
		}
		return nil, context.DeadlineExceeded
	}
	cases := []struct {
		name, peer, cf, forwarded, want string
	}{
		{"through Cloudflare", "172.18.0.5:4000", "203.0.113.9", "172.18.0.9", "203.0.113.9"},
		{"through Cloudflare, IPv6", "172.18.0.5:4000", "2001:db8::1", "", "2001:db8::1"},
		{"trusted range", "10.9.1.2:4000", "203.0.113.9", "", "203.0.113.9"},
		{"local network, no Cloudflare", "172.18.0.5:4000", "", "6.6.6.6, 192.168.1.7", "192.168.1.7"},
		{"stranger pretends", "172.18.0.77:4000", "1.2.3.4", "1.2.3.4", "172.18.0.77"},
		{"trusted proxy, broken header", "172.18.0.5:4000", "nonsense", "", "172.18.0.5"},
		{"no proxy", "198.51.100.3:4000", "", "", "198.51.100.3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newProxies([]string{"myvm-frontend", "gone.example", "10.9.0.0/16"}, lookup)
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = c.peer
			if c.cf != "" {
				r.Header.Set("CF-Connecting-IP", c.cf)
			}
			if c.forwarded != "" {
				r.Header.Set("X-Forwarded-For", c.forwarded)
			}
			if got := p.visitor(r).String(); got != c.want {
				t.Errorf("visitor = %s, want %s", got, c.want)
			}
		})
	}
}

func TestLabelNamesBrowserAndSystem(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36":                         "Chrome, Windows",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0":           "Edge, Windows",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.5 Mobile/15E148 Safari/604.1": "Safari, iPhone",
		"Mozilla/5.0 (Linux; Android 16; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36":                   "Chrome, Android",
		"Mozilla/5.0 (X11; Linux x86_64; rv:146.0) Gecko/20100101 Firefox/146.0":                                                                  "Firefox, Linux",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Safari/605.1.15":                   "Safari, macOS",
		"curl/8.9": "Unknown browser",
		"":         "Unknown browser",
	} {
		if got := label(ua); got != want {
			t.Errorf("label(%q) = %q, want %q", ua, got, want)
		}
	}
}
