package hub

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// proxies knows which neighbours may tell the hub the address of a visitor. Anyone else can
// write the same headers, so their word is ignored.
type proxies struct {
	ranges []netip.Prefix
	hosts  []string
	lookup func(context.Context, string) ([]string, error)

	mu      sync.Mutex
	known   map[netip.Addr]bool
	checked time.Time
}

func newProxies(trusted []string, lookup func(context.Context, string) ([]string, error)) *proxies {
	p := &proxies{lookup: lookup}
	for _, t := range trusted {
		if r, err := netip.ParsePrefix(t); err == nil {
			p.ranges = append(p.ranges, r.Masked())
		} else if a, err := netip.ParseAddr(t); err == nil {
			p.ranges = append(p.ranges, netip.PrefixFrom(a, a.BitLen()))
		} else {
			p.hosts = append(p.hosts, t)
		}
	}
	return p
}

func (p *proxies) trusts(ctx context.Context, a netip.Addr) bool {
	for _, r := range p.ranges {
		if r.Contains(a) {
			return true
		}
	}
	if len(p.hosts) == 0 {
		return false
	}
	// Containers get a new address when they are created again, so names are looked up again
	// every few seconds.
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.checked) > 10*time.Second {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		p.known, p.checked = map[netip.Addr]bool{}, time.Now()
		for _, h := range p.hosts {
			addrs, _ := p.lookup(ctx, h)
			for _, s := range addrs {
				if a, err := netip.ParseAddr(s); err == nil {
					p.known[a.Unmap()] = true
				}
			}
		}
	}
	return p.known[a]
}

func (p *proxies) visitor(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.IPv4Unspecified()
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return netip.IPv4Unspecified()
	}
	peer = peer.Unmap()
	if !p.trusts(r.Context(), peer) {
		return peer
	}
	if a, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))); err == nil {
		return a.Unmap()
	}
	// Without Cloudflare, the last address is the one our own proxy added.
	chain := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	if a, err := netip.ParseAddr(strings.TrimSpace(chain[len(chain)-1])); err == nil {
		return a.Unmap()
	}
	return peer
}

// label turns a User-Agent into words for the audit log. It is a hint, not proof.
func label(ua string) string {
	first := func(pairs ...[2]string) string {
		for _, p := range pairs {
			if strings.Contains(ua, p[0]) {
				return p[1]
			}
		}
		return ""
	}
	browser := first([2]string{"Edg", "Edge"}, [2]string{"OPR/", "Opera"}, [2]string{"SamsungBrowser", "Samsung Internet"},
		[2]string{"Firefox/", "Firefox"}, [2]string{"FxiOS", "Firefox"}, [2]string{"CriOS", "Chrome"}, [2]string{"Chrome/", "Chrome"}, [2]string{"Safari/", "Safari"})
	system := first([2]string{"iPhone", "iPhone"}, [2]string{"iPad", "iPad"}, [2]string{"Android", "Android"}, [2]string{"Windows", "Windows"},
		[2]string{"Mac OS X", "macOS"}, [2]string{"CrOS", "ChromeOS"}, [2]string{"Linux", "Linux"})
	if browser == "" || system == "" {
		return "Unknown browser"
	}
	return browser + ", " + system
}
