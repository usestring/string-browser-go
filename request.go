package stringbrowser

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// retryBase is the first retry's backoff, doubling per attempt up to retryCap. A variable so
// tests can shorten it.
var retryBase = 500 * time.Millisecond

const (
	retryCap      = 8 * time.Second
	retryMaxDelay = 60 * time.Second // a server asking for longer is answered with its error
	errorBodyMax  = 64 << 10
)

var userAgent = "string-browser-go/" + Version + " " + runtime.Version()

type requestConfig struct {
	maxRetries     int
	timeout        time.Duration
	timeoutSet     bool
	header         http.Header
	idempotencyKey string
	responseHeader *http.Header
}

// request describes one API call.
type request struct {
	method string
	path   string
	query  url.Values
	header http.Header

	// json is marshalled as the body. body is sent as is, with contentType; it is replayed on a
	// retry only when sectionOf can make it replayable.
	json        any
	body        io.Reader
	contentType string

	// idempotent requests are retried after a connection failure; others only on an answer
	// that says the request was not acted on.
	idempotent bool
	// idempotencyKey: the call takes an Idempotency-Key, generated when the caller gives none,
	// which makes it idempotent.
	idempotencyKey bool
	// timeout overrides the client's per-attempt default unless the caller set one.
	timeout time.Duration
	// stream: the caller reads the body, so the attempt's timeout stops at the headers.
	stream bool
	// accept, when set, is sent as Accept.
	accept string
}

// do sends req and decodes a JSON answer into out (nil to discard it).
func (c *Client) do(ctx context.Context, req *request, out any, opts []RequestOption) error {
	resp, err := c.send(ctx, req, opts)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("stringbrowser: %s %s: decoding the answer: %w", req.method, req.path, err)
	}
	return nil
}

// send performs req with retries and returns a 2xx response whose body the caller closes.
func (c *Client) send(ctx context.Context, req *request, opts []RequestOption) (*http.Response, error) {
	// endpoint makes an empty segment only from an empty id, and the API would read the
	// shorter path as another operation (GET /sessions/ as the list).
	if slices.Contains(strings.Split(req.path, "/")[1:], "") {
		return nil, fmt.Errorf("stringbrowser: %s %s: an id is empty", req.method, req.path)
	}
	cfg := c.cfg.defaults
	cfg.header = maps.Clone(cfg.header)
	for _, o := range opts {
		o.applyRequest(&cfg)
	}
	// A timeout the caller chose, on the client or the call, beats the call's own default.
	if req.timeout != 0 && !cfg.timeoutSet {
		cfg.timeout = req.timeout
	}

	var payload []byte
	if req.json != nil {
		b, err := json.Marshal(req.json)
		if err != nil {
			return nil, callErr(req, err)
		}
		payload = b
	}
	idempotent := req.idempotent
	// Only a call that takes a key sends one: the API refuses it elsewhere.
	var key string
	if req.idempotencyKey {
		key = cfg.idempotencyKey
		if key == "" {
			key = crand.Text()
		}
		idempotent = true
	}
	section, replayable := sectionOf(req.body)

	u := c.url(req.path, req.query)
	for attempt := 0; ; attempt++ {
		var body io.Reader
		size := int64(-1)
		switch {
		case payload != nil:
			body, size = bytes.NewReader(payload), int64(len(payload))
		case replayable:
			// A fresh section per attempt: the transport may still be reading the last one.
			sr := section()
			body, size = sr, sr.Size()
		case req.body != nil:
			// Sent once; hide Close so the transport does not close the caller's reader.
			body = io.NopCloser(req.body)
		}
		resp, stop, err := c.attempt(ctx, req, &cfg, u, body, size, key)
		if err == nil && resp.StatusCode < 300 {
			if cfg.responseHeader != nil {
				*cfg.responseHeader = resp.Header.Clone()
			}
			resp.Body = &stopOnClose{ReadCloser: resp.Body, stop: stop}
			return resp, nil
		}
		// Either an API refusal (apiErr) or no answer at all (err).
		var apiErr *Error
		if err == nil {
			apiErr = readError(resp)
			resp.Body.Close()
		}
		stop()
		if ctx.Err() != nil {
			return nil, callErr(req, ctx.Err())
		}

		retry, delay := retryable(apiErr, idempotent, attempt)
		if !retry || attempt >= cfg.maxRetries || (req.body != nil && !replayable) {
			if apiErr != nil {
				return nil, apiErr
			}
			return nil, callErr(req, err)
		}
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, callErr(req, ctx.Err())
		case <-t.C:
		}
	}
}

