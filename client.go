package stringbrowser

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Version is this SDK's version, sent in the User-Agent header.
const Version = "0.2.0"

// DefaultBaseURL is the API's address.
const DefaultBaseURL = "https://browser.usestring.ai/v1"

const (
	envAPIKey  = "STRING_API_KEY"
	envBaseURL = "STRING_BROWSER_BASE_URL"

	defaultMaxRetries     = 2
	defaultRequestTimeout = 60 * time.Second
)

// Client calls the String Browser API. It is safe for concurrent use; make one and share it.
// Its fields reach the API's resources; its own methods, Screenshot, PDF and Content, are the
// quick actions that need no session.
type Client struct {
	Sessions   *SessionService
	Extensions *ExtensionService
	Presets    *PresetService
	Limits     *LimitService
	Labels     *LabelService
	Usage      *UsageService
	// Files keeps the account's file settings; a session's own files are Sessions.Files.
	Files *AccountFileService

	cfg clientConfig
}

type clientConfig struct {
	apiKey   string
	baseURL  *url.URL
	http     *http.Client
	defaults requestConfig
}

// NewClient returns a client. Without WithAPIKey it reads the key from STRING_API_KEY, and it
// fails when there is none. Without WithBaseURL it uses STRING_BROWSER_BASE_URL, else
// DefaultBaseURL.
func NewClient(opts ...ClientOption) (*Client, error) {
	cfg := clientConfig{
		apiKey: os.Getenv(envAPIKey),
		http:   &http.Client{},
		defaults: requestConfig{
			maxRetries: defaultMaxRetries,
			timeout:    defaultRequestTimeout,
		},
	}
	for _, o := range opts {
		if err := o.applyClient(&cfg); err != nil {
			return nil, err
		}
	}
	if cfg.baseURL == nil {
		base := os.Getenv(envBaseURL)
		if base == "" {
			base = DefaultBaseURL
		}
		if err := cfg.setBaseURL(base); err != nil {
			return nil, err
		}
	}
	if cfg.apiKey == "" {
		return nil, errors.New("stringbrowser: no API key: pass WithAPIKey or set " + envAPIKey)
	}
	c := &Client{cfg: cfg}
	c.Sessions = newSessionService(c)
	c.Extensions = &ExtensionService{c: c}
	c.Presets = &PresetService{c: c}
	c.Limits = &LimitService{c: c}
	c.Labels = &LabelService{c: c}
	c.Usage = &UsageService{c: c, Alerts: &UsageAlertService{c: c}}
	c.Files = &AccountFileService{c: c}
	return c, nil
}

func (cfg *clientConfig) setBaseURL(raw string) error {
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("stringbrowser: base URL must be an absolute http(s) URL, got " + raw)
	}
	cfg.baseURL = u
	return nil
}

// ClientOption configures NewClient.
type ClientOption interface {
	applyClient(*clientConfig) error
}

// RequestOption configures one call. Options that also configure the client (WithMaxRetries,
// WithRequestTimeout, WithHeader) override the client's setting for that call.
type RequestOption interface {
	applyRequest(*requestConfig)
}

// Option configures either the client or one call.
type Option interface {
	ClientOption
	RequestOption
}

type clientOptionFunc func(*clientConfig) error

func (f clientOptionFunc) applyClient(c *clientConfig) error { return f(c) }

type requestOptionFunc func(*requestConfig)

func (f requestOptionFunc) applyRequest(r *requestConfig) { f(r) }

type bothOption func(*requestConfig)

func (f bothOption) applyClient(c *clientConfig) error { f(&c.defaults); return nil }
func (f bothOption) applyRequest(r *requestConfig)     { f(r) }

// WithAPIKey sets the API key, a String key from the portal.
func WithAPIKey(key string) ClientOption {
	return clientOptionFunc(func(c *clientConfig) error {
		if key == "" {
			return errors.New("stringbrowser: WithAPIKey got an empty key")
		}
		c.apiKey = key
		return nil
	})
}

// WithBaseURL points the client at another API address, such as a regional host
// (https://iad.browser.usestring.ai/v1) or a test server.
func WithBaseURL(u string) ClientOption {
	return clientOptionFunc(func(c *clientConfig) error { return c.setBaseURL(u) })
}

// WithHTTPClient sets the HTTP client requests go through. Its Timeout should be zero or longer
// than the request timeout, since a session create can queue for capacity.
func WithHTTPClient(hc *http.Client) ClientOption {
	return clientOptionFunc(func(c *clientConfig) error {
		if hc == nil {
			return errors.New("stringbrowser: WithHTTPClient got nil")
		}
		c.http = hc
		return nil
	})
}

// WithMaxRetries sets how many times a failed request is retried (default 2). Zero turns
// retries off.
func WithMaxRetries(n int) Option {
	return bothOption(func(r *requestConfig) { r.maxRetries = max(n, 0) })
}

// WithRequestTimeout bounds each attempt of a request (default 60s). The context passed to a
// call bounds the whole call, retries included. Zero means no per-attempt bound.
func WithRequestTimeout(d time.Duration) Option {
	return bothOption(func(r *requestConfig) { r.timeout = max(d, 0); r.timeoutSet = true })
}

// WithHeader adds a header to every request (as a client option) or to one call.
func WithHeader(name, value string) Option {
	return bothOption(func(r *requestConfig) {
		if r.header == nil {
			r.header = http.Header{}
		}
		r.header.Set(name, value)
	})
}

// WithIdempotencyKey sets the call's Idempotency-Key. Calls that take one (session, link and
// handoff creates) get a random key when none is given, the same across retries, so a retried
// create never makes two. Other calls ignore it.
func WithIdempotencyKey(key string) RequestOption {
	return requestOptionFunc(func(r *requestConfig) { r.idempotencyKey = key })
}

// WithResponseHeader copies the answer's HTTP headers into dst when the call succeeds, for the
// headers a result does not carry: on a session create, Idempotent-Replayed ("true" when the
// answer is an earlier create's) and the account's concurrent sessions, which ConcurrencyFrom
// reads. A failed call's headers are in Error.Header.
func WithResponseHeader(dst *http.Header) RequestOption {
	return requestOptionFunc(func(r *requestConfig) { r.responseHeader = dst })
}
