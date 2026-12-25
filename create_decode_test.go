package stringbrowser

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const unreadID = "iad_3fj0ke6pz5yc8mv1d9qa2wnbt7"

// deletes returns the paths of the DELETE requests the fake received.
func (f *fake) deletes() []string {
	var paths []string
	for _, r := range f.requests() {
		if r.Method == http.MethodDelete {
			paths = append(paths, r.Path)
		}
	}
	return paths
}

// createUnread runs a create against a fake that answers 201 with body, and returns the
// error as a *CreateDecodeError.
func createUnread(t *testing.T, f *fake, c *Client, body string, opts ...RequestOption) *CreateDecodeError {
	t.Helper()
	f.handle("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("String-Concurrency-Limit", "5")
		w.Header().Set("String-Concurrency-Used", "1")
		writeJSON(w, 201, []byte(body))
	})
	s, err := c.Sessions.Create(context.Background(), nil, opts...)
	if s != nil {
		t.Errorf("Create returned a session with its error: %+v", s)
	}
	var decodeErr *CreateDecodeError
	if !errors.As(err, &decodeErr) {
		t.Fatalf("Create's error is %T (%v), want a *CreateDecodeError", err, err)
	}
	if decodeErr.Err == nil || errors.Unwrap(err) != decodeErr.Err {
		t.Errorf("the error does not wrap the decode error: %v", err)
	}
	for _, secret := range []string{testKey, f.srv.URL, "http://", "https://"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the error's text holds %q: %v", secret, err)
		}
	}
	return decodeErr
}

func TestCreateEndsTheSessionWhenItsAnswerDoesNotDecode(t *testing.T) {
	for name, body := range map[string]string{
		"a field of another JSON type": `{"id":"` + unreadID + `","state":"active","keyId":"forty-two"}`,
		"a malformed duration":         `{"id":"` + unreadID + `","state":"active","timeout":"soon"}`,
		"an answer cut short":          `{"id":"` + unreadID + `","state":"active"`,
	} {
		t.Run(name, func(t *testing.T) {
			f, c := newFake(t)
			f.handle("DELETE /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})
			var header http.Header
			e := createUnread(t, f, c, body, WithResponseHeader(&header))
			if name == "an answer cut short" {
				// Not a JSON object, so no id can be read from it.
				if e.SessionID != "" || e.Ended || len(f.deletes()) != 0 {
					t.Errorf("id %q, ended %t, deletes %v; want none", e.SessionID, e.Ended, f.deletes())
				}
				return
			}
			if e.SessionID != unreadID || !e.Ended {
				t.Errorf("id %q, ended %t; want %q, ended", e.SessionID, e.Ended, unreadID)
			}
			if got := f.deletes(); len(got) != 1 || got[0] != "/v1/sessions/"+unreadID {
				t.Errorf("deletes = %v, want one of the session", got)
			}
			if !strings.Contains(e.Error(), "session "+unreadID+" was ended") {
				t.Errorf("the error does not say the session was ended: %v", e)
			}
			// The create's headers stay the caller's, not the end call's.
			if conc, ok := ConcurrencyFrom(header); !ok || conc.Limit != 5 {
				t.Errorf("the response header is not the create's: %v", header)
			}
		})
	}
}

func TestCreateEndsNothingWhenItsAnswerHasNoID(t *testing.T) {
	for name, body := range map[string]string{
		"no id":             `{"state":7}`,
		"an id of a number": `{"id":7,"state":"active"}`,
		"a null id":         `{"id":null,"state":7}`,
		"an empty id":       `{"id":"","state":7}`,
		"not an object":     `[{"id":"` + unreadID + `"}]`,
		"not JSON":          `<html>bad gateway</html>`,
		"an empty answer":   ``,
	} {
		t.Run(name, func(t *testing.T) {
			f, c := newFake(t)
			e := createUnread(t, f, c, body)
			if e.SessionID != "" || e.Ended {
				t.Errorf("id %q, ended %t; want neither", e.SessionID, e.Ended)
			}
			if got := f.requests(); len(got) != 1 {
				t.Errorf("%d requests reached the server, want the create alone", len(got))
			}
			if !strings.Contains(e.Error(), "no session was ended") {
				t.Errorf("the error does not say nothing was ended: %v", e)
			}
		})
	}
}

func TestCreateReturnsTheDecodeErrorWhenEndingFails(t *testing.T) {
	f, c := newFake(t)
	f.handle("DELETE /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, 500, `{"code":"internal","status":500,"retryable":true}`)
	})
	e := createUnread(t, f, c, `{"id":"`+unreadID+`","state":"active","timeout":"soon"}`)
	if e.SessionID != unreadID || e.Ended {
		t.Errorf("id %q, ended %t; want %q, not ended", e.SessionID, e.Ended, unreadID)
	}
	// One attempt, though the API called the failure retryable.
	if got := f.deletes(); len(got) != 1 {
		t.Errorf("deletes = %v, want exactly one", got)
	}
	var apiErr *Error
	if errors.As(e, &apiErr) {
		t.Errorf("the end call's error replaced the decode error: %v", e)
	}
	if !strings.Contains(e.Error(), "may still be running") {
		t.Errorf("the error does not say the session may still be running: %v", e)
	}
}

// cancelAfterCreate answers a create from the wire and then cancels the caller's context, as a
// caller would whose deadline passes between the answer and its decoding.
type cancelAfterCreate struct{ cancel context.CancelFunc }

func (rt cancelAfterCreate) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil || r.Method != http.MethodPost {
		return resp, err
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	rt.cancel()
	return resp, nil
}

func TestCreateEndsTheSessionAfterTheCallersContextIsCanceled(t *testing.T) {
	f, _ := newFake(t)
	f.handle("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, []byte(`{"id":"`+unreadID+`","state":"active","timeout":"soon"}`))
	})
	f.handle("DELETE /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, err := NewClient(WithAPIKey(testKey), WithBaseURL(f.srv.URL+"/v1"),
		WithHTTPClient(&http.Client{Transport: cancelAfterCreate{cancel}}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Sessions.Create(ctx, nil)
	var e *CreateDecodeError
	if !errors.As(err, &e) {
		t.Fatalf("Create's error is %T (%v), want a *CreateDecodeError", err, err)
	}
	if ctx.Err() == nil {
		t.Fatal("the caller's context was not canceled; the test proves nothing")
	}
	if !e.Ended || len(f.deletes()) != 1 {
		t.Errorf("ended %t, deletes %v; want the session ended once", e.Ended, f.deletes())
	}
}
