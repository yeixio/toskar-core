package hfclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// The daily store build failed outright on one 429 (#1529); with Retries it
// waits as asked and carries on, and sends the token when it has one.
func TestGetWaitsOutRateLimit(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer hf_test" {
			t.Errorf("Authorization = %q", got)
		}
		if calls.Add(1) <= 2 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	c := New()
	c.BaseURL = srv.URL
	c.Token = "hf_test"
	c.Retries = 3
	if _, err := c.Search(context.Background(), "qwen", 5); err != nil {
		t.Fatalf("Search: %v", err)
	}
	if n := calls.Load(); n != 3 {
		t.Fatalf("calls = %d, want 3", n)
	}
}

// Without retries (the app, where a person waits) a 429 is an error at once.
func TestGetNoRetriesByDefault(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "" {
			t.Error("sent a token it doesn't have")
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := New()
	c.BaseURL = srv.URL
	if _, err := c.Search(context.Background(), "qwen", 5); err == nil {
		t.Fatal("want an error")
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("calls = %d, want 1", n)
	}
}

func TestRetryWait(t *testing.T) {
	for _, tc := range []struct {
		after string
		try   int
		want  time.Duration
	}{
		{"", 0, 5 * time.Second},
		{"", 2, 20 * time.Second},
		{"", 10, maxRetryWait},
		{"7", 0, 7 * time.Second},
		{"9999", 0, maxRetryWait},
	} {
		if got := retryWait(tc.after, tc.try); got != tc.want {
			t.Errorf("retryWait(%q, %d) = %v, want %v", tc.after, tc.try, got, tc.want)
		}
	}
}
