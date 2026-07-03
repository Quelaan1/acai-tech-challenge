# Solution notes

This document summarises the changes I made for the challenge, the reasoning
behind them, and how to run and test everything. Each task is a separate commit
so the diff is easy to follow.

## TL;DR

All five tasks are implemented, plus the bonuses:

| Task | Done | Bonus |
| --- | --- | --- |
| 1 — Fix conversation title | ✅ | ✅ faster `StartConversation` (parallel + cheaper model) |
| 2 — Real weather | ✅ Open-Meteo (no API key) | ✅ multi-day forecast |
| 3 — Refactor tools | ✅ `Tool` interface + registry | ✅ new `get_local_time` tool |
| 4 — `StartConversation` test | ✅ | ✅ `Title` method test |
| 5 — OpenTelemetry metrics | ✅ count / latency / errors (stdout exporter) | ✅ request tracing |

## Task 1 — Fix conversation title

**The bug.** `Title` allocated the message slice with `make(..., len(messages))`,
put the instruction in `msgs[0]`, then a loop wrote every conversation message
starting at index `0` — overwriting the instruction. The model therefore only
ever saw the raw user question, so it *answered* it instead of *summarising* it.

**The fix.** The instruction now goes in a proper **system** message and the
conversation messages follow with their real roles, so the instruction always
survives. The prompt was sharpened ("summarize, do not answer", with a worked
example), and title cleanup is rune-aware so multi-byte characters can't be cut
at the 80-character boundary.

**Bonus — latency.** Two changes:

1. Switched the title model from `o1` (a slow, expensive reasoning model) to
   `gpt-4o-mini` and capped output tokens. A one-line title does not need a
   reasoning model.
2. `Title` and `Reply` are independent OpenAI calls, so `StartConversation` now
   runs them **concurrently** instead of back-to-back, roughly halving latency.
   Both only read the conversation, so it is race-free (verified with
   `go test -race`). A failed title stays non-fatal; a failed reply still aborts.

Verified live against the OpenAI API: *"What is the weather like in Barcelona?"*
now produces the title **"Weather in Barcelona"**.

## Task 2 — Real weather

`get_weather` used to return the string `"weather is fine"`. I added a small
`internal/weather` package with a provider-agnostic `Client` interface and an
**Open-Meteo** implementation.

**Why Open-Meteo instead of the suggested WeatherAPI?** Open-Meteo is free and
needs **no API key**, so the tool works out of the box — a reviewer can run it
without signing up for anything. The `Client` interface keeps callers decoupled,
so a WeatherAPI.com backend could be dropped in later without changing the tool.
The implementation uses only the standard library (`net/http`, `encoding/json`).

Flow: geocode the free-text location → fetch current conditions (and daily
forecast when requested) → map the WMO weather code to a human-readable
description → format a compact report for the model.

**Bonus — forecast.** The tool accepts an optional `forecast_days` argument; the
client then requests the daily forecast and returns per-day min/max and
conditions.

## Task 3 — Refactor tools

Previously every tool was declared inline inside `Reply`, and calls were
dispatched from a growing `switch`. Adding a tool meant editing the core reply
loop in three places (definition, dispatch, argument parsing).

I introduced a small, provider-agnostic **`Tool`** abstraction:

```go
type Tool interface {
    Name() string
    Description() string
    Parameters() map[string]any // JSON schema, nil for no args
    Call(ctx context.Context, args json.RawMessage) (string, error)
}
```

An ordered **`Registry`** builds the OpenAI tool definitions and dispatches calls
by name. Each tool now lives in its own file (`tool_date.go`, `tool_weather.go`,
`tool_holidays.go`, `tool_time.go`). **Adding a capability is now: implement the
interface in a file, and register it in `defaultTools()`.** The reply loop never
changes. Tool errors are fed back to the model as the tool result so it can
recover gracefully.

**Bonus — new tool.** `get_local_time` returns the current time in a given IANA
time zone (standard library only), which is handy for a travel assistant.

