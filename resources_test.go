package stringbrowser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestUploadAndDownload(t *testing.T) {
	f, c := newFake(t)
	content := []byte("hello world")
	sum := sha256.Sum256(content)
	var fail atomic.Bool
	f.handle("PUT /v1/sessions/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		if fail.CompareAndSwap(true, false) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, 201, fixture(t, "file.json"))
	})
	f.handle("GET /v1/sessions/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		digest := sum[:]
		if r.URL.Query().Get("path") == "downloads/bad" {
			digest = make([]byte, sha256.Size)
		}
		w.Header().Set("Repr-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(digest)+":")
		_, _ = w.Write(content)
	})

	fail.Store(true)
	file, err := c.Sessions.Files.Upload(context.Background(), "iad_x", "report.pdf", bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	if file.BrowserPath == "" || file.Path != "uploads/report.pdf" || file.State != FileCompleted {
		t.Errorf("file = %+v", file)
	}
	reqs := f.requests()
	if len(reqs) != 2 || !bytes.Equal(reqs[1].Body, content) {
		t.Fatalf("the retried upload did not resend the whole body: %d requests", len(reqs))
	}
	if reqs[1].Query["name"][0] != "report.pdf" || reqs[1].Header.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("upload request = %+v", reqs[1])
	}

	rc, err := c.Sessions.Files.Download(context.Background(), "iad_x", "downloads/good", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("download = %q, %v", got, err)
	}

	rc, err = c.Sessions.Files.Download(context.Background(), "iad_x", "downloads/bad", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(rc)
	rc.Close()
	if !errors.Is(err, ErrIntegrity) {
		t.Fatalf("err = %v, want ErrIntegrity", err)
	}
}

func TestDeleteFile(t *testing.T) {
	f, c := newFake(t)
	f.handle("DELETE /v1/sessions/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	if err := c.Sessions.Files.Delete(t.Context(), "iad_x", "downloads/r.csv"); err != nil {
		t.Fatal(err)
	}
	if r := f.last(); r.Method != http.MethodDelete || r.Path != "/v1/sessions/iad_x/files" || r.Query["path"][0] != "downloads/r.csv" {
		t.Errorf("request = %s %s %v", r.Method, r.Path, r.Query)
	}
	if err := c.Sessions.Files.DeleteAll(t.Context(), "iad_x"); err != nil {
		t.Fatal(err)
	}
	if r := f.last(); r.Query["all"][0] != "true" || r.Query["path"] != nil {
		t.Errorf("DeleteAll query = %v", r.Query)
	}
}

func TestFilesSettings(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/files/settings", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []byte(`{"keepFor":"7d"}`))
	})
	f.handle("PATCH /v1/files/settings", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []byte(`{"keepFor":"30d"}`))
	})
	got, err := c.Files.Settings(t.Context())
	if err != nil || got.KeepFor != KeepFor7d {
		t.Fatalf("Settings = %+v, %v", got, err)
	}
	got, err = c.Files.UpdateSettings(t.Context(), &FilesSettingsUpdateParams{KeepFor: KeepFor30d})
	if err != nil || got.KeepFor != KeepFor30d {
		t.Fatalf("UpdateSettings = %+v, %v", got, err)
	}
	if body := string(f.last().Body); body != `{"keepFor":"30d"}` {
		t.Errorf("PATCH body = %s", body)
	}
}

