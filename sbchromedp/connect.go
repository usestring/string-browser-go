// Package sbchromedp connects chromedp to String Browser sessions.
//
// [Connect] creates a session and returns a chromedp context on its tab; canceling it ends the
// session. [Attach] connects to a session you already have and leaves it running.
//
//	ctx, cancel, _, err := sbchromedp.Connect(ctx, c, nil)
//	if err != nil {
//		return err
//	}
//	defer cancel() // disconnects and ends the session
//	if err := chromedp.Do(ctx, chromedp.Navigate("https://example.com")); err != nil {
//		return err
//	}
//	title, err := chromedp.Run(ctx, chromedp.Title())
//
// It is a module of its own, so the String Browser client does not depend on chromedp.
package sbchromedp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
	stringbrowser "github.com/usestring/string-browser-go"
)

// endTimeout bounds ending the session when a Connect context is canceled.
const endTimeout = 30 * time.Second

// Option configures Connect.
type Option func(*config)

type config struct {
	keepSession bool
	ctxOpts     []chromedp.ContextOption
}

// KeepSession leaves the session running when the Connect context is canceled: the tab stays
// open, so a client can attach again with Attach (create the session with KeepAlive so it
// outlives the disconnect).
func KeepSession() Option { return func(c *config) { c.keepSession = true } }

// WithContextOptions passes options, such as chromedp.WithLogf, to the chromedp context.
func WithContextOptions(opts ...chromedp.ContextOption) Option {
	return func(c *config) { c.ctxOpts = append(c.ctxOpts, opts...) }
}

// Connect creates a session with params (nil for the defaults) and returns a chromedp context
// on its tab. Canceling the context disconnects and ends the session, unless KeepSession is
// given. An error from ending the session is not reported; end it yourself with
// c.Sessions.End to see one.
func Connect(ctx context.Context, c *stringbrowser.Client, params *stringbrowser.SessionCreateParams, opts ...Option) (context.Context, context.CancelFunc, *stringbrowser.Session, error) {
	var cfg config
	for _, o := range opts {
		o(&cfg)
	}
	s, err := c.Sessions.Create(ctx, params)
	if err != nil {
		return nil, nil, nil, err
	}
	end := func() {
		ectx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endTimeout)
		defer cancel()
		_ = c.Sessions.End(ectx, s.ID)
	}
	tabCtx, detach, err := attach(ctx, s, cfg.ctxOpts, cfg.keepSession)
	if err != nil {
		end()
		return nil, nil, nil, err
	}
	if cfg.keepSession {
		return tabCtx, detach, s, nil
	}
	return tabCtx, func() { detach(); end() }, s, nil
}

// Attach returns a chromedp context on the session's first tab, connecting to its CDPURL.
// Canceling the context disconnects and leaves the tab and the session as they are.
func Attach(ctx context.Context, s *stringbrowser.Session, opts ...Option) (context.Context, context.CancelFunc, error) {
	var cfg config
	for _, o := range opts {
		o(&cfg)
	}
	return attach(ctx, s, cfg.ctxOpts, true)
}

func attach(ctx context.Context, s *stringbrowser.Session, ctxOpts []chromedp.ContextOption, keepTab bool) (context.Context, context.CancelFunc, error) {
	if s == nil || s.CDPURL == "" {
		return nil, nil, errors.New("sbchromedp: the session has no CDPURL")
	}
	// The CDPURL is signed and has a query, so the allocator dials it as it is.
	allocCtx, cancelAlloc := remote.NewAllocator(ctx, s.CDPURL)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx, ctxOpts...)
	targets, err := chromedp.Targets(browserCtx)
	if err != nil {
		cancelBrowser()
		cancelAlloc()
		return nil, nil, fmt.Errorf("sbchromedp: connecting to the session: %w", err)
	}
	tabOpts := append([]chromedp.ContextOption(nil), ctxOpts...)
	if id, ok := firstPage(targets); ok {
		tabOpts = append(tabOpts, chromedp.WithTargetID(id))
	}
	if keepTab {
		tabOpts = append(tabOpts, chromedp.WithDetachOnCancel())
	}
	tabCtx, cancelTab := chromedp.NewContext(browserCtx, tabOpts...)
	cancel := func() {
		cancelTab()
		cancelBrowser()
		cancelAlloc()
	}
	if err := chromedp.Do(tabCtx); err != nil {
		cancel()
		return nil, nil, fmt.Errorf("sbchromedp: attaching to the tab: %w", err)
	}
	return tabCtx, cancel, nil
}

// firstPage picks the tab to drive: the first page target. A session starts with one.
func firstPage(targets []*target.Info) (target.ID, bool) {
	for _, t := range targets {
		if t.Type == "page" {
			return t.TargetID, true
		}
	}
	return "", false
}
