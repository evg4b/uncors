# CLAUDE.md

UNCORS is a development-only HTTP/HTTPS proxy that rewrites CORS headers, mocks
responses, runs Lua scripts, serves static files, caches responses, rewrites
requests, and records HAR files. Details: `ARCHITECTURE.md`, `CONTRIBUTING.md`.

## Commands

```bash
make check              # format + test + build (build only compiles packages)
make test               # Unit tests with -race
make generate           # Generate the mocks; needed before a bare `go test`
make test-integration   # tests/integration, -tags integration (server + real sockets + TLS)
make test-release       # Unit tests with -tags release
make build-release      # Build the ./uncors binary
make format-docs        # Prettier over docs/*.md and root *.md
./uncors generate-certs # Local CA in ~/.config/uncors (needed for https mappings)
make playground         # Show one TUI story, rebuilt on change; see .claude/skills/tui-stories
```

`make format-docs` also realigns tables in untouched files; revert those before
committing.

## Architecture

Request flow:

1. `internal/server`: one listener per port/scheme group of mappings.
2. `internal/handler/router`: picks the mapping by host, then the first matching
   route: statics → mocks → scripts → rewrites → default handler.
3. Default handler (`prepareDefaultHandler`): HAR → cache → OPTIONS → proxy.

Statics and rewrites fall through to the default handler, so only proxied
traffic is cached and recorded to HAR. Proxy, mock, and script handlers add CORS
headers; statics do not.

Core and UI are separate (`TestCoreDoesNotImportTheUI` enforces it):

- `internal/generation`: `Generation` is everything built from one
  `UncorsConfig`. Register anything config-derived that holds resources on it so
  a reload releases it; `Resources` holds what generations share.
- `internal/server`: runs the proxy headless. `Server.Apply` serves a generation
  and swaps it on reload, and owns it from then on (`Discard` on failure, one
  `Close` when replaced). Apply, Shutdown, and Close are serialized.
- `internal/events`: the core reports only by publishing events on a `Bus`
  (non-blocking; slow subscribers drop). Each request publishes exactly
  `RequestStarted` and `RequestCompleted`; the handler that answers calls
  `tracking.Claim` (`internal/tracking`).
- `internal/cli` supervisor: builds generations and owns the server, the config
  watcher, signals, and the version check; frontends send it `events.Restart` /
  `events.Shutdown`. An invalid file publishes `ReloadFailed` and keeps the previous config.
- Frontends only render events: the TUI (`internal/tui`, BubbleTea, the
  default) and the headless printer (`--interactive=false`), both through
  `render.EventRenderer` (`internal/tui/render`, no BubbleTea).

## Conventions

- Handlers implement `contracts.Handler`, middleware `contracts.Middleware`;
  build them in `generation.Generation` and wire them in `internal/handler/router`.
  A handler that produces a response calls `tracking.Claim`.
- Constructors take required dependencies as arguments and optional settings as
  functional options (`helpers.ApplyOptions`).
- Use the injected `afero.Fs`, never `os`.
- YAML tags are kebab-case.
- Mocks: minimock into `testing/mocks`, not committed; the `go:generate`
  line goes under the interface. Snapshots: go-snaps. Helpers:
  `testing/testutils`. TUI stories: `testing/stories`.
- Commit prefixes: `feat:`, `fix:`, `docs:`, `refactor:`, `test:`.
- No `//nolint`: fix the finding, or add a path- and rule-scoped exclusion to
  `.golangci.yml`. The golangci-lint version is pinned in the Makefile and CI.

## Configuration

- `internal/config` uses pflag + yaml.v3; flags override the file. Validation is
  plain Go.
- `schema.json` is editor/test-only (not used at runtime); keep it in sync by
  hand.
- A new option needs: struct field, validation, `schema.json`, a fixture in
  `tests/schema/`, and docs in `docs/`.
- `--interactive` is a CLI flag only, not a YAML key.

## Documentation

`docs/*.md` is published to the GitHub wiki on release, so it must match main.
Update the relevant page when behavior changes; put breaking changes since the
last release in `docs/Migration-Guide.md`.

## Debugging

`UNCORS_TRACE=true` exports OpenTelemetry traces, logs, and metrics over
OTLP/HTTP (`OTEL_EXPORTER_OTLP_*`, default `localhost:4318`); without it
nothing is collected. `docker compose up --build` runs the working tree with
`.uncors.yaml` and otelop (UI at `localhost:4319`). For Jaeger, run
`docker run --rm -p 16686:16686 -p 4318:4318 jaegertracing/jaeger` and open
`localhost:16686` (Jaeger takes only traces: add `OTEL_LOGS_EXPORTER=none` and
`OTEL_METRICS_EXPORTER=none`). Never write diagnostics to the terminal: only
the UI/printer renders there.

- Spans: `telemetry.StartRequest` in handlers and middleware (it returns the
  request carrying the span), `telemetry.Start` elsewhere. Record errors
  with `telemetry.Fail`. Names are `component.operation`; attributes use `semconv`
  or the `uncors.` prefix.
- Logs: `telemetry.Debug/Info/Warn/Error(ctx, …)`, correlated to the span in
  `ctx`.
- Metrics: add an instrument in `internal/telemetry/metrics.go` with a typed
  recording function (`telemetry.CacheLookup`, …) that returns at once when
  tracing is off, so call sites need no guard. Keep attributes low-cardinality.
- Outgoing HTTP goes through `infra.MakeHTTPClient`, whose transport
  `telemetry.WrapTransport` traces with otelhttp only when tracing is on. No
  propagator is set: proxied requests must reach the upstream unchanged.
- Route attributes are built once in the router (`traced`) and attached only
  when tracing was on when the generation was built.
- Tracing off must cost nothing on the request path. Variadic and `any`
  arguments escape even when the callee ignores them, so guard attribute
  building and log calls there with `if span.IsRecording()` or
  `if telemetry.Enabled()`. `internal/telemetry` tests allocations;
  `BenchmarkRequestDisabled` and `BenchmarkRequestEnabled` (`internal/server`)
  measure a proxied request with tracing off and on. Upstream connection phases
  are traced only with `UNCORS_TRACE_CONNECTIONS=true`: they cost as much as the
  rest of the upstream span.
- Failures the user must act on are also published as `events.Notice`.
- Tests: `testutils.Telemetry(t)` records spans, logs, and metrics (`Sum`) in
  memory; such tests must not call `t.Parallel()`, and must call it before
  building a router.
