package stringbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestOSIsSentWhereverASessionIsMade: a create, a preset and each quick action send the OS the
// caller names, and send none when it is unset, so the API's default stands.
func TestOSIsSentWhereverASessionIsMade(t *testing.T) {
	f, c := newFake(t)
	f.handle("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, fixture(t, "session.json"))
	})
	f.handle("PUT /v1/presets/{name}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, []byte(`{"name":"mac","version":1,"config":{"os":"macos"},"createdAt":"2026-12-05T16:00:00Z"}`))
	})
	for _, route := range []string{"screenshot", "pdf", "content"} {
		f.handle("POST /v1/"+route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("x"))
		})
	}
	ctx := context.Background()
	sent := func(what string, err error, want string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if got := string(f.last().Body); got != want {
			t.Errorf("%s sent %s, want %s", what, got, want)
		}
	}

	_, err := c.Sessions.Create(ctx, &SessionCreateParams{OS: OSMacOS})
	sent("create", err, `{"os":"macos"}`)
	_, err = c.Sessions.Create(ctx, &SessionCreateParams{})
	sent("create with no OS", err, `{}`)

	preset, err := c.Presets.Publish(ctx, "mac", &SessionCreateParams{OS: OSMacOS})
	sent("preset", err, `{"config":{"os":"macos"}}`)
	if preset.Config.OS != OSMacOS {
		t.Errorf("preset OS = %q", preset.Config.OS)
	}

	const page = "https://example.com/"
	_, err = c.Screenshot(ctx, &ScreenshotParams{URL: page, OS: OSMacOS})
	sent("screenshot", err, `{"url":"https://example.com/","os":"macos"}`)
	_, err = c.PDF(ctx, &PDFParams{URL: page, OS: OSMacOS})
	sent("pdf", err, `{"url":"https://example.com/","os":"macos"}`)
	_, err = c.Content(ctx, &ContentParams{URL: page, OS: OSMacOS})
	sent("content", err, `{"url":"https://example.com/","os":"macos"}`)
}

// TestSessionReportsItsOS: a create's answer, a read and a list's row each carry the session's
// OS, and a session with none recorded still decodes, with OS empty.
func TestSessionReportsItsOS(t *testing.T) {
	f, c := newFake(t)
	var base map[string]any
	if err := json.Unmarshal(fixture(t, "session.json"), &base); err != nil {
		t.Fatal(err)
	}
	delete(base, "os")
	with := func(os string) []byte {
		s := map[string]any{}
		for k, v := range base {
			s[k] = v
		}
		if os != "" {
			s["os"] = os
		}
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	read := "windows"
	f.handle("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, with("macos"))
	})
	f.handle("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, with(read))
	})
	f.handle("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []byte(fmt.Sprintf(`{"sessions":[%s],"nextCursor":null}`, with("macos"))))
	})
	ctx := context.Background()

	// A create that names no OS reads which one it was given.
	created, err := c.Sessions.Create(ctx, &SessionCreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if created.OS != OSMacOS {
		t.Errorf("create's answer: OS = %q, want %q", created.OS, OSMacOS)
	}
	got, err := c.Sessions.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.OS != OSWindows {
		t.Errorf("read: OS = %q, want %q", got.OS, OSWindows)
	}
	page, err := c.Sessions.ListPage(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].OS != OSMacOS {
		t.Errorf("list row: %+v", page.Items)
	}

	read = ""
	bare, err := c.Sessions.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("a session with no OS recorded: %v", err)
	}
	if bare.ID != created.ID || bare.OS != "" {
		t.Errorf("a session with no OS recorded: ID = %q, OS = %q", bare.ID, bare.OS)
	}
}

func TestCreateSendsTheAPIsForm(t *testing.T) {
	f, c := newFake(t)
	f.handle("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, fixture(t, "session.json"))
	})
	s, err := c.Sessions.Create(context.Background(), &SessionCreateParams{
		OS:          OSWindows,
		Timeout:     new(90 * time.Minute),
		SolveBudget: new(1500 * time.Millisecond),
		Queue:       new(time.Duration(0)),
		KeepAlive:   new(true),
		PauseDelay:  new(5 * time.Minute),
		Size:        SizeLarge,
		Idle:        IdleOff,
		ByteCap:     new(int64(500_000_000)),
		Proxy:       &Proxy{Type: ProxyResidential, Country: "US", State: "CA", City: "Fresno"},
		Labels:      map[string]string{"task": "trial"},
	}, WithIdempotencyKey("my-key"))
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(f.last().Body, &body); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"os":          "windows",
		"timeout":     "1h30m",
		"solveBudget": "1s500ms",
		"queue":       "0s",
		"keepAlive":   true,
		"pauseDelay":  "5m",
		"size":        "large",
		"idle":        "off",
		"byteCap":     float64(500_000_000),
		"proxy":       map[string]any{"type": "residential", "country": "US", "state": "CA", "city": "Fresno"},
		"labels":      map[string]any{"task": "trial"},
	}
	if got, w := fmt.Sprint(body), fmt.Sprint(want); got != w {
		t.Errorf("body\n got %s\nwant %s", got, w)
	}
	if k := f.last().Header.Get("Idempotency-Key"); k != "my-key" {
		t.Errorf("Idempotency-Key = %q", k)
	}

	if s.ID != "iad_3fj0ke6pz5yc8mv1d9qa2wnbt7" || s.State != StateActive || !strings.HasPrefix(s.CDPURL, "wss://") {
		t.Errorf("session = %+v", s)
	}
	if s.Timeout != time.Hour || !s.Idle.Off() || s.SolveBudget != 35*time.Second {
		t.Errorf("durations: timeout %s idle %s budget %s", s.Timeout, s.Idle, s.SolveBudget)
	}
	if s.KeyID != 42 {
		t.Errorf("keyId = %d", s.KeyID)
	}
	if !s.KeepAlive || s.PauseDelay != 5*time.Minute {
		t.Errorf("keepAlive %v, pause delay %s", s.KeepAlive, s.PauseDelay)
	}
	if s.Size != SizeLarge {
		t.Errorf("size = %q", s.Size)
	}
}

