// Package stringbrowser is the Go client for String Browser: hosted browser sessions you drive
// over the Chrome DevTools Protocol.
//
// Create a [Client] with [NewClient], start a session with [SessionService.Create], and connect
// any CDP library to the session's [Session.CDPURL]. For chromedp, the sbchromedp package
// (module github.com/usestring/string-browser-go/sbchromedp) creates the session and connects in
// one call.
//
// # Authentication
//
// [NewClient] reads the API key from STRING_API_KEY unless [WithAPIKey] gives one, and fails
// when there is none. STRING_BROWSER_BASE_URL or [WithBaseURL] points the client at another
// address, such as a regional host.
//
// # Contexts and timeouts
//
// Every call takes a context.Context first. Its deadline bounds the whole call, retries
// included. [WithRequestTimeout] bounds each attempt (60s by default).
//
// # Errors
//
// When the API refuses or fails a request, the error is an [*Error]. errors.Is matches it
// against the Err values by HTTP status, such as [ErrNotFound] or [ErrRateLimit]. errors.As gives
// the [Error] itself: branch on its Code, and when it is Retryable, wait RetryAfter before sending
// the request again.
//
// # Lists
//
// List methods return an iterator that fetches each page as the loop reaches it; stop at the
// first non-nil error. ListPage methods read one page: pass its NextCursor as the next call's
// Cursor.
//
// # Retries
//
// A request is retried up to twice ([WithMaxRetries]) with backoff, after the API's delay when
// it sends one. It is retried when the API says the request was not acted on, or when the
// connection failed on a call that is safe to repeat. Session, link and handoff creates carry an
// Idempotency-Key that stays the same across retries, so a retried create never makes two.
//
// # Optional fields
//
// Params structs leave the API's default for every nil or zero field. Pointer fields take
// new(value): KeepAlive: new(true), Timeout: new(10 * time.Minute). Durations are
// time.Duration; the client converts them to the API's form.
//
// # Options
//
// A [ClientOption] configures [NewClient]; a [RequestOption] configures one call.
// [WithHeader], [WithMaxRetries] and [WithRequestTimeout] are both, and override the client's
// setting for that call.
package stringbrowser
