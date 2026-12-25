package stringbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
)

// UsageService reports spend and usage, and keeps alerts on it.
type UsageService struct {
	Alerts *UsageAlertService

	c *Client
}

// UsageParams picks the window and grouping of a usage report.
type UsageParams struct {
	// Start of the window, rounded down to the bucket. Required.
	Start time.Time
	// End of the window, exclusive, rounded up to the bucket; now by default.
	End time.Time
	// Granularity is UsageByDay (the default) or UsageByHour.
	Granularity UsageGranularity
	// KeyID keeps one API key's sessions, by the key's id.
	KeyID int64
	// Labels keeps sessions carrying every one of these labels.
	Labels map[string]string
	// GroupBy splits the report by a label's values, written "labels.<name>", or by preset,
	// written "preset".
	GroupBy string
}

// UsageGranularity is a report's bucket size.
type UsageGranularity string

const (
	UsageByDay  UsageGranularity = "day"
	UsageByHour UsageGranularity = "hour"
)

// Currency is the unit of a report's amounts.
type Currency string

const CurrencyUSD Currency = "usd"

// UsageReport is spend and usage over a window. Amounts are in Currency (USD).
type UsageReport struct {
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Currency Currency  `json:"currency"`
	// ToppedUp is whether the account may use the residential proxy and paid solves. It is
	// false for an account that has never paid, whose creates asking for either are refused
	// with CodeTopUpRequired. It does not depend on the window.
	ToppedUp    bool             `json:"toppedUp"`
	Granularity UsageGranularity `json:"granularity"`
	// SpendCap is the key's spend cap, when KeyID names a key that has one.
	SpendCap *SpendCap `json:"spendCap,omitempty"`
	// IncludedSolves is the account's included standard paid solves for the current UTC
	// month. It is present only on a plan that includes standard paid solves, and nil on any
	// other. It does not depend on the window.
	IncludedSolves *IncludedSolves `json:"includedSolves,omitempty"`
	Total          UsageFigures    `json:"total"`
	Days           []UsageDay      `json:"days,omitempty"`
	Hours          []UsageHour     `json:"hours,omitempty"`
	// Keys is every key with a charge in the window, highest spend first.
	Keys []UsageKey `json:"keys"`
	// Labels is the GroupBy label's values, highest spend first.
	Labels []UsageLabel `json:"labels,omitempty"`
	// Presets is spend by preset with GroupBy "preset", highest spend first.
	Presets []UsagePreset `json:"presets,omitempty"`
}

// UsageFigures is usage and spend for one bucket or group.
type UsageFigures struct {
	Sessions int64 `json:"sessions"`
	// Active is the sessions' running time; the API sends it in milliseconds.
	Active time.Duration `json:"activeMs"`
	// Paused is the time sessions were paused, which is not part of Active; the API sends it
	// in milliseconds.
	Paused      time.Duration    `json:"pausedMs"`
	EgressBytes UsageEgressBytes `json:"egressBytes"`
	PaidSolves  int64            `json:"paidSolves"`
	// Spend is the sum of the four lines below.
	Spend        float64 `json:"spend"`
	HourSpend    float64 `json:"hourSpend"`
	PausedSpend  float64 `json:"pausedSpend"`
	TrafficSpend float64 `json:"trafficSpend"`
	SolveSpend   float64 `json:"solveSpend"`
}

