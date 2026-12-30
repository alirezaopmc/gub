package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIPRateLimiterClientKeyAndLimit(t *testing.T) {
	trusted := parseTrustedProxies("172.16.0.0/12")
	limiter := newIPRateLimiter(1, 2, trusted)

	// Trusted proxy forwards real client IP; untrusted peer cannot spoof X-Forwarded-For.
	reqProxy := httptest.NewRequest(http.MethodPost, "/api/rooms/join", nil)
	reqProxy.RemoteAddr = "172.18.0.5:4321"
	reqProxy.Header.Set("X-Forwarded-For", "203.0.113.10, 172.18.0.2")
	if got := limiter.clientKey(reqProxy); got != "203.0.113.10" {
		t.Errorf("trusted proxy clientKey = %q, want 203.0.113.10", got)
	}

	reqSpoof := httptest.NewRequest(http.MethodPost, "/api/rooms/join", nil)
	reqSpoof.RemoteAddr = "198.51.100.7:9999"
	reqSpoof.Header.Set("X-Forwarded-For", "203.0.113.99")
	if got := limiter.clientKey(reqSpoof); got != "198.51.100.7" {
		t.Errorf("untrusted clientKey = %q, want 198.51.100.7", got)
	}

	now := time.Now()
	if !limiter.allow("1.2.3.4", now) || !limiter.allow("1.2.3.4", now) {
		t.Fatalf("first two burst requests should pass")
	}
	if limiter.allow("1.2.3.4", now) {
		t.Fatalf("third request without refill should be rate limited")
	}
	if !limiter.allow("1.2.3.4", now.Add(time.Second)) {
		t.Fatalf("request after 1s refill should pass")
	}

	handler := limiter.wrap(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	rec := httptest.NewRecorder()
	reqLimit := httptest.NewRequest(http.MethodPost, "/api/rooms/join", nil)
	reqLimit.RemoteAddr = "1.2.3.5:1234"
	handler(rec, reqLimit)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 on first wrapped request, got %d", rec.Code)
	}
	recBlocked := httptest.NewRecorder()
	reqBlocked := httptest.NewRequest(http.MethodPost, "/api/rooms/join", nil)
	reqBlocked.RemoteAddr = "1.2.3.4:1234"
	handler(recBlocked, reqBlocked)
	if recBlocked.Code != http.StatusTooManyRequests {
		t.Errorf("expected 429 on exhausted bucket, got %d", recBlocked.Code)
	}
}
