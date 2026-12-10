package stringbrowser

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The key and address TestLive uses, read before the examples' API double replaces them in the
// environment.
var (
	liveKey     = os.Getenv(envAPIKey)
	liveBaseURL = cmp.Or(os.Getenv(envBaseURL), DefaultBaseURL)
)

// TestLive runs the client against the real API: one session it creates, uses and ends, the
// three quick actions, and the read-only account routes. It runs only with STRING_BROWSER_LIVE=1
// and a STRING_API_KEY, and it is billed as a few short sessions. It changes no account setting
// and touches no session but its own.
//
// Nothing it prints holds a credential: a failure names a member or a state, never a URL.
func TestLive(t *testing.T) {
	if os.Getenv("STRING_BROWSER_LIVE") != "1" || liveKey == "" {
		t.Skip("set STRING_BROWSER_LIVE=1 and STRING_API_KEY to run against the real API")
	}
	tap := &answerTap{base: http.DefaultTransport}
	c, err := NewClient(WithAPIKey(liveKey), WithBaseURL(liveBaseURL), WithHTTPClient(&http.Client{Transport: tap}))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	label := map[string]string{"sdk": "go-live-test"}

	var limits *Limits
	t.Run("limits", func(t *testing.T) {
		limits, err = c.Limits.Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		tap.complete(t, "Limits", limits)
		if limits.ConcurrentSessions == nil || limits.ConcurrentSessions.Limit <= 0 || limits.MaxTimeout <= 0 {
			t.Errorf("limits lack a concurrency limit or a longest timeout")
		}
	})

	var s *Session
	t.Run("create", func(t *testing.T) {
		var h http.Header
		s, err = c.Sessions.Create(ctx, &SessionCreateParams{
			Timeout:   new(4 * time.Minute),
			KeepAlive: new(true),
			Takeover:  new(true),
			Record:    new(true),
			Capture:   []CaptureStream{CaptureNetwork, CaptureConsole},
			Labels:    label,
		}, WithResponseHeader(&h))
		if err != nil {
			t.Fatal(err)
		}
		tap.complete(t, "Session (create)", s)
		if s.State == StateEnded || !strings.HasPrefix(s.CDPURL, "wss://") || !strings.HasPrefix(s.WebDriverURL, "https://") {
			t.Errorf("created session: state %s, CDP URL set %v, WebDriver URL set %v", s.State, s.CDPURL != "", s.WebDriverURL != "")
		}
		if !s.KeepAlive || !s.Takeover || s.Timeout != 4*time.Minute || s.Labels["sdk"] != "go-live-test" {
			t.Errorf("created session does not report what was asked: keepAlive %v, takeover %v, timeout %s", s.KeepAlive, s.Takeover, s.Timeout)
		}
		if s.WatchURL == "" || s.WatchURLExpiresAt.IsZero() {
			t.Errorf("created session has no watch URL")
		}
		if got, ok := ConcurrencyFrom(h); !ok || got.Limit <= 0 || got.Used <= 0 {
			t.Errorf("create's answer has no concurrency headers (found %v)", ok)
		}
	})
	if s == nil {
		t.Fatal("no session to go on with")
	}
	ended := false
	t.Cleanup(func() {
		if !ended {
			if err := c.Sessions.End(context.WithoutCancel(ctx), s.ID); err != nil {
				t.Errorf("ending the session: %v", err)
			}
		}
	})

	t.Run("get and list", func(t *testing.T) {
		got, err := c.Sessions.Get(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		tap.complete(t, "Session (read)", got)
		if got.ID != s.ID || got.CDPURL == "" {
			t.Errorf("read session: same id %v, CDP URL set %v", got.ID == s.ID, got.CDPURL != "")
		}
		if got.Diagnostics == nil {
			t.Log("read session has no diagnostics yet")
		}
		page, err := c.Sessions.ListPage(ctx, &SessionListParams{
			State:        []SessionState{StateStarting, StateActive},
			Labels:       label,
			CreatedAfter: s.CreatedAt.Add(-time.Minute),
			Limit:        20,
		})
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(page.Items, func(x *Session) bool { return x.ID == s.ID })
		if i < 0 {
			t.Fatalf("the session is not in a list of %d filtered by its state, label and age", len(page.Items))
		}
		tap.complete(t, "Session (list row)", page.Items[i], "sessions", i)
		if row := page.Items[i]; row.CDPURL != "" || row.WebDriverURL != "" || row.WatchURL != "" {
			t.Errorf("a list row carries a URL")
		}
		// The session names the key that created it, and the list finds it by that key.
		if s.KeyID < 1 || got.KeyID != s.KeyID || page.Items[i].KeyID != s.KeyID {
			t.Errorf("key id: set on the create %v, the same on the read %v and the list row %v", s.KeyID >= 1, got.KeyID == s.KeyID, page.Items[i].KeyID == s.KeyID)
		}
		byKey, err := c.Sessions.ListPage(ctx, &SessionListParams{KeyID: s.KeyID, State: []SessionState{StateStarting, StateActive}, Labels: label, Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(byKey.Items, func(x *Session) bool { return x.ID == s.ID }) {
			t.Errorf("the session is not in a list of %d filtered by its key", len(byKey.Items))
		}
		if slices.ContainsFunc(byKey.Items, func(x *Session) bool { return x.KeyID != s.KeyID }) {
			t.Errorf("a list filtered by a key holds a session of another")
		}
		none, err := c.Sessions.ListPage(ctx, &SessionListParams{State: []SessionState{StateEnded}, Outcome: OutcomeFailed, Labels: label, CreatedAfter: s.CreatedAt.Add(-time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(none.Items, func(x *Session) bool { return x.ID == s.ID }) {
			t.Errorf("a running session is in a list of ended, failed ones")
		}
	})

	t.Run("links", func(t *testing.T) {
		for _, typ := range []LinkType{LinkWatch, LinkTakeover} {
			l, err := c.Sessions.Links.Create(ctx, s.ID, &LinkParams{Type: typ, TTL: new(time.Minute)})
			if err != nil {
				t.Fatalf("%s link: %v", typ, err)
			}
			tap.complete(t, "Link", l)
			if l.Type != typ || !strings.HasPrefix(l.ID, "lnk_") || !strings.HasPrefix(l.URL, "https://") {
				t.Errorf("%s link: type %s, id prefixed %v, URL set %v", typ, l.Type, strings.HasPrefix(l.ID, "lnk_"), l.URL != "")
			}
			if d := time.Until(l.ExpiresAt); d <= 0 || d > 2*time.Minute {
				t.Errorf("%s link asked for 1m expires in %s", typ, d.Round(time.Second))
			}
			if err := c.Sessions.Links.End(ctx, s.ID, l.ID); err != nil {
				t.Errorf("ending the %s link: %v", typ, err)
			}
		}
	})

	t.Run("rotate", func(t *testing.T) {
		r, err := c.Sessions.Rotate(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		tap.complete(t, "Session (rotate)", r)
		if r.CDPURL == "" || r.CDPURL == s.CDPURL {
			t.Errorf("rotate: CDP URL set %v, changed %v", r.CDPURL != "", r.CDPURL != s.CDPURL)
		}
		if r.WebDriverURL == "" || r.WebDriverURL == s.WebDriverURL {
			t.Errorf("rotate: WebDriver URL set %v, changed %v", r.WebDriverURL != "", r.WebDriverURL != s.WebDriverURL)
		}
	})

	t.Run("files", func(t *testing.T) {
		const body = "hello from the Go SDK live test\n"
		f, err := c.Sessions.Files.Upload(ctx, s.ID, "hello.txt", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		tap.complete(t, "SessionFile (upload)", f)
		if f.Path != "uploads/hello.txt" || f.Size != int64(len(body)) || f.State != FileCompleted || f.BrowserPath == "" {
			t.Errorf("uploaded file: path %q, size %d, state %s, browser path %q", f.Path, f.Size, f.State, f.BrowserPath)
		}
		t.Logf("an upload's browser path is %q", f.BrowserPath)
		files, err := c.Sessions.Files.List(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(files, func(x *SessionFile) bool { return x.Path == f.Path })
		if i < 0 {
			t.Fatalf("the upload is not among the session's %d files", len(files))
		}
		tap.complete(t, "SessionFile (list)", files[i], "files", i)

		read := func(p *DownloadParams) string {
			rc, err := c.Sessions.Files.Download(ctx, s.ID, f.Path, p)
			if err != nil {
				t.Fatalf("download %+v: %v", p, err)
			}
			defer rc.Close()
			b, err := io.ReadAll(rc)
			if err != nil {
				t.Fatalf("reading download %+v: %v", p, err)
			}
			return string(b)
		}
		if got := read(nil); got != body {
			t.Errorf("download = %q", got)
		}
		if got := read(&DownloadParams{Offset: 6, Length: 4}); got != body[6:10] {
			t.Errorf("bytes 6-9 = %q, want %q", got, body[6:10])
		}
		if got := read(&DownloadParams{Offset: 11}); got != body[11:] {
			t.Errorf("bytes from 11 = %q, want %q", got, body[11:])
		}
		zip, err := c.Sessions.Files.DownloadZip(ctx, s.ID)
		if err != nil {
			t.Errorf("downloads.zip of a session with no downloads: %v", err)
		} else {
			b, _ := io.ReadAll(zip)
			zip.Close()
			if !bytes.HasPrefix(b, []byte("PK")) {
				t.Errorf("downloads.zip is %d bytes and not a zip", len(b))
			}
		}
		if err := c.Sessions.Files.Delete(ctx, s.ID, f.Path); err != nil {
			t.Fatal(err)
		}
		files, err = c.Sessions.Files.List(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(files, func(x *SessionFile) bool { return x.Path == f.Path }) {
			t.Errorf("a deleted file is still listed")
		}
	})

	t.Run("handoffs", func(t *testing.T) {
		h, err := c.Sessions.Handoffs.Create(ctx, s.ID, &HandoffCreateParams{Message: "SDK live test: nothing to do", Timeout: new(time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		tap.complete(t, "Handoff (create)", h)
		if h.State != HandoffPending || !strings.HasPrefix(h.ID, "hof_") || h.URL == "" || h.ExpiresAt.IsZero() {
			t.Errorf("created handoff: state %s, URL set %v", h.State, h.URL != "")
		}
		list, err := c.Sessions.Handoffs.List(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(list, func(x *Handoff) bool { return x.ID == h.ID }); i < 0 {
			t.Errorf("the handoff is not among the session's %d", len(list))
		} else {
			tap.complete(t, "Handoff (list)", list[i], "handoffs", i)
		}
		l, err := c.Sessions.Links.Create(ctx, s.ID, &LinkParams{Type: LinkTakeover, HandoffID: h.ID})
		if err != nil {
			t.Errorf("a takeover link scoped to the handoff: %v", err)
		} else if err := c.Sessions.Links.End(ctx, s.ID, l.ID); err != nil {
			t.Errorf("ending the scoped link: %v", err)
		}
		done, err := c.Sessions.Handoffs.Complete(ctx, s.ID, h.ID, &HandoffCompleteParams{Feedback: "completed by the test"})
		if err != nil {
			t.Fatal(err)
		}
		tap.complete(t, "Handoff (complete)", done)
		if done.State != HandoffCompleted || done.EndedBy != HandoffEndedByCaller || done.EndedAt.IsZero() || done.Feedback != "completed by the test" {
			t.Errorf("completed handoff: state %s, ended by %q, feedback %q", done.State, done.EndedBy, done.Feedback)
		}
		wctx, wcancel := context.WithTimeout(ctx, 20*time.Second)
		defer wcancel()
		if got, err := c.Sessions.Handoffs.WaitForEnd(wctx, s.ID, h.ID, nil); err != nil || got.State != HandoffCompleted {
			t.Errorf("WaitForEnd on an ended handoff: %v", err)
		}
		_, err = c.Sessions.Handoffs.Cancel(ctx, s.ID, h.ID)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != CodeHandoffEnded || !errors.Is(err, ErrConflict) {
			t.Errorf("cancelling an ended handoff: %v", err)
		}

		h2, err := c.Sessions.Handoffs.Create(ctx, s.ID, &HandoffCreateParams{Message: "SDK live test: to be canceled"})
		if err != nil {
			t.Fatal(err)
		}
		if d := time.Until(h2.ExpiresAt); d < 9*time.Minute && time.Until(s.ExpiresAt) > 10*time.Minute {
			t.Errorf("a handoff with the default timeout expires in %s", d.Round(time.Second))
		}
		gone, err := c.Sessions.Handoffs.Cancel(ctx, s.ID, h2.ID)
		if err != nil {
			t.Fatal(err)
		}
		tap.complete(t, "Handoff (cancel)", gone)
		if gone.State != HandoffCanceled || gone.EndedBy != HandoffEndedByCaller {
			t.Errorf("canceled handoff: state %s, ended by %q", gone.State, gone.EndedBy)
		}
	})

	t.Run("logs and recording", func(t *testing.T) {
		events, err := c.Sessions.Logs.ListPage(ctx, s.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		if events.State != LogLive || len(events.Items) == 0 || events.Items[0].Type != "created" {
			t.Errorf("timeline: state %s, %d events", events.State, len(events.Items))
		}
		for i, e := range events.Items {
			tap.complete(t, "TimelineEvent "+e.Type, e, "events", i)
		}
		if n, err := c.Sessions.Logs.NetworkPage(ctx, s.ID, nil); err != nil || n.State != LogLive {
			t.Errorf("network log: %v", err)
		}
		if n, err := c.Sessions.Logs.ConsolePage(ctx, s.ID, nil); err != nil || n.State != LogLive {
			t.Errorf("console log: %v", err)
		}
		if har, err := c.Sessions.Logs.HAR(ctx, s.ID); err != nil || !json.Valid(har) {
			t.Errorf("HAR: %v", err)
		}
		// No client has attached, so no page has been recorded yet: the API says so with
		// recording_not_found until the first segment exists.
		rec, err := c.Sessions.Recording.Get(ctx, s.ID)
		var apiErr *Error
		switch {
		case errors.As(err, &apiErr) && apiErr.Code == CodeRecordingNotFound && errors.Is(err, ErrNotFound):
		case err != nil:
			t.Errorf("recording: %v", err)
		default:
			tap.complete(t, "SessionRecording", rec)
			if rec.State != RecordingLive {
				t.Errorf("recording of a running session: state %s", rec.State)
			}
		}
		if err := c.Sessions.Recording.Pause(ctx, s.ID); err != nil {
			t.Errorf("pausing the recording: %v", err)
		}
		if err := c.Sessions.Recording.Start(ctx, s.ID); err != nil {
			t.Errorf("starting the recording again: %v", err)
		}
	})

	t.Run("pause and resume", func(t *testing.T) {
		p, err := c.Sessions.Pause(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		tap.complete(t, "Session (pause)", p)
		if p.State != StatePaused || p.PausedAt == nil {
			t.Errorf("paused session: state %s, pausedAt set %v", p.State, p.PausedAt != nil)
		}
		if got, err := c.Sessions.Get(ctx, s.ID); err != nil || got.State != StatePaused {
			t.Errorf("reading a paused session: %v", err)
		}
		page, err := c.Sessions.ListPage(ctx, &SessionListParams{State: []SessionState{StatePaused}, Labels: label})
		if err != nil || !slices.ContainsFunc(page.Items, func(x *Session) bool { return x.ID == s.ID }) {
			t.Errorf("the paused session is not in a list of paused ones: %v", err)
		}
		time.Sleep(2 * time.Second) // paused time to find in the ended session's usage
		r, err := c.Sessions.Resume(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		tap.complete(t, "Session (resume)", r)
		if r.State != StateActive && r.State != StateStarting {
			t.Errorf("resumed session: state %s", r.State)
		}
		if r.PausedAt != nil {
			t.Errorf("a resumed session still has pausedAt")
		}
	})

	t.Run("end", func(t *testing.T) {
		if err := c.Sessions.End(ctx, s.ID); err != nil {
			t.Fatal(err)
		}
		ended = true
		wctx, wcancel := context.WithTimeout(ctx, time.Minute)
		defer wcancel()
		final, err := c.Sessions.WaitForEnd(wctx, s.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		tap.complete(t, "Session (ended)", final)
		if final.State != StateEnded || final.EndReason != EndReasonClientClosed || final.Outcome != OutcomeCompleted || final.EndedAt == nil {
			t.Errorf("ended session: state %s, reason %q, outcome %q", final.State, final.EndReason, final.Outcome)
		}
		if final.CDPURL != "" || final.WatchURL != "" {
			t.Errorf("an ended session still carries a URL")
		}
		if final.KeyID != s.KeyID {
			t.Errorf("the ended session names another key than the create did")
		}
		// A replay link is made after the end when the session has a recording, and is
		// recording_not_found when it has none.
		_, recErr := c.Sessions.Recording.Get(ctx, s.ID)
		l, err := c.Sessions.Links.Create(ctx, s.ID, &LinkParams{Type: LinkReplay, TTL: new(time.Minute)})
		var linkErr *Error
		switch {
		case recErr == nil && err == nil:
			tap.complete(t, "Link (replay)", l)
			if l.Type != LinkReplay || !strings.HasPrefix(l.URL, "https://") {
				t.Errorf("replay link: type %s, URL set %v", l.Type, l.URL != "")
			}
		case recErr != nil && errors.As(err, &linkErr) && linkErr.Code == CodeRecordingNotFound && errors.Is(err, ErrNotFound):
		case recErr != nil && err == nil && l.Type == LinkReplay:
			// The session was created to record and no client attached, so it has no segment.
			t.Logf("the recording reads %v, and the API still made a replay link to it", recErr)
		default:
			t.Errorf("the recording reads %v, and a replay link to it answers %v", recErr, err)
		}
		if err := c.Sessions.End(ctx, s.ID); err != nil {
			t.Errorf("ending an ended session: %v", err)
		}
		_, err = c.Sessions.Pause(ctx, s.ID)
		var apiErr *Error
		if !errors.As(err, &apiErr) {
			t.Fatalf("pausing an ended session: %v", err)
		}
		t.Logf("pausing an ended session answers %d %s", apiErr.Status, apiErr.Code)
		if _, err := c.Sessions.Files.List(ctx, s.ID); notYetServed(t, "the kept files of an ended session", err, CodeNotFound, CodeFilesNotKept) {
			// printed by notYetServed
		} else if err != nil {
			t.Errorf("files of the ended session: %v", err)
		}
		if events, err := c.Sessions.Logs.ListPage(ctx, s.ID, nil); err != nil {
			t.Errorf("timeline of the ended session: %v", err)
		} else {
			for i, e := range events.Items {
				tap.complete(t, "TimelineEvent "+e.Type, e, "events", i)
			}
		}
	})

	t.Run("quick actions", func(t *testing.T) {
		check := func(name string, r *ActionResult, err error, contentType string, magic string) {
			if err != nil {
				t.Errorf("%s: %v", name, err)
				return
			}
			if !strings.HasPrefix(r.ContentType, contentType) || !bytes.HasPrefix(r.Data, []byte(magic)) || len(r.Data) < 100 {
				t.Errorf("%s: %d bytes of %q", name, len(r.Data), r.ContentType)
			}
			if r.SessionID == "" || r.PageStatus != 200 || !strings.HasPrefix(r.PageURL, "https://example.com") || r.WaitTimedOut || r.Truncated {
				t.Errorf("%s: session id set %v, page status %d, page URL %q, wait timed out %v, truncated %v",
					name, r.SessionID != "", r.PageStatus, r.PageURL, r.WaitTimedOut, r.Truncated)
				return
			}
			wctx, wcancel := context.WithTimeout(ctx, 30*time.Second)
			defer wcancel()
			as, err := c.Sessions.WaitForEnd(wctx, r.SessionID, nil)
			if err != nil {
				t.Errorf("%s: reading its session: %v", name, err)
				return
			}
			tap.complete(t, "Session (of "+name+")", as)
			if as.EndReason != EndReasonActionDone || as.Outcome != OutcomeCompleted || as.Labels["sdk"] != "go-live-test" {
				t.Errorf("%s: its session ended %q, outcome %q, labelled %v", name, as.EndReason, as.Outcome, as.Labels["sdk"] != "")
			}
		}
		shot, err := c.Screenshot(ctx, &ScreenshotParams{URL: "https://example.com/", Labels: label})
		check("screenshot", shot, err, "image/png", "\x89PNG")
		jpeg, err := c.Screenshot(ctx, &ScreenshotParams{
			URL: "https://example.com/", Format: ImageJPEG, Quality: 60, FullPage: new(true),
			WaitUntil: WaitLoad, Viewport: &Viewport{Width: 1024, Height: 768}, Labels: label,
		})
		check("jpeg screenshot", jpeg, err, "image/jpeg", "\xff\xd8")
		pdf, err := c.PDF(ctx, &PDFParams{URL: "https://example.com/", Paper: PaperA4, Landscape: new(true), Labels: label})
		check("pdf", pdf, err, "application/pdf", "%PDF")
		md, err := c.Content(ctx, &ContentParams{URL: "https://example.com/", Labels: label})
		check("content", md, err, "text/markdown", "")
		if err == nil && !strings.Contains(string(md.Data), "documentation examples") {
			t.Errorf("content: the page's text is not in %d bytes of markdown, which start %q", len(md.Data), firstBytes(md.Data, 160))
		}
		html, err := c.Content(ctx, &ContentParams{URL: "https://example.com/", Format: ContentHTML, Labels: label})
		check("html content", html, err, "text/html", "")

		_, err = c.Screenshot(ctx, &ScreenshotParams{URL: "https://example.com/", Format: "bmp", Labels: label})
		var apiErr *Error
		if !errors.As(err, &apiErr) || !errors.Is(err, ErrBadRequest) {
			t.Errorf("a screenshot in a format the API lacks: %v", err)
		} else {
			t.Logf("an unknown screenshot format answers %d %s, field %q", apiErr.Status, apiErr.Code, apiErr.Field)
		}
		_, err = c.Content(ctx, &ContentParams{URL: "https://nonexistent.invalid/", Labels: label})
		if !errors.As(err, &apiErr) {
			t.Errorf("content of a host that does not resolve: %v", err)
		} else {
			t.Logf("a host that does not resolve answers %d %s, reason %q, retryable %v", apiErr.Status, apiErr.Code, apiErr.Reason, apiErr.Retryable)
			if apiErr.Code != CodeNavigationFailed || apiErr.Reason == "" {
				t.Errorf("want navigation_failed with a reason")
			}
		}
	})

	t.Run("read-only account routes", func(t *testing.T) {
		labels, err := c.Labels.List(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(labels, func(l *Label) bool { return l.Name == "sdk" }); i < 0 {
			t.Errorf("the label this test set is not among the %d listed", len(labels))
		} else {
			tap.complete(t, "Label", labels[i], "labels", i)
		}
		values, err := c.Labels.ListValues(ctx, "sdk", &LabelListParams{Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(values, func(v *LabelValue) bool { return v.Value == "go-live-test" }); i < 0 {
			t.Errorf("the label value this test set is not among the %d listed", len(values))
		} else {
			tap.complete(t, "LabelValue", values[i], "values", i)
		}

		if _, err := c.Presets.ListPage(ctx, nil); err != nil {
			t.Errorf("presets: %v", err)
		}
		if _, err := c.Extensions.List(ctx); err != nil {
			t.Errorf("extensions: %v", err)
		}
		fs, err := c.Files.Settings(ctx)
		if notYetServed(t, "file settings", err) {
			// printed by notYetServed
		} else if err != nil {
			t.Errorf("file settings: %v", err)
		} else {
			tap.complete(t, "FilesSettings", fs)
		}
		after, err := c.Limits.Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if limits != nil && after.ConcurrentSessions.Limit != limits.ConcurrentSessions.Limit {
			t.Errorf("the concurrency limit changed during the test")
		}
	})

	t.Run("usage", func(t *testing.T) {
		now := time.Now().UTC()
		day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		u, err := c.Usage.Get(ctx, &UsageParams{Start: day.AddDate(0, 0, -1), End: day.AddDate(0, 0, 1)})
		if err != nil {
			t.Errorf("usage: %v", err)
		} else {
			tap.complete(t, "UsageReport", u)
			if u.Currency != "usd" || u.Granularity != UsageByDay || u.Total.Sessions <= 0 {
				t.Errorf("usage: currency %q, granularity %q, %d sessions", u.Currency, u.Granularity, u.Total.Sessions)
			}
		}
		if _, err := c.Usage.Get(ctx, &UsageParams{Start: day, End: day.AddDate(0, 0, 1), Granularity: UsageByHour, GroupBy: "label:sdk"}); err != nil {
			t.Errorf("hourly usage grouped by a label: %v", err)
		}
		if _, err := c.Usage.Alerts.List(ctx); err != nil {
			t.Errorf("usage alerts: %v", err)
		}
	})

	t.Run("errors", func(t *testing.T) {
		_, err := c.Sessions.Get(ctx, "iad_aaaaaaaaaaaaaaaaaaaaaaaaaa")
		var apiErr *Error
		if !errors.As(err, &apiErr) || !errors.Is(err, ErrNotFound) || apiErr.Code != CodeNotFound || apiErr.RequestID == "" || apiErr.Type == "" {
			t.Errorf("an unknown session: %v", err)
		}
		_, err = c.Sessions.Create(ctx, &SessionCreateParams{Timeout: new(time.Millisecond), Labels: label})
		if !errors.As(err, &apiErr) || !errors.Is(err, ErrBadRequest) || apiErr.Retryable {
			t.Errorf("a create with a timeout below the least: %v", err)
		} else {
			t.Logf("a timeout below the least answers %d %s, field %q", apiErr.Status, apiErr.Code, apiErr.Field)
		}
		bad, err := NewClient(WithAPIKey("not-a-key"), WithBaseURL(liveBaseURL), WithMaxRetries(0))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = bad.Limits.Get(ctx); !errors.Is(err, ErrAuthentication) {
			t.Errorf("a key the API does not know: %v", err)
		}
	})
}

// answerTap keeps the last JSON answer, so a test can see which members the API sent that the
// SDK's type has no field for.
type answerTap struct {
	base http.RoundTripper
	mu   sync.Mutex
	last []byte
}

func (a *answerTap) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := a.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.last = nil
	a.mu.Unlock()
	if resp.StatusCode/100 == 2 && strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		resp.Body = io.NopCloser(bytes.NewReader(b))
		a.mu.Lock()
		a.last = b
		a.mu.Unlock()
	}
	return resp, nil
}

// complete reports every member of the last answer that v, decoded from it, did not keep. at
// walks into the answer first: a member name, then an index. With a nil v it only checks that
// the answer was JSON. It prints member names and never a value.
func (a *answerTap) complete(t *testing.T, what string, v any, at ...any) {
	t.Helper()
	a.mu.Lock()
	raw := a.last
	a.mu.Unlock()
	var sent any
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Errorf("%s: the last answer was not JSON", what)
		return
	}
	if v == nil {
		return
	}
	for _, step := range at {
		switch k := step.(type) {
		case string:
			m, _ := sent.(map[string]any)
			sent = m[k]
		case int:
			l, _ := sent.([]any)
			if k >= len(l) {
				t.Errorf("%s: the answer has no item %d", what, k)
				return
			}
			sent = l[k]
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Errorf("%s: %v", what, err)
		return
	}
	var kept any
	_ = json.Unmarshal(b, &kept)
	var lost []string
	membersLost(sent, kept, "", &lost)
	slices.Sort(lost)
	lost = slices.Compact(lost)
	if known := slices.DeleteFunc(slices.Clone(lost), func(m string) bool { return !slices.Contains(membersNotCarried, m) }); len(known) > 0 {
		t.Logf("%s: the API sent %s, which this version has no field for", what, strings.Join(known, ", "))
	}
	if lost = slices.DeleteFunc(lost, func(m string) bool { return slices.Contains(membersNotCarried, m) }); len(lost) > 0 {
		t.Errorf("%s: the API sent members the SDK has no field for: %s", what, strings.Join(lost, ", "))
	}
}

// membersNotCarried are the members the API is known to send that this version of the client
// has no field for. The test names them in its log each time it meets one.
var membersNotCarried = []string{}

// notYetServed reports whether err is the 404 the API answers for a feature it does not serve
// yet, and prints that the check was skipped. Only the routes documented as not yet served are
// passed through it: the same answer anywhere else fails the test. also names codes, besides
// endpoint_not_found, that the route answers with while the feature is off.
func notYetServed(t *testing.T, what string, err error, also ...Code) bool {
	t.Helper()
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		return false
	}
	if apiErr.Code != CodeEndpointNotFound && !slices.Contains(also, apiErr.Code) {
		return false
	}
	t.Logf("SKIP %s: not yet served, the API answers %d %s", what, apiErr.Status, apiErr.Code)
	return true
}

func firstBytes(b []byte, n int) string { return string(b[:min(n, len(b))]) }

// membersLost lists the members of sent, by dotted path, that kept lacks. A member whose value
// is null, false, zero or empty is one the SDK encodes as absent, so it is not counted.
func membersLost(sent, kept any, path string, lost *[]string) {
	switch s := sent.(type) {
	case map[string]any:
		k, _ := kept.(map[string]any)
		for name, sv := range s {
			if emptyJSON(sv) {
				continue
			}
			kv, ok := k[name]
			if !ok {
				*lost = append(*lost, path+name)
				continue
			}
			membersLost(sv, kv, path+name+".", lost)
		}
	case []any:
		k, _ := kept.([]any)
		for i, sv := range s {
			if i < len(k) {
				membersLost(sv, k[i], path, lost)
			}
		}
	}
}

func emptyJSON(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case bool:
		return !v
	case float64:
		return v == 0
	case string:
		return v == ""
	case map[string]any:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}
