package stringbrowser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPauseResumeAndRotate(t *testing.T) {
	f, c := newFake(t)
	for _, verb := range []string{"pause", "resume", "rotate"} {
		f.handle("POST /v1/sessions/{id}/"+verb, func(w http.ResponseWriter, r *http.Request) {
			var s map[string]any
			_ = json.Unmarshal(fixture(t, "session.json"), &s)
			if verb == "pause" {
				s["state"], s["pausedAt"] = "paused", "2026-12-05T16:10:00Z"
			}
			b, _ := json.Marshal(s)
			writeJSON(w, 200, b)
		})
	}
	s, err := c.Sessions.Pause(t.Context(), "iad_x")
	if err != nil {
		t.Fatal(err)
	}
	if s.State != StatePaused || s.PausedAt == nil || s.WatchURL == "" || s.WatchURLExpiresAt.IsZero() {
		t.Errorf("paused session = %+v", s)
	}
	if r := f.last(); r.Path != "/v1/sessions/iad_x/pause" || len(r.Body) != 0 || r.Header.Get("Idempotency-Key") != "" {
		t.Errorf("pause request = %+v", r)
	}
	if s, err = c.Sessions.Resume(t.Context(), "iad_x"); err != nil || s.State != StateActive {
		t.Fatalf("Resume = %+v, %v", s, err)
	}
	if s, err = c.Sessions.Rotate(t.Context(), "iad_x"); err != nil || s.CDPURL == "" || s.WebDriverURL == "" {
		t.Fatalf("Rotate = %+v, %v", s, err)
	}
	if got := f.last().Path; got != "/v1/sessions/iad_x/rotate" {
		t.Errorf("rotate path = %s", got)
	}
}

func TestSessionReadsTheNewMembers(t *testing.T) {
	var s Session
	if err := json.Unmarshal(fixture(t, "session.json"), &s); err != nil {
		t.Fatal(err)
	}
	d := s.Diagnostics
	if d == nil || d.Build != "b-2026-12-04" || d.Tier != TierShared || d.Persona.Base != "windows-11" || d.DeviceID != "dev-123" {
		t.Errorf("diagnostics = %+v", d)
	}
	if s.Recorded != 9*time.Second || s.KeyID != 42 {
		t.Errorf("recorded %s, keyId %d", s.Recorded, s.KeyID)
	}
	if s.Proxy == nil || s.Proxy.Type != ProxyResidential || s.Proxy.Country != "US" {
		t.Errorf("proxy = %+v", s.Proxy)
	}
	var ended Session
	if err := json.Unmarshal(fixture(t, "session_ended.json"), &ended); err != nil {
		t.Fatal(err)
	}
	if ended.Outcome != OutcomeCompleted || ended.WatchURL != "" {
		t.Errorf("ended session = %+v", ended)
	}
}