func TestFilesSettingsDestination(t *testing.T) {
	f, c := newFake(t)
	f.handle("PATCH /v1/files/settings", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []byte(`{"keepFor":"7d","destination":{"kind":"s3","bucket":"acme-downloads","region":"us-east-1","accessKeyId":"AKIA…WXYZ","secretAccessKey":"…9f3a","prefix":"string/","state":"verifying"}}`))
	})
	got, err := c.Files.UpdateSettings(t.Context(), &FilesSettingsUpdateParams{Destination: &FilesDestinationParams{
		Kind: DestinationS3, Bucket: "acme-downloads", Region: "us-east-1", AccessKeyID: "AKIAEXAMPLEWXYZ", SecretAccessKey: "not-a-real-secret", Prefix: "string/",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if d := got.Destination; d == nil || d.Kind != DestinationS3 || d.State != DestinationVerifying || d.Bucket != "acme-downloads" || d.CheckedAt != nil {
		t.Errorf("destination = %+v", d)
	}
	want := `{"destination":{"kind":"s3","bucket":"acme-downloads","region":"us-east-1","accessKeyId":"AKIAEXAMPLEWXYZ","secretAccessKey":"not-a-real-secret","prefix":"string/"}}`
	if body := string(f.last().Body); body != want {
		t.Errorf("PATCH body = %s", body)
	}

	// Removing the destination sends an explicit null; an answer with a null has none.
	f2, c2 := newFake(t)
	f2.handle("PATCH /v1/files/settings", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []byte(`{"keepFor":"7d","destination":null}`))
	})
	got, err = c2.Files.UpdateSettings(t.Context(), &FilesSettingsUpdateParams{RemoveDestination: true})
	if err != nil || got.Destination != nil {
		t.Fatalf("UpdateSettings = %+v, %v", got, err)
	}
	if body := string(f2.last().Body); body != `{"destination":null}` {
		t.Errorf("PATCH body = %s", body)
	}

	// Nothing to change, and both a destination and its removal, never reach the API.
	if _, err := c2.Files.UpdateSettings(t.Context(), &FilesSettingsUpdateParams{}); err == nil {
		t.Error("an empty update was sent")
	}
	if _, err := c2.Files.UpdateSettings(t.Context(), &FilesSettingsUpdateParams{RemoveDestination: true, Destination: &FilesDestinationParams{Kind: DestinationAzure}}); err == nil {
		t.Error("an update that sets and removes the destination was sent")
	}
	if n := len(f2.requests()); n != 1 {
		t.Errorf("%d requests reached the API, want 1", n)
	}
}

func TestUploadFromAFileIsRetriedAndLeftOpen(t *testing.T) {
	f, c := newFake(t)
	var fail atomic.Bool
	fail.Store(true)
	f.handle("PUT /v1/sessions/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength != 6 {
			t.Errorf("Content-Length = %d, want 6", r.ContentLength)
		}
		if fail.CompareAndSwap(true, false) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, 201, fixture(t, "file.json"))
	})
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("skip:upload"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Seek(5, io.SeekStart); err != nil { // send from the reader's position
		t.Fatal(err)
	}
	if _, err := c.Sessions.Files.Upload(context.Background(), "iad_x", "a.txt", file); err != nil {
		t.Fatal(err)
	}
	reqs := f.requests()
	if len(reqs) != 2 || string(reqs[0].Body) != "upload" || string(reqs[1].Body) != "upload" {
		t.Fatalf("bodies = %q", reqs)
	}
	if _, err := file.Stat(); err != nil {
		t.Errorf("Upload closed the caller's file: %v", err)
	}
}

func TestUploadFromAPlainReaderIsSentOnce(t *testing.T) {
	f, c := newFake(t)
	f.handle("PUT /v1/sessions/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	_, err := c.Sessions.Files.Upload(context.Background(), "iad_x", "a", io.MultiReader(strings.NewReader("x")))
	if err == nil {
		t.Fatal("no error")
	}
	if got := len(f.requests()); got != 1 {
		t.Errorf("a body that cannot be replayed was sent %d times", got)
	}
}

func TestWaitForDownload(t *testing.T) {
	f, c := newFake(t)
	var calls atomic.Int32
	f.handle("GET /v1/sessions/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		old := `{"path":"downloads/old","guid":"g-old","size":1,"state":"completed"}`
		switch calls.Add(1) {
		case 1:
			writeJSON(w, 200, []byte(`{"files":[`+old+`]}`))
		case 2:
			writeJSON(w, 200, []byte(`{"files":[`+old+`,{"path":"downloads/new","guid":"g-new","size":5,"totalSize":10,"state":"in_progress"}]}`))
		default:
			writeJSON(w, 200, []byte(`{"files":[`+old+`,{"path":"downloads/new","guid":"g-new","size":10,"state":"completed","suggestedFilename":"r.csv"}]}`))
		}
	})
	file, err := c.Sessions.Files.WaitForDownload(context.Background(), "iad_x", &WaitDownloadParams{PollInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if file.GUID != "g-new" || file.SuggestedFilename != "r.csv" {
		t.Errorf("file = %+v", file)
	}
}

func TestWaitForDownloadTimesOut(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []byte(`{"files":[]}`))
	})
	_, err := c.Sessions.Files.WaitForDownload(t.Context(), "iad_x", &WaitDownloadParams{Timeout: 30 * time.Millisecond, PollInterval: time.Millisecond})
	if !errors.Is(err, ErrWaitTimeout) {
		t.Fatalf("err = %v, want ErrWaitTimeout", err)
	}
}

