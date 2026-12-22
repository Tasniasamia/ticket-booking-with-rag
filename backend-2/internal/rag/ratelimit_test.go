package rag

import (
	"testing"
	"time"
)

func TestRateLimiterSlidingWindow(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	l := NewRateLimiter(2, time.Minute)
	l.now = func() time.Time { return now }

	if ok, _ := l.Allow("1.2.3.4"); !ok {
		t.Fatal("first request should be allowed")
	}
	if ok, _ := l.Allow("1.2.3.4"); !ok {
		t.Fatal("second request should be allowed")
	}
	ok, retry := l.Allow("1.2.3.4")
	if ok {
		t.Fatal("third request should be blocked")
	}
	if retry <= 0 || retry > time.Minute {
		t.Fatalf("unexpected retry duration: %v", retry)
	}
	if ok, _ := l.Allow("5.6.7.8"); !ok {
		t.Fatal("a different IP should still be allowed")
	}

	now = now.Add(61 * time.Second)
	if ok, _ := l.Allow("1.2.3.4"); !ok {
		t.Fatal("request after window should be allowed")
	}
}

func TestRateLimiterDisabled(t *testing.T) {
	l := NewRateLimiter(0, time.Minute)
	for i := 0; i < 5; i++ {
		if ok, _ := l.Allow("ip"); !ok {
			t.Fatal("limit 0 should disable limiting")
		}
	}
	var nilLimiter *RateLimiter
	if ok, _ := nilLimiter.Allow("ip"); !ok {
		t.Fatal("nil limiter should allow")
	}
}