func TestListSendsEveryFilter(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []byte(`{"sessions":[],"nextCursor":null}`))
	})
	after := time.Date(2026, 12, 1, 0, 0, 0, 123456000, time.UTC)
	_, err := c.Sessions.ListPage(t.Context(), &SessionListParams{
		State:         []SessionState{StateEnded},
		EndReason:     []EndReason{EndReasonTimeout, EndReasonIdleTimeout},
		Outcome:       OutcomeCompleted,
		Preset:        "checkout@3",
		CreatedAfter:  after,
		CreatedBefore: after.Add(24 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	q := f.last().Query
	for k, want := range map[string]string{
		"state": "ended", "endReason": "timeout,idle_timeout", "outcome": "completed", "preset": "checkout@3",
		"createdAfter": "2026-12-01T00:00:00.123456Z", "createdBefore": "2026-12-02T00:00:00.123456Z",
	} {
		if len(q[k]) != 1 || q[k][0] != want {
			t.Errorf("%s = %v, want %q", k, q[k], want)
		}
	}
}

func TestHandoffs(t *testing.T) {
	f, c := newFake(t)
	var reads atomic.Int32
	ended := bytes.Replace(fixture(t, "handoff.json"), []byte(`"pending"`), []byte(`"completed", "endedBy": "person", "endedAt": "2026-12-05T16:03:00Z", "feedback": "done"`), 1)
	f.handle("POST /v1/sessions/{id}/handoffs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, fixture(t, "handoff.json"))
	})
	f.handle("GET /v1/sessions/{id}/handoffs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []byte(`{"handoffs":[`+string(fixture(t, "handoff.json"))+`]}`))
	})
	f.handle("GET /v1/sessions/{id}/handoffs/{h}", func(w http.ResponseWriter, r *http.Request) {
		if reads.Add(1) < 3 {
			writeJSON(w, 200, fixture(t, "handoff.json"))
			return
		}
		writeJSON(w, 200, ended)
	})
	f.handle("POST /v1/sessions/{id}/handoffs/{h}/complete", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, ended)
	})
	f.handle("POST /v1/sessions/{id}/handoffs/{h}/cancel", func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, 409, `{"type":"x","title":"Conflict","status":409,"code":"handoff_ended","retryable":false}`)
	})

	h, err := c.Sessions.Handoffs.Create(t.Context(), "iad_x", &HandoffCreateParams{Message: "Sign in, then press Done", Timeout: new(15 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if h.State != HandoffPending || h.URL == "" || h.State.Ended() {
		t.Errorf("handoff = %+v", h)
	}
	if r := f.last(); string(r.Body) != `{"message":"Sign in, then press Done","timeout":"15m"}` || r.Header.Get("Idempotency-Key") == "" {
		t.Errorf("create request = %s, key %q", r.Body, r.Header.Get("Idempotency-Key"))
	}
	if _, err := c.Sessions.Handoffs.Create(t.Context(), "iad_x", nil); err == nil {
		t.Error("a handoff without a message was asked for")
	}
	list, err := c.Sessions.Handoffs.List(t.Context(), "iad_x")
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %v, %v", list, err)
	}
	done, err := c.Sessions.Handoffs.WaitForEnd(t.Context(), "iad_x", h.ID, &WaitParams{PollInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if done.State != HandoffCompleted || done.EndedBy != HandoffEndedByPerson || done.Feedback != "done" || done.EndedAt.IsZero() {
		t.Errorf("ended handoff = %+v", done)
	}
	if _, err := c.Sessions.Handoffs.Complete(t.Context(), "iad_x", h.ID, &HandoffCompleteParams{Feedback: "signed in"}); err != nil {
		t.Fatal(err)
	}
	if r := f.last(); r.Path != "/v1/sessions/iad_x/handoffs/"+h.ID+"/complete" || string(r.Body) != `{"feedback":"signed in"}` {
		t.Errorf("complete request = %s %s", r.Path, r.Body)
	}
	_, err = c.Sessions.Handoffs.Cancel(t.Context(), "iad_x", h.ID)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeHandoffEnded || !errors.Is(err, ErrConflict) {
		t.Errorf("Cancel err = %v", err)
	}
}

func TestQuickActions(t *testing.T) {
	f, c := newFake(t)
	f.handle("POST /v1/screenshot", func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "image/png")
		h.Set("String-Session-Id", "iad_y")
		h.Set("String-Page-Status", "404")
		h.Set("String-Page-Url", "https://example.com/missing")
		h.Set("String-Wait-Timed-Out", "true")
		h.Set("String-Truncated", "true")
		_, _ = w.Write([]byte("\x89PNG"))
	})
	f.handle("POST /v1/pdf", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF"))
	})
	f.handle("POST /v1/content", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Should-Retry", "false")
		writeProblem(w, 422, `{"type":"x","title":"Unprocessable","status":422,"code":"challenge_unsolved","retryable":false,"reason":"budget","challengeKind":"turnstile"}`)
	})

	shot, err := c.Screenshot(t.Context(), &ScreenshotParams{
		URL:      "https://example.com/missing",
		FullPage: new(true),
		Format:   ImagePNG,
		Timeout:  new(45 * time.Second),
		Queue:    new(time.Duration(0)),
		Proxy:    &Proxy{Type: ProxyResidential, Country: "DE"},
	}, WithIdempotencyKey("ignored"))
	if err != nil {
		t.Fatal(err)
	}
	if string(shot.Data) != "\x89PNG" || shot.ContentType != "image/png" || shot.SessionID != "iad_y" || shot.PageStatus != 404 ||
		shot.PageURL != "https://example.com/missing" || !shot.WaitTimedOut || !shot.Truncated {
		t.Errorf("screenshot = %+v", shot)
	}
	r := f.last()
	if got := string(r.Body); got != `{"url":"https://example.com/missing","format":"png","fullPage":true,"proxy":{"type":"residential","country":"DE"},"timeout":"45s","queue":"0s"}` {
		t.Errorf("screenshot body = %s", got)
	}
	if k := r.Header.Get("Idempotency-Key"); k != "" {
		t.Errorf("a quick action, which takes no Idempotency-Key, was sent %q", k)
	}

	pdf, err := c.PDF(t.Context(), &PDFParams{
		URL:    "https://example.com",
		Paper:  PaperA4,
		Margin: &PDFMargin{Top: "1cm", Bottom: "1cm"},
		Media:  MediaScreen,
	})
	if err != nil || string(pdf.Data) != "%PDF" {
		t.Fatalf("PDF = %+v, %v", pdf, err)
	}
	if got := string(f.last().Body); got != `{"url":"https://example.com","paper":"a4","margin":{"top":"1cm","bottom":"1cm"},"media":"screen"}` {
		t.Errorf("pdf body = %s", got)
	}
	if _, err := c.PDF(t.Context(), &PDFParams{URL: "https://example.com", Paper: PaperSize("210mm", "297mm")}); err != nil {
		t.Fatal(err)
	}
	if got := string(f.last().Body); got != `{"url":"https://example.com","paper":{"width":"210mm","height":"297mm"}}` {
		t.Errorf("pdf body with a size of its own = %s", got)
	}

	before := len(f.requests())
	_, err = c.Content(t.Context(), &ContentParams{URL: "https://example.com", Format: ContentHTML})
	var apiErr *Error
	if !errors.As(err, &apiErr) || !errors.Is(err, ErrUnprocessableEntity) {
		t.Fatalf("Content err = %v", err)
	}
	if apiErr.Code != CodeChallengeUnsolved || apiErr.Reason != "budget" || apiErr.ChallengeKind != "turnstile" {
		t.Errorf("error = %+v", apiErr)
	}
	if got := len(f.requests()) - before; got != 1 {
		t.Errorf("a refused action was sent %d times", got)
	}
	if _, err := c.Content(t.Context(), &ContentParams{}); err == nil {
		t.Error("an action without a URL was sent")
	}
}