func TestLogsFollowAndStop(t *testing.T) {
	f, c := newFake(t)
	var calls atomic.Int32
	f.handle("GET /v1/sessions/{id}/logs/console", func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			writeJSON(w, 200, fixture(t, "console_page.json")) // live, 2 entries, cursor c2
		case 2:
			if r.URL.Query().Get("cursor") != "c2" {
				t.Errorf("cursor = %q", r.URL.Query().Get("cursor"))
			}
			writeJSON(w, 200, []byte(`{"state":"live","entries":[],"nextCursor":"c2"}`))
		default:
			writeJSON(w, 200, []byte(`{"state":"complete","total":3,"entries":[{"n":3,"at":"2026-12-05T16:00:04Z","kind":"console","text":"bye"}],"nextCursor":null}`))
		}
	})
	var texts []string
	for e, err := range c.Sessions.Logs.Console(context.Background(), "iad_x", &LogParams{Follow: true, PollInterval: time.Millisecond}) {
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, e.Text)
	}
	if strings.Join(texts, ",") != "boom,TypeError: x is undefined,bye" {
		t.Errorf("entries = %v", texts)
	}

	calls.Store(0)
	n := 0
	for _, err := range c.Sessions.Logs.Console(context.Background(), "iad_x", nil) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 2 {
		t.Errorf("without Follow read %d entries, want the 2 kept now", n)
	}
}

