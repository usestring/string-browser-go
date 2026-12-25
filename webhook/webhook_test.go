package webhook

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"
)

var (
	key       = []byte("0123456789abcdef0123456789abcdef")
	secret    = "whsec_" + base64.StdEncoding.EncodeToString(key)
	oldKey    = []byte("fedcba9876543210fedcba9876543210")
	oldSecret = "whsec_" + base64.StdEncoding.EncodeToString(oldKey)
	now       = time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC)
	body      = []byte(`{"id":"evt_abcdefghijklmnopqrstuvwxyz","type":"usage.threshold_reached","createdAt":"2026-12-05T16:00:00Z","data":{"alertId":"alr_abcdefghijklmnopqrstuvwxyz","name":"monthly","scope":{"labels":{"team":"data"}},"period":"month","periodStart":"2026-12-01T00:00:00Z","threshold":{"percent":80},"budget":200,"spent":161.5}}`)
)

func headers(k []byte, id string, at time.Time, b []byte) http.Header {
	ts := strconv.FormatInt(at.Unix(), 10)
	h := http.Header{}
	h.Set("webhook-id", id)
	h.Set("webhook-timestamp", ts)
	h.Set("webhook-signature", "v1,"+base64.StdEncoding.EncodeToString(sign(k, id, ts, b)))
	return h
}

func fixed() time.Time { return now }

func TestUnwrapAValidDelivery(t *testing.T) {
	ev, err := Verifier{Secrets: []string{secret}, Now: fixed}.Unwrap(body, headers(key, "msg_1", now, body))
	if err != nil {
		t.Fatal(err)
	}
	u, ok := ev.(*UsageThresholdReached)
	if !ok {
		t.Fatalf("event = %T", ev)
	}
	if u.ID != "msg_1" || u.Name != "monthly" || u.Threshold.Percent != 80 || *u.Budget != 200 || u.Spent != 161.5 || u.Scope.Labels["team"] != "data" {
		t.Errorf("event = %+v", u)
	}
	if !u.PeriodStart.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("periodStart = %s", u.PeriodStart)
	}
}

func TestEitherSecretMatchesDuringRotation(t *testing.T) {
	h := headers(oldKey, "msg_2", now, body)
	if _, err := (Verifier{Secrets: []string{secret, oldSecret}, Now: fixed}).Unwrap(body, h); err != nil {
		t.Fatalf("the old secret did not match: %v", err)
	}
	// A sender signing with both keys sends a space-separated list; one match is enough.
	h.Set("webhook-signature", "v1,bm90LWl0 "+h.Get("webhook-signature"))
	if _, err := (Verifier{Secrets: []string{secret, oldSecret}, Now: fixed}).Unwrap(body, h); err != nil {
		t.Fatalf("a list of signatures did not match: %v", err)
	}
}

func TestRefusals(t *testing.T) {
	v := Verifier{Secrets: []string{secret}, Now: fixed}
	tampered := append([]byte(nil), body...)
	tampered[len(tampered)-3] = '9'
	for name, tc := range map[string]struct {
		body []byte
		h    http.Header
		want error
	}{
		"changed body":    {tampered, headers(key, "msg_3", now, body), ErrInvalidSignature},
		"other key":       {body, headers(oldKey, "msg_3", now, body), ErrInvalidSignature},
		"no headers":      {body, http.Header{}, ErrInvalidSignature},
		"replayed":        {body, headers(key, "msg_3", now.Add(-6*time.Minute), body), ErrTimestamp},
		"from the future": {body, headers(key, "msg_3", now.Add(6*time.Minute), body), ErrTimestamp},
	} {
		if _, err := v.Unwrap(tc.body, tc.h); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

func TestSecretFromTheEnvironment(t *testing.T) {
	t.Setenv(envSecret, secret)
	h := headers(key, "msg_4", time.Now(), body)
	if _, err := Unwrap(body, h); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envSecret, "")
	if _, err := Unwrap(body, h); err == nil {
		t.Error("verified with no secret at all")
	}
}

func TestFileEvents(t *testing.T) {
	unwrap := func(t *testing.T, typ, data string) Event {
		t.Helper()
		b := []byte(`{"id":"evt_abcdefghijklmnopqrstuvwxyz","type":"` + typ + `","createdAt":"2026-12-05T16:00:00Z","data":` + data + `}`)
		ev, err := Verifier{Secrets: []string{secret}, Now: fixed}.Unwrap(b, headers(key, "msg_6", now, b))
		if err != nil {
			t.Fatal(err)
		}
		if e := ev.Envelope(); e.ID != "msg_6" || e.Type != typ || !e.CreatedAt.Equal(now) {
			t.Errorf("envelope = %+v", e)
		}
		return ev
	}
	const file = `"sessionId":"iad_x","guid":"0f8fad5b","suggestedFilename":"report.pdf","size":2048`

	ready, ok := unwrap(t, TypeFileReady, `{`+file+`,"path":"downloads/0f8fad5b","sha256":"ab12","keptUntil":"2026-12-12T16:00:00Z"}`).(*FileReady)
	if !ok || ready.SessionID != "iad_x" || ready.Path != "downloads/0f8fad5b" || ready.Size != 2048 || ready.SHA256 != "ab12" || ready.KeptUntil.IsZero() {
		t.Errorf("file.ready = %+v", ready)
	}
	notKept, ok := unwrap(t, TypeFileNotKept, `{`+file+`,"reason":"quota"}`).(*FileNotKept)
	if !ok || notKept.Reason != NotKeptQuota || notKept.SuggestedFilename != "report.pdf" {
		t.Errorf("file.not_kept = %+v", notKept)
	}
	exported, ok := unwrap(t, TypeFileExported, `{`+file+`,"sha256":"ab12","destination":{"kind":"s3","bucket":"acme-downloads","name":"string/iad_x/0f8fad5b/report.pdf"}}`).(*FileExported)
	if !ok || exported.Destination.Kind != "s3" || exported.Destination.Bucket != "acme-downloads" || exported.Destination.Name == "" {
		t.Errorf("file.exported = %+v", exported)
	}
	failed, ok := unwrap(t, TypeFileExportFailed, `{`+file+`,"reason":"403 AccessDenied"}`).(*FileExportFailed)
	if !ok || failed.Reason != "403 AccessDenied" || failed.GUID != "0f8fad5b" {
		t.Errorf("file.export_failed = %+v", failed)
	}
}

func TestUnknownEventType(t *testing.T) {
	b := []byte(`{"id":"evt_abcdefghijklmnopqrstuvwxyz","type":"session.ended","createdAt":"2026-12-05T16:00:00Z","data":{"sessionId":"iad_x"}}`)
	ev, err := Verifier{Secrets: []string{secret}, Now: fixed}.Unwrap(b, headers(key, "msg_5", now, b))
	if err != nil {
		t.Fatal(err)
	}
	u, ok := ev.(*Unknown)
	if !ok || u.Type != "session.ended" || string(u.Data) != `{"sessionId":"iad_x"}` {
		t.Errorf("event = %#v", ev)
	}
}
