# String Browser for Go

Go client for [String Browser](https://docs.usestring.ai/string-browser): hosted browser sessions you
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
| Choose proxy, timeout, labels | `Sessions.Create` with `SessionCreateParams` | [Configuration](https://docs.usestring.ai/string-browser/configuration) |
| Reconnect to a running session | `KeepAlive: new(true)`, then `sbchromedp.Attach` | [Connect](https://docs.usestring.ai/string-browser/connect) |
| Share a live view or hand control to a person | `Sessions.Links.Create`, `Sessions.Handoffs.Create` | [Live view](https://docs.usestring.ai/string-browser/live-view) |
| Screenshot, PDF or text of a page in one call | `Screenshot`, `PDF`, `Content` | [Actions](https://docs.usestring.ai/string-browser/actions) |
| Pause a session and resume it later | `Sessions.Pause`, `Sessions.Resume` | [Session](https://docs.usestring.ai/string-browser/session) |
| Upload a file, save a download | `Sessions.Files.Upload`, `WaitForDownload`, `Download` | [Files](https://docs.usestring.ai/string-browser/files) |
| Keep downloads, push them to your own bucket | `Files.UpdateSettings` with `KeepFor` and `Destination` | [Files](https://docs.usestring.ai/string-browser/files) |
| Record the whole browser window | `Takeover: new(true)` with `Record`, then `Sessions.Recording.Get` | [Live view](https://docs.usestring.ai/string-browser/live-view) |
| Read network, console and HAR captures | `Sessions.Logs.Network`, `Console`, `HAR` | [Session](https://docs.usestring.ai/string-browser/session) |
| Read usage, limits and labels | `Usage.Get`, `Limits.Get`, `Labels.List` | [Usage](https://docs.usestring.ai/string-browser/usage) |
| Reuse settings by name | `Presets.Publish`, then `Preset: "name"` | [Presets](https://docs.usestring.ai/string-browser/presets) |
| Hand a URL to a tool that takes only a URL | `Sessions.ConnectURL` | [Frameworks](https://docs.usestring.ai/string-browser/frameworks) |
| Verify a webhook and read its event (usage alerts, kept files) | `webhook.Unwrap` | [Webhooks](https://docs.usestring.ai/string-browser/webhooks) |

The package docs (`go doc -all github.com/usestring/string-browser-go`) have examples and cover
errors, pagination, retries and options. The REST reference is at
https://docs.usestring.ai/string-browser/api.

An agent that speaks the Model Context Protocol needs no SDK: String Browser serves an MCP
endpoint at https://browser.usestring.ai/mcp ([guide](https://docs.usestring.ai/string-browser/mcp)).