func TestTimelineAndNetworkPages(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/sessions/{id}/logs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, fixture(t, "timeline_page.json"))
	})
	f.handle("GET /v1/sessions/{id}/logs/network", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, fixture(t, "network_page.json"))
	})
	f.handle("GET /v1/sessions/{id}/logs/frames/{n}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte{0xff, 0xd8, 0xff})
	})
	page, err := c.Sessions.Logs.ListPage(context.Background(), "iad_x", nil)
	if err != nil {
		t.Fatal(err)
	}
	if page.State != LogComplete || len(page.Items) != 5 || page.Items[3].Width != 1280 || page.NextCursor != "" {
		t.Errorf("timeline page = %+v", page)
	}
	np, err := c.Sessions.Logs.NetworkPage(context.Background(), "iad_x", &LogParams{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if np.Total != 1 || np.Items[0].Status != 200 || np.Items[0].ResponseHeaders[0].Name != "content-type" {
		t.Errorf("network page = %+v", np)
	}
	if e := np.Items[0]; e.Wait != 40500*time.Microsecond || e.Receive != 3200*time.Microsecond {
		t.Errorf("wait, receive = %s, %s; want 40.5ms, 3.2ms", e.Wait, e.Receive)
	}
	if f.last().Query["limit"][0] != "10" {
		t.Errorf("limit not sent")
	}
	jpeg, err := c.Sessions.Logs.Frame(context.Background(), "iad_x", "2-1")
	if err != nil || len(jpeg) != 3 {
		t.Fatalf("frame = %v, %v", jpeg, err)
	}
}

func TestMillisecondFieldsRoundTrip(t *testing.T) {
	var ev TimelineEvent
	if err := json.Unmarshal([]byte(`{"type":"tool_called","at":"2026-12-05T16:00:00Z","toolName":"search","durationMs":1250}`), &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Duration != 1250*time.Millisecond || ev.ToolName != "search" {
		t.Errorf("event = %+v", ev)
	}
	var page logWire[NetworkEntry]
	if err := json.Unmarshal([]byte(`{"state":"partial","ended":"host_budget","entries":[]}`), &page); err != nil {
		t.Fatal(err)
	}
	if page.page().Ended != LogBoundHostBudget {
		t.Errorf("ended = %q", page.page().Ended)
	}
	for _, tc := range []struct {
		v    any
		want []string
	}{
		{NetworkEntry{Wait: 40500 * time.Microsecond}, []string{`"waitMs":40.5`}},
		{UsageDay{Date: "2026-12-02", UsageFigures: UsageFigures{Active: time.Second}}, []string{`{"date":"2026-12-02",`, `"activeMs":1000`}},
	} {
		b, err := json.Marshal(tc.v)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range tc.want {
			if !strings.Contains(string(b), w) {
				t.Errorf("%T = %s; want it to hold %s", tc.v, b, w)
			}
		}
	}
}

func TestExtensionUploadPicksTheContentType(t *testing.T) {
	f, c := newFake(t)
	f.handle("POST /v1/extensions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, fixture(t, "extension.json"))
	})
	if _, err := c.Extensions.Upload(context.Background(), strings.NewReader("PK\x03\x04rest")); err != nil {
		t.Fatal(err)
	}
	if ct := f.last().Header.Get("Content-Type"); ct != "application/zip" {
		t.Errorf("zip sent as %q", ct)
	}
	if _, err := c.Extensions.Upload(context.Background(), strings.NewReader("Cr24rest")); err != nil {
		t.Fatal(err)
	}
	if ct := f.last().Header.Get("Content-Type"); ct != "application/x-chrome-extension" {
		t.Errorf("crx sent as %q", ct)
	}
	if _, err := c.Extensions.Upload(context.Background(), strings.NewReader("nope")); err == nil {
		t.Error("a package that is neither zip nor CRX was sent")
	}
}

func TestPresetConfigRoundTrips(t *testing.T) {
	f, c := newFake(t)
	f.handle("PUT /v1/presets/{name}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, fixture(t, "preset.json"))
	})
	p, err := c.Presets.Publish(context.Background(), "scraper", &SessionCreateParams{Timeout: new(15 * time.Minute), Solve: SolvePaid, KeepAlive: new(true), PauseDelay: new(time.Minute), Size: SizeLarge})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(f.last().Body); got != `{"config":{"size":"large","keepAlive":true,"solve":"paid","timeout":"15m","pauseDelay":"1m"}}` {
		t.Errorf("body = %s", got)
	}
	if p.Config.Size != SizeLarge {
		t.Errorf("preset size = %q", p.Config.Size)
	}
	if p.Config.PauseDelay == nil || *p.Config.PauseDelay != time.Minute {
		t.Errorf("preset pause delay = %v", p.Config.PauseDelay)
	}
	if p.Version != 2 || *p.Config.Timeout != 15*time.Minute || p.Config.Idle.Duration() != 2*time.Minute || p.Config.Proxy.Country != "DE" {
		t.Errorf("preset = %+v", p)
	}
}

func TestUsageReport(t *testing.T) {
	f, c := newFake(t)
	f.handle("GET /v1/usage", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, fixture(t, "usage_report.json"))
	})
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	rep, err := c.Usage.Get(context.Background(), &UsageParams{Start: start, GroupBy: "labels.team", Labels: map[string]string{"env": "prod"}})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total.Spend != 1.5 || len(rep.Days) != 2 || rep.Days[1].PaidSolves != 1 || rep.Keys[0].ID != 7 || rep.Labels[0].Value != nil {
		t.Errorf("report = %+v", rep)
	}
	if rep.Total.Active != 10*time.Minute || rep.Days[1].Date != "2026-12-02" || rep.Days[1].Active != 200*time.Second || *rep.Keys[0].Name != "prod" {
		t.Errorf("report rows lost a field: %+v", rep)
	}
	q := f.last().Query
	if q["start"][0] != "2026-12-01T00:00:00Z" || q["groupBy"][0] != "labels.team" || q["labels.env"][0] != "prod" {
		t.Errorf("query = %v", q)
	}
	if _, err := c.Usage.Get(context.Background(), &UsageParams{}); err == nil {
		t.Error("a report without a start was asked for")
	}
}

