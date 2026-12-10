package stringbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// HandoffService asks a person to finish a step in a session, such as signing in: the person
// opens the handoff's link, takes control, and presses Done or Can't complete. The session
// must have been created with Takeover.
type HandoffService struct{ c *Client }

// HandoffCreateParams asks for a handoff.
type HandoffCreateParams struct {
	// Message is what the person reads in the viewer, up to 1000 characters of plain text.
	// Required.
	Message string `json:"message"`
	// Timeout is how long the person has, 30s to 1h (10m by default), cut at the session's
	// end. The handoff ends HandoffExpired when it passes.
	Timeout *time.Duration `json:"timeout,omitempty"`
}

func (p HandoffCreateParams) MarshalJSON() ([]byte, error) {
	type alias HandoffCreateParams
	return json.Marshal(struct {
		alias
		Timeout *durationText `json:"timeout,omitempty"`
	}{alias(p), toText(p.Timeout)})
}

// HandoffCompleteParams ends a handoff as completed.
type HandoffCompleteParams struct {
	// Feedback is a note kept on the handoff, up to 500 characters.
	Feedback string `json:"feedback,omitempty"`
}

// Handoff is a step handed to a person.
type Handoff struct {
	ID    string       `json:"id"`
	State HandoffState `json:"state"`
	// Message is the create's message.
	Message string `json:"message,omitempty"`
	// URL is a takeover link scoped to this handoff, working until ExpiresAt. Set on Create's
	// answer and while the handoff is open.
	URL       string    `json:"url,omitempty"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
	// ClaimedAt is when a person last took control.
	ClaimedAt time.Time `json:"claimedAt,omitzero"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
	// EndedBy says who ended the handoff.
	EndedBy HandoffEndedBy `json:"endedBy,omitempty"`
	// Feedback is what the person, or Complete, wrote.
	Feedback string `json:"feedback,omitempty"`
}

// HandoffState is where a handoff is.
type HandoffState string

const (
	// HandoffPending waits for a person.
	HandoffPending HandoffState = "pending"
	// HandoffClaimed is while a person holds control through the handoff's link; it is pending
	// again when they let go.
	HandoffClaimed   HandoffState = "claimed"
	HandoffCompleted HandoffState = "completed"
	HandoffFailed    HandoffState = "failed"
	HandoffCanceled  HandoffState = "canceled"
	HandoffExpired   HandoffState = "expired"
)

// Ended reports whether the handoff is over: completed, failed, canceled or expired.
func (s HandoffState) Ended() bool {
	return s != HandoffPending && s != HandoffClaimed && s != ""
}

// HandoffEndedBy is who ended a handoff.
type HandoffEndedBy string

const (
	HandoffEndedByPerson HandoffEndedBy = "person"
	// HandoffEndedByCaller is a Complete or Cancel call.
	HandoffEndedByCaller HandoffEndedBy = "caller"
	// HandoffEndedBySystem is the timeout passing or the session ending.
	HandoffEndedBySystem HandoffEndedBy = "system"
)

func handoffPath(sessionID, handoffID string, rest ...string) string {
	return sessionPath(sessionID, append([]string{"handoffs", handoffID}, rest...)...)
}

// Create opens a handoff and returns it with its link, Handoff.URL, to give to the person. The
// API refuses with ErrConflict on a session created without Takeover (CodeTakeoverNotEnabled)
// and while another handoff of the session is open (CodeHandoffOpen). An open handoff keeps the
// session from its idle timeout and from pausing.
func (s *HandoffService) Create(ctx context.Context, sessionID string, params *HandoffCreateParams, opts ...RequestOption) (*Handoff, error) {
	if params == nil || params.Message == "" {
		return nil, errors.New("stringbrowser: HandoffCreateParams.Message is required")
	}
	var out Handoff
	err := s.c.do(ctx, &request{method: http.MethodPost, path: sessionPath(sessionID, "handoffs"), json: params, idempotencyKey: true}, &out, opts)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// List returns the session's handoffs, newest first.
func (s *HandoffService) List(ctx context.Context, sessionID string, opts ...RequestOption) ([]*Handoff, error) {
	var out struct {
		Handoffs []*Handoff `json:"handoffs"`
	}
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: sessionPath(sessionID, "handoffs"), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return out.Handoffs, nil
}

// Get reads a handoff. It works after the session has ended too.
func (s *HandoffService) Get(ctx context.Context, sessionID, handoffID string, opts ...RequestOption) (*Handoff, error) {
	var out Handoff
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: handoffPath(sessionID, handoffID), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// Complete ends a handoff as completed, for a caller that saw the step succeed; params may be
// nil. Control goes back to the session's clients and the handoff's links stop working. On a
// handoff that ended another way the error is ErrConflict with CodeHandoffEnded.
func (s *HandoffService) Complete(ctx context.Context, sessionID, handoffID string, params *HandoffCompleteParams, opts ...RequestOption) (*Handoff, error) {
	if params == nil {
		params = &HandoffCompleteParams{}
	}
	var out Handoff
	err := s.c.do(ctx, &request{method: http.MethodPost, path: handoffPath(sessionID, handoffID, "complete"), json: params, idempotent: true}, &out, opts)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Cancel ends a handoff as canceled. On a handoff that ended another way the error is
// ErrConflict with CodeHandoffEnded.
func (s *HandoffService) Cancel(ctx context.Context, sessionID, handoffID string, opts ...RequestOption) (*Handoff, error) {
	var out Handoff
	err := s.c.do(ctx, &request{method: http.MethodPost, path: handoffPath(sessionID, handoffID, "cancel"), idempotent: true}, &out, opts)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// WaitForEnd polls the handoff until it has ended and returns it; params may be nil. Read its
// State for how it ended. The context bounds the wait; when it ends first the error is
// ErrWaitTimeout (or context.Canceled).
func (s *HandoffService) WaitForEnd(ctx context.Context, sessionID, handoffID string, params *WaitParams, opts ...RequestOption) (*Handoff, error) {
	every := deref(params).PollInterval
	if every <= 0 {
		every = defaultSessionPoll
	}
	return poll(ctx, every, func() (*Handoff, bool, error) {
		h, err := s.Get(ctx, sessionID, handoffID, opts...)
		if err != nil {
			return nil, false, err
		}
		return h, h.State.Ended(), nil
	})
}
