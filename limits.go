package stringbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// LimitService reads what a session create is held to.
type LimitService struct{ c *Client }

// Limits is what a create is held to and where the account stands. A limit the plan does not
// set is nil.
type Limits struct {
	// ConcurrentSessions is the limit on sessions live at once.
	ConcurrentSessions *Concurrency `json:"concurrentSessions,omitempty"`
	// CreatesPerMinute is the limit on session creates a minute.
	CreatesPerMinute *CreateRate `json:"createsPerMinute,omitempty"`
	// MaxTimeout is the longest SessionCreateParams.Timeout a create takes.
	MaxTimeout time.Duration `json:"maxTimeout"`
	// DefaultTimeout is the Timeout a create runs with when it names none and no KeepAlive.
	DefaultTimeout time.Duration `json:"defaultTimeout"`
}

func (l *Limits) UnmarshalJSON(b []byte) error {
	type alias Limits
	aux := struct {
		*alias
		MaxTimeout     *durationText `json:"maxTimeout"`
		DefaultTimeout *durationText `json:"defaultTimeout"`
	}{alias: (*alias)(l)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	l.MaxTimeout = deref(fromText(aux.MaxTimeout))
	l.DefaultTimeout = deref(fromText(aux.DefaultTimeout))
	return nil
}

func (l Limits) MarshalJSON() ([]byte, error) {
	type alias Limits
	return json.Marshal(struct {
		alias
		MaxTimeout     *durationText `json:"maxTimeout"`
		DefaultTimeout *durationText `json:"defaultTimeout"`
	}{alias(l), toText(&l.MaxTimeout), toText(&l.DefaultTimeout)})
}

// Concurrency is the account's limit on sessions live at once and how many count against it
// now, paused ones included. Used can pass Limit when the limit was lowered under live
// sessions.
type Concurrency struct {
	Limit int `json:"limit"`
	Used  int `json:"used"`
}

// CreateRate is the account's limit on session creates a minute.
type CreateRate struct {
	Limit int `json:"limit"`
	// Remaining is the creates that may be made now.
	Remaining int `json:"remaining"`
	// ResetSeconds is the whole seconds until the full limit is available again.
	ResetSeconds int `json:"resetSeconds"`
}

// Get reads the account's limits. It makes no session and counts against no limit.
func (s *LimitService) Get(ctx context.Context, opts ...RequestOption) (*Limits, error) {
	var out Limits
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: "/limits", idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// LabelService lists the labels the account's recent sessions carry: its newest sessions, up
// to 10,000 from the last 31 days.
type LabelService struct{ c *Client }

// LabelListParams bounds a label list.
type LabelListParams struct {
	// Limit is the most entries to return, 1 to 200 (50 by default). There are no pages: a
	// longer list is cut to the newest.
	Limit int
}

// Label is a label name sessions carry.
type Label struct {
	Name string `json:"name"`
	// LastUsedAt is when the newest session carrying the name was created.
	LastUsedAt time.Time `json:"lastUsedAt"`
}

// LabelValue is a value a label took.
type LabelValue struct {
	Value string `json:"value"`
	// LastUsedAt is when the newest session carrying the value was created.
	LastUsedAt time.Time `json:"lastUsedAt"`
}

// List returns the label names in use, newest use first; params may be nil.
func (s *LabelService) List(ctx context.Context, params *LabelListParams, opts ...RequestOption) ([]*Label, error) {
	var out struct {
		Labels []*Label `json:"labels"`
	}
	q := pageQuery("", deref(params).Limit)
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: "/labels", query: q, idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return out.Labels, nil
}

// ListValues returns the values one label took, newest use first; params may be nil. A name no
// recent session carries gives an empty list.
func (s *LabelService) ListValues(ctx context.Context, name string, params *LabelListParams, opts ...RequestOption) ([]*LabelValue, error) {
	if name == "" {
		return nil, errors.New("stringbrowser: ListValues needs a label name")
	}
	var out struct {
		Values []*LabelValue `json:"values"`
	}
	q := pageQuery("", deref(params).Limit)
	q.Set("name", name)
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: "/labels/values", query: q, idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return out.Values, nil
}
