// Package webhook verifies and reads the webhooks String Browser sends: a usage alert crossing
// its threshold, and a session's download being kept, not kept, or pushed to the account's own
// bucket. It needs the endpoint's signing secret, not an API key.
//
// Pass the request body, exactly as received, and its headers to [Unwrap]; switch on the type
// of the [Event] it returns. The Unwrap example is a complete handler.
//
// Signatures follow the Standard Webhooks scheme (webhook-id, webhook-timestamp and
// webhook-signature headers, HMAC-SHA256 over "id.timestamp.body"), so any Standard Webhooks
// verifier works too. Deliveries are retried, so dedupe on EventEnvelope.ID.
package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	stringbrowser "github.com/usestring/string-browser-go"
)

// DefaultTolerance is how far a delivery's timestamp may be from now.
const DefaultTolerance = 5 * time.Minute

const (
	envSecret    = "STRING_BROWSER_WEBHOOK_SECRET"
	secretPrefix = "whsec_"
)

var (
	// ErrInvalidSignature: the headers are missing or malformed, or no signature matches any
	// secret. The request did not come from String Browser, or was changed on the way.
	ErrInvalidSignature = errors.New("webhook: invalid signature")
	// ErrTimestamp: the delivery's timestamp is too far from now, as a replayed request's is.
	ErrTimestamp = errors.New("webhook: timestamp outside the tolerance")
)

// Unwrap verifies a delivery against the given secrets (STRING_BROWSER_WEBHOOK_SECRET when none
// are given) and returns its event. Pass the old and new secret while rotating; either matches.
// body must be the request body exactly as received.
func Unwrap(body []byte, header http.Header, secrets ...string) (Event, error) {
	return Verifier{Secrets: secrets}.Unwrap(body, header)
}

// Verifier verifies deliveries with settings other than Unwrap's.
type Verifier struct {
	// Secrets are the endpoint's signing secrets ("whsec_…"); STRING_BROWSER_WEBHOOK_SECRET
	// when empty.
	Secrets []string
	// Tolerance is how far a timestamp may be from now; DefaultTolerance when zero.
	Tolerance time.Duration
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// Unwrap verifies a delivery and returns its event.
func (v Verifier) Unwrap(body []byte, header http.Header) (Event, error) {
	keys, err := v.keys()
	if err != nil {
		return nil, err
	}
	id := header.Get("webhook-id")
	ts := header.Get("webhook-timestamp")
	sigs := header.Get("webhook-signature")
	if id == "" || ts == "" || sigs == "" {
		return nil, fmt.Errorf("%w: missing webhook-id, webhook-timestamp or webhook-signature", ErrInvalidSignature)
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: webhook-timestamp %q is not unix seconds", ErrInvalidSignature, ts)
	}
	if !v.matches(keys, id, ts, body, sigs) {
		return nil, ErrInvalidSignature
	}
	// Checked after the signature, so an unsigned request learns nothing about the clock.
	sent := time.Unix(sec, 0)
	tol := v.Tolerance
	if tol <= 0 {
		tol = DefaultTolerance
	}
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	if d := now().Sub(sent); d > tol || d < -tol {
		return nil, fmt.Errorf("%w: sent %s, %s from now", ErrTimestamp, sent.UTC().Format(time.RFC3339), d.Round(time.Second))
	}
	return decode(id, body)
}

func (v Verifier) keys() ([][]byte, error) {
	secrets := v.Secrets
	if len(secrets) == 0 {
		if s := os.Getenv(envSecret); s != "" {
			secrets = []string{s}
		}
	}
	if len(secrets) == 0 {
		return nil, errors.New("webhook: no signing secret: pass one or set " + envSecret)
	}
	keys := make([][]byte, 0, len(secrets))
	for _, s := range secrets {
		k, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, secretPrefix))
		if err != nil || len(k) == 0 {
			return nil, errors.New("webhook: a signing secret is not a whsec_ secret")
		}
		keys = append(keys, k)
	}
	return keys, nil
}

// matches reports whether any v1 signature in the header is any key's HMAC of the delivery.
func (v Verifier) matches(keys [][]byte, id, ts string, body []byte, header string) bool {
	for _, key := range keys {
		want := sign(key, id, ts, body)
		for _, sig := range strings.Fields(header) {
			version, value, ok := strings.Cut(sig, ",")
			if !ok || version != "v1" {
				continue
			}
			got, err := base64.StdEncoding.DecodeString(value)
			if err == nil && hmac.Equal(got, want) {
				return true
			}
		}
	}
	return false
}

func sign(key []byte, id, ts string, body []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(id + "." + ts + "."))
	m.Write(body)
	return m.Sum(nil)
}

// Event is a delivered event: a pointer to one of this package's event types. An event type
// newer than this SDK arrives as *Unknown.
type Event interface {
	Envelope() *EventEnvelope
}

