package sbchromedp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	stringbrowser "github.com/usestring/string-browser-go"
)

// localBrowser starts a headless Chrome and returns its browser websocket URL with a query
// added, the shape of a session's signed CDPURL. CHROME_PATH picks the binary.
func localBrowser(t *testing.T) string {
	t.Helper()
	bin := os.Getenv("CHROME_PATH")
	if bin == "" {
		home, _ := os.UserHomeDir()
		candidates, _ := filepath.Glob(filepath.Join(home, ".cache/ms-playwright/chromium_headless_shell-*/*/chrome-headless-shell"))
		for _, name := range []string{"google-chrome", "chromium", "chromium-browser"} {
			if p, err := exec.LookPath(name); err == nil {
				candidates = append(candidates, p)
			}
		}
		if len(candidates) == 0 {
			t.Skip("no Chrome found; set CHROME_PATH")
		}
		bin = candidates[0]
	}
	// Not t.TempDir: Chrome's child processes can still write the profile for a moment after
	// the browser exits, which fails TempDir's single RemoveAll.
	dir, err := os.MkdirTemp("", "sbchromedp-")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, bin, "--headless", "--no-sandbox", "--disable-gpu", "--no-first-run",
		"--remote-debugging-port=0", "--user-data-dir="+dir, "about:blank")
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
		for range 50 {
			if os.RemoveAll(dir) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Logf("could not remove %s", dir)
	})
	// Chrome writes its port and browser path to DevToolsActivePort once it listens.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
		if lines := strings.Split(strings.TrimSpace(string(b)), "\n"); err == nil && len(lines) == 2 {
			return fmt.Sprintf("ws://127.0.0.1:%s%s?sig=test", lines[0], lines[1])
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("Chrome did not open its debugging port")
	return ""
}

func pageCount(t *testing.T, ctx context.Context) int {
	t.Helper()
	targets, err := chromedp.Targets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, tg := range targets {
		if tg.Type == "page" {
			n++
		}
	}
	return n
}

func TestAttachDrivesTheSessionsTabAndLeavesIt(t *testing.T) {
	cdpURL := localBrowser(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	tabCtx, detach, err := Attach(ctx, &stringbrowser.Session{ID: "iad_x", CDPURL: cdpURL})
	if err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(tabCtx, chromedp.Navigate("data:text/html,<title>hello</title>")); err != nil {
		t.Fatal(err)
	}
	title, err := chromedp.Run(tabCtx, chromedp.Title())
	if err != nil {
		t.Fatal(err)
	}
	if title != "hello" {
		t.Errorf("title = %q", title)
	}
	if n := pageCount(t, tabCtx); n != 1 {
		t.Errorf("%d tabs open, want the session's one tab reused", n)
	}
	detach()

	// The tab survives the detach: attach again and find the page as it was left.
	again, detach2, err := Attach(ctx, &stringbrowser.Session{ID: "iad_x", CDPURL: cdpURL})
	if err != nil {
		t.Fatal(err)
	}
	defer detach2()
	if title, err = chromedp.Run(again, chromedp.Title()); err != nil {
		t.Fatal(err)
	}
	if title != "hello" {
		t.Errorf("after reattaching, title = %q, want the page left behind", title)
	}
}

func TestConnectEndsTheSessionOnCancel(t *testing.T) {
	cdpURL := localBrowser(t)
	var ended atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "iad_x", "state": "active", "cdpUrl": cdpURL, "build": "b", "createdAt": time.Now().UTC(),
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/sessions/iad_x":
			ended.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	c, err := stringbrowser.NewClient(stringbrowser.WithAPIKey("test"), stringbrowser.WithBaseURL(api.URL+"/v1"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	tabCtx, done, s, err := Connect(ctx, c, &stringbrowser.SessionCreateParams{Timeout: new(5 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "iad_x" {
		t.Errorf("session = %+v", s)
	}
	n, err := chromedp.Run(tabCtx, chromedp.Evaluate[int](`1 + 1`))
	if err != nil || n != 2 {
		t.Fatalf("evaluate = %d, %v", n, err)
	}
	if ended.Load() != 0 {
		t.Fatal("the session ended before cancel")
	}
	done()
	if ended.Load() != 1 {
		t.Errorf("cancel ended the session %d times, want 1", ended.Load())
	}
}

func TestConnectEndsTheSessionWhenAttachFails(t *testing.T) {
	var ended atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			ended.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		// A CDP URL nothing listens on.
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "iad_x", "state": "active", "cdpUrl": "ws://127.0.0.1:1/devtools/browser/x?sig=t", "build": "b", "createdAt": time.Now().UTC()})
	}))
	defer api.Close()
	c, err := stringbrowser.NewClient(stringbrowser.WithAPIKey("test"), stringbrowser.WithBaseURL(api.URL+"/v1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := Connect(context.Background(), c, nil); err == nil {
		t.Fatal("Connect succeeded with nothing to connect to")
	}
	if ended.Load() != 1 {
		t.Errorf("the session was ended %d times after a failed attach, want 1", ended.Load())
	}
}
