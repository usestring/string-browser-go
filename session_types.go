package stringbrowser

import (
	"encoding/json"
	"time"
)

// SessionCreateParams configures a new session. Every field is optional; nil and zero values
// leave the API's default. Pointer fields take new(value): KeepAlive: new(true).
type SessionCreateParams struct {
	// Everyday settings.

	// Tier is the CPU tier, TierShared by default. TierPriority is not served yet.
	Tier Tier `json:"tier,omitempty"`
	// Size is the size of the machine the browser runs on, SizeStandard by default. An hour on
	// SizeLarge is billed at twice the plan's browser hour. The API refuses SizeLarge on the
	// Free plan with 403, CodeNotInPlan and Field "/size", and where it is not served with
	// 400, CodeInvalidRequest and Field "/size".
	Size Size `json:"size,omitempty"`
	// Proxy is the session's egress, String's datacenter proxy in the region's country by
	// default.
	Proxy *Proxy `json:"proxy,omitempty"`
	// OS is the operating system the browser presents, OSWindows by default. See OS for the
	// values and how the API refuses one.
	OS OS `json:"os,omitempty"`
	// Timeout is the session's life, 10s to 72h within the plan's maximum. With KeepAlive it is
	// 24h by default and at most.
	Timeout *time.Duration `json:"timeout,omitempty"`
	// KeepAlive keeps the session through disconnects until its Timeout.
	KeepAlive *bool `json:"keepAlive,omitempty"`
	// PauseDelay is how long a KeepAlive session goes with no client before it pauses, 10s to
	// 1h and no longer than its Idle or Timeout (10s by default). A client that reconnects
	// within the delay finds the browser running, and the wait bills at the active rate. The
	// API refuses it without KeepAlive, and on a plan whose sessions do not pause, with
	// CodeInvalidRequest and Field "/pauseDelay".
	PauseDelay *time.Duration `json:"pauseDelay,omitempty"`
	// Record records each tab, to watch afterwards.
	Record *bool `json:"record,omitempty"`
	// RecordWindow adds one track of the whole browser window (tab strip, address bar, page,
	// dialogs and popups) to the session's recording, whenever it records. Only a session with
	// Takeover has a window: unset, it is on with Takeover and off without; new(false) turns it
	// off. It starts no recording, and a session's details do not echo it.
	RecordWindow *bool `json:"recordWindow,omitempty"`
	// Solve is which challenges String solves in the tab. Left unset, the API chooses: SolvePaid
	// once the organization has made its first payment, and SolveFree before that and for an
	// organization with zero data retention. Set SolveFree to keep a session from buying solves.
	Solve SolveMode `json:"solve,omitempty"`

	// Advanced settings.

	// Preset creates from a saved preset: "name" for its current version, "name@3" for one
	// version. Fields set here override the preset's.
	Preset string `json:"preset,omitempty"`
	// Build names a browser build; the region's current one by default. The API accepts only
	// the region's current build today, and refuses any other with 400, CodeInvalidRequest and
	// Field "/build".
	Build    string    `json:"build,omitempty"`
	Viewport *Viewport `json:"viewport,omitempty"`
	// Humanize humanizes the client's plain mouse and key events, so a stock click needs no
	// humanizing of its own. HumanizeOff by default. It is not the Humanize CDP methods,
	// which a client can call whatever this says.
	Humanize Humanize `json:"humanize,omitempty"`
	// SolveBudget is the budget per solve, 5s to 45s (35s by default).
	SolveBudget *time.Duration `json:"solveBudget,omitempty"`
	// SiteWalls is what the session does when a site answers a page with its own bot wall,
	// which no solve clears. Left unset, it is SiteWallsNewExit on ProxyDatacenter and
	// ProxyResidential, and SiteWallsReport with a custom proxy, from a profile, and with
	// SolveManual or SolveOff.
	SiteWalls SiteWalls `json:"siteWalls,omitempty"`
	// ByteCap ends the session once it has carried this many bytes through its proxy, up and
	// down added together, as Session.Usage counts them: new(int64(500_000_000)). From 1 to
	// 9007199254740991; nil sets no cap. At the cap the session ends with
	// EndReasonByteCapReached, and is not paused. It can pass the cap by up to 32 KiB each way
	// for each connection it had open, and nothing changes the cap of a running session.
	// Screenshot, PDF and Content take none.
	ByteCap *int64 `json:"byteCap,omitempty"`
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
	// Idle ends a session after a time with no client connected and no activity (5m by default,
	// 1h with KeepAlive). See IdleAfter.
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
		PauseDelay  *durationText `json:"pauseDelay,omitempty"`
		SolveBudget *durationText `json:"solveBudget,omitempty"`
		Grace       *durationText `json:"grace,omitempty"`
		Queue       *durationText `json:"queue,omitempty"`
	}{alias(p), toText(p.Timeout), toText(p.PauseDelay), toText(p.SolveBudget), toText(p.Grace), toText(p.Queue)})
}

