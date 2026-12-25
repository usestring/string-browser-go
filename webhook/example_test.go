package webhook_test

import (
	"errors"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/usestring/string-browser-go/webhook"
)

// A receiver reads the body whole, verifies it and answers 2xx quickly. The secret comes from
// STRING_BROWSER_WEBHOOK_SECRET.
func ExampleUnwrap() {
	http.HandleFunc("POST /webhooks/string-browser", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
			return
		}
		ev, err := webhook.Unwrap(body, r.Header)
		if err != nil {
			http.Error(w, "bad signature", http.StatusBadRequest)
			return
		}
		// Deliveries are retried: skip an ev.Envelope().ID already handled.
		switch ev := ev.(type) {
		case *webhook.UsageThresholdReached:
			log.Printf("alert %q: %.2f USD spent this %s", ev.Name, ev.Spent, ev.Period)
		case *webhook.FileReady:
			// Kept until ev.KeptUntil: read it with Sessions.Files.Download(ctx, ev.SessionID, ev.Path, nil).
			log.Printf("session %s kept %s (%d bytes)", ev.SessionID, ev.SuggestedFilename, ev.Size)
		case *webhook.FileNotKept:
			log.Printf("session %s did not keep %s: %s", ev.SessionID, ev.SuggestedFilename, ev.Reason)
		case *webhook.FileExported:
			log.Printf("%s is in your bucket as %s", ev.SuggestedFilename, ev.Destination.Name)
		case *webhook.FileExportFailed:
			log.Printf("%s was not pushed to your bucket: %s", ev.SuggestedFilename, ev.Reason)
		case *webhook.Unknown:
			log.Printf("event %s is newer than this SDK", ev.Type)
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// While rotating the signing secret, pass both; either one matches.
func ExampleVerifier() {
	v := webhook.Verifier{Secrets: []string{os.Getenv("OLD_WEBHOOK_SECRET"), os.Getenv("NEW_WEBHOOK_SECRET")}}
	http.HandleFunc("POST /webhooks/string-browser", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, err := v.Unwrap(body, r.Header)
		switch {
		case errors.Is(err, webhook.ErrTimestamp):
			http.Error(w, "stale delivery", http.StatusBadRequest)
		case err != nil:
			http.Error(w, "bad signature", http.StatusBadRequest)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
}
