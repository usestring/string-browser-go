package stringbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

// defaultActionTimeout is the API's bound on a quick action when its Timeout is unset.
const defaultActionTimeout = 30 * time.Second

// WaitUntil is what a quick action waits for before it captures the page.
type WaitUntil string

const (
	// WaitDOMContentLoaded is the HTML parsed.
	WaitDOMContentLoaded WaitUntil = "domcontentloaded"
	// WaitLoad is images, frames and stylesheets loaded too; the default.
	WaitLoad WaitUntil = "load"
	// WaitNetworkIdle0 is no request for 500ms.
	WaitNetworkIdle0 WaitUntil = "networkidle0"
	// WaitNetworkIdle2 is at most two requests for 500ms.
	WaitNetworkIdle2 WaitUntil = "networkidle2"
)

// ActionResult is a quick action's answer: the file, and what the page did.
type ActionResult struct {
	// Data is the image, the PDF, or the page's text.
	Data []byte
	// ContentType is Data's media type, such as "image/png" or "text/markdown".
	ContentType string
	// SessionID is the session the answer was made in, which has ended; read it with
	// Sessions.Get for what it used.
	SessionID string
	// PageStatus is the HTTP status the page answered with. The action answers even when it is
	// an error status such as 404, so check it.
	PageStatus int
	// PageURL is the page's URL once loaded, after any redirects.
	PageURL string
	// WaitTimedOut is true when WaitUntil gave up after 10s and the page was captured as it
	// was.
	WaitTimedOut bool
	// Truncated is true when a full-page screenshot was cut at 16,384 pixels, or Markdown at
	// 10 MiB.
	Truncated bool
}

// ScreenshotParams asks for a picture of a page. URL is required; the rest is optional.
type ScreenshotParams struct {
	// URL is the http or https page to open.
	URL string `json:"url"`
	// WaitUntil is what to wait for before the capture, WaitLoad by default.
	WaitUntil WaitUntil `json:"waitUntil,omitempty"`
	// WaitForSelector is a CSS selector to wait for after WaitUntil; when nothing matches
	// before Timeout the error's Code is CodeSelectorNotFound.
	WaitForSelector string `json:"waitForSelector,omitempty"`
	// Timeout bounds the whole action, 1s to 120s (30s by default).
	Timeout *time.Duration `json:"timeout,omitempty"`

	// Format is ImagePNG (the default), ImageJPEG or ImageWebP.
	Format ImageFormat `json:"format,omitempty"`
	// Quality is 1 to 100. It applies to ImageJPEG and ImageWebP; the API refuses it with
	// ImagePNG.
	Quality int `json:"quality,omitempty"`
	// FullPage captures the whole page, not only the viewport, up to 16,384 pixels tall.
	FullPage *bool `json:"fullPage,omitempty"`
	// Selector captures only the first element this CSS selector matches. Not with FullPage.
	Selector string `json:"selector,omitempty"`
	// OmitBackground makes the page's default white background transparent, for ImagePNG and
	// ImageWebP.
	OmitBackground *bool `json:"omitBackground,omitempty"`

	// The action's browser is a session, so it takes these of SessionCreateParams' settings,
	// with the same meaning.

	Build       string            `json:"build,omitempty"`
	OS          OS                `json:"os,omitempty"`
	Proxy       *Proxy            `json:"proxy,omitempty"`
	Solve       SolveMode         `json:"solve,omitempty"`
	SolveBudget *time.Duration    `json:"solveBudget,omitempty"`
	SiteWalls   SiteWalls         `json:"siteWalls,omitempty"`
	Viewport    *Viewport         `json:"viewport,omitempty"`
	Navigation  *Navigation       `json:"navigation,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Extensions  []string          `json:"extensions,omitempty"`
	Queue       *time.Duration    `json:"queue,omitempty"`
	Preset      string            `json:"preset,omitempty"`
	// Size is SizeStandard only. The API refuses SizeLarge on a quick action, set here or by
	// the preset, with 400, CodeUnsupportedCombination and Field "/size".
	Size Size `json:"size,omitempty"`
}

func (p ScreenshotParams) MarshalJSON() ([]byte, error) {
	type alias ScreenshotParams
	return json.Marshal(struct {
		alias
		Timeout     *durationText `json:"timeout,omitempty"`
		SolveBudget *durationText `json:"solveBudget,omitempty"`
		Queue       *durationText `json:"queue,omitempty"`
	}{alias(p), toText(p.Timeout), toText(p.SolveBudget), toText(p.Queue)})
}

// ImageFormat is a screenshot's file format.
type ImageFormat string

const (
	ImagePNG  ImageFormat = "png"
	ImageJPEG ImageFormat = "jpeg"
	ImageWebP ImageFormat = "webp"
)

// PDFParams asks for a PDF of a page. URL is required; the rest is optional.
type PDFParams struct {
	// URL is the http or https page to open.
	URL string `json:"url"`
	// WaitUntil is what to wait for before printing, WaitLoad by default.
	WaitUntil WaitUntil `json:"waitUntil,omitempty"`
	// WaitForSelector is a CSS selector to wait for after WaitUntil.
	WaitForSelector string `json:"waitForSelector,omitempty"`
	// Timeout bounds the whole action, 1s to 120s (30s by default).
	Timeout *time.Duration `json:"timeout,omitempty"`

	// Paper is the paper size, PaperLetter by default.
	Paper Paper `json:"paper,omitzero"`
	// Landscape turns the paper sideways.
	Landscape *bool `json:"landscape,omitempty"`
	// Margin sets the page margins, 0.4in each by default.
	Margin *PDFMargin `json:"margin,omitempty"`
	// PrintBackground set to false leaves background colors and images out.
	PrintBackground *bool `json:"printBackground,omitempty"`
	// Scale is 0.1 to 2 (1 by default).
	Scale float64 `json:"scale,omitempty"`
	// PageRanges picks pages to print, such as "1-3,5"; every page by default.
	PageRanges string `json:"pageRanges,omitempty"`
	// Media is MediaPrint (the default) or MediaScreen, which lays the page out with its
	// screen styles.
	Media PDFMedia `json:"media,omitempty"`
	// PreferCSSPageSize uses the page's own CSS @page size over Paper.
	PreferCSSPageSize *bool `json:"preferCSSPageSize,omitempty"`

	// The action's browser is a session, so it takes these of SessionCreateParams' settings,
	// with the same meaning.

	Build       string            `json:"build,omitempty"`
	OS          OS                `json:"os,omitempty"`
	Proxy       *Proxy            `json:"proxy,omitempty"`
	Solve       SolveMode         `json:"solve,omitempty"`
	SolveBudget *time.Duration    `json:"solveBudget,omitempty"`
	SiteWalls   SiteWalls         `json:"siteWalls,omitempty"`
	Viewport    *Viewport         `json:"viewport,omitempty"`
	Navigation  *Navigation       `json:"navigation,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Extensions  []string          `json:"extensions,omitempty"`
	Queue       *time.Duration    `json:"queue,omitempty"`
	Preset      string            `json:"preset,omitempty"`
	// Size is SizeStandard only. The API refuses SizeLarge on a quick action, set here or by
	// the preset, with 400, CodeUnsupportedCombination and Field "/size".
	Size Size `json:"size,omitempty"`
}