// EventEnvelope holds what every delivery carries.
type EventEnvelope struct {
	// ID is the delivery's webhook-id, the same across retries of one event: dedupe on it.
	ID        string    `json:"-"`
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"createdAt"`
}

// Envelope returns the event's common fields.
func (e *EventEnvelope) Envelope() *EventEnvelope { return e }

// TypeUsageThresholdReached names UsageThresholdReached.
const TypeUsageThresholdReached = "usage.threshold_reached"

// UsageThresholdReached: spend crossed one of a usage alert's thresholds in its period.
type UsageThresholdReached struct {
	EventEnvelope
	AlertID string                        `json:"alertId"`
	Name    string                        `json:"name"`
	Scope   stringbrowser.UsageAlertScope `json:"scope"`
	Period  stringbrowser.AlertPeriod     `json:"period"`
	// PeriodStart is the start of the day or month the spend is summed over.
	PeriodStart time.Time                    `json:"periodStart"`
	Threshold   stringbrowser.AlertThreshold `json:"threshold"`
	// Budget in USD, when the alert has one.
	Budget *float64 `json:"budget"`
	// Spent is the spend in the period, in USD, when the threshold was crossed.
	Spent float64 `json:"spent"`
}

// The event types of a session's downloads.
const (
	TypeFileReady        = "file.ready"
	TypeFileNotKept      = "file.not_kept"
	TypeFileExported     = "file.exported"
	TypeFileExportFailed = "file.export_failed"
)

// FileReady: a session's download was kept, and can be read after the session ends. It is sent
// once per download, as soon as it is kept. It carries no link: read the file with
// Sessions.Files.Download(ctx, SessionID, Path, nil).
type FileReady struct {
	EventEnvelope
	SessionID string `json:"sessionId"`
	GUID      string `json:"guid"`
	// Path is the file's path in the session, "downloads/<guid>".
	Path              string `json:"path"`
	SuggestedFilename string `json:"suggestedFilename"`
	// Size is in bytes.
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	// KeptUntil is when the download stops being kept.
	KeptUntil time.Time `json:"keptUntil"`
}

// FileNotKept: a session's download was not kept. The download worked in the session all the
// same.
type FileNotKept struct {
	EventEnvelope
	SessionID         string `json:"sessionId"`
	GUID              string `json:"guid"`
	SuggestedFilename string `json:"suggestedFilename"`
	// Size is in bytes; for NotKeptIncomplete, the bytes received when the session ended.
	Size   int64         `json:"size"`
	Reason NotKeptReason `json:"reason"`
}

// NotKeptReason is why a download was not kept. The API may add reasons.
type NotKeptReason string

const (
	// NotKeptQuota: it would take the account past its quota of kept downloads. Sent when the
	// download completes.
	NotKeptQuota NotKeptReason = "quota"
	// NotKeptIncomplete: it had not finished when the session ended.
	NotKeptIncomplete NotKeptReason = "incomplete"
	// NotKeptSessionLimit: it would take the session's kept downloads past their limit.
	NotKeptSessionLimit NotKeptReason = "session_limit"
	// NotKeptFailed: its copy to storage did not succeed.
	NotKeptFailed NotKeptReason = "failed"
)

// FileExported: a kept download was pushed to the account's destination
// (stringbrowser.FilesSettings.Destination).
type FileExported struct {
	EventEnvelope
	SessionID         string `json:"sessionId"`
	GUID              string `json:"guid"`
	SuggestedFilename string `json:"suggestedFilename"`
	// Size is in bytes.
	Size        int64          `json:"size"`
	SHA256      string         `json:"sha256"`
	Destination ExportedObject `json:"destination"`
}

// ExportedObject is where a pushed download is.
type ExportedObject struct {
	Kind stringbrowser.DestinationKind `json:"kind"`
	// Bucket is set for DestinationS3, ContainerURL for DestinationAzure.
	Bucket       string `json:"bucket,omitempty"`
	ContainerURL string `json:"containerUrl,omitempty"`
	// Name is the object's name in the bucket or container.
	Name string `json:"name"`
}

// FileExportFailed: a kept download was not pushed to the account's destination within 24
// hours of being kept. The download is still kept.
type FileExportFailed struct {
	EventEnvelope
	SessionID         string `json:"sessionId"`
	GUID              string `json:"guid"`
	SuggestedFilename string `json:"suggestedFilename"`
	// Size is in bytes.
	Size int64 `json:"size"`
	// Reason is the last refusal: the store's HTTP status and error code, that it could not be
	// reached, or that the destination was never checked ok.
	Reason string `json:"reason"`
}

// Unknown is an event type this SDK does not know yet; Data is its payload.
type Unknown struct {
	EventEnvelope
	Data json.RawMessage `json:"data"`
}

// known makes the event each type this SDK knows is read into.
var known = map[string]func(EventEnvelope) Event{
	TypeUsageThresholdReached: func(e EventEnvelope) Event { return &UsageThresholdReached{EventEnvelope: e} },
	TypeFileReady:             func(e EventEnvelope) Event { return &FileReady{EventEnvelope: e} },
	TypeFileNotKept:           func(e EventEnvelope) Event { return &FileNotKept{EventEnvelope: e} },
	TypeFileExported:          func(e EventEnvelope) Event { return &FileExported{EventEnvelope: e} },
	TypeFileExportFailed:      func(e EventEnvelope) Event { return &FileExportFailed{EventEnvelope: e} },
}

func decode(id string, body []byte) (Event, error) {
	var wire struct {
		Type      string          `json:"type"`
		CreatedAt time.Time       `json:"createdAt"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("webhook: reading the delivery: %w", err)
	}
	env := EventEnvelope{ID: id, Type: wire.Type, CreatedAt: wire.CreatedAt}
	newEvent, ok := known[wire.Type]
	if !ok {
		return &Unknown{EventEnvelope: env, Data: wire.Data}, nil
	}
	ev := newEvent(env)
	if err := json.Unmarshal(wire.Data, ev); err != nil {
		return nil, fmt.Errorf("webhook: reading %s: %w", wire.Type, err)
	}
	// The payload's members are the event's own; the envelope stays as the delivery had it.
	*ev.Envelope() = env
	return ev, nil
}
