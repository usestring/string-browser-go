package stringbrowser

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewClientNeedsAKey(t *testing.T) {
	t.Setenv(envAPIKey, "")
	if _, err := NewClient(); err == nil || !strings.Contains(err.Error(), envAPIKey) {
		t.Fatalf("err = %v, want one naming %s", err, envAPIKey)
	}
}

func TestNewClientReadsTheEnvironment(t *testing.T) {
	t.Setenv(envAPIKey, "from-env")
	t.Setenv(envBaseURL, "https://iad.browser.usestring.ai/v1/")
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if c.cfg.apiKey != "from-env" {
		t.Errorf("key not read from %s", envAPIKey)
	}
	if got := c.url("/sessions", nil); got != "https://iad.browser.usestring.ai/v1/sessions" {
		t.Errorf("url = %s", got)
	}
}

func TestNewClientRefusesABadBaseURL(t *testing.T) {
	if _, err := NewClient(WithAPIKey("k"), WithBaseURL("browser.usestring.ai")); err == nil {
		t.Fatal("a base URL without a scheme was accepted")
	}
}

func TestRequestsCarryKeyAndUserAgent(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, fixture(t, "session.json"))
	})
	if _, err := c.Sessions.Get(context.Background(), "iad_x", WithHeader("X-Trace", "1")); err != nil {
		t.Fatal(err)
	}
	h := f.last().Header
	if !strings.HasPrefix(h.Get("User-Agent"), "string-browser-go/"+Version) {
		t.Errorf("User-Agent = %q", h.Get("User-Agent"))
	}
	if h.Get("X-Trace") != "1" {
		t.Error("per-call header not sent")
	}
}

func TestErrorFromProblem(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, 404, `{"type":"https://docs.usestring.ai/string-browser/errors#error-not_found","title":"Not Found","status":404,"code":"not_found","detail":"no such session","retryable":false,"requestId":"req_9"}`)
	})
	_, err := c.Sessions.Get(context.Background(), "iad_x")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("errors.Is(err, ErrNotFound) = false for %v", err)
	}
	if errors.Is(err, ErrConflict) {
		t.Error("a 404 matched ErrConflict")
	}
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatal("not an *Error")
	}
	if apiErr.Code != CodeNotFound || apiErr.RequestID != "req_9" || apiErr.Detail != "no such session" {
		t.Errorf("error = %+v", apiErr)
	}
	if want := "stringbrowser: 404 not_found: no such session [request req_9]"; err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
	if len(f.requests()) != 1 {
		t.Errorf("a 404 was retried: %d requests", len(f.requests()))
	}
}

func TestErrorWithoutProblemBody(t *testing.T) {
	f, c := newFake(t)
	f.handle("DELETE /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "<html>bad gateway</html>")
	})
	err := c.Sessions.End(context.Background(), "iad_x", WithMaxRetries(0))
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Status != 502 || apiErr.Code != "" {
		t.Fatalf("err = %#v", err)
	}
	if !errors.Is(err, ErrInternalServer) {
		t.Error("a 502 did not match ErrInternalServer")
	}
}

func TestRetriesARetryableProblemAfterItsDelay(t *testing.T) {
	f, c := newFake(t)
	var n atomic.Int32
	f.handle("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			writeProblem(w, 503, `{"type":"x","title":"Service Unavailable","status":503,"code":"no_capacity","retryable":true,"retryAfterMs":20}`)
			return
		}
		writeJSON(w, 201, fixture(t, "session.json"))
	})
	start := time.Now()
	if _, err := c.Sessions.Create(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 20*time.Millisecond {
		t.Error("retried before retryAfterMs")
	}
	reqs := f.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests, want 2", len(reqs))
	}
	k1, k2 := reqs[0].Header.Get("Idempotency-Key"), reqs[1].Header.Get("Idempotency-Key")
	if k1 == "" || k1 != k2 {
		t.Errorf("idempotency keys %q and %q: want one key, the same on the retry", k1, k2)
	}
}

func TestDoesNotRetryANonRetryableProblem(t *testing.T) {
	f, c := newFake(t)
	f.handle("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, 503, `{"type":"x","title":"Service Unavailable","status":503,"code":"recording_unavailable","retryable":false}`)
	})
	_, err := c.Sessions.Create(context.Background(), nil)
	if !errors.Is(err, ErrInternalServer) {
		t.Fatalf("err = %v", err)
	}
	if len(f.requests()) != 1 {
		t.Errorf("%d requests, want 1", len(f.requests()))
	}
}

func TestRetryAfterHeaderAndRetryLimit(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	_, err := c.Sessions.Get(context.Background(), "iad_x", WithMaxRetries(3))
	if !errors.Is(err, ErrRateLimit) {
		t.Fatalf("err = %v", err)
	}
	if got := len(f.requests()); got != 4 {
		t.Errorf("%d requests, want 1 + 3 retries", got)
	}
}

