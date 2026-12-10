package stringbrowser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Error is a refusal or failure the API answered with. Branch on Code; Detail explains it in
// words and can change.
//
//	var apiErr *stringbrowser.Error
//	if errors.As(err, &apiErr) && apiErr.Code == stringbrowser.CodeConcurrencyLimit {
//		time.Sleep(apiErr.RetryAfter)
//	}
//
// errors.Is matches an Error against the Err* values by HTTP status:
// errors.Is(err, stringbrowser.ErrNotFound).
type Error struct {
	// Status is the HTTP status.
	Status int
	// Code is the reason, such as CodeConcurrencyLimit. It is empty when the answer was not
	// an API problem (a proxy's error page, say).
	Code Code
	// Type links to the code's row in the error docs.
	Type   string
	Title  string
	Detail string
	// Field is the JSON pointer of the setting to change, such as "/timeout".
	Field string
	// Preset names the preset version that supplied the refused value, on a create.
	Preset string
	// Reason says why a quick action's page did not load (CodeNavigationFailed) or its
	// challenge was not solved (CodeChallengeUnsolved).
	Reason string
	// ChallengeKind is the challenge the page was, on CodeChallengeUnsolved.
	ChallengeKind string
	// EndReason and EndedAt say how and when the session ended, on the CodeSessionEnded answer
	// to an ended session's signed URL.
	EndReason EndReason
	EndedAt   time.Time
	// Concurrency is the account's concurrent sessions and their limit, on
	// CodeConcurrencyLimit; nil otherwise.
	Concurrency *Concurrency
	Instance    string
	// RequestID identifies the request when asking for help.
	RequestID string
	// Retryable says whether the same request may be sent again, after RetryAfter.
	Retryable  bool
	RetryAfter time.Duration
	// Header is the response's headers.
	Header http.Header

	retryAfterSet bool // the answer named a delay, possibly zero
}

func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "stringbrowser: %d", e.Status)
	if e.Code != "" {
		b.WriteString(" " + string(e.Code))
	} else if t := http.StatusText(e.Status); t != "" {
		b.WriteString(" " + t)
	}
	if e.Detail != "" {
		b.WriteString(": " + e.Detail)
	}
	if e.Field != "" {
		b.WriteString(" (field " + e.Field + ")")
	}
	if e.RequestID != "" {
		b.WriteString(" [request " + e.RequestID + "]")
	}
	return b.String()
}

// Is reports whether target is the Err* value for e's status.
func (e *Error) Is(target error) bool {
	k, ok := target.(*statusKind)
	return ok && k.match(e.Status)
}

type statusKind struct {
	name  string
	match func(status int) bool
}

func (k *statusKind) Error() string { return "stringbrowser: " + k.name }

func status(s int) func(int) bool { return func(got int) bool { return got == s } }

// Values to match an *Error against with errors.Is, one per kind of HTTP status.
var (
	ErrBadRequest       error = &statusKind{"bad request", status(http.StatusBadRequest)}
	ErrAuthentication   error = &statusKind{"authentication failed", status(http.StatusUnauthorized)}
	ErrPaymentRequired  error = &statusKind{"payment required", status(http.StatusPaymentRequired)}
	ErrPermissionDenied error = &statusKind{"permission denied", status(http.StatusForbidden)}
	ErrNotFound         error = &statusKind{"not found", status(http.StatusNotFound)}
	ErrConflict         error = &statusKind{"conflict", status(http.StatusConflict)}
	ErrGone             error = &statusKind{"gone", status(http.StatusGone)}
	ErrPayloadTooLarge  error = &statusKind{"payload too large", status(http.StatusRequestEntityTooLarge)}
	// ErrUnprocessableEntity is a quick action whose page could not be captured: a selector
	// that matched nothing, a page range the document lacks, an unsolved challenge.
	ErrUnprocessableEntity error = &statusKind{"unprocessable entity", status(http.StatusUnprocessableEntity)}
	ErrRateLimit           error = &statusKind{"rate limited", status(http.StatusTooManyRequests)}
	ErrInternalServer      error = &statusKind{"server error", func(s int) bool { return s >= 500 }}
)

// ConcurrencyFrom reads the account's concurrent sessions and their limit from an answer's
// headers: a session create's (see WithResponseHeader) or an Error's. ok is false when the
// answer carries none, as for a plan with no limit.
func ConcurrencyFrom(h http.Header) (c Concurrency, ok bool) {
	limit, errLimit := strconv.Atoi(h.Get("String-Concurrency-Limit"))
	used, errUsed := strconv.Atoi(h.Get("String-Concurrency-Used"))
	if errLimit != nil || errUsed != nil {
		return Concurrency{}, false
	}
	return Concurrency{Limit: limit, Used: used}, true
}

