package stringbrowser

import (
	"context"
	"iter"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// createSlack is added to a create's queueing time for its per-attempt timeout, so a
	// create waiting for capacity is not cut off.
	createSlack = 60 * time.Second
	// defaultCreateQueue is the API's queueing time when SessionCreateParams.Queue is unset.
	defaultCreateQueue = 20 * time.Second
	defaultSessionPoll = 2 * time.Second
)

// SessionService starts, reads and ends sessions. Its fields reach a session's parts.
type SessionService struct {
	Links     *LinkService
	Handoffs  *HandoffService
	Files     *FileService
	Recording *RecordingService
	Logs      *LogService

	c *Client
}

func newSessionService(c *Client) *SessionService {
	return &SessionService{
		c:         c,
		Links:     &LinkService{c: c},
		Handoffs:  &HandoffService{c: c},
		Files:     &FileService{c: c},
		Recording: &RecordingService{c: c},
		Logs:      &LogService{c: c},
	}
}

func sessionPath(id string, rest ...string) string {
	return endpoint(append([]string{"sessions", id}, rest...)...)
}

// Create starts a session and returns once its browser is bound; params may be nil for the
// defaults. Connect to the answer's CDPURL; its WatchURL opens the live view. A retried create
// never makes a second session: it carries an Idempotency-Key (WithIdempotencyKey to choose
// it). When the account is at its session limit the error is ErrRateLimit with
// CodeConcurrencyLimit, and its Concurrency says where the account stands.
func (s *SessionService) Create(ctx context.Context, params *SessionCreateParams, opts ...RequestOption) (*Session, error) {
	if params == nil {
		params = &SessionCreateParams{}
	}
	wait := defaultCreateQueue
	if params.Queue != nil {
		wait = *params.Queue
	}
	var out Session
	err := s.c.do(ctx, &request{
		method:         http.MethodPost,
		path:           "/sessions",
		json:           params,
		idempotencyKey: true,
		timeout:        wait + createSlack,
	}, &out, opts)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Get reads a session, live or ended.
func (s *SessionService) Get(ctx context.Context, id string, opts ...RequestOption) (*Session, error) {
	var out Session
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: sessionPath(id), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// List iterates the account's sessions, newest first, across pages, fetching each page as the
// loop reaches it. A listed session carries no CDPURL, WebDriverURL or WatchURL: read it with
// Get for those.
//
//	for s, err := range c.Sessions.List(ctx, nil) {
//		if err != nil { return err }
//		fmt.Println(s.ID, s.State)
//	}
func (s *SessionService) List(ctx context.Context, params *SessionListParams, opts ...RequestOption) iter.Seq2[*Session, error] {
	p := deref(params)
	return all(ctx, p.Cursor, func(ctx context.Context, cursor string) (*Page[*Session], error) {
		page := p
		page.Cursor = cursor
		return s.ListPage(ctx, &page, opts...)
	})
}

// ListPage reads one page of sessions.
func (s *SessionService) ListPage(ctx context.Context, params *SessionListParams, opts ...RequestOption) (*Page[*Session], error) {
	p := deref(params)
	q := pageQuery(p.Cursor, p.Limit)
	// Several values travel in one parameter, separated by commas.
	if len(p.State) > 0 {
		q.Set("state", joinComma(p.State))
	}
	if len(p.EndReason) > 0 {
		q.Set("endReason", joinComma(p.EndReason))
	}
	if p.Outcome != "" {
		q.Set("outcome", string(p.Outcome))
	}
	if p.Preset != "" {
		q.Set("preset", p.Preset)
	}
	if p.KeyID != 0 {
		q.Set("keyId", strconv.FormatInt(p.KeyID, 10))
	}
	if !p.CreatedAfter.IsZero() {
		q.Set("createdAfter", p.CreatedAfter.UTC().Format(time.RFC3339Nano))
	}
	if !p.CreatedBefore.IsZero() {
		q.Set("createdBefore", p.CreatedBefore.UTC().Format(time.RFC3339Nano))
	}
	addLabels(q, p.Labels)
	var out struct {
		Sessions   []*Session `json:"sessions"`
		NextCursor *string    `json:"nextCursor"`
	}
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: "/sessions", query: q, idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &Page[*Session]{Items: out.Sessions, NextCursor: deref(out.NextCursor)}, nil
}

// End ends a session. Ending one that has already ended succeeds.
func (s *SessionService) End(ctx context.Context, id string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{method: http.MethodDelete, path: sessionPath(id), idempotent: true}, nil, opts)
}

// Rotate replaces every signed URL of the session: connections made with the old CDPURL and
// WebDriverURL are closed, every live view link ends, and the answer carries a new CDPURL,
// WebDriverURL and WatchURL. To end one link and keep the rest, use Sessions.Links.End.
func (s *SessionService) Rotate(ctx context.Context, id string, opts ...RequestOption) (*Session, error) {
	return s.post(ctx, id, "rotate", opts)
}

// Pause closes the session's clients and pauses its browser in memory: tabs, page state,
// cookies and storage stay as they are, and paused time is billed at the paused rate. Pausing
// a paused session answers it as it is. The API refuses with ErrConflict while the session is
// starting, has an open handoff or a person in control, or is busy with another call
// (CodeSessionBusy, which is retryable).
func (s *SessionService) Pause(ctx context.Context, id string, opts ...RequestOption) (*Session, error) {
	return s.post(ctx, id, "pause", opts)
}

// Resume resumes a paused session; on an active one it answers the session as it is. A
// client's connect resumes a paused session too, so Resume is optional. It connects no client:
// a resumed session nobody connects to pauses again, or ends, as its settings say.
func (s *SessionService) Resume(ctx context.Context, id string, opts ...RequestOption) (*Session, error) {
	return s.post(ctx, id, "resume", opts)
}

// post sends one of the session's verbs, each safe to repeat, and reads the session back.
func (s *SessionService) post(ctx context.Context, id, verb string, opts []RequestOption) (*Session, error) {
	var out Session
	if err := s.c.do(ctx, &request{method: http.MethodPost, path: sessionPath(id, verb), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

func joinComma[T ~string](values []T) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = string(v)
	}
	return strings.Join(parts, ",")
}

// WaitForEnd polls the session until it ends and returns it, final usage included; params may
// be nil. The context bounds the wait; when it ends first the error is ErrWaitTimeout (or
// context.Canceled).
func (s *SessionService) WaitForEnd(ctx context.Context, id string, params *WaitParams, opts ...RequestOption) (*Session, error) {
	every := deref(params).PollInterval
	if every <= 0 {
		every = defaultSessionPoll
	}
	return poll(ctx, every, func() (*Session, bool, error) {
		sess, err := s.Get(ctx, id, opts...)
		if err != nil {
			return nil, false, err
		}
		return sess, sess.State == StateEnded, nil
	})
}
