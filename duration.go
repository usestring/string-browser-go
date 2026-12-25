package stringbrowser

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// formatDuration writes d in the API's form: whole units chained largest first, such as "10m",
// "1h30m" or "1s500ms". The API takes nothing finer than a millisecond and nothing negative.
func formatDuration(name string, d time.Duration) (string, error) {
	if d < 0 {
		return "", fmt.Errorf("stringbrowser: %s is negative (%s)", name, d)
	}
	if d%time.Millisecond != 0 {
		return "", fmt.Errorf("stringbrowser: %s is finer than a millisecond (%s)", name, d)
	}
	if d == 0 {
		return "0s", nil
	}
	var b strings.Builder
	for _, u := range []struct {
		unit time.Duration
		name string
	}{{time.Hour, "h"}, {time.Minute, "m"}, {time.Second, "s"}, {time.Millisecond, "ms"}} {
		if n := d / u.unit; n > 0 {
			b.WriteString(strconv.FormatInt(int64(n), 10) + u.name)
			d -= n * u.unit
		}
	}
	return b.String(), nil
}

// durationText is a duration that travels as the API's text.
type durationText time.Duration

func (d durationText) MarshalJSON() ([]byte, error) {
	s, err := formatDuration("duration", time.Duration(d))
	if err != nil {
		return nil, err
	}
	return json.Marshal(s)
}

func (d *durationText) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("stringbrowser: reading duration %q: %w", s, err)
	}
	*d = durationText(v)
	return nil
}

// millis is a duration that travels as a number of milliseconds, possibly fractional.
type millis time.Duration

func (m millis) MarshalJSON() ([]byte, error) {
	return strconv.AppendFloat(nil, float64(m)/float64(time.Millisecond), 'f', -1, 64), nil
}

func (m *millis) UnmarshalJSON(b []byte) error {
	var ms float64
	if err := json.Unmarshal(b, &ms); err != nil {
		return fmt.Errorf("stringbrowser: reading milliseconds %s: %w", b, err)
	}
	*m = millis(math.Round(ms * float64(time.Millisecond)))
	return nil
}

func toText(d *time.Duration) *durationText {
	if d == nil {
		return nil
	}
	t := durationText(*d)
	return &t
}

func fromText(t *durationText) *time.Duration {
	if t == nil {
		return nil
	}
	d := time.Duration(*t)
	return &d
}

// Idle is a session's idle timeout: IdleOff, or IdleAfter a duration. The zero value leaves the
// API's default.
type Idle struct {
	set bool
	off bool
	d   time.Duration
}

// IdleOff runs no idle timer, so the session's timeout alone bounds it.
var IdleOff = Idle{set: true, off: true}

// IdleAfter ends a session, with EndReasonIdleTimeout, after d with no client connected and no
// activity. A connected CDP client or takeover viewer holds it off for as long as it stays
// connected, whether or not it sends anything, so d counts from when the last one goes; a
// session whose client stays connected and silent runs until its Timeout. On a KeepAlive
// session it bounds each pause.
func IdleAfter(d time.Duration) Idle { return Idle{set: true, d: d} }

// IsZero reports whether the API's default applies.
func (i Idle) IsZero() bool { return !i.set }

// Off reports whether no idle timer runs.
func (i Idle) Off() bool { return i.off }

// Duration is the idle timeout; zero when Off or unset.
func (i Idle) Duration() time.Duration { return i.d }

func (i Idle) String() string {
	switch {
	case !i.set:
		return "default"
	case i.off:
		return "off"
	}
	s, _ := formatDuration("idle", i.d)
	return s
}

func (i Idle) MarshalJSON() ([]byte, error) {
	if i.off {
		return []byte(`"off"`), nil
	}
	s, err := formatDuration("idle", i.d)
	if err != nil {
		return nil, err
	}
	return json.Marshal(s)
}

func (i *Idle) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if strings.EqualFold(s, "off") {
		*i = IdleOff
		return nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("stringbrowser: reading idle %q: %w", s, err)
	}
	*i = IdleAfter(d)
	return nil
}