func TestLimitsAndLabels(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/limits", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, fixture(t, "limits.json"))
	})
	f.handle("GET /v1/labels", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []byte(`{"labels":[{"name":"task","lastUsedAt":"2026-12-05T16:00:00Z"}]}`))
	})
	f.handle("GET /v1/labels/values", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []byte(`{"values":[{"value":"trial","lastUsedAt":"2026-12-05T16:00:00Z"}]}`))
	})
	l, err := c.Limits.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if l.MaxTimeout != 90*time.Minute || l.DefaultTimeout != time.Hour || l.ConcurrentSessions.Limit != 5 || l.ConcurrentSessions.Used != 2 || l.CreatesPerMinute.Remaining != 58 {
		t.Errorf("limits = %+v", l)
	}
	labels, err := c.Labels.List(t.Context(), &LabelListParams{Limit: 10})
	if err != nil || len(labels) != 1 || labels[0].Name != "task" || labels[0].LastUsedAt.IsZero() {
		t.Fatalf("Labels.List = %+v, %v", labels, err)
	}
	if f.last().Query["limit"][0] != "10" {
		t.Error("limit not sent")
	}
	values, err := c.Labels.ListValues(t.Context(), "team/a b", nil)
	if err != nil || len(values) != 1 || values[0].Value != "trial" {
		t.Fatalf("Labels.ListValues = %+v, %v", values, err)
	}
	if got := f.last().Query["name"]; len(got) != 1 || got[0] != "team/a b" {
		t.Errorf("name = %v", got)
	}
}

