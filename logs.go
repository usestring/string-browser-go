package stringbrowser

import (
	"context"
	"encoding/json"
	"io"
	"iter"
	"net/http"
	"time"
)

const defaultFollowPoll = 2 * time.Second

// LogService reads what a session kept: its timeline with screen frames, and the network and
// console captures it was created with (SessionCreateParams.Capture).
type LogService struct{ c *Client }

// LogParams configures reading a log.
type LogParams struct {
	// Follow keeps reading a live session's log as it grows, until the session ends and the
	// log is complete. Without it, iteration stops at the end of what is kept now.
	Follow bool
	// PollInterval is the time between reads while following (2s by default).
	PollInterval time.Duration
	// Cursor starts from a page a previous call returned.
	Cursor string
	// Limit is the page size, 1 to 1000 (500 by default).
	Limit int
}

// LogPage is one page of a log.
type LogPage[T any] struct {
	State LogState
	// Total and Bytes count the entries kept, once State is LogComplete.
	Total int64
	Bytes int64
	// Dropped counts entries not kept: malformed, or past a bound.
	Dropped int64
	// Ended names the bound that stopped a capture before its session ended; empty when none
	// did.
	Ended LogBound
	Items []T
	// NextCursor reads on. It is empty once an ended session's log is all read; a live
	// session's last page has one, to ask again later.
	NextCursor string
}

// LogState is how complete a log is.
type LogState string

const (
	LogLive        LogState = "live"
	LogComplete    LogState = "complete"
	LogPartial     LogState = "partial"
	LogExpired     LogState = "expired"
	LogUnavailable LogState = "unavailable"
)

// LogBound is a bound that stops a capture early.
type LogBound string

const (
	// LogBoundEntries is the capture's entry count.
	LogBoundEntries LogBound = "entries"
	// LogBoundBytes is the capture's size.
	LogBoundBytes LogBound = "bytes"
	// LogBoundHostBudget is the host's ceiling shared by every session's captures.
	LogBoundHostBudget LogBound = "host_budget"
)

type logWire[T any] struct {
	State      LogState `json:"state"`
	Total      int64    `json:"total"`
	Bytes      int64    `json:"bytes"`
	Dropped    int64    `json:"dropped"`
	Ended      LogBound `json:"ended"`
	Entries    []T      `json:"entries"`
	Events     []T      `json:"events"`
	NextCursor *string  `json:"nextCursor"`
}

func (w *logWire[T]) page() *LogPage[T] {
	items := w.Entries
	if items == nil {
		items = w.Events
	}
	return &LogPage[T]{State: w.State, Total: w.Total, Bytes: w.Bytes, Dropped: w.Dropped, Ended: w.Ended, Items: items, NextCursor: deref(w.NextCursor)}
}

func logPage[T any](ctx context.Context, c *Client, path string, p LogParams, opts []RequestOption) (*LogPage[T], error) {
	var w logWire[T]
	err := c.do(ctx, &request{method: http.MethodGet, path: path, query: pageQuery(p.Cursor, p.Limit), idempotent: true}, &w, opts)
	if err != nil {
		return nil, err
	}
	return w.page(), nil
}

func logAll[T any](ctx context.Context, c *Client, path string, params *LogParams, opts []RequestOption) iter.Seq2[T, error] {
	start := deref(params)
	every := start.PollInterval
	if every <= 0 {
		every = defaultFollowPoll
	}
	return func(yield func(T, error) bool) {
		var zero T
		p := start // per iteration, so ranging twice reads from the start twice
		for {
			page, err := logPage[T](ctx, c, path, p, opts)
			if err != nil {
				yield(zero, err)
				return
			}
			for _, it := range page.Items {
				if !yield(it, nil) {
					return
				}
			}
			if page.NextCursor == "" {
				return
			}
			p.Cursor = page.NextCursor
			if len(page.Items) > 0 {
				continue
			}
			if !p.Follow || page.State != LogLive {
				return
			}
			t := time.NewTimer(every)
			select {
			case <-ctx.Done():
				t.Stop()
				yield(zero, ctx.Err())
				return
			case <-t.C:
			}
		}
	}
}