func (p PDFParams) MarshalJSON() ([]byte, error) {
	type alias PDFParams
	return json.Marshal(struct {
		alias
		Timeout     *durationText `json:"timeout,omitempty"`
		SolveBudget *durationText `json:"solveBudget,omitempty"`
		Queue       *durationText `json:"queue,omitempty"`
	}{alias(p), toText(p.Timeout), toText(p.SolveBudget), toText(p.Queue)})
}

// Paper is a PDF's paper size: one of the named sizes, or PaperSize for one of your own. The
// zero value leaves the API's default.
type Paper struct {
	name          string
	width, height string
}

// The named paper sizes.
var (
	PaperLetter  = Paper{name: "letter"}
	PaperLegal   = Paper{name: "legal"}
	PaperTabloid = Paper{name: "tabloid"}
	PaperA3      = Paper{name: "a3"}
	PaperA4      = Paper{name: "a4"}
	PaperA5      = Paper{name: "a5"}
)

// PaperSize is a paper size of your own; each side is a length in in, cm, mm or px, such as
// "210mm".
func PaperSize(width, height string) Paper { return Paper{width: width, height: height} }

// IsZero reports whether the API's default applies.
func (p Paper) IsZero() bool { return p == Paper{} }

func (p Paper) MarshalJSON() ([]byte, error) {
	if p.name != "" {
		return json.Marshal(p.name)
	}
	return json.Marshal(struct {
		Width  string `json:"width"`
		Height string `json:"height"`
	}{p.width, p.height})
}

// PDFMargin is a PDF's page margins. Each side is a length in in, cm, mm or px, or "0"; a
// side left empty keeps its default.
type PDFMargin struct {
	Top    string `json:"top,omitempty"`
	Right  string `json:"right,omitempty"`
	Bottom string `json:"bottom,omitempty"`
	Left   string `json:"left,omitempty"`
}

// PDFMedia is the styles a PDF is laid out with.
type PDFMedia string

const (
	MediaPrint  PDFMedia = "print"
	MediaScreen PDFMedia = "screen"
)