## Task 4 — Tests

**`StartConversation`** (`internal/chat/server_test.go`): the server takes an
`Assistant` interface, so the test injects a `fakeAssistant` and asserts a
conversation is created, the title is populated, the reply is appended, both
assistant methods are invoked, and the two messages are persisted with the right
roles. It also covers empty-message rejection, non-fatal title failure, and fatal
reply failure. (Call counters are atomic because Title/Reply now run
concurrently.) These follow the repo's existing MongoDB-backed test style.

**Bonus — `Title`** (`internal/chat/assistant/assistant_test.go`): the OpenAI
client is pointed at an `httptest` fake server via `option.WithBaseURL`, so these
run with no network, no API key and no MongoDB. They assert the summarised title
and — as a direct regression guard for the original bug — that the instruction is
sent as a **system** message and the user message is preserved.

## Task 5 — OpenTelemetry

`internal/telemetry` sets up stdout-backed `MeterProvider` and `TracerProvider`
using OpenTelemetry's first-party stdout exporters (no third-party dependencies).
Metrics flush to stdout periodically; traces print per span. Exporter setup is
deliberately minimal — as the task asks — so the substance is in the middleware:

- **`httpx.Metrics`** records `http.server.requests` (count),
  `http.server.request.duration` (seconds histogram) and `http.server.errors`
  (5xx count), labelled by method, matched route template and status code —
  covering request rate, latency and error rate.
- **`httpx.Tracing`** (bonus) starts a server span per request with HTTP
  attributes and status, and propagates it via the request context.

Route labels use the **matched gorilla/mux route template** (e.g. `/twirp/`), so
raw path ids never explode label cardinality. A shared status-capturing response
recorder is used by the logger, metrics and tracing middleware.

## How to run

```bash
export OPENAI_API_KEY=...      # your key
make up run                    # starts MongoDB + the server on :8080
```

Then, in another shell:

```bash
go run ./cmd/cli ask                 # chat with the assistant
```

Request spans print to the server's stdout as they happen, and the collected
metrics are flushed to stdout periodically.

## How to test

```bash
make up          # MongoDB is required for the internal/chat tests
go test ./...
```

Most tests are **hermetic** and need neither MongoDB nor the network nor an API
key (they use `httptest` fakes): everything in `internal/weather`,
`internal/httpx`, and the `Title`/tool tests in `internal/chat/assistant`. Only
the `internal/chat` server tests need MongoDB, matching the repo's existing
convention.

## Robustness

After implementing the tasks I reviewed the whole diff for correctness. That
surfaced a subtle interaction worth calling out: parallelising `Title`/`Reply`
(task 1) moved `Reply` off the request goroutine, so a panic inside a tool (e.g.
the pre-existing `get_holidays` nil-`SUMMARY` dereference) would escape
`httpx.Recovery()` and crash the process. The final commit hardens this:

- `get_holidays` guards the optional `SUMMARY` property.
- `StartConversation` runs the assistant through a `safeAssist` helper that
  recovers panics into errors.
- `Recovery` is now the innermost middleware and the metrics/tracing middleware
  record in a `defer`, so a panicking request is still counted as a `5xx` and
  its span is marked `Error`.

Each of these has a regression test.

## Notes & decisions

- **Dependencies kept minimal**, per the challenge's "keep it simple" guidance:
  the weather client and the new tool are standard-library only, and Task 5 uses
  OpenTelemetry with its **first-party stdout exporters** — no Prometheus client
  or other third-party exporter stack, which also keeps the module on Go 1.24.
  (A Prometheus `/metrics` endpoint would be the natural next step in
  production; it was intentionally left out here to avoid the extra dependency
  tree.)
- **`get_local_time`** relies on the system time-zone database (present on
  macOS/Linux). For a minimal container, add a blank import of `time/tzdata`.
- **Commits** are one-per-task with descriptive messages, so the review can
  follow the reasoning step by step.
