# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [0.1.1] - 2026-12-28

### Security

- `Messages.Delete(ctx, "bulk")` is refused before any request. It reached `DELETE /v1/messages/bulk`, which
  deletes every message on the account. Ids that are `.` or `..` are refused as well.
- Redirects are no longer followed. No API call needs one, and a redirect to another host would have
  received the API key in the `Token` header. A client passed to `WithHTTPClient` with its own
  `CheckRedirect` keeps it.

## [0.1.0] - 2026-12-26

### Added

- `NewClient` with API key (`Token` header) or bearer token auth, env fallback
  (`POCKETALERT_API_KEY`, `POCKETALERT_BASE_URL`), per-attempt timeout, retries,
  custom `*http.Client` and default headers.
- Messages: `Send` (JSON or multipart image upload, levels, actions, scheduling via
  `SendAt`/`Delay`, idempotency key), `List`, auto-paging `Iter`, `Get`, `Delete`,
  `MarkRead`, `MarkAllRead`, `Stats`, `Usage`.
- Scheduled messages: `List`, `Cancel`.
- Applications, devices, webhooks (incl. `History`) and API keys: list, get, create,
  update, delete where the API supports them.
- `*APIError` with rate-limit fields and `IsNotFound`, `IsUnauthorized`,
  `IsRateLimited`, `IsPermissionDenied`, `IsConflict` helpers; `*ConnectionError`
  with `Timeout()`.
- Retries with exponential backoff and `Retry-After` support; `POST` is retried only
  on 429.
- Contract tests against a Prism mock of the OpenAPI spec.
- Approvals: `Client.Ask` sends a question to the phone and blocks until it is
  answered, long-polling in 25 s slices, polling through transient errors and cancelling the
  question when `ctx` is canceled. Returns `*QuestionError` wrapping `ErrQuestionTimeout` or
  `ErrQuestionCancelled`.
- `Questions` service: `Create`, `Get` (optional long-poll `Wait`), `List`, `Cancel`, with
  `Question`, `QuestionOption`, `QuestionAnswer` and `QuestionStatus` types.

[0.1.1]: https://github.com/PocketAlert/pocketalert-go/releases/tag/v0.1.1
[0.1.0]: https://github.com/PocketAlert/pocketalert-go/releases/tag/v0.1.0
