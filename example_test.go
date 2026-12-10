package stringbrowser_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"time"

	stringbrowser "github.com/usestring/string-browser-go"
)

func Example() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient() // reads STRING_API_KEY
	if err != nil {
		log.Fatal(err)
	}
	s, err := c.Sessions.Create(ctx, &stringbrowser.SessionCreateParams{
		Timeout: new(10 * time.Minute),
		Proxy:   &stringbrowser.Proxy{Type: stringbrowser.ProxyResidential, Country: "US"},
	})
	if err != nil {
		log.Fatal(err)
	}
	defer c.Sessions.End(context.WithoutCancel(ctx), s.ID)

	// Connect any CDP client (chromedp, rod, Playwright) to s.CDPURL.
	fmt.Println(s.State)
	// Output: active
}

func ExampleError() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	_, err = c.Sessions.Get(ctx, "iad_unknown")

	var apiErr *stringbrowser.Error
	switch {
	case errors.Is(err, stringbrowser.ErrNotFound):
		fmt.Println("no such session")
	case errors.As(err, &apiErr) && apiErr.Code == stringbrowser.CodeConcurrencyLimit:
		fmt.Println("at the session limit; try again in", apiErr.RetryAfter)
	case err != nil:
		log.Fatal(err)
	}
	// Output: no such session
}

func ExampleSessionService_Create() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	s, err := c.Sessions.Create(ctx, &stringbrowser.SessionCreateParams{
		KeepAlive: new(true), // survives disconnects until Timeout
		Timeout:   new(time.Hour),
		Idle:      stringbrowser.IdleOff,
		Record:    new(true),
		Labels:    map[string]string{"job": "nightly"},
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(s.KeepAlive, s.Exit.Country)
	// Output: true US
}

func ExampleSessionService_List() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	for s, err := range c.Sessions.List(ctx, &stringbrowser.SessionListParams{State: []stringbrowser.SessionState{stringbrowser.StateActive}}) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(s.ID, s.Labels["task"])
	}
	// Output: iad_3fj0ke6pz5yc8mv1d9qa2wnbt7 trial
}

func ExampleSessionService_WaitForEnd() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	s, err := c.Sessions.WaitForEnd(ctx, "iad_3fj0ke6pz5yc8mv1d9qa2wnbt7", nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(s.EndReason, s.Outcome)
	// Output: client_closed completed
}

// For tools that take only a WebSocket URL: each connection to it creates a session.
func ExampleSessionService_ConnectURL() {
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	u, err := c.Sessions.ConnectURL(&stringbrowser.SessionCreateParams{
		Proxy:   &stringbrowser.Proxy{Type: stringbrowser.ProxyDatacenter, Country: "DE"},
		Timeout: new(5 * time.Minute),
	}, stringbrowser.IncludeKey())
	if err != nil {
		log.Fatal(err)
	}
	_ = u // hand u to the tool; it carries the key, so keep it out of logs
}

// One call opens a page in a session of its own, takes the picture and ends the session.
func ExampleClient_Screenshot() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	shot, err := c.Screenshot(ctx, &stringbrowser.ScreenshotParams{
		URL:      "https://example.com",
		FullPage: new(true),
	})
	if err != nil {
		log.Fatal(err)
	}
	// shot.Data is the image; write it to a file or hand it on.
	fmt.Println(shot.ContentType, shot.PageStatus, len(shot.Data))
	// Output: image/png 200 8
}

// A handoff asks a person to do one thing in the session's browser, such as signing in, and
// ends when they press Done, when the code completes or cancels it, or when it times out.
func ExampleHandoffService_Create() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	const sessionID = "iad_3fj0ke6pz5yc8mv1d9qa2wnbt7"
	h, err := c.Sessions.Handoffs.Create(ctx, sessionID, &stringbrowser.HandoffCreateParams{
		Message: "Sign in to your account, then press Done",
		Timeout: new(15 * time.Minute),
	})
	if err != nil {
		log.Fatal(err)
	}
	// Send h.URL to the person, then wait for them.
	h, err = c.Sessions.Handoffs.WaitForEnd(ctx, sessionID, h.ID, nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(h.State, h.EndedBy)
	// Output: completed person
}