// ContentParams asks for a page's content. URL is required; the rest is optional.
type ContentParams struct {
	// URL is the http or https page to open.
	URL string `json:"url"`
	// WaitUntil is what to wait for before reading, WaitLoad by default.
	WaitUntil WaitUntil `json:"waitUntil,omitempty"`
	// WaitForSelector is a CSS selector to wait for after WaitUntil.
	WaitForSelector string `json:"waitForSelector,omitempty"`
	// Timeout bounds the whole action, 1s to 120s (30s by default).
	Timeout *time.Duration `json:"timeout,omitempty"`

	// Format is ContentMarkdown (the default) or ContentHTML.
	Format ContentFormat `json:"format,omitempty"`

	// The action's browser is a session, so it takes these of SessionCreateParams' settings,
	// with the same meaning.

	Build       string            `json:"build,omitempty"`
	OS          OS                `json:"os,omitempty"`
	Proxy       *Proxy            `json:"proxy,omitempty"`
	Solve       SolveMode         `json:"solve,omitempty"`
	SolveBudget *time.Duration    `json:"solveBudget,omitempty"`
	SiteWalls   SiteWalls         `json:"siteWalls,omitempty"`
	Viewport    *Viewport         `json:"viewport,omitempty"`
	Navigation  *Navigation       `json:"navigation,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Extensions  []string          `json:"extensions,omitempty"`
	Queue       *time.Duration    `json:"queue,omitempty"`
	Preset      string            `json:"preset,omitempty"`
	// Size is SizeStandard only. The API refuses SizeLarge on a quick action, set here or by
	// the preset, with 400, CodeUnsupportedCombination and Field "/size".
	Size Size `json:"size,omitempty"`
}

func (p ContentParams) MarshalJSON() ([]byte, error) {
	type alias ContentParams
	return json.Marshal(struct {
		alias
		Timeout     *durationText `json:"timeout,omitempty"`
		SolveBudget *durationText `json:"solveBudget,omitempty"`
		Queue       *durationText `json:"queue,omitempty"`
	}{alias(p), toText(p.Timeout), toText(p.SolveBudget), toText(p.Queue)})
}

// ContentFormat is the form a page's content is answered in.
type ContentFormat string

const (
	// ContentMarkdown is the page's body as Markdown, with absolute links.
	ContentMarkdown ContentFormat = "markdown"
	// ContentHTML is the page's document as the browser serializes it.
	ContentHTML ContentFormat = "html"
)

// Screenshot opens a page in a browser of its own and returns a picture of it. The browser is
// a session that ends as soon as the action answers, billed like any other. When the page does
// not load, is a challenge that was not cleared, or the action runs out of time, the error is
// an *Error whose Code says which: CodeNavigationFailed, CodeChallengeUnsolved or
// CodeActionTimeout. A failed call is not sent again unless the API says nothing was done.
func (c *Client) Screenshot(ctx context.Context, params *ScreenshotParams, opts ...RequestOption) (*ActionResult, error) {
	if params == nil || params.URL == "" {
		return nil, errors.New("stringbrowser: ScreenshotParams.URL is required")
	}
	return c.action(ctx, "/screenshot", params, params.Timeout, params.Queue, opts)
}

// PDF opens a page in a browser of its own and returns it printed as a PDF. It runs and fails
// as Screenshot does.
func (c *Client) PDF(ctx context.Context, params *PDFParams, opts ...RequestOption) (*ActionResult, error) {
	if params == nil || params.URL == "" {
		return nil, errors.New("stringbrowser: PDFParams.URL is required")
	}
	return c.action(ctx, "/pdf", params, params.Timeout, params.Queue, opts)
}

// Content opens a page in a browser of its own and returns its content, as Markdown or HTML,
// as the browser holds it once the page has loaded. It runs and fails as Screenshot does.
func (c *Client) Content(ctx context.Context, params *ContentParams, opts ...RequestOption) (*ActionResult, error) {
	if params == nil || params.URL == "" {
		return nil, errors.New("stringbrowser: ContentParams.URL is required")
	}
	return c.action(ctx, "/content", params, params.Timeout, params.Queue, opts)
}

func (c *Client) action(ctx context.Context, path string, body any, timeout, queue *time.Duration, opts []RequestOption) (*ActionResult, error) {
	// The API answers within the action's timeout after queueing for a session, so an attempt
	// gets both and the slack a create gets.
	wait := defaultActionTimeout
	if timeout != nil {
		wait = *timeout
	}
	if queue != nil {
		wait += *queue
	} else {
		wait += defaultCreateQueue
	}
	resp, err := c.send(ctx, &request{
		method:  http.MethodPost,
		path:    path,
		json:    body,
		accept:  "*/*",
		timeout: wait + createSlack,
	}, opts)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, callErr(&request{method: http.MethodPost, path: path}, err)
	}
	h := resp.Header
	status, _ := strconv.Atoi(h.Get("String-Page-Status"))
	return &ActionResult{
		Data:         data,
		ContentType:  h.Get("Content-Type"),
		SessionID:    h.Get("String-Session-Id"),
		PageStatus:   status,
		PageURL:      h.Get("String-Page-Url"),
		WaitTimedOut: h.Get("String-Wait-Timed-Out") == "true",
		Truncated:    h.Get("String-Truncated") == "true",
	}, nil
}