// TimelineEvent is one entry of a session's timeline. Which fields are set depends on Type.
type TimelineEvent struct {
	// Type is "navigated", "tab_opened", "challenge_detected", "frame" and so on.
	Type string    `json:"type"`
	At   time.Time `json:"at"`
	// FrameURL, Width and Height describe a "frame": a picture of the screen, read with Frame.
	FrameURL    string `json:"frameUrl,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	TargetID    string `json:"targetId,omitempty"`
	OpenerID    string `json:"openerId,omitempty"`
	URL         string `json:"url,omitempty"`
	Host        string `json:"host,omitempty"`
	Method      string `json:"method,omitempty"`
	Code        string `json:"code,omitempty"`
	Reason      string `json:"reason,omitempty"`
	DeniedBy    string `json:"deniedBy,omitempty"`
	Port        int    `json:"port,omitempty"`
	Rule        string `json:"rule,omitempty"`
	Count       int    `json:"count,omitempty"`
	ChallengeID string `json:"challengeId,omitempty"`
	// From and To are the exit before and after an "exit_changed", or a proxy rule's exit
	// before and after a "proxy_rule_exit".
	From *TimelineExit `json:"from,omitempty"`
	To   *TimelineExit `json:"to,omitempty"`
	// Outcome is what happened to a proxy rule's exit on a "proxy_rule_exit": "bound",
	// "changed" or "lost".
	Outcome string `json:"outcome,omitempty"`
	// FrameID, Origin, ToolName, Status and Duration describe a "tool_called": a call to a
	// tool a page published (SessionCreateParams.WebMCP). The call's input and output are
	// never kept.
	FrameID  string `json:"frameId,omitempty"`
	Origin   string `json:"origin,omitempty"`
	ToolName string `json:"toolName,omitempty"`
	// Status is how the call ended: "completed", "canceled", "error", or why the page never
	// answered, such as "page_unloaded".
	Status string `json:"status,omitempty"`
	// Duration is from the call to its end; the API sends it in milliseconds.
	Duration time.Duration `json:"durationMs,omitempty"`
}

func (e *TimelineEvent) UnmarshalJSON(b []byte) error {
	type alias TimelineEvent
	aux := struct {
		*alias
		Duration millis `json:"durationMs"`
	}{alias: (*alias)(e)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	e.Duration = time.Duration(aux.Duration)
	return nil
}

func (e TimelineEvent) MarshalJSON() ([]byte, error) {
	type alias TimelineEvent
	return json.Marshal(struct {
		alias
		Duration millis `json:"durationMs,omitempty"`
	}{alias(e), millis(e.Duration)})
}

// TimelineExit is an exit as the timeline names it: a session's Exit without its proxy session.
type TimelineExit struct {
	Type     ProxyType `json:"type,omitempty"`
	Country  string    `json:"country,omitempty"`
	Timezone string    `json:"timezone,omitempty"`
	IP       string    `json:"ip,omitempty"`
}

// NetworkEntry is one request of a network capture.
type NetworkEntry struct {
	N int64 `json:"n"`
	// ID is the request, the same across its redirect hops.
	ID string `json:"id"`
	// Hop is 0 for the request as made, 1 for its first redirect, and so on.
	Hop               int             `json:"hop"`
	At                time.Time       `json:"at"`
	FrameID           string          `json:"frameId,omitempty"`
	Initiator         string          `json:"initiator,omitempty"`
	ResourceType      string          `json:"resourceType,omitempty"`
	Method            string          `json:"method"`
	URL               string          `json:"url"`
	RequestHeaders    []CaptureHeader `json:"requestHeaders,omitempty"`
	Status            int             `json:"status"`
	StatusText        string          `json:"statusText,omitempty"`
	HTTPVersion       string          `json:"httpVersion,omitempty"`
	Protocol          string          `json:"protocol,omitempty"`
	ResponseHeaders   []CaptureHeader `json:"responseHeaders,omitempty"`
	RedirectTo        string          `json:"redirectTo,omitempty"`
	FromCache         bool            `json:"fromCache,omitempty"`
	FromServiceWorker bool            `json:"fromServiceWorker,omitempty"`
	EncodedBytes      int64           `json:"encodedBytes"`
	DecodedBytes      int64           `json:"decodedBytes"`
	// Wait is from the request's start to its response head; the API sends it in milliseconds.
	Wait time.Duration `json:"waitMs,omitempty"`
	// Receive is from the response head to the end of the body; the API sends it in
	// milliseconds.
	Receive   time.Duration `json:"receiveMs,omitempty"`
	Error     string        `json:"error,omitempty"`
	Canceled  bool          `json:"canceled,omitempty"`
	Truncated bool          `json:"truncated,omitempty"`
}

func (e *NetworkEntry) UnmarshalJSON(b []byte) error {
	type alias NetworkEntry
	aux := struct {
		*alias
		Wait    millis `json:"waitMs"`
		Receive millis `json:"receiveMs"`
	}{alias: (*alias)(e)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	e.Wait, e.Receive = time.Duration(aux.Wait), time.Duration(aux.Receive)
	return nil
}

func (e NetworkEntry) MarshalJSON() ([]byte, error) {
	type alias NetworkEntry
	return json.Marshal(struct {
		alias
		Wait    millis `json:"waitMs,omitempty"`
		Receive millis `json:"receiveMs,omitempty"`
	}{alias(e), millis(e.Wait), millis(e.Receive)})
}

// CaptureHeader is one HTTP header of a captured request or response.
type CaptureHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ConsoleEntry is one console message or uncaught exception.
type ConsoleEntry struct {
	N  int64     `json:"n"`
	At time.Time `json:"at"`
	// Kind is "console" or "exception".
	Kind string `json:"kind"`
	// Level is the console call ("log", "error", "warning", ...); empty for an exception.
	Level     string       `json:"level,omitempty"`
	Text      string       `json:"text"`
	TargetID  string       `json:"targetId,omitempty"`
	URL       string       `json:"url,omitempty"`
	Line      int          `json:"line,omitempty"`
	Column    int          `json:"column,omitempty"`
	Stack     []StackFrame `json:"stack,omitempty"`
	Truncated bool         `json:"truncated,omitempty"`
}

// StackFrame is one frame of an exception's stack.
type StackFrame struct {
	Function string `json:"function,omitempty"`
	URL      string `json:"url,omitempty"`
	Line     int    `json:"line,omitempty"`
	Column   int    `json:"column,omitempty"`
}

// List iterates the session's timeline.
func (s *LogService) List(ctx context.Context, sessionID string, params *LogParams, opts ...RequestOption) iter.Seq2[*TimelineEvent, error] {
	return logAll[*TimelineEvent](ctx, s.c, sessionPath(sessionID, "logs"), params, opts)
}

// ListPage reads one page of the session's timeline.
func (s *LogService) ListPage(ctx context.Context, sessionID string, params *LogParams, opts ...RequestOption) (*LogPage[*TimelineEvent], error) {
	return logPage[*TimelineEvent](ctx, s.c, sessionPath(sessionID, "logs"), deref(params), opts)
}

// Network iterates the session's network capture.
func (s *LogService) Network(ctx context.Context, sessionID string, params *LogParams, opts ...RequestOption) iter.Seq2[*NetworkEntry, error] {
	return logAll[*NetworkEntry](ctx, s.c, sessionPath(sessionID, "logs", "network"), params, opts)
}

// NetworkPage reads one page of the session's network capture.
func (s *LogService) NetworkPage(ctx context.Context, sessionID string, params *LogParams, opts ...RequestOption) (*LogPage[*NetworkEntry], error) {
	return logPage[*NetworkEntry](ctx, s.c, sessionPath(sessionID, "logs", "network"), deref(params), opts)
}

// Console iterates the session's console capture.
func (s *LogService) Console(ctx context.Context, sessionID string, params *LogParams, opts ...RequestOption) iter.Seq2[*ConsoleEntry, error] {
	return logAll[*ConsoleEntry](ctx, s.c, sessionPath(sessionID, "logs", "console"), params, opts)
}

// ConsolePage reads one page of the session's console capture.
func (s *LogService) ConsolePage(ctx context.Context, sessionID string, params *LogParams, opts ...RequestOption) (*LogPage[*ConsoleEntry], error) {
	return logPage[*ConsoleEntry](ctx, s.c, sessionPath(sessionID, "logs", "console"), deref(params), opts)
}

// HAR returns the session's network capture as a HAR document.
func (s *LogService) HAR(ctx context.Context, sessionID string, opts ...RequestOption) (json.RawMessage, error) {
	var out json.RawMessage
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: sessionPath(sessionID, "logs", "har"), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return out, nil
}

// Frame returns a timeline frame, a JPEG picture of the screen. frame is the last segment of
// a "frame" event's FrameURL: the frame's number, such as "12", or "2-12" for one taken after
// the session moved hosts.
func (s *LogService) Frame(ctx context.Context, sessionID, frame string, opts ...RequestOption) ([]byte, error) {
	resp, err := s.c.send(ctx, &request{
		method:     http.MethodGet,
		path:       sessionPath(sessionID, "logs", "frames", frame),
		idempotent: true,
		accept:     "image/jpeg",
	}, opts)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}
