package stringbrowser

import (
	"encoding/json"
	"time"
)

// SessionCreateParams configures a new session. Every field is optional; nil and zero values
// leave the API's default. Pointer fields take new(value): KeepAlive: new(true).
type SessionCreateParams struct {
	// Everyday settings.

	// Tier is the CPU tier, TierShared by default.
	Tier Tier `json:"tier,omitempty"`
	// Proxy is the session's egress, String's datacenter proxy in the region's country by
	// default.
	Proxy *Proxy `json:"proxy,omitempty"`
	// OS is the operating system the browser presents, OSWindows by default.
	OS OS `json:"os,omitempty"`
	// Timeout is the session's life, 10s to 24h within the plan's maximum.
	Timeout *time.Duration `json:"timeout,omitempty"`
	// KeepAlive keeps the session through disconnects until its Timeout.
	KeepAlive *bool `json:"keepAlive,omitempty"`
	// Record records each tab, to watch afterwards.
	Record *bool `json:"record,omitempty"`
	// Solve is which challenges String solves in the tab, SolveFree by default.
	Solve SolveMode `json:"solve,omitempty"`

	// Advanced settings.

	// Preset creates from a saved preset: "name" for its current version, "name@3" for one
	// version. Fields set here override the preset's.
	Preset string `json:"preset,omitempty"`
	// Build pins a browser build; the region's current one by default.
	Build    string    `json:"build,omitempty"`
	Viewport *Viewport `json:"viewport,omitempty"`
	// InputPacing humanizes plain mouse and key events. InputPacingOff, the default, is the one
	// value the API serves.
	InputPacing InputPacing `json:"inputPacing,omitempty"`
	// SolveBudget is the budget per solve, 5s to 45s (22s by default).
	SolveBudget *time.Duration `json:"solveBudget,omitempty"`
	// SolveWidgets is when a challenge widget in a page is solved.
	SolveWidgets SolveWidgets `json:"solveWidgets,omitempty"`
	// Takeover lets a person take control through a takeover link.
	Takeover *bool `json:"takeover,omitempty"`
	// WebMCP gives the session's CDP connection the WebMCP domain, to find and call the tools a
	// page publishes (experimental).
	WebMCP *bool `json:"webMcp,omitempty"`
	// TakeoverConflict is what the clients' commands meet while a person holds a page,
	// TakeoverConflictHold by default. It has an effect only with Takeover.
	TakeoverConflict TakeoverConflict `json:"takeoverConflict,omitempty"`
	// Capture names the streams the session keeps to read afterwards with Sessions.Logs:
	// CaptureNetwork, CaptureConsole or both.
	Capture []CaptureStream `json:"capture,omitempty"`
	// Grace is how long a session without KeepAlive waits for a client to come back, 0s to
	// 10m (5s by default).
	Grace *time.Duration `json:"grace,omitempty"`
	// Queue is how long a create queues when the account is at its session limit, 0s to 2m
	// (20s by default). Zero refuses at once.
	Queue *time.Duration `json:"queue,omitempty"`
	// Idle ends a session after a time with no activity (5m by default, 1h with KeepAlive).
	Idle Idle `json:"idle,omitzero"`
	// Labels tag the session, to list, end and report usage by. Up to 16.
	Labels map[string]string `json:"labels,omitempty"`
	// Extensions are ids of uploaded extensions to load, in order.
	Extensions []string `json:"extensions,omitempty"`
	// Navigation limits where the browser may connect.
	Navigation *Navigation `json:"navigation,omitempty"`
}

func (p SessionCreateParams) MarshalJSON() ([]byte, error) {
	type alias SessionCreateParams
	return json.Marshal(struct {
		alias
		Timeout     *durationText `json:"timeout,omitempty"`
		SolveBudget *durationText `json:"solveBudget,omitempty"`
		Grace       *durationText `json:"grace,omitempty"`
		Queue       *durationText `json:"queue,omitempty"`
	}{alias(p), toText(p.Timeout), toText(p.SolveBudget), toText(p.Grace), toText(p.Queue)})
}