// sectionOf makes a body that can be sent again: one that reads at offsets (io.ReaderAt) and
// knows its position and size (io.Seeker), such as *os.File, *bytes.Reader or *strings.Reader.
// Each call of the returned func reads the same bytes, from the reader's current position to
// its end, without moving the reader.
func sectionOf(r io.Reader) (func() *io.SectionReader, bool) {
	ra, okAt := r.(io.ReaderAt)
	s, okSeek := r.(io.Seeker)
	if !okAt || !okSeek {
		return nil, false
	}
	start, err := s.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, false
	}
	end, err := s.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, false
	}
	if _, err := s.Seek(start, io.SeekStart); err != nil {
		return nil, false
	}
	return func() *io.SectionReader { return io.NewSectionReader(ra, start, end-start) }, true
}

var errAttemptTimeout = fmt.Errorf("request timed out: %w", context.DeadlineExceeded)

// attempt sends one try. stop releases the attempt's timer and context; the caller calls it
// once the response body is done with.
func (c *Client) attempt(ctx context.Context, req *request, cfg *requestConfig, u string, body io.Reader, size int64, key string) (*http.Response, func(), error) {
	actx, cancel := context.WithCancelCause(ctx)
	var timer *time.Timer
	if cfg.timeout > 0 {
		timer = time.AfterFunc(cfg.timeout, func() { cancel(errAttemptTimeout) })
	}
	stop := func() {
		if timer != nil {
			timer.Stop()
		}
		cancel(context.Canceled)
	}
	hr, err := http.NewRequestWithContext(actx, req.method, u, body)
	if err != nil {
		stop()
		return nil, func() {}, err
	}
	switch {
	case body == nil:
		hr.Body = http.NoBody
	case size >= 0:
		hr.ContentLength = size
	}
	h := hr.Header
	h.Set("Authorization", "Bearer "+c.cfg.apiKey)
	h.Set("User-Agent", userAgent)
	h.Set("Accept", "application/json")
	if req.accept != "" {
		h.Set("Accept", req.accept)
	}
	switch {
	case req.json != nil:
		h.Set("Content-Type", "application/json")
	case req.contentType != "":
		h.Set("Content-Type", req.contentType)
	}
	if key != "" {
		h.Set("Idempotency-Key", key)
	}
	for k, v := range req.header {
		h[k] = v
	}
	for k, v := range cfg.header {
		h[k] = v
	}
	resp, err := c.cfg.http.Do(hr)
	if err != nil {
		if cause := context.Cause(actx); errors.Is(cause, errAttemptTimeout) {
			err = fmt.Errorf("after %s: %w", cfg.timeout, errAttemptTimeout)
		}
		stop()
		return nil, func() {}, err
	}
	if req.stream && timer != nil {
		// The timeout bounds waiting for the answer, not reading a stream.
		timer.Stop()
	}
	return resp, stop, nil
}

// url joins the base URL and an escaped path from endpoint. The path goes in RawPath so String
// sends it as it is instead of escaping it a second time.
func (c *Client) url(path string, q url.Values) string {
	u := *c.cfg.baseURL
	u.RawPath = strings.TrimRight(u.EscapedPath(), "/") + path
	// Cannot fail: the base was parsed and endpoint escaped every segment.
	u.Path, _ = url.PathUnescape(u.RawPath)
	u.RawQuery = q.Encode()
	return u.String()
}

// endpoint joins path segments into an escaped request path: endpoint("sessions", id, "files")
// is "/sessions/<id>/files", and a "/" inside id stays part of id.
func endpoint(segments ...string) string {
	var b strings.Builder
	for _, s := range segments {
		b.WriteByte('/')
		b.WriteString(url.PathEscape(s))
	}
	return b.String()
}

