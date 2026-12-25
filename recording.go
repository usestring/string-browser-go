package stringbrowser

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// RecordingService starts, pauses and reads a session's recording.
type RecordingService struct{ c *Client }

// SessionRecording is a session's recording: one HLS playlist per tab, and one of the whole
// browser window when the session records it.
type SessionRecording struct {
	// StartedAt is when the recording started, the zero of every time in a replay.
	StartedAt time.Time `json:"startedAt"`
	// Duration is from StartedAt to the last moment recorded, or to now while the session
	// runs; the API sends it in milliseconds.
	Duration time.Duration `json:"durationMs"`
	// Recorded is the time actually recorded, which leaves out the times recording was paused;
	// the API sends it in milliseconds.
	Recorded time.Duration  `json:"recordedMs"`
	State    RecordingState `json:"state"`
	Tabs     []RecordingTab `json:"tabs"`
	// Window is the track of the whole browser window, of a session created with Takeover and
	// RecordWindow. It is nil for any other recording, and until the track has its first
	// segment; with it and no tab's playlist yet, Tabs is empty.
	Window *RecordingWindow `json:"window,omitempty"`
	// Manifest is a signed read-only link to the tab manifest.
	Manifest string `json:"manifest"`
	// ExpiresAt is when the signed links stop working; Get again for fresh ones.
	ExpiresAt time.Time `json:"expiresAt"`
}

func (r *SessionRecording) UnmarshalJSON(b []byte) error {
	type alias SessionRecording
	aux := struct {
		*alias
		Duration millis `json:"durationMs"`
		Recorded millis `json:"recordedMs"`
	}{alias: (*alias)(r)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	r.Duration, r.Recorded = time.Duration(aux.Duration), time.Duration(aux.Recorded)
	return nil
}

func (r SessionRecording) MarshalJSON() ([]byte, error) {
	type alias SessionRecording
	return json.Marshal(struct {
		alias
		Duration millis `json:"durationMs"`
		Recorded millis `json:"recordedMs"`
	}{alias(r), millis(r.Duration), millis(r.Recorded)})
}

// RecordingState is how complete a recording is.
type RecordingState string

const (
	// RecordingLive is while the session runs.
	RecordingLive RecordingState = "live"
	// RecordingComplete is every file of an ended session's recording in.
	RecordingComplete RecordingState = "complete"
	// RecordingPartial is an ended session's recording before that, or with files lost.
	RecordingPartial RecordingState = "partial"
)

// RecordingTab is one tab's recording.
type RecordingTab struct {
	TargetID string `json:"targetId"`
	// Title is the title of the first page the tab recorded.
	Title string    `json:"title"`
	Start time.Time `json:"start"`
	// End is nil while the tab still records.
	End *time.Time `json:"end"`
	// Playlist is the tab's HLS media playlist, a signed link any player can open.
	Playlist string `json:"playlist"`
}

// RecordingWindow is the recording of the whole browser window: tab strip, address bar, page,
// and the dialogs and popups over it.
type RecordingWindow struct {
	Start time.Time `json:"start"`
	// End is nil while the window still records.
	End *time.Time `json:"end"`
	// Playlist is the window's HLS media playlist, a signed link any player can open.
	Playlist string `json:"playlist"`
}

// Get returns the session's recording, with signed links to play it.
func (s *RecordingService) Get(ctx context.Context, sessionID string, opts ...RequestOption) (*SessionRecording, error) {
	var out SessionRecording
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: sessionPath(sessionID, "recording"), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// Start starts recording a live session, or resumes a paused recording in the same recording.
// It works on a session created without Record.
func (s *RecordingService) Start(ctx context.Context, sessionID string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{method: http.MethodPost, path: sessionPath(sessionID, "recording", "start"), idempotent: true}, nil, opts)
}

// Pause pauses recording; Start resumes it. The recording ends with the session.
func (s *RecordingService) Pause(ctx context.Context, sessionID string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{method: http.MethodPost, path: sessionPath(sessionID, "recording", "pause"), idempotent: true}, nil, opts)
}
