package main

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	trustedProxiesEnv = "RATE_LIMIT_TRUSTED_PROXIES"
	maxRateLimitKeys  = 10000
)

type ipBucket struct {
	tokens float64
	last   time.Time
}

// ipRateLimiter enforces a per-client-IP token bucket for HTTP handlers.
type ipRateLimiter struct {
	mu             sync.Mutex
	ratePerSec     float64
	burst          float64
	trustedProxies []netip.Prefix
	buckets        map[string]*ipBucket
	lastPrune      time.Time
}

func newIPRateLimiter(ratePerSec, burst float64, trustedProxies []netip.Prefix) *ipRateLimiter {
	return &ipRateLimiter{
		ratePerSec:     ratePerSec,
		burst:          burst,
		trustedProxies: trustedProxies,
		buckets:        make(map[string]*ipBucket),
		lastPrune:      time.Now(),
	}
}

func parseTrustedProxies(raw string) []netip.Prefix {
	var out []netip.Prefix
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(p); err == nil {
			out = append(out, prefix)
			continue
		}
		if addr, err := netip.ParseAddr(p); err == nil {
			out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
		}
	}
	return out
}

func (l *ipRateLimiter) isTrusted(addr netip.Addr) bool {
	for _, prefix := range l.trustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func (l *ipRateLimiter) clientKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	remoteAddr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return host
	}
	if !l.isTrusted(remoteAddr) {
		return remoteAddr.String()
	}

	// Walk X-Forwarded-For from right to left and return the first untrusted IP.
	xff := r.Header.Get("X-Forwarded-For")
	if xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			candidate, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
			if err != nil {
				continue
			}
			if !l.isTrusted(candidate) {
				return candidate.String()
			}
		}
	}
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		if addr, err := netip.ParseAddr(realIP); err == nil && !l.isTrusted(addr) {
			return addr.String()
		}
	}
	return remoteAddr.String()
}

func (l *ipRateLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastPrune) > 5*time.Minute || len(l.buckets) > maxRateLimitKeys {
		cutoff := now.Add(-10 * time.Minute)
		for k, b := range l.buckets {
			if b.last.Before(cutoff) {
				delete(l.buckets, k)
			}
		}
		l.lastPrune = now
	}

	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= maxRateLimitKeys {
			return false
		}
		b = &ipBucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	} else {
		elapsed := now.Sub(b.last).Seconds()
		b.last = now
		if elapsed > 0 {
			b.tokens += elapsed * l.ratePerSec
			if b.tokens > l.burst {
				b.tokens = l.burst
			}
		}
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (l *ipRateLimiter) wrap(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodOptions && !l.allow(l.clientKey(r), time.Now()) {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		next(w, r)
	}
}
