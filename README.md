<div align="center">

# Pocket Alert Go SDK

**Push notifications to your phone from Go.**

Send push notifications from your code, ask for an approval and wait for the answer, and manage your Pocket Alert account.

[![Release](https://img.shields.io/github/v/release/PocketAlert/pocketalert-go?color=f97316)](https://github.com/PocketAlert/pocketalert-go/releases/latest)
[![CI](https://github.com/PocketAlert/pocketalert-go/actions/workflows/ci.yml/badge.svg)](https://github.com/PocketAlert/pocketalert-go/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Website](https://pocketalert.app) · [Documentation](https://info.pocketalert.app/) · [Go Reference](https://pkg.go.dev/github.com/PocketAlert/pocketalert-go) · [Releases](https://github.com/PocketAlert/pocketalert-go/releases)

<img src="https://raw.githubusercontent.com/PocketAlert/pocketalert-go/main/assets/hero.png" alt="Code that asks for a deploy approval, and the push notification with Approve and Deny buttons" width="900">

</div>

## Features

- **Send in one call.** Pick the application, the device and the level, or reach every device by default.
- **Ask and wait.** `client.Ask` blocks until someone taps Approve or Deny on the phone and returns the answer.
- **Alert levels.** Levels run from `silent` to `critical`, and critical alerts get through Do Not Disturb.
- **Action buttons.** Open a URL, call a webhook or copy text right from the notification.
- **Scheduled delivery.** Send at a set time or after a delay, and cancel any time.
- **Images.** Attach a picture by URL or upload a file.
- **Manage everything.** Messages, applications, devices, webhooks with request history, and API keys. `Iter` pages through the whole history for you.
- **Safe retries.** Failed requests are retried with backoff, but never in a way that could deliver a push twice.
- **Standard library only.** Go 1.22+, typed params and responses, `context.Context` on every call.

## Quick start

```bash
go get github.com/PocketAlert/pocketalert-go
export POCKETALERT_API_KEY="..."   # from https://pocketalert.app/account/apikeys
```

```go
package main

import (
	"context"
	"log"

	pocketalert "github.com/PocketAlert/pocketalert-go"
)

func main() {
	client, err := pocketalert.NewClient() // reads POCKETALERT_API_KEY
	if err != nil {
		log.Fatal(err)
	}
	_, err = client.Messages.Send(context.Background(), pocketalert.SendMessageParams{
		Title:   "Hello",
		Message: "It works 🎉",
	})
	if err != nil {
		log.Fatal(err)
	}
}
```

To receive it, install the Pocket Alert app ([iOS](https://apps.apple.com/us/app/pocket-alert/id6446805143), [Android](https://play.google.com/store/apps/details?id=com.pocketalert.app)) and sign in.

## Configuration

```go
client, err := pocketalert.NewClient(
	pocketalert.WithAPIKey("YOUR_API_KEY"),        // or env POCKETALERT_API_KEY
	pocketalert.WithBaseURL("https://api.pocketalert.app"), // or env POCKETALERT_BASE_URL
	pocketalert.WithTimeout(30*time.Second),
	pocketalert.WithMaxRetries(2),
	pocketalert.WithHTTPClient(&http.Client{}),
	pocketalert.WithHeader("X-Request-Source", "billing-worker"),
)
```

| Option | Default | Notes |
|---|---|---|
| `WithAPIKey` | env `POCKETALERT_API_KEY` | sent as header `Token: <key>` |
| `WithBearerToken` | – | a JWT, sent as `Authorization: Bearer <jwt>`; instead of an API key |
| `WithBaseURL` | env `POCKETALERT_BASE_URL`, else `https://api.pocketalert.app` | trailing slash stripped |
| `WithTimeout` | 30s | per attempt; `0` disables |
| `WithMaxRetries` | 2 | see [Retries](#retries-and-idempotency); `0` disables |
| `WithHTTPClient` | `&http.Client{}` | for proxies, custom transports, tracing |
| `WithHeader` | – | extra header on every request |

`NewClient` fails with `pocketalert.ErrMissingCredentials` when there is neither an API key
nor a bearer token (after the env fallback). Every configuration error wraps
`pocketalert.ErrInvalidConfig`. A `*Client` is safe for concurrent use.

Every method takes a `context.Context` first. Methods that only acknowledge
(`{"data": "success"}`) return just an `error`.

## Send notifications

```go
res, err := client.Messages.Send(ctx, pocketalert.SendMessageParams{
	Title:         "Backup failed",
	Message:       "nightly-db: exit code 2",
	ApplicationID: "APP_TID",    // optional
	DeviceID:      "DEVICE_TID", // optional; empty reaches every device
	Level:         pocketalert.LevelHigh,
})
```

`Send` returns a `*SendResult` that covers both response shapes: a message delivered now
(`Scheduled == false`, `CreatedAt` set) and one stored for later (`Scheduled == true`, with
`Status`, `DeliverAt`, `DeliverAtUTC` and `TZ`).

> The critical level and images need a paid plan. On the free plan critical is delivered as high, and a message with an image is refused with an error.

### Levels

| `Level` constant | `Priority` | Behavior |
|---|---|---|
| `LevelSilent` | `-2` | Delivered to the tray only, no sound or vibration |
| `LevelLow` | `-1` | Quiet, does not interrupt |
| `LevelDefault` | `0` | Standard banner and sound |
| `LevelHigh` | `1` | Time-sensitive, gets through Focus and the scheduled summary |
| `LevelCritical` | `2` | Wakes the device through the silent switch and Do Not Disturb |

Messages take a `Level`; responses report the resolved level as an integer `Priority`, and
application/webhook `DefaultLevel` takes the integer (`PrioritySilent` … `PriorityCritical`).

### Action buttons

Up to three buttons per notification:

```go
Actions: []pocketalert.Action{
	{Type: pocketalert.ActionView, Label: "Open dashboard", Value: "https://status.example.com"},
	{Type: pocketalert.ActionHTTP, Label: "Acknowledge", Value: `{"url":"https://api.example.com/ack","method":"POST"}`},
	{Type: pocketalert.ActionCopy, Label: "Copy ID", Value: "INC-4211"},
},
```

`view` opens a URL, `http` fires a background request described by a JSON string, `copy` copies
text.

### Scheduling

Messages can be delivered later, at most 30 days ahead. Set either `SendAt` (sent as RFC 3339) or
`Delay` (sent as whole seconds):

```go
res, err := client.Messages.Send(ctx, pocketalert.SendMessageParams{
	Title: "Stand-up", Message: "Starts in 5 minutes",
	SendAt: time.Date(2027, 3, 1, 9, 55, 0, 0, time.Local), // or Delay: 25 * time.Minute
})
if res.Scheduled {
	fmt.Println("delivery at", res.DeliverAtUTC, "tid", res.TID) // cancel with ScheduledMessages.Cancel
}
```

```go
pending, err := client.ScheduledMessages.List(ctx, nil) // pending only (server default)
all, err := client.ScheduledMessages.List(ctx, &pocketalert.ListScheduledMessagesParams{
	Status: pocketalert.ScheduledStatusAll, // or Pending, Sending, Sent, Canceled, Failed
})

err = client.ScheduledMessages.Cancel(ctx, "SCHEDULED_TID")
if pocketalert.IsConflict(err) {
	// already sent or canceled
}
```

### Images

Attach an image (paid plans) by URL, data URL or base64 in `Image`, or upload a file with
`ImageFile`, which switches the request to `multipart/form-data` (file part `image`, max 10 MB):

```go
f, err := os.Open("chart.png")
if err != nil {
	log.Fatal(err)
}
defer f.Close()

_, err = client.Messages.Send(ctx, pocketalert.SendMessageParams{
	Title: "Daily chart", Message: "Signups are up 12%",
	ImageFile: f, // ImageFileName defaults to the file's name
})
```

## Ask and wait for an answer

`client.Ask` sends a question to the phone and blocks until someone presses a button. Without
`Options` the buttons are Approve (`approve`) and Deny (`deny`):

```go
q, err := client.Ask(ctx, pocketalert.CreateQuestionParams{
	Question: "Deploy v1.4.2 to production?",
	Details:  "Pipeline #812, 14 commits",
	Timeout:  15 * time.Minute, // 30s..24h, default 1h
})
switch {
case errors.Is(err, pocketalert.ErrQuestionTimeout): // expired without an answer
	log.Fatal("no answer, deploy skipped")
case errors.Is(err, pocketalert.ErrQuestionCancelled):
	log.Fatal("question cancelled")
case err != nil:
	log.Fatal(err)
}
if q.Answer.Option != "approve" {
	log.Fatal("deploy denied")
}
```

Custom buttons are `QuestionOption{ID, Label, Auth, Destructive}` (up to 3, `Auth` requires
unlocking the phone); `AllowText` adds a text reply (`q.Answer.Text`). With `DefaultAnswer` an
expired question returns that option with `q.Answer.Default == true` instead of
`ErrQuestionTimeout`. Both errors are a `*pocketalert.QuestionError` carrying the last `Question`.

`Ask` long-polls in slices of at most 25 seconds and keeps polling through network errors, 5xx
and 429 until the question's timeout plus 30 seconds. When `ctx` is canceled it cancels the
question so the push disappears (best effort) and returns the context error. The lower-level
calls are on `client.Questions`:

```go
q, err := client.Questions.Create(ctx, pocketalert.CreateQuestionParams{Question: "Rotate keys?"})
q, err = client.Questions.Get(ctx, q.TID, &pocketalert.GetQuestionParams{Wait: 20 * time.Second})
list, err := client.Questions.List(ctx, &pocketalert.ListQuestionsParams{Status: pocketalert.QuestionStatusPending})
q, err = client.Questions.Cancel(ctx, q.TID)
```

`Create` (POST) is never retried on network errors or 5xx, since a retry would send a second push.

## Manage your account

### Messages

```go
page, err := client.Messages.List(ctx, &pocketalert.ListMessagesParams{
	Size: 50, Sort: pocketalert.SortDesc, DeviceID: "DEVICE_TID",
})
fmt.Println(page.Meta.Total, page.Meta.HasMore, page.Meta.NextOffset)

// Auto-paging over every message.
it := client.Messages.Iter(ctx, &pocketalert.ListMessagesParams{Size: 200})
for it.Next() {
	m := it.Message()
	fmt.Println(m.CreatedAt, m.Title)
}
if err := it.Err(); err != nil {
	log.Fatal(err)
}

msg, err := client.Messages.Get(ctx, "MESSAGE_TID") // also marks it as read
err = client.Messages.MarkRead(ctx, "MESSAGE_TID")
err = client.Messages.MarkAllRead(ctx)
err = client.Messages.Delete(ctx, "MESSAGE_TID")

stats, err := client.Messages.Stats(ctx) // []MessageStat{Date, Count}, per day
usage, err := client.Messages.Usage(ctx) // today's usage vs. the daily limit
if usage.Limit != nil {
	fmt.Printf("%d/%d used, resets at %s\n", usage.Used, *usage.Limit, usage.ResetsAt)
}
```

A message created by a question carries its outcome in `Question` (status and answer).

The SDK does not expose `DELETE /v1/messages/bulk` (delete every message) on purpose.

### Applications

```go
apps, err := client.Applications.List(ctx)
app, err := client.Applications.Get(ctx, "APP_TID")
app, err = client.Applications.Create(ctx, pocketalert.CreateApplicationParams{
	Name:         "Production API",
	Color:        "#FF5733",
	DefaultLevel: pocketalert.Int(pocketalert.PriorityHigh), // used when a message sets no level
})
err = client.Applications.Update(ctx, app.TID, pocketalert.UpdateApplicationParams{
	Name: pocketalert.String("Prod API"), // nil fields stay unchanged
})
err = client.Applications.Delete(ctx, app.TID)
```

The server skips zero values on update: `String("")` clears nothing and `IsActive: Bool(false)`
does not deactivate an application. `DefaultLevel: pocketalert.Int(0)` is applied.

### Devices

```go
devices, err := client.Devices.List(ctx)
device, err := client.Devices.Get(ctx, "DEVICE_TID")
err = client.Devices.Update(ctx, "DEVICE_TID", pocketalert.UpdateDeviceParams{Name: "Work iPhone"})
err = client.Devices.Delete(ctx, "DEVICE_TID")
```

A phone that receives push notifications can only be removed in the Pocket Alert app or console; with an API key the API refuses with 403 (`IsPermissionDenied(err)`). Devices without push can be deleted with a key.

The server ignores an empty device name on update.

### Webhooks

Webhooks turn JSON posted to `https://p4a.me/wh/{url}` by third-party services into
notifications. `Message` is a template: `*` forwards the whole payload, `%field.path%` extracts
values.

```go
wh, err := client.Webhooks.Create(ctx, pocketalert.CreateWebhookParams{
	Name:         "Grafana",
	Message:      "%title%: %message%",
	DeviceID:     "all",
	DefaultLevel: pocketalert.Int(pocketalert.PriorityHigh),
	Actions: []pocketalert.Action{ // JSON-encoded by the SDK; or pass ActionsJSON
		{Type: pocketalert.ActionView, Label: "Open rule", Value: "%ruleUrl%"},
	},
})
fmt.Println("https://p4a.me/wh/" + wh.URL)

hooks, err := client.Webhooks.List(ctx)
wh, err = client.Webhooks.Get(ctx, "WEBHOOK_TID")
history, err := client.Webhooks.History(ctx, "WEBHOOK_TID", &pocketalert.WebhookHistoryParams{
	Page: 1, Per: 50, Status: pocketalert.WebhookRequestStatusError,
})
err = client.Webhooks.Delete(ctx, "WEBHOOK_TID")
```

`Update` applies the non-nil fields on top of the stored webhook; nil fields keep their current
values. `ApplicationID: pocketalert.String("")` detaches the application,
`ActionsJSON: pocketalert.String("")` removes every action, and `IsActive: pocketalert.Bool(false)`
deactivates the webhook. `Name`, `Message` and `URL` cannot be emptied, and the default level can
only be set on create.

```go
err = client.Webhooks.Update(ctx, wh.TID, pocketalert.UpdateWebhookParams{
	Message:  pocketalert.String("[%status%] %title%"),
	IsActive: pocketalert.Bool(false),
})
```

### API keys

```go
keys, err := client.APIKeys.List(ctx)
key, err := client.APIKeys.Create(ctx, pocketalert.CreateAPIKeyParams{Name: "ci-agent"})
fmt.Println(key.Token) // plaintext key
err = client.APIKeys.Delete(ctx, key.TID)
```

## Error handling

Any non-2xx response is a `*pocketalert.APIError` (`StatusCode`, `Message`, `Details`, `Body`,
`Header`); a request that got no response at all is a `*pocketalert.ConnectionError`
(`Timeout()` tells timeouts apart). Both work with `errors.As`, and causes are wrapped, so
`errors.Is(err, context.Canceled)` works too.

```go
_, err := client.Messages.Send(ctx, params)

var apiErr *pocketalert.APIError
var connErr *pocketalert.ConnectionError
switch {
case pocketalert.IsRateLimited(err): // 429
	errors.As(err, &apiErr)
	log.Printf("daily limit %d/%d, resets at %s (retry after %s)",
		apiErr.Used, apiErr.Limit, apiErr.ResetsAt, apiErr.RetryAfter)
case pocketalert.IsUnauthorized(err): // 401
case pocketalert.IsPermissionDenied(err): // 403: not on your plan, or plan limit reached
case pocketalert.IsNotFound(err): // 404, or 500 "record not found"
case pocketalert.IsConflict(err): // 409
case errors.As(err, &apiErr):
	log.Printf("API error %d: %s", apiErr.StatusCode, apiErr.Message)
case errors.As(err, &connErr):
	log.Printf("network error (timeout=%t): %v", connErr.Timeout(), connErr)
}
```

The API currently answers some missing resources with `500 {"error": "record not found"}`;
`IsNotFound` treats that as not found and it is never retried. Arguments rejected before sending
(an empty TID, both `Image` and `ImageFile`, both `Actions` and `ActionsJSON`) wrap `pocketalert.ErrInvalidParams`.

## Retries and idempotency

Failed requests are retried up to `WithMaxRetries` times (default 2):

- Network errors, timeouts, 408, 500, 502, 503 and 504 are retried for GET, PUT and DELETE only.
  `Send` (POST) is never retried on these: the server cannot yet deduplicate a repeated message,
  so a retry could deliver a duplicate push.
- 429 is retried for every method, but only when `Retry-After` is at most 60 seconds. The daily
  limit answers with hours, so it surfaces immediately as a rate-limit error.
- The delay is `Retry-After` when present, else exponential backoff (0.5s, 1s, 2s … capped at
  8s) with ±25% jitter.

Every `Send` carries an `Idempotency-Key` header: a random UUID per call, reused across its
retries, or your own via `SendMessageParams.IdempotencyKey`. The server will use it to drop
duplicates once server-side idempotency ships.

## Timestamps

`CreatedAt` and `DeliverAt` are display strings in the account timezone
(`DD.MM.YYYY HH:MM:SS`, e.g. `04.01.2025 09:12:08`) and are kept as strings. Fields ending in
`UTC` and `ResetsAt` are RFC 3339 strings; parse them with `time.Parse(time.RFC3339, s)`.

## Other SDKs and tools

[Node.js](https://github.com/PocketAlert/pocketalert-node) · [Python](https://github.com/PocketAlert/pocketalert-python) · [PHP](https://github.com/PocketAlert/pocketalert-php) · [CLI](https://github.com/PocketAlert/cli)

<details>
<summary><b>Development</b></summary>

```bash
go vet ./...
go test -race ./...
bash scripts/contract-test.sh   # contract tests against a Prism mock of the spec (needs Node 18+; PORT=4013 by default)
```

`spec/openapi.json` is a copy of the [published OpenAPI spec](https://pocketalert.app/openapi.json). The `spec-sync` workflow refreshes it daily and opens a pull request with the contract test result.

**Release.** Update `Version` in `version.go` and [CHANGELOG.md](CHANGELOG.md), merge to `main`, then push a matching tag:

```bash
git tag v0.1.0 && git push origin v0.1.0
```

The release workflow checks that the tag matches the version, runs the tests, asks the Go module proxy to index it and creates the GitHub release.

</details>

## License

[MIT](LICENSE)