func (p *SessionCreateParams) UnmarshalJSON(b []byte) error {
	type alias SessionCreateParams
	aux := struct {
		*alias
		Timeout     *durationText `json:"timeout"`
		PauseDelay  *durationText `json:"pauseDelay"`
		SolveBudget *durationText `json:"solveBudget"`
		Grace       *durationText `json:"grace"`
		Queue       *durationText `json:"queue"`
	}{alias: (*alias)(p)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	p.Timeout, p.SolveBudget, p.Grace, p.Queue = fromText(aux.Timeout), fromText(aux.SolveBudget), fromText(aux.Grace), fromText(aux.Queue)
	p.PauseDelay = fromText(aux.PauseDelay)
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
	// State is a US state for ProxyResidential with Country "US", as its two-letter code
	// ("CA"). Best effort: when no exit in the state is found the session exits in another
	// state and starts up to 4s slower, unless StrictGeo is set, which ends it with
	// EndReasonExitGeoMismatch. Session.Exit says where it is.
	State string `json:"state,omitempty"`
	// City is a city within Country (and State, when set) for ProxyResidential, compared
	// without case. Best effort: the exit can be elsewhere in the state.
	City string `json:"city,omitempty"`
	// StrictGeo keeps the session in its time zone when its exit is lost: it ends with
	// EndReasonExitLost when no exit is left there. For ProxyDatacenter and ProxyResidential, and
	// on a create only: ConnectURL refuses it, since the URL has no parameter for it.
	StrictGeo *bool `json:"strictGeo,omitempty"`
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
	// Usage is what the session has used so far. Nil when the API sent none.
	Usage *SessionUsage `json:"usage,omitempty"`

	Exit  *Exit         `json:"exit,omitempty"`
	Proxy *SessionProxy `json:"proxy,omitempty"`

	Labels     map[string]string `json:"labels,omitempty"`
	Extensions []string          `json:"extensions,omitempty"`
	Navigation *Navigation       `json:"navigation,omitempty"`

	Timeout   time.Duration `json:"timeout,omitempty"`
	Idle      Idle          `json:"idle,omitzero"`
	Grace     time.Duration `json:"grace,omitempty"`
	KeepAlive bool          `json:"keepAlive,omitempty"`
	// PauseDelay is the pause delay a KeepAlive session runs with, the default filled in. Zero
	// on a session without KeepAlive and on one whose plan's sessions do not pause.
	PauseDelay time.Duration `json:"pauseDelay,omitempty"`
	// Size is the size the session runs on, the default filled in.
	Size Size `json:"size,omitempty"`
	// OS is the operating system the session's browser presents: the create's, or the default
	// where the create named none, so a create that named none can read which it was given.
	// Empty only for a session with none recorded.
	OS          OS            `json:"os,omitempty"`
	Takeover    bool          `json:"takeover,omitempty"`
	Solve       SolveMode     `json:"solve,omitempty"`
	SolveBudget time.Duration `json:"solveBudget,omitempty"`
	// ByteCap is the byte cap the session was created with, kept once it has ended. Zero for
	// a session created with none.
	ByteCap int64 `json:"byteCap,omitempty"`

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
		PauseDelay  *durationText `json:"pauseDelay"`
		SolveBudget *durationText `json:"solveBudget"`
		Recorded    millis        `json:"recordedMs"`
	}{alias: (*alias)(s)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	s.Timeout, s.Grace, s.SolveBudget = deref(fromText(aux.Timeout)), deref(fromText(aux.Grace)), deref(fromText(aux.SolveBudget))
	s.PauseDelay = deref(fromText(aux.PauseDelay))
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
		PauseDelay  *durationText `json:"pauseDelay,omitempty"`
		SolveBudget *durationText `json:"solveBudget,omitempty"`
		Recorded    millis        `json:"recordedMs,omitempty"`
	}{alias(s), opt(s.Timeout), opt(s.Grace), opt(s.PauseDelay), opt(s.SolveBudget), millis(s.Recorded)})
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// SessionUsage is what a session's charges add up to so far. The figures are provisional while
// Final is false: they are written about once a minute while the session runs, and once more
// shortly after it ends.
type SessionUsage struct {
	// ActiveMs is the time the session was active, in milliseconds. Paused time is not in it.
	ActiveMs int64 `json:"activeMs"`
	// PausedMs is the time the session was paused, in milliseconds.
	PausedMs int64 `json:"pausedMs"`
	// Final reports whether the figures no longer change. Bill or reconcile from them only
	// once it is true.
	Final bool `json:"final"`
	// Partial is true only with Final, for a session whose last figures never arrived: the
	// figures are then a lower bound.
	Partial bool `json:"partial,omitempty"`
	// EgressBytes counts the session's bytes by egress class. Each byte is in one field.
	EgressBytes UsageEgressBytes `json:"egressBytes"`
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
	TierShared Tier = "shared"
	// TierPriority is not served yet: a create that sends it is refused with 400,
	// CodeInvalidRequest and Field "/tier".
	TierPriority Tier = "priority"
)

