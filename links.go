package stringbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// LinkService makes and ends links to a session that need no API key: watch links, takeover links
// that let a person take control, and replay links to its recording.
type LinkService struct{ c *Client }

// LinkParams asks for a link to a session.
type LinkParams struct {
	// Type is LinkWatch (view only), LinkTakeover (control; the session needs Takeover) or
	// LinkReplay (the recording, also after the session has ended).
	Type LinkType `json:"type"`
	// TTL is how long the link works, 10s to 1h (1h by default), never past the session.
	TTL *time.Duration `json:"ttl,omitempty"`
	// HandoffID scopes a takeover link to an open handoff of the session.
	HandoffID string `json:"handoffId,omitempty"`
	// ChallengeID scopes a takeover link to a challenge waiting for a person.
	ChallengeID string `json:"challengeId,omitempty"`
}

func (p LinkParams) MarshalJSON() ([]byte, error) {
	type alias LinkParams
	return json.Marshal(struct {
		alias
		TTL *durationText `json:"ttl,omitempty"`
	}{alias(p), toText(p.TTL)})
}

// LinkType is what a link lets its holder do.
type LinkType string

const (
	LinkWatch    LinkType = "watch"
	LinkTakeover LinkType = "takeover"
	// LinkReplay opens the replay of a session that recorded. Unlike the others it is also
	// made after the session has ended; a session with no recording answers ErrNotFound.
	LinkReplay LinkType = "replay"
)

// Link is a signed link to a session's live view.
type Link struct {
	// ID ends the link with End.
	ID   string   `json:"id"`
	Type LinkType `json:"type"`
	// URL opens the live view in a browser. Anyone with it can watch (or take control).
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Create makes a link to the session. It works before the first client attaches and while the
// session is paused.
func (s *LinkService) Create(ctx context.Context, sessionID string, params *LinkParams, opts ...RequestOption) (*Link, error) {
	if params == nil || params.Type == "" {
		return nil, errors.New("stringbrowser: LinkParams.Type is required")
	}
	var out Link
	err := s.c.do(ctx, &request{method: http.MethodPost, path: sessionPath(sessionID, "links"), json: params, idempotencyKey: true}, &out, opts)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// End stops one link working and closes its viewers. The session's other links and its CDPURL
// keep working; Sessions.Rotate ends every one instead.
func (s *LinkService) End(ctx context.Context, sessionID, linkID string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{method: http.MethodDelete, path: sessionPath(sessionID, "links", linkID), idempotent: true}, nil, opts)
}