func TestALongServerDelayIsNotWaitedFor(t *testing.T) {
	f, c := newFake(t)
	f.handle("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, 429, `{"type":"x","title":"t","status":429,"code":"concurrency_limit","retryable":true,"retryAfterMs":120000}`)
	})
	_, err := c.Sessions.Create(context.Background(), nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.RetryAfter != 2*time.Minute {
		t.Fatalf("err = %v", err)
	}
	if len(f.requests()) != 1 {
		t.Errorf("waited for a two-minute delay: %d requests", len(f.requests()))
	}
}

func TestConnectionFailuresRetryOnlyIdempotentCalls(t *testing.T) {
	var conns atomic.Int32
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			conn.Close() // no answer at all
		}
	}()
	c, err := NewClient(WithAPIKey(testKey), WithBaseURL("http://"+ln.Addr().String()+"/v1"), WithMaxRetries(2))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Sessions.Get(context.Background(), "iad_x"); err == nil {
		t.Fatal("no error from a server that never answers")
	}
	if got := conns.Load(); got != 3 {
		t.Errorf("GET made %d connections, want 3", got)
	}
	conns.Store(0)
	if _, err := c.Usage.Alerts.Create(context.Background(), &UsageAlertCreateParams{Name: "a", Period: AlertDaily, Thresholds: []AlertThreshold{ThresholdAmount(1)}}); err == nil {
		t.Fatal("no error")
	}
	if got := conns.Load(); got != 1 {
		t.Errorf("a POST without an idempotency key made %d connections, want 1", got)
	}
}

func TestRequestTimeoutBoundsEachAttempt(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	_, err := c.Sessions.Get(context.Background(), "iad_x", WithRequestTimeout(30*time.Millisecond), WithMaxRetries(1))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
	if got := len(f.requests()); got != 2 {
		t.Errorf("%d attempts, want 2", got)
	}
}

func TestContextEndsTheCall(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := c.Sessions.Get(ctx, "iad_x", WithMaxRetries(100))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if !strings.HasPrefix(err.Error(), "stringbrowser: GET /sessions/iad_x: ") {
		t.Errorf("err = %q, want it to name the call", err)
	}
}

func TestRetryableDecisions(t *testing.T) {
	for _, tc := range []struct {
		name       string
		err        *Error
		idempotent bool
		want       bool
	}{
		{"retryable problem", &Error{Status: 409, Code: CodeFileInProgress, Retryable: true}, false, true},
		{"non-retryable problem on 503", &Error{Status: 503, Code: CodeRecordingUnavailable}, true, false},
		{"bare 429 idempotent", &Error{Status: 429}, true, true},
		{"bare 429 not idempotent", &Error{Status: 429}, false, false},
		{"bare 503 not idempotent", &Error{Status: 503}, false, false},
		{"bare 500 idempotent", &Error{Status: 500}, true, true},
		{"bare 500 not idempotent", &Error{Status: 500}, false, false},
		{"bare 408 idempotent", &Error{Status: 408}, true, true},
		{"bare 400", &Error{Status: 400}, true, false},
	} {
		got, _ := retryable(tc.err, tc.idempotent, 0)
		if got != tc.want {
			t.Errorf("%s: retry = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestBackoffStaysWithinBounds(t *testing.T) {
	for attempt := range 10 {
		_, d := retryable(nil, true, attempt)
		if d <= 0 || d > retryCap {
			t.Errorf("attempt %d: delay %s", attempt, d)
		}
	}
}

func TestPathParamsAreEscapedOnce(t *testing.T) {
	f, c := newFake(t)
	var gotRaw, gotID string
	f.handle("GET /v1/extensions/{id}", func(w http.ResponseWriter, r *http.Request) {
		gotRaw, gotID = r.URL.EscapedPath(), r.PathValue("id")
		writeJSON(w, 200, fixture(t, "extension.json"))
	})
	if _, err := c.Extensions.Get(t.Context(), "a b/c"); err != nil {
		t.Fatal(err)
	}
	if gotRaw != "/v1/extensions/a%20b%2Fc" || gotID != "a b/c" {
		t.Errorf("server saw path %q, id %q", gotRaw, gotID)
	}
}

func TestEmptyIDIsRefusedBeforeSending(t *testing.T) {
	f, c := newFake(t)
	for name, call := range map[string]func() error{
		"Sessions.Get":   func() error { _, err := c.Sessions.Get(t.Context(), ""); return err },
		"Sessions.End":   func() error { return c.Sessions.End(t.Context(), "") },
		"Links.End":      func() error { return c.Sessions.Links.End(t.Context(), "iad_x", "") },
		"Presets.Delete": func() error { return c.Presets.Delete(t.Context(), "") },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "an id is empty") {
			t.Errorf("%s: err = %v, want an empty-id error", name, err)
		}
	}
	if n := len(f.requests()); n != 0 {
		t.Errorf("%d requests reached the server", n)
	}
}