// Size is the size of the machine a session's browser runs on. What a size holds may change
// without a change to the API: today SizeStandard has 2 vCPUs and SizeLarge has 4.
type Size string

const (
	// SizeStandard is the default.
	SizeStandard Size = "standard"
	// SizeLarge is billed at twice the plan's browser hour for the time the session runs.
	// Paused time, traffic and solves cost the same at either size.
	SizeLarge Size = "large"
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

// OS is the operating system a session's browser presents: OSWindows or OSMacOS. Unset, a
// session is OSWindows. The API refuses any other value with 400, CodeInvalidRequest and Field
// "/os".
type OS string

const (
	OSWindows OS = "windows"
	// OSMacOS cannot pick its exit by place: with Proxy.State or Proxy.City the API refuses it
	// with 400, CodeUnsupportedCombination and Field "/os".
	OSMacOS OS = "macos"
)

// SolveMode is which challenges String solves, and when. It is the one solving choice.
type SolveMode string

const (
	// SolveFree solves challenges a gesture clears, each as it is detected, a widget in a
	// page as well as a challenge page.
	SolveFree SolveMode = "free"
	// SolvePaid also solves challenges that need a paid solve, each billed.
	SolvePaid SolveMode = "paid"
	// SolveManual solves nothing until asked: every challenge is reported and left, and is
	// solved when the client sends String.solve for its tab. A solve asked for this way is a
	// paid one, billed, where only a paid solve clears the challenge.
	SolveManual SolveMode = "manual"
	// SolveOff solves nothing and detects nothing.
	SolveOff SolveMode = "off"
)

// Humanize is how much the client's plain Input.* mouse and key events are humanized.
type Humanize string

const (
	HumanizeOff Humanize = "off"
	// HumanizePace times presses, releases and keys as a person's, in the client's order
	// and at its coordinates.
	HumanizePace Humanize = "pace"
	// HumanizeFull is HumanizePace plus the mouse path a hand would take to each point.
	HumanizeFull Humanize = "full"
)

// SiteWalls is what a session does when a site answers a page with its own bot wall: a page
// with nothing on it a solve can clear, such as a sign-in wall.
type SiteWalls string

const (
	// SiteWallsReport reports the wall (a challenge detected, then failed with reason
	// "site_wall") and changes nothing.
	SiteWallsReport SiteWalls = "report"
	// SiteWallsNewExit gives the session one new exit in the same country and time zone and
	// loads the page again, when the wall is the first page the session loaded of that site.
	// The session's IP address changes mid-session.
	SiteWallsNewExit SiteWalls = "new_exit"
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
	// EndReasonLoginRunDone ends the session of a login run once the run has said how it went.
	// The API does not serve logins yet, so no session ends with it.
	EndReasonLoginRunDone EndReason = "login_run_done"
	// EndReasonByteCapReached ends a session that carried the ByteCap it was created with.
	EndReasonByteCapReached EndReason = "byte_cap_reached"
	// EndReasonSolveManualNotServed ends a session created with SolveManual and a Build that
	// predates it: it was not started, served no client and is charged nothing. Leave Build
	// unset, or name the current one.
	EndReasonSolveManualNotServed EndReason = "solve_manual_not_served"
)
