package sbchromedp

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	stringbrowser "github.com/usestring/string-browser-go"
)

// TestLive runs one session against the real API: create, drive with chromedp, end, and read
// it back ended. It runs only with STRING_BROWSER_LIVE=1 and a STRING_API_KEY, and it is billed
// as a short session.
func TestLive(t *testing.T) {
	if os.Getenv("STRING_BROWSER_LIVE") != "1" || os.Getenv("STRING_API_KEY") == "" {
		t.Skip("set STRING_BROWSER_LIVE=1 and STRING_API_KEY to run against the real API")
	}
	c, err := stringbrowser.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	tabCtx, done, s, err := Connect(ctx, c, &stringbrowser.SessionCreateParams{
		Timeout: new(2 * time.Minute),
		Record:  new(true),
		Capture: []stringbrowser.CaptureStream{stringbrowser.CaptureNetwork, stringbrowser.CaptureConsole},
		Labels:  map[string]string{"sdk": "go-live-test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ended := false
	defer func() {
		if !ended {
			done()
		}
	}()
	if s.State == stringbrowser.StateEnded || !strings.HasPrefix(s.CDPURL, "wss://") {
		t.Fatalf("created session: state %s", s.State)
	}
	if err := chromedp.Do(tabCtx, chromedp.Navigate("https://example.com/")); err != nil {
		t.Fatal(err)
	}
	title, err := chromedp.Run(tabCtx, chromedp.Title())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(title, "Example") {
		t.Errorf("title = %q", title)
	}

	// What the page did is in the session's logs and its recording, a moment later.
	var navigated, requested bool
	var rec *stringbrowser.SessionRecording
	for range 30 { // the network log is up to 30s behind
		if !navigated {
			for e, err := range c.Sessions.Logs.List(ctx, s.ID, nil) {
				if err != nil {
					t.Fatalf("timeline: %v", err)
				}
				navigated = navigated || e.Type == "navigated"
			}
		}
		if !requested {
			page, err := c.Sessions.Logs.NetworkPage(ctx, s.ID, nil)
			if err != nil {
				t.Fatalf("network log: %v", err)
			}
			for _, e := range page.Items {
				requested = requested || (strings.HasPrefix(e.URL, "https://example.com") && e.Status == 200)
			}
		}
		if rec == nil {
			r, err := c.Sessions.Recording.Get(ctx, s.ID)
			switch {
			case err == nil:
				rec = r
			case !errors.Is(err, stringbrowser.ErrNotFound):
				t.Fatalf("recording: %v", err)
			}
		}
		if navigated && requested && rec != nil {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if !navigated || !requested {
		t.Errorf("after 60s: the timeline has the navigation: %v; the network log has the page's request: %v", navigated, requested)
	}
	if rec == nil {
		t.Errorf("after 60s the session has no recording")
	} else if rec.State != stringbrowser.RecordingLive || len(rec.Tabs) == 0 || rec.Tabs[0].Playlist == "" {
		t.Errorf("recording: state %s, %d tabs", rec.State, len(rec.Tabs))
	}
	if _, err := c.Sessions.Logs.ConsolePage(ctx, s.ID, nil); err != nil {
		t.Errorf("console log: %v", err)
	}

	done()
	ended = true

	wctx, wcancel := context.WithTimeout(ctx, time.Minute)
	defer wcancel()
	final, err := c.Sessions.WaitForEnd(wctx, s.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if final.State != stringbrowser.StateEnded || final.EndReason != stringbrowser.EndReasonClientClosed || final.Outcome != stringbrowser.OutcomeCompleted {
		t.Errorf("after End: state %s, reason %q, outcome %q", final.State, final.EndReason, final.Outcome)
	}
	if rec, err := c.Sessions.Recording.Get(ctx, s.ID); err != nil {
		t.Errorf("recording of the ended session: %v", err)
	} else {
		t.Logf("recording of the ended session: state %s, %d tabs, %s long, %s recorded", rec.State, len(rec.Tabs), rec.Duration.Round(time.Second), rec.Recorded.Round(time.Second))
	}
	if final.KeyID < 1 || final.KeyID != s.KeyID {
		t.Errorf("the ended session names the key that created it: %v", final.KeyID >= 1 && final.KeyID == s.KeyID)
	}
	// The session recorded, so a replay link to it can be made after its end.
	l, err := c.Sessions.Links.Create(ctx, s.ID, &stringbrowser.LinkParams{Type: stringbrowser.LinkReplay, TTL: new(time.Minute)})
	if err != nil {
		t.Fatalf("a replay link to the ended session: %v", err)
	}
	if l.Type != stringbrowser.LinkReplay || !strings.HasPrefix(l.URL, "https://") || !strings.HasPrefix(l.ID, "lnk_") {
		t.Errorf("replay link: type %s, URL set %v", l.Type, l.URL != "")
	}
	if err := c.Sessions.Links.End(ctx, s.ID, l.ID); err != nil {
		t.Errorf("ending the replay link: %v", err)
	}
}