// A watch link shows the session's browser to a person; a takeover link lets them control it.
func ExampleLinkService_Create() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	l, err := c.Sessions.Links.Create(ctx, "iad_3fj0ke6pz5yc8mv1d9qa2wnbt7", &stringbrowser.LinkParams{
		Type: stringbrowser.LinkTakeover, // the session needs Takeover
		TTL:  new(15 * time.Minute),
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(l.Type, l.URL)
	// Output: takeover https://browser.usestring.ai/v1/s/iad_3fj0ke6pz5yc8mv1d9qa2wnbt7/live#grant
}

func ExampleFileService_Upload() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	// An *os.File works too, and is retried after a failure the same way.
	csv := strings.NewReader("name,city\nAda,London\n")
	file, err := c.Sessions.Files.Upload(ctx, "iad_3fj0ke6pz5yc8mv1d9qa2wnbt7", "contacts.csv", csv)
	if err != nil {
		log.Fatal(err)
	}
	// Set a file input to file.BrowserPath with DOM.setFileInputFiles.
	fmt.Println(file.BrowserPath)
	// Output: /profile/files/uploads/contacts.csv
}

// Wait for a download the page started, then save it. The GUID comes from the browser's
// Browser.downloadWillBegin event; without one, WaitForDownload takes the next download to finish.
func ExampleFileService_WaitForDownload() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	const sessionID = "iad_3fj0ke6pz5yc8mv1d9qa2wnbt7"
	f, err := c.Sessions.Files.WaitForDownload(ctx, sessionID, &stringbrowser.WaitDownloadParams{GUID: "7f3c"})
	if err != nil {
		log.Fatal(err)
	}
	r, err := c.Sessions.Files.Download(ctx, sessionID, f.Path, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer r.Close()
	n, err := io.Copy(io.Discard, r) // or an *os.File
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(f.SuggestedFilename, n)
	// Output: invoice.pdf 16
}

// Network capture is kept when the session is created with CaptureNetwork in Capture.
func ExampleLogService_Network() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	for e, err := range c.Sessions.Logs.Network(ctx, "iad_3fj0ke6pz5yc8mv1d9qa2wnbt7", nil) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(e.Status, e.Method, e.URL)
	}
	// Output: 200 GET https://example.com/
}

func ExampleLogService_HAR() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	har, err := c.Sessions.Logs.HAR(ctx, "iad_3fj0ke6pz5yc8mv1d9qa2wnbt7")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(strings.Contains(string(har), `"version":"1.2"`)) // write har to a .har file to open it in DevTools
	// Output: true
}

// Save settings once as a preset, then create sessions from it by name.
func ExamplePresetService_Publish() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	p, err := c.Presets.Publish(ctx, "scraper", &stringbrowser.SessionCreateParams{
		Proxy:   &stringbrowser.Proxy{Type: stringbrowser.ProxyResidential, Country: "DE"},
		Timeout: new(15 * time.Minute),
		Solve:   stringbrowser.SolvePaid,
	})
	if err != nil {
		log.Fatal(err)
	}
	if _, err := c.Sessions.Create(ctx, &stringbrowser.SessionCreateParams{Preset: "scraper"}); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s@%d\n", p.Name, p.Version)
	// Output: scraper@2
}

func ExampleUsageService_Get() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	r, err := c.Usage.Get(ctx, &stringbrowser.UsageParams{
		Start: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		log.Fatal(err)
	}
	for _, d := range r.Days {
		fmt.Printf("%s %d sessions $%.2f\n", d.Date, d.Sessions, d.Spend)
	}
	// Output:
	// 2026-12-01 2 sessions $1.00
	// 2026-12-02 1 sessions $0.50
}