func TestCreateWithNoParamsSendsAnEmptyObject(t *testing.T) {
	f, c := newFake(t)
	f.handle("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, fixture(t, "session.json"))
	})
	if _, err := c.Sessions.Create(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if got := string(f.last().Body); got != "{}" {
		t.Errorf("body = %s", got)
	}
}

func TestCreateRefusesADurationTheAPICannotTake(t *testing.T) {
	_, c := newFake(t)
	_, err := c.Sessions.Create(context.Background(), &SessionCreateParams{Timeout: new(1500 * time.Microsecond)})
	if err == nil || !strings.Contains(err.Error(), "millisecond") {
		t.Fatalf("err = %v", err)
	}
}

func TestEndedSessionDecodes(t *testing.T) {
	var s Session
	if err := json.Unmarshal(fixture(t, "session_ended.json"), &s); err != nil {
		t.Fatal(err)
	}
	if s.EndReason != EndReasonClientClosed || s.EndedAt == nil || s.Grace != 5*time.Second || s.Idle.Duration() != 5*time.Minute {
		t.Errorf("session = %+v", s)
	}
	out, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"timeout":"10m"`) || !strings.Contains(string(out), `"idle":"5m"`) || strings.Contains(string(out), "cdpUrl") {
		t.Errorf("marshalled session = %s", out)
	}
}

func TestListIteratesPagesLazily(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		cursor := r.URL.Query().Get("cursor")
		next := map[string]string{"": `"p2"`, "p2": `"p3"`, "p3": "null"}[cursor]
		var s map[string]any
		_ = json.Unmarshal(fixture(t, "session.json"), &s)
		s["id"] = "iad_" + cursor
		b, _ := json.Marshal(s)
		writeJSON(w, 200, []byte(fmt.Sprintf(`{"sessions":[%s,%s],"nextCursor":%s}`, b, b, next)))
	})
	n := 0
	for s, err := range c.Sessions.List(context.Background(), &SessionListParams{State: []SessionState{StateActive, StatePaused}, KeyID: 7, Labels: map[string]string{"task": "trial"}, Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		if s.ID == "" {
			t.Fatal("empty session")
		}
		n++
	}
	if n != 6 {
		t.Errorf("iterated %d sessions, want 6", n)
	}
	q := f.requests()[0].Query
	if q["state"][0] != "active,paused" || q["keyId"][0] != "7" || q["labels.task"][0] != "trial" || q["limit"][0] != "2" {
		t.Errorf("query = %v", q)
	}

	before := len(f.requests())
	for range c.Sessions.List(context.Background(), nil) {
		break
	}
	if got := len(f.requests()) - before; got != 1 {
		t.Errorf("breaking after one item fetched %d pages, want 1", got)
	}
}

func TestListCanBeRangedTwice(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		s := string(fixture(t, "session.json"))
		if r.URL.Query().Get("cursor") == "" {
			writeJSON(w, 200, []byte(`{"sessions":[`+s+`],"nextCursor":"p2"}`))
			return
		}
		writeJSON(w, 200, []byte(`{"sessions":[`+s+`],"nextCursor":null}`))
	})
	seq := c.Sessions.List(context.Background(), nil)
	for round := range 2 {
		n := 0
		for _, err := range seq {
			if err != nil {
				t.Fatal(err)
			}
			n++
		}
		if n != 2 {
			t.Errorf("round %d read %d sessions, want 2", round, n)
		}
	}
}

func TestListStopsOnAnError(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, 401, `{"type":"x","title":"Unauthorized","status":401,"code":"key_unknown","retryable":false}`)
	})
	var errs int
	for _, err := range c.Sessions.List(context.Background(), nil) {
		if err != nil {
			errs++
		}
	}
	if errs != 1 {
		t.Errorf("%d errors yielded, want 1", errs)
	}
}

func TestWaitForEnd(t *testing.T) {
	f, c := newFake(t)
	var calls atomic.Int32
	f.handle("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			writeJSON(w, 200, fixture(t, "session.json"))
			return
		}
		writeJSON(w, 200, fixture(t, "session_ended.json"))
	})
	s, err := c.Sessions.WaitForEnd(context.Background(), "iad_x", &WaitParams{PollInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if s.State != StateEnded || s.EndReason != EndReasonClientClosed || s.KeyID != 42 {
		t.Errorf("session = %+v", s)
	}
}

func TestWaitForEndTimesOut(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, fixture(t, "session.json"))
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := c.Sessions.WaitForEnd(ctx, "iad_x", &WaitParams{PollInterval: time.Millisecond})
	if !errors.Is(err, ErrWaitTimeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestEndSendsDelete(t *testing.T) {
	f, c := newFake(t)
	f.handle("DELETE /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	if err := c.Sessions.End(context.Background(), "iad_x"); err != nil {
		t.Fatal(err)
	}
	if f.last().Path != "/v1/sessions/iad_x" {
		t.Errorf("path = %s", f.last().Path)
	}
}

func TestConnectURL(t *testing.T) {
	t.Setenv(envBaseURL, "") // the examples' API double sets it for the whole test binary
	c, err := NewClient(WithAPIKey(testKey))
	if err != nil {
		t.Fatal(err)
	}
	u, err := c.Sessions.ConnectURL(&SessionCreateParams{
		OS:         OSMacOS,
		Proxy:      &Proxy{Type: ProxyResidential, Country: "DE"},
		Timeout:    new(10 * time.Minute),
		Idle:       IdleOff,
		KeepAlive:  new(true),
		PauseDelay: new(5 * time.Minute),
		Size:       SizeLarge,
		ByteCap:    new(int64(500_000_000)),
		Extensions: []string{"ext_a", "ext_b"},
	}, IncludeKey())
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := url.Parse(u)
	if parsed.Scheme != "wss" || parsed.Host != "browser.usestring.ai" || parsed.Path != "/v1/connect" {
		t.Errorf("url = %s", u)
	}
	q := parsed.Query()
	for k, want := range map[string]string{"key": testKey, "os": "macos", "proxy": "residential", "country": "DE", "timeout": "10m", "idle": "off", "keepAlive": "true", "pauseDelay": "5m", "size": "large", "byteCap": "500000000", "extensions": "ext_a,ext_b"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}

	u, err = c.Sessions.ConnectURL(nil)
	if err != nil || strings.Contains(u, "key=") {
		t.Errorf("ConnectURL(nil) = %s, %v", u, err)
	}
	u, err = c.Sessions.ConnectURL(&SessionCreateParams{
		Record:           new(true),
		WebMCP:           new(true),
		Takeover:         new(true),
		TakeoverConflict: TakeoverConflictFail,
		Queue:            new(5 * time.Second),
		Capture:          []CaptureStream{CaptureNetwork, CaptureConsole},
		Viewport:         &Viewport{Width: 1280, Height: 720},
		Labels:           map[string]string{"task": "trial"},
	})
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ = url.Parse(u)
	q = parsed.Query()
	for k, want := range map[string]string{
		"record": "true", "webMcp": "true", "takeover": "true", "takeoverConflict": "fail", "queue": "5s",
		"capture": "network,console", "viewport": "1280x720", "labels.task": "trial",
	} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	if _, err := c.Sessions.ConnectURL(&SessionCreateParams{Build: "b-1"}); err == nil {
		t.Error("a setting the URL cannot carry was dropped silently")
	}
	if _, err := c.Sessions.ConnectURL(&SessionCreateParams{Proxy: &Proxy{Type: ProxyCustom, URL: "http://u:p@h:1"}}); err == nil {
		t.Error("a custom proxy URL was put in a URL")
	}
	strict := true
	if _, err := c.Sessions.ConnectURL(&SessionCreateParams{Proxy: &Proxy{Type: ProxyDatacenter, StrictGeo: &strict}}); err == nil {
		t.Error("Proxy.StrictGeo, which the URL cannot carry, was dropped silently")
	}
	u, err = c.Sessions.ConnectURL(&SessionCreateParams{Proxy: &Proxy{Type: ProxyResidential, Country: "US", State: "CA", City: "Fresno"}})
	if err != nil || !strings.Contains(u, "state=CA") || !strings.Contains(u, "city=Fresno") {
		t.Errorf("ConnectURL with a proxy state and city = %s, %v", u, err)
	}
}

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                                   "0s",
		500 * time.Millisecond:              "500ms",
		10 * time.Minute:                    "10m",
		90 * time.Minute:                    "1h30m",
		24 * time.Hour:                      "24h",
		61*time.Second + 5*time.Millisecond: "1m1s5ms",
	} {
		got, err := formatDuration("d", d)
		if err != nil || got != want {
			t.Errorf("formatDuration(%s) = %q, %v; want %q", d, got, err, want)
		}
	}
	if _, err := formatDuration("d", -time.Second); err == nil {
		t.Error("a negative duration was formatted")
	}
}
