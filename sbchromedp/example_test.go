package sbchromedp_test

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/chromedp/chromedp"
	stringbrowser "github.com/usestring/string-browser-go"
	"github.com/usestring/string-browser-go/sbchromedp"
)

func ExampleConnect() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient() // reads STRING_API_KEY
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel, _, err := sbchromedp.Connect(ctx, c, nil) // creates a session, attaches to its tab
	if err != nil {
		log.Fatal(err)
	}
	defer cancel() // disconnects and ends the session

	if err := chromedp.Do(ctx, chromedp.Navigate("https://example.com")); err != nil {
		log.Fatal(err)
	}
	title, err := chromedp.Run(ctx, chromedp.Title())
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(title)
}

// Keep a session between runs: create it with KeepAlive, leave it with KeepSession, and attach
// to it again later by id.
func ExampleAttach() {
	ctx := context.Background()
	c, err := stringbrowser.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	s, err := c.Sessions.Create(ctx, &stringbrowser.SessionCreateParams{
		KeepAlive: new(true),
		Timeout:   new(time.Hour),
	})
	if err != nil {
		log.Fatal(err)
	}

	// Later, possibly in another process: read the session by id and attach to it.
	s, err = c.Sessions.Get(ctx, s.ID)
	if err != nil {
		log.Fatal(err)
	}
	tab, cancel, err := sbchromedp.Attach(ctx, s)
	if err != nil {
		log.Fatal(err)
	}
	defer cancel() // disconnects; the session keeps running until c.Sessions.End or its timeout

	url, err := chromedp.Run(tab, chromedp.Location())
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(url)
}