// ErrWaitTimeout is returned when a Wait* call's context ends before what it waits for. It
// wraps context.DeadlineExceeded.
var ErrWaitTimeout = fmt.Errorf("stringbrowser: wait timed out: %w", context.DeadlineExceeded)

// ErrIntegrity is returned by the final Read of a download whose bytes do not match the digest
// the API sent.
var ErrIntegrity = errors.New("stringbrowser: downloaded bytes do not match their digest")

// Code is an API error's reason. The constants are the codes known when this SDK was released;
// the API may send others.
type Code string

const (
	// The request itself.
	CodeInvalidRequest         Code = "invalid_request"
	CodeUnknownField           Code = "unknown_field"
	CodeUnsupportedCombination Code = "unsupported_combination"
	CodeUnsupportedMediaType   Code = "unsupported_media_type"
	CodeMethodNotAllowed       Code = "method_not_allowed"
	CodeIdempotencyMismatch    Code = "idempotency_mismatch"

	// The key and the account.
	CodeUnauthorized        Code = "unauthorized"
	CodeCredentialMissing   Code = "credential_missing"
	CodeCredentialMalformed Code = "credential_malformed"
	CodeKeyUnknown          Code = "key_unknown"
	CodeScopeMissing        Code = "scope_missing"
	CodeKeySpendCap         Code = "key_spend_cap"
	CodeCreditsExhausted    Code = "credits_exhausted"
	CodeSolveDisabled       Code = "solve_disabled"
	CodeRecordingDisabled   Code = "recording_disabled"
	CodeCaptureDisabled     Code = "capture_disabled"
	CodeZeroRetention       Code = "zero_retention"

	// Limits and capacity; each is retryable.
	CodeConcurrencyLimit Code = "concurrency_limit"
	CodeRateLimited      Code = "rate_limited"
	CodeNoCapacity       Code = "no_capacity"

	// What is missing. CodeNotFound is a session, or a thing in one, that is not there;
	// CodeEndpointNotFound is a path the API does not serve.
	CodeNotFound          Code = "not_found"
	CodeEndpointNotFound  Code = "endpoint_not_found"
	CodeRecordingNotFound Code = "recording_not_found"
	CodeCaptureNotFound   Code = "capture_not_found"
	CodeExtensionNotFound Code = "extension_not_found"
	CodePresetNotFound    Code = "preset_not_found"
	CodeFilesNotKept      Code = "files_not_kept"

	// The session's state.
	CodeSessionStarting    Code = "session_starting"
	CodeSessionEnded       Code = "session_ended"
	CodeSessionBusy        Code = "session_busy"
	CodeTakeoverNotEnabled Code = "takeover_not_enabled"
	CodeTakeoverActive     Code = "takeover_active"
	CodeHandoffOpen        Code = "handoff_open"
	CodeHandoffEnded       Code = "handoff_ended"

	// Proxies, profiles, recordings, files, extensions and presets.
	CodeProxyNotAllowed      Code = "proxy_not_allowed"
	CodeProxyUnreachable     Code = "proxy_unreachable"
	CodeProxyAuthFailed      Code = "proxy_auth_failed"
	CodeExitGeoMismatch      Code = "exit_geo_mismatch"
	CodeProfileLocked        Code = "profile_locked"
	CodeProfileReadOnly      Code = "profile_read_only"
	CodeProfileOSMismatch    Code = "profile_os_mismatch"
	CodeRecordingUnavailable Code = "recording_unavailable"
	CodeFileInProgress       Code = "file_in_progress"
	CodeFileTooLarge         Code = "file_too_large"
	CodeStorageFull          Code = "storage_full"
	CodeExtensionInvalid     Code = "extension_invalid"
	CodeExtensionLimit       Code = "extension_limit"
	CodeExtensionLoadFailed  Code = "extension_load_failed"
	CodePresetLimit          Code = "preset_limit"

	// Quick actions: Client.Screenshot, PDF and Content.
	CodeNavigationFailed  Code = "navigation_failed"
	CodeActionTimeout     Code = "action_timeout"
	CodeSelectorNotFound  Code = "selector_not_found"
	CodeInvalidPageRange  Code = "invalid_page_range"
	CodeOutputTooLarge    Code = "output_too_large"
	CodeChallengeUnsolved Code = "challenge_unsolved"

	CodeInternal Code = "internal"
)