func TestUsageReportIncludedSolves(t *testing.T) {
	get := func(body []byte) *UsageReport {
		t.Helper()
		f, c := newFake(t)
		f.handle("GET /v1/usage", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, body)
		})
		rep, err := c.Usage.Get(context.Background(), &UsageParams{Start: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	body := fixture(t, "usage_report.json")
	rep := get(body)
	if rep.IncludedSolves == nil || *rep.IncludedSolves != (IncludedSolves{Month: "2027-01", Included: 15, Used: 4, Left: 11}) {
		t.Errorf("included solves = %+v", rep.IncludedSolves)
	}

	// A plan that includes no standard paid solves sends no member: the field is nil, which a
	// zero-valued struct would hide.
	var without map[string]json.RawMessage
	if err := json.Unmarshal(body, &without); err != nil {
		t.Fatal(err)
	}
	delete(without, "includedSolves")
	body, err := json.Marshal(without)
	if err != nil {
		t.Fatal(err)
	}
	rep = get(body)
	if rep.IncludedSolves != nil {
		t.Errorf("a report without included solves read %+v", rep.IncludedSolves)
	}
	if rep.SpendCap == nil || rep.Total.Spend != 1.5 {
		t.Errorf("a report without included solves lost a field: %+v", rep)
	}
	out, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("includedSolves")) {
		t.Errorf("a report without included solves encodes one: %s", out)
	}
}

func TestUsageAlertUpdateCanRemoveTheBudget(t *testing.T) {
	f, c := newFake(t)
	f.handle("PATCH /v1/usage/alerts/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, fixture(t, "usage_alert.json"))
	})
	a, err := c.Usage.Alerts.Update(context.Background(), "alr_x", &UsageAlertUpdateParams{RemoveBudget: true, Thresholds: []AlertThreshold{ThresholdAmount(50)}})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(f.last().Body); got != `{"thresholds":[{"amount":50}],"budget":null}` {
		t.Errorf("body = %s", got)
	}
	if a.Thresholds[0].Percent != 80 || a.Scope.Labels["team"] != "data" {
		t.Errorf("alert = %+v", a)
	}
	if _, err := c.Usage.Alerts.Update(context.Background(), "alr_x", &UsageAlertUpdateParams{RemoveBudget: true, Budget: new(1.0)}); err == nil {
		t.Error("Budget and RemoveBudget together were sent")
	}
}

func TestLinksAndRecording(t *testing.T) {
	f, c := newFake(t)
	f.handle("POST /v1/sessions/{id}/links", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, fixture(t, "link.json"))
	})
	f.handle("DELETE /v1/sessions/{id}/links/{link}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	f.handle("GET /v1/sessions/{id}/recording", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, fixture(t, "recording.json"))
	})
	f.handle("POST /v1/sessions/{id}/recording/pause", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	l, err := c.Sessions.Links.Create(context.Background(), "iad_x", &LinkParams{Type: LinkTakeover, TTL: new(5 * time.Minute), HandoffID: "hof_1"})
	if err != nil {
		t.Fatal(err)
	}
	if l.Type != LinkTakeover || f.last().Header.Get("Idempotency-Key") == "" {
		t.Errorf("link = %+v", l)
	}
	if got := string(f.last().Body); got != `{"type":"takeover","handoffId":"hof_1","ttl":"5m"}` {
		t.Errorf("body = %s", got)
	}
	if err := c.Sessions.Links.End(context.Background(), "iad_x", l.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.last().Path; got != "/v1/sessions/iad_x/links/"+l.ID {
		t.Errorf("End path = %s", got)
	}
	rec, err := c.Sessions.Recording.Get(context.Background(), "iad_x")
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Tabs) != 2 || rec.Tabs[1].End != nil || rec.Tabs[0].End == nil {
		t.Errorf("recording = %+v", rec)
	}
	if rec.State != RecordingLive || rec.Duration != 5*time.Minute || rec.Recorded != 4*time.Minute || rec.StartedAt.IsZero() {
		t.Errorf("recording times = %+v", rec)
	}
	if err := c.Sessions.Recording.Pause(context.Background(), "iad_x"); err != nil {
		t.Fatal(err)
	}
}
