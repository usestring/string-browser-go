# String Browser for Go

Go client for [String Browser](https://browser.usestring.ai/docs): hosted browser sessions you
drive over the Chrome DevTools Protocol. Requires Go 1.26 or later.

## Quickstart

```sh
go get github.com/usestring/string-browser-go github.com/usestring/string-browser-go/sbchromedp
export STRING_API_KEY=...   # from https://portal.usestring.ai/settings
```

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/chromedp/chromedp"
	stringbrowser "github.com/usestring/string-browser-go"
	"github.com/usestring/string-browser-go/sbchromedp"
)

func main() {
	c, err := stringbrowser.NewClient() // reads STRING_API_KEY
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel, _, err := sbchromedp.Connect(context.Background(), c, nil) // creates a session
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
```

Not using chromedp? `c.Sessions.Create(ctx, params)` returns a session whose `CDPURL` any CDP
client connects to with no extra headers. The client module depends on the standard library only.

## Common tasks

| Task | Call | Guide |
|---|---|---|
| Choose proxy, timeout, labels | `Sessions.Create` with `SessionCreateParams` | [Configuration](https://browser.usestring.ai/docs/configuration) |
| Reconnect to a running session | `KeepAlive: new(true)`, then `sbchromedp.Attach` | [Connect](https://browser.usestring.ai/docs/connect) |
| Share a live view or hand control to a person | `Sessions.Links.Create`, `Sessions.Handoffs.Create` | [Live view](https://browser.usestring.ai/docs/live-view) |
| Screenshot, PDF or text of a page in one call | `Screenshot`, `PDF`, `Content` | [Actions](https://browser.usestring.ai/docs/actions) |
| Pause a session and resume it later | `Sessions.Pause`, `Sessions.Resume` | [Session](https://browser.usestring.ai/docs/session) |
| Upload a file, save a download | `Sessions.Files.Upload`, `WaitForDownload`, `Download` | [Files](https://browser.usestring.ai/docs/files) |
| Read network, console and HAR captures | `Sessions.Logs.Network`, `Console`, `HAR` | [Session](https://browser.usestring.ai/docs/session) |
| Read usage, limits and labels | `Usage.Get`, `Limits.Get`, `Labels.List` | [Usage](https://browser.usestring.ai/docs/usage) |
| Reuse settings by name | `Presets.Publish`, then `Preset: "name"` | [Presets](https://browser.usestring.ai/docs/presets) |
| Hand a URL to a tool that takes only a URL | `Sessions.ConnectURL` | [Frameworks](https://browser.usestring.ai/docs/frameworks) |
| Verify a webhook | `webhook.Unwrap` | [Webhooks](https://browser.usestring.ai/docs/webhooks) |

The package docs (`go doc -all github.com/usestring/string-browser-go`) have examples and cover
errors, pagination, retries and options. The REST reference is at
https://browser.usestring.ai/docs/api.

## Not yet served

The client has methods for a few things the API does not serve yet. Each calls the API and
returns its error.

| Call | Status |
|---|---|
| `Files.Settings`, `Files.UpdateSettings` | Not yet served: the API answers 404 until this feature is switched on. |
| `Sessions.Files.List`, `Download` and `DeleteAll` on an ended session (a running session's files work) | Not yet served: the API answers 404 until this feature is switched on. |
| `Usage.Alerts.Create`, `Update`, `Delete` | Not yet served: the API may refuse this until webhook delivery is switched on. |

An agent that speaks the Model Context Protocol needs no SDK: String Browser serves an MCP
endpoint at https://browser.usestring.ai/mcp ([guide](https://browser.usestring.ai/docs/mcp)).