type stopOnClose struct {
	io.ReadCloser
	stop func()
}

func (s *stopOnClose) Close() error {
	err := s.ReadCloser.Close()
	s.stop()
	return err
}

// retryable decides whether to try again and after how long. apiErr is nil when no answer
// came: connection refused, reset, or the attempt timed out.
func retryable(apiErr *Error, idempotent bool, attempt int) (bool, time.Duration) {
	backoff := retryBase << attempt
	backoff = min(backoff, retryCap)
	backoff = backoff/2 + rand.N(backoff/2+1)
	if apiErr == nil {
		return idempotent, backoff
	}
	var retry bool
	switch {
	case apiErr.Code != "" || apiErr.Header.Get("X-Should-Retry") != "":
		// The API says whether this request was left undone and may be sent again.
		retry = apiErr.Retryable
	case apiErr.Status == http.StatusRequestTimeout, apiErr.Status == http.StatusTooManyRequests, apiErr.Status >= 500:
		// An answer with no problem body (a proxy's, say) does not say whether the request ran,
		// so only a request that is safe to repeat is sent again.
		retry = idempotent
	}
	if !retry {
		return false, 0
	}
	if apiErr.retryAfterSet {
		if apiErr.RetryAfter > retryMaxDelay {
			return false, 0
		}
		return true, apiErr.RetryAfter
	}
	return true, backoff
}

// callErr names the call a transport or context error came from; errors.Is still sees err.
func callErr(req *request, err error) error {
	return fmt.Errorf("stringbrowser: %s %s: %w", req.method, req.path, err)
}

type problem struct {
	Type          string     `json:"type"`
	Title         string     `json:"title"`
	Status        int        `json:"status"`
	Detail        string     `json:"detail"`
	Instance      string     `json:"instance"`
	Code          Code       `json:"code"`
	Retryable     bool       `json:"retryable"`
	RetryAfterMs  *int64     `json:"retryAfterMs"`
	Field         string     `json:"field"`
	Preset        string     `json:"preset"`
	Reason        string     `json:"reason"`
	ChallengeKind string     `json:"challengeKind"`
	EndReason     EndReason  `json:"endReason"`
	EndedAt       *time.Time `json:"endedAt"`
	RequestID     string     `json:"requestId"`
}

// readError turns a non-2xx answer into an *Error, from its problem body when it has one.
func readError(resp *http.Response) *Error {
	e := &Error{Status: resp.StatusCode, Header: resp.Header, RequestID: resp.Header.Get("X-Request-Id")}
	// The problem's code and retry rule also travel as headers, for an answer whose body is
	// lost or cut; the body, when it reads, says the same.
	e.Code = Code(resp.Header.Get("String-Error"))
	e.Retryable = resp.Header.Get("X-Should-Retry") == "true"
	if c, ok := ConcurrencyFrom(resp.Header); ok {
		e.Concurrency = &c
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyMax))
	var p problem
	if json.Unmarshal(b, &p) == nil && p.Code != "" {
		e.Code = p.Code
		e.Type, e.Title, e.Detail, e.Instance = p.Type, p.Title, p.Detail, p.Instance
		e.Field, e.Preset, e.Retryable = p.Field, p.Preset, p.Retryable
		e.Reason, e.ChallengeKind, e.EndReason = p.Reason, p.ChallengeKind, p.EndReason
		e.EndedAt = deref(p.EndedAt)
		if p.RetryAfterMs != nil {
			e.RetryAfter, e.retryAfterSet = time.Duration(*p.RetryAfterMs)*time.Millisecond, true
		}
		if p.RequestID != "" {
			e.RequestID = p.RequestID
		}
	}
	if !e.retryAfterSet {
		e.RetryAfter, e.retryAfterSet = parseRetryAfter(resp.Header.Get("Retry-After"))
	}
	return e
}

// parseRetryAfter reads a Retry-After header: seconds, or an HTTP date.
func parseRetryAfter(v string) (time.Duration, bool) {
	if v == "" {
		return 0, false
	}
	if s, err := strconv.ParseFloat(v, 64); err == nil && s >= 0 {
		return time.Duration(s * float64(time.Second)), true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0), true
	}
	return 0, false
}