func (f *UsageFigures) UnmarshalJSON(b []byte) error {
	type alias UsageFigures
	aux := struct {
		*alias
		Active millis `json:"activeMs"`
		Paused millis `json:"pausedMs"`
	}{alias: (*alias)(f)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	f.Active, f.Paused = time.Duration(aux.Active), time.Duration(aux.Paused)
	return nil
}

func (f UsageFigures) MarshalJSON() ([]byte, error) {
	type alias UsageFigures
	return json.Marshal(struct {
		alias
		Active millis `json:"activeMs"`
		Paused millis `json:"pausedMs"`
	}{alias(f), millis(f.Active), millis(f.Paused)})
}

// The report rows embed UsageFigures, so its JSON methods would stand in for theirs and drop
// the row's own fields. Each row reads and writes its figures and its own fields apart.

func unmarshalRow(b []byte, f *UsageFigures, own any) error {
	if err := json.Unmarshal(b, f); err != nil {
		return err
	}
	return json.Unmarshal(b, own)
}

func marshalRow(f UsageFigures, own any) ([]byte, error) {
	fb, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	ob, err := json.Marshal(own)
	if err != nil {
		return nil, err
	}
	// Both are non-empty JSON objects: join their members.
	return slices.Concat(ob[:len(ob)-1], []byte{','}, fb[1:]), nil
}

// UsageEgressBytes is traffic by egress class.
type UsageEgressBytes struct {
	Datacenter  int64 `json:"datacenter"`
	Residential int64 `json:"residential"`
	// Custom is traffic through the caller's own proxy.
	Custom int64 `json:"custom"`
	// Direct is traffic sent from the host's own address, with no proxy.
	Direct int64 `json:"direct"`
}

// UsageDay is one day of a report.
type UsageDay struct {
	// Date is the day, "2006-01-02".
	Date string `json:"date"`
	UsageFigures
}

type usageDayOwn struct {
	Date string `json:"date"`
}

func (d *UsageDay) UnmarshalJSON(b []byte) error {
	var own usageDayOwn
	err := unmarshalRow(b, &d.UsageFigures, &own)
	d.Date = own.Date
	return err
}

func (d UsageDay) MarshalJSON() ([]byte, error) {
	return marshalRow(d.UsageFigures, usageDayOwn{d.Date})
}

// UsageHour is one hour of a report.
type UsageHour struct {
	Hour time.Time `json:"hour"`
	UsageFigures
}

type usageHourOwn struct {
	Hour time.Time `json:"hour"`
}

func (h *UsageHour) UnmarshalJSON(b []byte) error {
	var own usageHourOwn
	err := unmarshalRow(b, &h.UsageFigures, &own)
	h.Hour = own.Hour
	return err
}

func (h UsageHour) MarshalJSON() ([]byte, error) {
	return marshalRow(h.UsageFigures, usageHourOwn{h.Hour})
}

// UsageKey is one API key's share of a report.
type UsageKey struct {
	ID   int64   `json:"id"`
	Name *string `json:"name"`
	UsageFigures
}

type usageKeyOwn struct {
	ID   int64   `json:"id"`
	Name *string `json:"name"`
}

func (k *UsageKey) UnmarshalJSON(b []byte) error {
	var own usageKeyOwn
	err := unmarshalRow(b, &k.UsageFigures, &own)
	k.ID, k.Name = own.ID, own.Name
	return err
}

func (k UsageKey) MarshalJSON() ([]byte, error) {
	return marshalRow(k.UsageFigures, usageKeyOwn{k.ID, k.Name})
}

// UsageLabel is one label value's share of a report; Value is nil for sessions without it.
type UsageLabel struct {
	Value *string `json:"value"`
	UsageFigures
}

type usageLabelOwn struct {
	Value *string `json:"value"`
}

func (l *UsageLabel) UnmarshalJSON(b []byte) error {
	var own usageLabelOwn
	err := unmarshalRow(b, &l.UsageFigures, &own)
	l.Value = own.Value
	return err
}

func (l UsageLabel) MarshalJSON() ([]byte, error) {
	return marshalRow(l.UsageFigures, usageLabelOwn{l.Value})
}

// UsagePreset is one preset's share of a report, every version together; Name is nil for
// sessions created from no preset.
type UsagePreset struct {
	Name *string `json:"name"`
	UsageFigures
}

type usagePresetOwn struct {
	Name *string `json:"name"`
}

func (p *UsagePreset) UnmarshalJSON(b []byte) error {
	var own usagePresetOwn
	err := unmarshalRow(b, &p.UsageFigures, &own)
	p.Name = own.Name
	return err
}

func (p UsagePreset) MarshalJSON() ([]byte, error) {
	return marshalRow(p.UsageFigures, usagePresetOwn{p.Name})
}

// SpendCap is a key's spend cap and its spend in the current period.
type SpendCap struct {
	Limit  float64        `json:"limit"`
	Period SpendCapPeriod `json:"period"`
	// PeriodStart is nil for a lifetime cap.
	PeriodStart *time.Time `json:"periodStart"`
	// Spent is the key's spend on every String product; BrowserSpent is String Browser's part.
	Spent        float64 `json:"spent"`
	BrowserSpent float64 `json:"browserSpent"`
}

// IncludedSolves is the standard paid solves a plan includes, for one UTC month. A standard
// paid solve is charged only once the month's included ones are used. Unused ones do not carry
// over to the next month.
type IncludedSolves struct {
	// Month is the UTC month, "2006-01".
	Month string `json:"month"`
	// Included is how many the month includes so far: each started hour of a session's active
	// time adds 5.
	Included int64 `json:"included"`
	// Used is how many standard paid solves the included ones have covered.
	Used int64 `json:"used"`
	// Left is how many more they still cover.
	Left int64 `json:"left"`
}

// SpendCapPeriod is the period a key's spend cap counts over.
type SpendCapPeriod string

const (
	SpendCapDaily    SpendCapPeriod = "day"
	SpendCapMonthly  SpendCapPeriod = "month"
	SpendCapLifetime SpendCapPeriod = "lifetime"
)

// Get returns a usage report.
func (s *UsageService) Get(ctx context.Context, params *UsageParams, opts ...RequestOption) (*UsageReport, error) {
	if params == nil || params.Start.IsZero() {
		return nil, errors.New("stringbrowser: UsageParams.Start is required")
	}
	q := url.Values{"start": {params.Start.UTC().Format(time.RFC3339)}}
	if !params.End.IsZero() {
		q.Set("end", params.End.UTC().Format(time.RFC3339))
	}
	if params.Granularity != "" {
		q.Set("granularity", string(params.Granularity))
	}
	if params.KeyID != 0 {
		q.Set("keyId", strconv.FormatInt(params.KeyID, 10))
	}
	if params.GroupBy != "" {
		q.Set("groupBy", params.GroupBy)
	}
	addLabels(q, params.Labels)
	var out UsageReport
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: "/usage", query: q, idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// UsageAlertService keeps alerts that notify by webhook when spend crosses a threshold. An
// alert stops nothing; a key's spend cap does.
type UsageAlertService struct{ c *Client }

// UsageAlert watches spend over a period.
type UsageAlert struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Scope UsageAlertScope `json:"scope"`
	// Period is AlertDaily or AlertMonthly, calendar days or months in UTC.
	Period AlertPeriod `json:"period"`
	// Budget in USD, which percent thresholds are taken of.
	Budget     *float64         `json:"budget"`
	Thresholds []AlertThreshold `json:"thresholds"`
	CreatedAt  time.Time        `json:"createdAt"`
	UpdatedAt  time.Time        `json:"updatedAt"`
}

// UsageAlertScope picks the spend an alert watches: one key's, sessions carrying labels, or
// (empty) the whole account's.
type UsageAlertScope struct {
	KeyID  int64             `json:"keyId,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
}

// AlertPeriod is the period an alert's spend is summed over.
type AlertPeriod string

const (
	AlertDaily   AlertPeriod = "day"
	AlertMonthly AlertPeriod = "month"
)

// AlertThreshold is a percent of the alert's budget or an amount in USD. Make one with
// ThresholdPercent or ThresholdAmount.
type AlertThreshold struct {
	Percent float64 `json:"percent,omitempty"`
	Amount  float64 `json:"amount,omitempty"`
}

// ThresholdPercent fires at p percent of the alert's budget (above 0, at most 1000).
func ThresholdPercent(p float64) AlertThreshold { return AlertThreshold{Percent: p} }

// ThresholdAmount fires at usd spent.
func ThresholdAmount(usd float64) AlertThreshold { return AlertThreshold{Amount: usd} }

// UsageAlertCreateParams makes an alert.
type UsageAlertCreateParams struct {
	// Name, Period and Thresholds are required.
	Name   string           `json:"name"`
	Scope  *UsageAlertScope `json:"scope,omitempty"`
	Period AlertPeriod      `json:"period"`
	// Budget in USD; needed by percent thresholds.
	Budget     *float64         `json:"budget,omitempty"`
	Thresholds []AlertThreshold `json:"thresholds"`
}

// UsageAlertUpdateParams changes an alert. Each field set replaces the alert's whole field.
type UsageAlertUpdateParams struct {
	Name   string           `json:"name,omitempty"`
	Scope  *UsageAlertScope `json:"scope,omitempty"`
	Period AlertPeriod      `json:"period,omitempty"`
	Budget *float64         `json:"budget,omitempty"`
	// RemoveBudget clears the budget; percent thresholds need one, so replace them too.
	RemoveBudget bool             `json:"-"`
	Thresholds   []AlertThreshold `json:"thresholds,omitempty"`
}

func (p UsageAlertUpdateParams) MarshalJSON() ([]byte, error) {
	if p.RemoveBudget && p.Budget != nil {
		return nil, errors.New("stringbrowser: UsageAlertUpdateParams sets both Budget and RemoveBudget")
	}
	type alias UsageAlertUpdateParams
	if !p.RemoveBudget {
		return json.Marshal(alias(p))
	}
	return json.Marshal(struct {
		alias
		Budget *float64 `json:"budget"`
	}{alias: alias(p)})
}

func alertPath(id string) string { return endpoint("usage", "alerts", id) }

// Create makes an alert.
func (s *UsageAlertService) Create(ctx context.Context, params *UsageAlertCreateParams, opts ...RequestOption) (*UsageAlert, error) {
	if params == nil {
		return nil, errors.New("stringbrowser: UsageAlertCreateParams is required")
	}
	var out UsageAlert
	if err := s.c.do(ctx, &request{method: http.MethodPost, path: "/usage/alerts", json: params}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// List returns the account's alerts.
func (s *UsageAlertService) List(ctx context.Context, opts ...RequestOption) ([]*UsageAlert, error) {
	var out struct {
		Alerts []*UsageAlert `json:"alerts"`
	}
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: "/usage/alerts", idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return out.Alerts, nil
}

// Get reads an alert.
func (s *UsageAlertService) Get(ctx context.Context, id string, opts ...RequestOption) (*UsageAlert, error) {
	var out UsageAlert
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: alertPath(id), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// Update changes an alert. Changing its budget or thresholds re-arms them for the period.
func (s *UsageAlertService) Update(ctx context.Context, id string, params *UsageAlertUpdateParams, opts ...RequestOption) (*UsageAlert, error) {
	if params == nil {
		return nil, errors.New("stringbrowser: UsageAlertUpdateParams is required")
	}
	var out UsageAlert
	if err := s.c.do(ctx, &request{method: http.MethodPatch, path: alertPath(id), json: params, idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete deletes an alert.
func (s *UsageAlertService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{method: http.MethodDelete, path: alertPath(id), idempotent: true}, nil, opts)
}
