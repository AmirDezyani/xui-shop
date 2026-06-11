package api

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// loginLimiter throttles failed logins per client IP: after `max`
// failures inside `window`, further attempts are rejected until the
// oldest failure ages out. Success clears the IP's slate. Keyed on
// RemoteAddr's host — deliberately NOT X-Forwarded-For, which an
// attacker controls; behind a reverse proxy all clients share one
// bucket, which is an acceptable lockout trade-off for a
// single-operator tool.
type loginLimiter struct {
	mu     sync.Mutex
	window time.Duration
	max    int
	fails  map[string][]time.Time
	now    func() time.Time // test clock
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{
		window: 15 * time.Minute,
		max:    5,
		fails:  map[string][]time.Time{},
		now:    time.Now,
	}
}

// allowed reports whether ip may attempt a login now; when blocked it
// also returns how long until the next attempt is allowed.
func (l *loginLimiter) allowed(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	recent := l.prune(ip)
	if len(recent) < l.max {
		return true, 0
	}
	return false, recent[0].Add(l.window).Sub(l.now())
}

// fail records a failed attempt for ip.
func (l *loginLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[ip] = append(l.prune(ip), l.now())
	// Paranoia bound: a spray across many spoofed-source IPs must not
	// grow the map without limit. 4096 distinct failing IPs in one
	// window is already an attack; reset and let them retry.
	if len(l.fails) > 4096 {
		l.fails = map[string][]time.Time{}
	}
}

// success clears the slate for ip.
func (l *loginLimiter) success(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, ip)
}

// prune drops entries older than the window. Caller holds l.mu.
func (l *loginLimiter) prune(ip string) []time.Time {
	cutoff := l.now().Add(-l.window)
	kept := l.fails[ip][:0]
	for _, t := range l.fails[ip] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.fails, ip)
		return nil
	}
	l.fails[ip] = kept
	return kept
}

// clientIP extracts the host part of RemoteAddr.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
