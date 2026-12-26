package stringbrowser

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ConnectURLOption configures ConnectURL.
type ConnectURLOption func(*connectURLConfig)

type connectURLConfig struct{ includeKey bool }

// IncludeKey puts the API key in the URL, for tools that take only a URL. Anyone with such a
// URL can create sessions on your account: keep it out of logs and shared config.
func IncludeKey() ConnectURLOption { return func(c *connectURLConfig) { c.includeKey = true } }

// ConnectURL builds the connect-and-create WebSocket URL: each connection to it creates a
// session with params. It makes no request. Only the settings the URL form takes are allowed;
// others are an error. Without IncludeKey the connecting client must send the API key in an
// Authorization header.
func (s *SessionService) ConnectURL(params *SessionCreateParams, opts ...ConnectURLOption) (string, error) {
	var cfg connectURLConfig
	for _, o := range opts {
		o(&cfg)
	}
	p := deref(params)
	if err := checkConnectable(&p); err != nil {
		return "", err
	}
	q, err := connectQuery(&p)
	if err != nil {
		return "", err
	}
	if cfg.includeKey {
		q.Set("key", s.c.cfg.apiKey)
	}

	u := *s.c.cfg.baseURL
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/connect"
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// checkConnectable refuses settings the URL form has no parameter for.
func checkConnectable(p *SessionCreateParams) error {
	if p.Proxy != nil && (p.Proxy.URL != "" || p.Proxy.Type == ProxyCustom) {
		return errors.New("stringbrowser: ConnectURL takes only a proxy type, country, state and city; create the session with Create for a custom proxy")
	}
	if p.Proxy != nil && p.Proxy.StrictGeo != nil {
		return errors.New("stringbrowser: ConnectURL has no parameter for Proxy.StrictGeo; use Create for it")
	}
	if p.Build != "" {
		return errors.New("stringbrowser: ConnectURL has no parameter for Build; use Create for it")
	}
	return nil
}

// connectQuery writes the settings checkConnectable allows as the URL's query parameters.
func connectQuery(p *SessionCreateParams) (url.Values, error) {
	q := url.Values{}
	setString := func(name, v string) {
		if v != "" {
			q.Set(name, v)
		}
	}
	setList := func(name string, v []string) {
		if len(v) > 0 {
			q.Set(name, strings.Join(v, ","))
		}
	}
	setBool := func(name string, b *bool) {
		if b != nil {
			q.Set(name, strconv.FormatBool(*b))
		}
	}
	setDuration := func(name string, d *time.Duration) error {
		if d == nil {
			return nil
		}
		v, err := formatDuration(name, *d)
		if err != nil {
			return err
		}
		q.Set(name, v)
		return nil
	}

	setString("os", string(p.OS))
	if p.Proxy != nil {
		setString("proxy", string(p.Proxy.Type))
		setString("country", p.Proxy.Country)
		setString("state", p.Proxy.State)
		setString("city", p.Proxy.City)
	}
	setString("solve", string(p.Solve))
	setString("siteWalls", string(p.SiteWalls))
	setString("humanize", string(p.Humanize))
	setString("tier", string(p.Tier))
	setString("size", string(p.Size))
	setString("preset", p.Preset)
	setString("takeoverConflict", string(p.TakeoverConflict))
	setBool("keepAlive", p.KeepAlive)
	setBool("takeover", p.Takeover)
	setBool("record", p.Record)
	setBool("recordWindow", p.RecordWindow)
	setBool("webMcp", p.WebMCP)
	setList("extensions", p.Extensions)
	if len(p.Capture) > 0 {
		q.Set("capture", joinComma(p.Capture))
	}
	if v := p.Viewport; v != nil {
		q.Set("viewport", strconv.Itoa(v.Width)+"x"+strconv.Itoa(v.Height))
	}
	if p.Navigation != nil {
		setList("navigation.allow", p.Navigation.Allow)
		setList("navigation.deny", p.Navigation.Deny)
	}
	if p.ByteCap != nil {
		q.Set("byteCap", strconv.FormatInt(*p.ByteCap, 10))
	}
	addLabels(q, p.Labels)

	for name, d := range map[string]*time.Duration{"solveBudget": p.SolveBudget, "timeout": p.Timeout, "queue": p.Queue, "grace": p.Grace, "pauseDelay": p.PauseDelay} {
		if err := setDuration(name, d); err != nil {
			return nil, err
		}
	}
	switch {
	case p.Idle.Off():
		q.Set("idle", "off")
	case !p.Idle.IsZero():
		d := p.Idle.Duration()
		if err := setDuration("idle", &d); err != nil {
			return nil, err
		}
	}
	return q, nil
}