func TestCreateReportsConcurrency(t *testing.T) {
	f, c := newFake(t)
	var full atomic.Bool
	f.handle("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("String-Concurrency-Limit", "5")
		if full.Load() {
			w.Header().Set("String-Concurrency-Used", "5")
			w.Header().Set("String-Error", "concurrency_limit")
			w.Header().Set("X-Should-Retry", "true")
			writeProblem(w, 429, strings.Replace(string(fixture(t, "problem.json")), `"retryAfterMs": 1500`, `"retryAfterMs": 90000`, 1))
			return
		}
		w.Header().Set("String-Concurrency-Used", "3")
		w.Header().Set("Idempotent-Replayed", "true")
		writeJSON(w, 201, fixture(t, "session.json"))
	})
	var h http.Header
	if _, err := c.Sessions.Create(t.Context(), nil, WithResponseHeader(&h)); err != nil {
		t.Fatal(err)
	}
	if got, ok := ConcurrencyFrom(h); !ok || got != (Concurrency{Limit: 5, Used: 3}) || h.Get("Idempotent-Replayed") != "true" {
		t.Errorf("create headers = %v", h)
	}

	full.Store(true)
	_, err := c.Sessions.Create(t.Context(), &SessionCreateParams{Queue: new(time.Duration(0))})
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeConcurrencyLimit || !errors.Is(err, ErrRateLimit) {
		t.Fatalf("err = %v", err)
	}
	if apiErr.Concurrency == nil || *apiErr.Concurrency != (Concurrency{Limit: 5, Used: 5}) {
		t.Errorf("concurrency = %+v", apiErr.Concurrency)
	}
}

func TestErrorReadsTheHeadersWhenTheBodyIsNotAProblem(t *testing.T) {
	f, c := newFake(t)
	var calls atomic.Int32
	f.handle("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("String-Error", "session_ended")
		w.Header().Set("X-Should-Retry", "false")
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	_, err := c.Sessions.Get(t.Context(), "iad_x")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeSessionEnded || apiErr.Retryable {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("an answer that said not to retry was retried: %d calls", calls.Load())
	}
	f.handle("GET /v1/limits", func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, 410, `{"type":"x","title":"Gone","status":410,"code":"session_ended","retryable":false,"endReason":"timeout","endedAt":"2026-12-05T16:01:01Z"}`)
	})
	_, err = c.Limits.Get(t.Context())
	if !errors.As(err, &apiErr) || apiErr.EndReason != EndReasonTimeout || apiErr.EndedAt.IsZero() || !errors.Is(err, ErrGone) {
		t.Errorf("err = %+v", apiErr)
	}
}

func TestDownloadPartAndZip(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		// A digest of the whole file comes with a part too, and must not be checked against it.
		w.Header().Set("Repr-Digest", "sha-256=:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=:")
		w.Header().Set("Content-Range", "bytes 6-10/11")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, "world")
	})
	f.handle("GET /v1/sessions/{id}/files/downloads.zip", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = io.WriteString(w, "PK\x03\x04")
	})
	rc, err := c.Sessions.Files.Download(t.Context(), "iad_x", "downloads/g", &DownloadParams{Offset: 6, Length: 5, IfRange: `"abc"`})
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || string(got) != "world" {
		t.Fatalf("part = %q, %v", got, err)
	}
	if r := f.last(); r.Header.Get("Range") != "bytes=6-10" || r.Header.Get("If-Range") != `"abc"` {
		t.Errorf("Range = %q, If-Range = %q", r.Header.Get("Range"), r.Header.Get("If-Range"))
	}
	if rc, err = c.Sessions.Files.Download(t.Context(), "iad_x", "downloads/g", &DownloadParams{Offset: 1024}); err != nil {
		t.Fatal(err)
	}
	rc.Close()
	if got := f.last().Header.Get("Range"); got != "bytes=1024-" {
		t.Errorf("Range = %q", got)
	}
	zip, err := c.Sessions.Files.DownloadZip(t.Context(), "iad_x")
	if err != nil {
		t.Fatal(err)
	}
	got, _ = io.ReadAll(zip)
	zip.Close()
	if string(got) != "PK\x03\x04" || f.last().Path != "/v1/sessions/iad_x/files/downloads.zip" {
		t.Errorf("zip = %q from %s", got, f.last().Path)
	}
}

func TestFilesOfAnEndedSession(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []byte(`{"files":[{"path":"","guid":"g1","size":40,"state":"failed","reason":"incomplete"}]}`))
	})
	files, err := c.Sessions.Files.List(context.Background(), "iad_x")
	if err != nil || len(files) != 1 || files[0].State != FileFailed || files[0].Reason != FileIncomplete {
		t.Fatalf("files = %+v, %v", files, err)
	}
	_, err = c.Sessions.Files.WaitForDownload(t.Context(), "iad_x", &WaitDownloadParams{GUID: "g1", PollInterval: time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "not kept: incomplete") {
		t.Errorf("err = %v", err)
	}
}
