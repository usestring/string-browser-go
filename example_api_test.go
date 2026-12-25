package stringbrowser_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
)

// The examples call NewClient() as a reader would, so this file points the environment at an
// API double before they run. It serves the testdata fixtures, and an id it does not know is
// a 404, so each example's output is checked by go test.
const exampleSessionID = "iad_3fj0ke6pz5yc8mv1d9qa2wnbt7"

func init() {
	srv := httptest.NewServer(exampleAPI())
	os.Setenv("STRING_API_KEY", "example-key-not-real")
	os.Setenv("STRING_BROWSER_BASE_URL", srv.URL+"/v1")
}

func exampleAPI() http.Handler {
	mux := http.NewServeMux()
	fixture := func(name string) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, r *http.Request) {
			b, err := os.ReadFile(filepath.Join("testdata", name+".json"))
			if err != nil {
				panic(err)
			}
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost || r.Method == http.MethodPut {
				w.WriteHeader(http.StatusCreated)
			}
			w.Write(b)
		}
	}
	known := func(h func(http.ResponseWriter, *http.Request)) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, r *http.Request) {
			if id := r.PathValue("id"); id != exampleSessionID {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprintf(w, `{"type":"https://docs.usestring.ai/string-browser/errors#error-not_found","title":"Not Found","status":404,"code":"not_found","detail":"no session %s"}`, id)
				return
			}
			h(w, r)
		}
	}

	mux.HandleFunc("POST /v1/sessions", fixture("session"))
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		b, _ := os.ReadFile(filepath.Join("testdata", "session.json"))
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"sessions":[%s],"nextCursor":null}`, b)
	})
	mux.HandleFunc("GET /v1/sessions/{id}", known(fixture("session_ended")))
	mux.HandleFunc("DELETE /v1/sessions/{id}", known(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("POST /v1/sessions/{id}/links", known(fixture("link")))
	mux.HandleFunc("POST /v1/sessions/{id}/handoffs", known(fixture("handoff")))
	mux.HandleFunc("GET /v1/sessions/{id}/handoffs/{handoff}", known(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":%q,"state":"completed","endedBy":"person","message":"Sign in","createdAt":"2026-12-05T16:00:00Z","expiresAt":"2026-12-05T16:15:00Z","endedAt":"2026-12-05T16:03:00Z"}`, r.PathValue("handoff"))
	}))
	mux.HandleFunc("POST /v1/screenshot", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("String-Session-Id", exampleSessionID)
		w.Header().Set("String-Page-Status", "200")
		w.Header().Set("String-Page-Url", "https://example.com/")
		w.Write([]byte("\x89PNG\r\n\x1a\n"))
	})
	mux.HandleFunc("PUT /v1/sessions/{id}/files", known(func(w http.ResponseWriter, r *http.Request) {
		p := "uploads/" + r.URL.Query().Get("name")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"path":%q,"browserPath":%q,"size":%d,"state":"completed"}`, p, "/profile/files/"+p, r.ContentLength)
	}))
	mux.HandleFunc("GET /v1/sessions/{id}/files", known(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("path") != "" {
			w.Header().Set("Content-Type", "application/pdf")
			w.Write([]byte("%PDF-1.7 example"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"files":[{"path":"downloads/7f3c","guid":"7f3c","suggestedFilename":"invoice.pdf","size":16,"state":"completed"}]}`))
	}))
	mux.HandleFunc("GET /v1/sessions/{id}/logs/network", known(fixture("network_page")))
	mux.HandleFunc("GET /v1/sessions/{id}/logs/har", known(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"log":{"version":"1.2","creator":{"name":"String Browser","version":"1"},"entries":[]}}`))
	}))
	mux.HandleFunc("PUT /v1/presets/{name}", fixture("preset"))
	mux.HandleFunc("GET /v1/usage", fixture("usage_report"))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		panic("example API: no route for " + r.Method + " " + strings.TrimPrefix(r.URL.Path, "/v1"))
	})
	return mux
}