func (p *SessionCreateParams) UnmarshalJSON(b []byte) error {
	type alias SessionCreateParams
	aux := struct {
		*alias
		Timeout     *durationText `json:"timeout"`
		SolveBudget *durationText `json:"solveBudget"`
		Grace       *durationText `json:"grace"`
		Queue       *durationText `json:"queue"`
	}{alias: (*alias)(p)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	p.Timeout, p.SolveBudget, p.Grace, p.Queue = fromText(aux.Timeout), fromText(aux.SolveBudget), fromText(aux.Grace), fromText(aux.Queue)
	return nil
}

// Proxy is a session's egress: String's datacenter or residential proxy in a country, or the
// caller's own proxy by URL.
type Proxy struct {
	Type ProxyType `json:"type,omitempty"`
	// URL is the caller's proxy for ProxyCustom: http://user:pass@host:port, https://… or
	// socks5://….
	URL string `json:"url,omitempty"`
	// Country is an ISO 3166-1 alpha-2 code ("US"), for ProxyDatacenter and ProxyResidential.
	Country string `json:"country,omitempty"`
}

// Viewport is the browser window's size in CSS pixels.
type Viewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// CaptureStream is a stream a session keeps to read with Sessions.Logs.
type CaptureStream string

const (
	CaptureNetwork CaptureStream = "network"
	CaptureConsole CaptureStream = "console"
)

// Navigation limits the destinations a session's browser reaches. Entries are "example.com"
// (that host), "*.example.com" (its subdomains) and similar; deny beats allow.
type Navigation struct {
	Allow []string `json:"allow,omitempty"`
	Deny  []string `json:"deny,omitempty"`
}

// Session is a hosted browser.
type Session struct {
	ID    string       `json:"id"`
	State SessionState `json:"state"`
	// KeyID is the id of the API key that created the session: the id usage reports name keys
	// by, and the one SessionListParams.KeyID matches. Zero for a session no key of the
	// account created.
	KeyID int64 `json:"keyId,omitempty"`
	// PausedAt is when the current pause began; set only while State is StatePaused.
	PausedAt *time.Time `json:"pausedAt,omitempty"`
	// EndReason says why an ended session ended.
	EndReason EndReason `json:"endReason,omitempty"`
	// Outcome says how an ended session ended: OutcomeCompleted for an ordinary end,
	// OutcomeFailed for any other. Empty until the session has ended.
	Outcome Outcome `json:"outcome,omitempty"`
	// CDPURL is the signed WebSocket URL to connect a CDP client to; it needs no API key.
	// Keep it private. Empty once the session ends, and in a list.
	CDPURL string `json:"cdpUrl,omitempty"`
	// WebDriverURL is the signed remote URL to connect a WebDriver client to, valid while
	// CDPURL is; empty once the session ends, and in a list. Keep it private.
	WebDriverURL string `json:"webDriverUrl,omitempty"`
	// WatchURL is a link a person opens in a browser to watch the session live, with no API
	// key. Create, Pause and Rotate answer with a new one; Get and List carry none. Make one
	// that can be ended on its own with Sessions.Links.Create.
	WatchURL string `json:"watchUrl,omitempty"`
	// WatchURLExpiresAt is when WatchURL stops working.
	WatchURLExpiresAt time.Time `json:"watchUrlExpiresAt,omitzero"`
	// Preset is the preset version the create resolved, as "name@version".
	Preset string `json:"preset,omitempty"`
	// Diagnostics is the browser build, CPU tier, persona and device that served the session,
	// to quote when reporting a problem. Its contents may change.
	Diagnostics *Diagnostics `json:"diagnostics,omitempty"`

	Exit  *Exit         `json:"exit,omitempty"`
	Proxy *SessionProxy `json:"proxy,omitempty"`

	Labels     map[string]string `json:"labels,omitempty"`
	Extensions []string          `json:"extensions,omitempty"`
	Navigation *Navigation       `json:"navigation,omitempty"`

	Timeout      time.Duration `json:"timeout,omitempty"`
	Idle         Idle          `json:"idle,omitzero"`
	Grace        time.Duration `json:"grace,omitempty"`
	KeepAlive    bool          `json:"keepAlive,omitempty"`
	Takeover     bool          `json:"takeover,omitempty"`
	Solve        SolveMode     `json:"solve,omitempty"`
	SolveBudget  time.Duration `json:"solveBudget,omitempty"`
	SolveWidgets SolveWidgets  `json:"solveWidgets,omitempty"`

	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt time.Time  `json:"expiresAt,omitzero"`
	EndedAt   *time.Time `json:"endedAt,omitempty"`
	// Recorded is how long the session has recorded, pauses of the recording left out; the
	// API sends it in milliseconds.
	Recorded time.Duration `json:"recordedMs,omitempty"`
}

func (s *Session) UnmarshalJSON(b []byte) error {
	type alias Session
	aux := struct {
		*alias
		Timeout     *durationText `json:"timeout"`
		Grace       *durationText `json:"grace"`
		SolveBudget *durationText `json:"solveBudget"`
		Recorded    millis        `json:"recordedMs"`
	}{alias: (*alias)(s)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	s.Timeout, s.Grace, s.SolveBudget = deref(fromText(aux.Timeout)), deref(fromText(aux.Grace)), deref(fromText(aux.SolveBudget))
	s.Recorded = time.Duration(aux.Recorded)
	return nil
}

func (s Session) MarshalJSON() ([]byte, error) {
	type alias Session
	opt := func(d time.Duration) *durationText {
		if d == 0 {
			return nil
		}
		return toText(&d)
	}
	return json.Marshal(struct {
		alias
		Timeout     *durationText `json:"timeout,omitempty"`
		Grace       *durationText `json:"grace,omitempty"`
		SolveBudget *durationText `json:"solveBudget,omitempty"`
		Recorded    millis        `json:"recordedMs,omitempty"`
	}{alias(s), opt(s.Timeout), opt(s.Grace), opt(s.SolveBudget), millis(s.Recorded)})
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// Diagnostics is what a session reports of the browser and device that served it. It is for
// support: nothing in it is an input.
type Diagnostics struct {
	// Build is the browser build that served the session.
	Build string `json:"build"`
	// Tier is the CPU tier the session runs on.
	Tier    Tier            `json:"tier"`
	Persona *SessionPersona `json:"persona,omitempty"`
	// DeviceID is the id of the device the session runs.
	DeviceID string `json:"deviceId,omitempty"`
}

// SessionPersona is the persona a session runs.
type SessionPersona struct {
	// Base is the persona class, such as "windows-11".
	Base string `json:"base,omitempty"`
	Hash string `json:"hash,omitempty"`
}

// Exit is where a session's traffic leaves for the internet.
type Exit struct {
	Type           ProxyType `json:"type,omitempty"`
	Country        string    `json:"country,omitempty"`
	Timezone       string    `json:"timezone,omitempty"`
	IP             string    `json:"ip,omitempty"`
	ProxySessionID string    `json:"proxySessionId,omitempty"`
}

// SessionProxy is the proxy a session runs with, defaults filled in.
type SessionProxy struct {
	Type    ProxyType `json:"type"`
	Country string    `json:"country,omitempty"`
}

// SessionListParams filters Sessions.List.
type SessionListParams struct {
	// State keeps sessions in any of these states; StateStarting, StateActive and StatePaused
	// together are every session still live.
	State []SessionState
	// EndReason keeps ended sessions that ended for any of these reasons. It goes with no
	// State, or with StateEnded alone.
	EndReason []EndReason
	// Outcome keeps ended sessions that ended this way.
	Outcome Outcome
	// Labels keeps sessions carrying every one of these labels.
	Labels map[string]string
	// Preset keeps sessions created from a preset: "name" or "name@3".
	Preset string
	// KeyID keeps the sessions one API key created, by the key's id.
	KeyID int64
	// CreatedAfter keeps sessions created at or after this moment; CreatedBefore, those
	// created before it.
	CreatedAfter  time.Time
	CreatedBefore time.Time
	// Cursor starts from a page a previous ListPage returned.
	Cursor string
	// Limit is the page size, 1 to 200 (50 by default).
	Limit int
}

// Tier is a session's CPU tier.
type Tier string

const (
	TierShared   Tier = "shared"
	TierPriority Tier = "priority"
)

// ProxyType is the kind of egress.
type ProxyType string

const (
	ProxyDatacenter  ProxyType = "datacenter"
	ProxyResidential ProxyType = "residential"
	ProxyCustom      ProxyType = "custom"
	// ProxyDirect is the host's own address, with no proxy. A session may report it in Exit and
	// Proxy; Create does not take it as Proxy.Type.
	ProxyDirect ProxyType = "direct"
)

// OS is a persona's operating system.
type OS string

const (
	OSWindows OS = "windows"
	OSMacOS   OS = "macos"
)

// SolveMode is which challenges String solves.
type SolveMode string

const (
	// SolveFree solves challenges a gesture clears.
	SolveFree SolveMode = "free"
	// SolvePaid also solves challenges that need a paid solve.
	SolvePaid SolveMode = "paid"
	SolveOff  SolveMode = "off"
)

// SolveWidgets is when a challenge widget inside a page is solved.
type SolveWidgets string

const (
	// SolveWidgetsOnRequest reports the widget and solves it when asked.
	SolveWidgetsOnRequest SolveWidgets = "on_request"
	SolveWidgetsAuto      SolveWidgets = "auto"
)

// InputPacing is how much plain Input.* events are humanized. Off is the one setting the API
// serves.
type InputPacing string

const (
	InputPacingOff InputPacing = "off"
)

// TakeoverConflict is what clients' commands meet while a person holds a page.
type TakeoverConflict string

const (
	TakeoverConflictHold TakeoverConflict = "hold"
	TakeoverConflictFail TakeoverConflict = "fail"
)

// SessionState is where a session is in its life.
type SessionState string

const (
	StateStarting SessionState = "starting"
	StateActive   SessionState = "active"
	// StatePaused is a session paused in memory: its tabs, cookies and storage stay as they
	// are until Resume or a client's connect.
	StatePaused SessionState = "paused"
	StateEnded  SessionState = "ended"
)

// Outcome is how an ended session ended.
type Outcome string

const (
	// OutcomeCompleted is an ordinary end: the client closed or left, a timeout, or a quick
	// action that answered.
	OutcomeCompleted Outcome = "completed"
	// OutcomeFailed is every other end.
	OutcomeFailed Outcome = "failed"
)

// EndReason is why a session ended.
type EndReason string

const (
	EndReasonClientClosed       EndReason = "client_closed"
	EndReasonClientDisconnected EndReason = "client_disconnected"
	EndReasonTimeout            EndReason = "timeout"
	EndReasonIdleTimeout        EndReason = "idle_timeout"
	// EndReasonActionDone ends the session of a quick action (Client.Screenshot, PDF or
	// Content) once the action has answered.
	EndReasonActionDone          EndReason = "action_done"
	EndReasonExitLost            EndReason = "exit_lost"
	EndReasonExitGeoMismatch     EndReason = "exit_geo_mismatch"
	EndReasonBrowserCrashed      EndReason = "browser_crashed"
	EndReasonVMFailed            EndReason = "vm_failed"
	EndReasonHostLost            EndReason = "host_lost"
	EndReasonNoCapacity          EndReason = "no_capacity"
	EndReasonKeyRevoked          EndReason = "key_revoked"
	EndReasonKeySpendCap         EndReason = "key_spend_cap"
	EndReasonCreditsExhausted    EndReason = "credits_exhausted"
	EndReasonStorageExhausted    EndReason = "storage_exhausted"
	EndReasonLocalizeFailed      EndReason = "localize_failed"
	EndReasonReleaseDrained      EndReason = "release_drained"
	EndReasonProxyUnreachable    EndReason = "proxy_unreachable"
	EndReasonProxyAuthFailed     EndReason = "proxy_auth_failed"
	EndReasonProxyNotAllowed     EndReason = "proxy_not_allowed"
	EndReasonExtensionLoadFailed EndReason = "extension_load_failed"
)
