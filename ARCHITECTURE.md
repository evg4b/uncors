# UNCORS architecture

How UNCORS handles a request and where the code for each part lives.

## Overview

UNCORS is a local reverse proxy for development. It listens on the ports named
in the `from` URLs of its mappings, picks a mapping by the request's host name,
and either answers the request itself (static file, mock, script) or forwards
it to the mapping's `to` URL. Responses get permissive CORS headers so the
browser accepts them.

## Packages

| Package                | Responsibility                                                                                                                       |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| `main.go`              | Resolves the version and runs `cmd`.                                                                                                 |
| `cmd`                  | Cobra commands: flags and wiring for the main command and `generate-certs`.                                                          |
| `internal/supervisor`  | Builds generations and owns the server, reloads, signals, and the version check.                                                     |
| `internal/frontends`   | The `Frontend` interface and its interactive and headless implementations.                                                           |
| `internal/commands`    | The `generate-certs` command implementation.                                                                                         |
| `internal/generation`  | `Generation`: everything built from one config; `Resources`: what a reload preserves (HTTP clients, caches, HAR writers, replacers). |
| `internal/shared`      | The reference-counted pool behind `Resources`.                                                                                       |
| `internal/config`      | YAML loading (`Manager`), normalization, validation, and the file watcher.                                                           |
| `internal/handler`     | Router, handlers, and middleware (see below).                                                                                        |
| `internal/server`      | Serves a `Generation` and swaps it on reload: listeners, and the per-request scope.                                                  |
| `internal/certs`       | The local CA and the host certificates signed with it on the first TLS handshake.                                                    |
| `internal/infra`       | HTTP client, CORS header helpers, error pages.                                                                                       |
| `internal/events`      | Events the core publishes, commands frontends send, and the non-blocking `Bus`.                                                      |
| `internal/tracking`    | Per-request scope: attributes each request to the component that answered it and publishes its two events.                           |
| `internal/urlreplacer` | Matching `from` hosts (with `{name}` placeholders) and building upstream URLs.                                                       |
| `internal/tui`         | The interactive Bubble Tea UI: the app model and its widgets.                                                                        |
| `internal/tui/render`  | Line formatting and console output shared by both frontends and the CLI commands; no Bubble Tea.                                     |
| `internal/tui/styles`  | Colors and block styles used by `render` and the widgets.                                                                            |
| `internal/version`     | The running version, and the check for a newer release on GitHub at startup.                                                         |
| `pkg/urlt`             | A fork of `net/url` with placeholder support.                                                                                        |
| `pkg/har`              | HAR 1.2 types, builders from `net/http`, and the file `Writer`; imports nothing from `internal`.                                     |
| `testing/`, `tests/`   | Shared test helpers and mocks; integration and schema tests.                                                                         |

## Configuration

`cmd` parses flags with `cobra` and passes them to `config.Manager`. Its `Load`
decodes the YAML file with `gopkg.in/yaml.v3`, applies flag overrides, normalizes
mappings, and validates the result in Go code. Validation also checks that referenced files
and directories exist and that the local CA exists when an HTTPS mapping is
configured.

`schema.json` describes the same format for editors and is checked by the tests
in `tests/schema`. It is not used at runtime, so changes to the config structs
must be mirrored there by hand.

`config.Watcher` watches the configuration file. On a change, the supervisor
reloads the configuration, builds a new `Generation` from it, and passes it to
`server.Apply`, which replaces the old one. If loading the file, building the
generation (constructors return errors instead of panicking), or applying it
fails, the supervisor publishes `ReloadFailed` and the old configuration stays
active. The first start goes through the same `Apply`.

The server owns a generation once it is passed to `Apply`: it calls `Discard`
on one it cannot serve and `Close`, once, on one it has replaced or stopped.
`Apply`, `Shutdown`, and `Close` run one at a time.

A reload does not close the proxy:

- `server.Server` keeps one listener per address and TLS flag. A listener whose
  address and flag are unchanged stays open, and its handler is swapped
  atomically, so connections, including keep-alive ones, are never refused.
- New addresses are bound before anything changes; if one cannot be bound, the
  reload fails and the previous generation keeps serving. Removed addresses
  stop accepting at once. An address that switches between http and https is
  closed and bound again with the new scheme.
- Certificates are issued only for the hosts in the targets' `TLSHosts`. During
  the swap both the old and the new hosts are allowed.
- Every request counts against the generation that accepted it. A reload
  closes the connections of the previous generation's requests at once and
  cancels their contexts (`net/http` does not while a request body is unread),
  and each of them completes with `events.ErrRestarted`. The previous generation is
  closed after its last handler returns, or after the shutdown timeout
  (15 seconds) for handlers that ignore their context. Shutdown and Close do
  not wait for that timeout.
- The reload runs off the supervisor loop, so a signal or a `Shutdown` command
  during a reload is handled at once; a reload that has not reached the server
  by then is dropped.

## Core, supervisor, and frontends

```
cmd.Execute   ─► supervisor ──Apply(generation)/Shutdown──► server.Server ──► router, handlers
                    ▲   │                                      │
   Restart/Shutdown │   │ ServerStopped, ReloadFailed,         │ ServerStarted/Restarted,
                    │   ▼ NewVersionAvailable                  ▼ RequestStarted/Completed
                 frontend ◄──────────────── events.Bus ◄───────┘
              (tui app or headless printer)
```

- The core (`server`, `generation`, `shared`, `handler`, `events`, `tracking`)
  has no UI dependency; `TestCoreDoesNotImportTheUI` enforces it.
  It reports only by publishing events, so tests can run it with a bus
  subscription and no frontend.
- The supervisor (`internal/supervisor`) is the only component that builds generations
  and starts, reloads, and stops the server. It reacts to frontend commands
  (`events.Restart`, `events.Shutdown`), config file changes, OS signals, and
  context cancellation, and runs the version check. Reloads run one at a time on
  their own goroutine; requests that arrive during one are merged into a single
  follow-up reload.
- A frontend runs on its own goroutine and only renders events
  (`render.EventRenderer`) and sends commands. The supervisor subscribes
  it before the server starts. `ServerStopped` is the last event; the
  supervisor then finishes the subscription, which closes once the queued events
  are read. If the server fails to start, that happens without `ServerStopped`.
  If the frontend exits on its own, the supervisor shuts down. `cmd` creates and
  closes the bus.
- Failures the user must act on (HAR writes, the config watcher, TLS
  certificates, cut-off requests) are published as `events.Notice`; the core
  never writes to the terminal.

## Request flow

Each listener serves the mappings that share its port and scheme. A
`gorilla/mux` router (`internal/handler/router`) selects the mapping by host
name and then the first matching route, in this order:

1. Static directories (`statics`), matched by path prefix.
2. Mocks, then scripts. Within each, entries with a method, query, or header
   filter come before entries that match on path alone.
3. Rewrites, matched by path or path prefix.
4. The mapping's default handler, for everything else.

Requests with a host that no mapping covers get a "host not mapped" error.

The default handler is a chain of middleware around the proxy handler:

```
HAR collector → cache → OPTIONS handling → proxy
```

- The HAR collector (if `har` is set) records the request and response.
- The cache (if `cache` globs are set) answers repeated requests from memory
  and stores 2xx responses.
- OPTIONS handling (unless disabled) answers preflight requests.
- The proxy rewrites the URL, `Origin`, `Referer`, cookies, and `Location`,
  forwards the request, and adds CORS headers to the response.

Static directories and rewrites hand requests they don't serve themselves to
this same default handler, so those requests are cached and recorded like
any other proxied request. Mock and script responses don't pass through it:
they are not cached or recorded, and they add CORS headers themselves. Files
served from static directories get no CORS headers.

When a mapping has `allowed-origins`, the router wraps its default handler,
mocks, and scripts in a check that calls `tracking.RejectOrigin` for an
`Origin` the patterns don't match. Every place that writes CORS headers (the
proxy, `infra.CORSWriter` for mocks and scripts, OPTIONS handling, cache hits,
and error pages) reads `tracking.OriginRejected` and withholds them instead;
OPTIONS handling answers `403`. The flag lives on the request's scope, so it
costs no allocation, and without `allowed-origins` there is no wrapper.

## Request events

Every request produces exactly two events on the bus: `RequestStarted` and
`RequestCompleted`. The server opens a `tracking.Scope` per request and puts it
in the request context. A component calls `tracking.Claim` at the moment it
decides to produce the response; the first claim publishes `RequestStarted`,
and `RequestCompleted` reports the last one. Only the component that answers
claims:

- the cache on a hit (a miss is claimed by the proxy that fetches it),
- OPTIONS handling when it answers a preflight,
- a static directory when it serves (or fails to serve) a file,
- mocks, scripts, and the proxy on entry.

Rewrites don't claim; they call `tracking.Rewrote` so both events carry the
path change. HAR only observes. A request nobody claimed (an unmapped host)
gets `HandlerNone`. Handler errors that become error pages are recorded with
`tracking.Fail` and carried in `RequestCompleted.Err`.

`Bus.Publish` never blocks: each subscriber has its own buffer, and events that
don't fit are dropped and counted, so a slow UI can't slow down traffic.

## Middleware and handler contracts

The contracts live in `internal/contracts`:

```go
type Handler interface {
	ServeHTTP(writer ResponseWriter, request *Request) error
}

type Next func(writer ResponseWriter, request *Request) error

type Middleware interface {
	ServeHTTP(writer ResponseWriter, request *Request, next Next) error
}
```

Handlers return errors instead of writing error pages themselves. The server
wraps the connection's writer in a `contracts.ResponseWriter` before anything
else runs, calls the target's `contracts.Handler` (the router, which matches a
route with `mux.Router.Match`), and passes a returned error to
`infra.HandleError`, which records it on the request's scope and turns it into a response. Components take what they need as constructor arguments and
the rest as functional options, generated by `options-gen`; they are built and
wired in `generation.Generation`.

## HAR collector

`internal/handler/har` records traffic in HAR 1.2 format with `pkg/har`, and
reports the writer's failures as notices.

- Requests never wait for disk I/O. The middleware sends each entry over a
  channel with capacity 4096 and drops the entry if the channel is full.
- One background goroutine per mapping drains the channel and rewrites the
  whole file after each batch, writing a temporary file and renaming it over
  the target, so the file on disk is always valid.
- Each `Writer` belongs to the `Generation` that created it. When the
  generation is closed on shutdown or reload, `Close` drains the channel and
  writes the file one last time. A new generation starts a new, empty
  recording.
- `Cookie`, `Set-Cookie`, `Authorization`, `WWW-Authenticate`,
  `Proxy-Authorization`, and `Proxy-Authenticate` are left out unless
  `capture-secure-headers` is set.

## HTTPS

`uncors generate-certs` creates a CA in `~/.config/uncors/`. At runtime,
`certs.Manager` loads it on the first TLS handshake, signs a
certificate for the SNI host name, and caches it in memory.

## Extending UNCORS

A new request handler:

1. Add a package under `internal/handler/`.
2. Implement `contracts.Handler`, and call `tracking.Claim` with a new
   `events.HandlerKind` when it produces a response.
3. Add a constructor to `generation.Generation` (and `router.Factory`) and
   register routes for it in `internal/handler/router`.
4. Give the new kind a label in `tui/styles.HandlerLabel`.
5. Add the config struct, validation, and `schema.json` entries.

New middleware:

1. Add a package under `internal/handler/`.
2. Implement `contracts.Middleware`.
3. Wire it into the router, usually in `prepareDefaultHandler`.

A new config option:

1. Add the field to the structs in `internal/config/`, with validation.
2. Add it to `schema.json` and a fixture under `tests/schema/`.
3. Document it in `docs/`.

## Testing

- Unit tests sit next to the code and use mocks generated with `minimock`
  (`make generate`; not committed).
- `tests/integration` holds end-to-end tests with real sockets and TLS; run
  them with `make test-integration`. The harness (`testing/integration`) loads
  the config through `config.Manager` and serves it with a
  `server.Server` directly, with no CLI or frontend, and records every bus
  event: `Env.DoTracked` returns a request's `RequestStarted` and
  `RequestCompleted`, `Env.Events` everything published.
  `tests/integration/cli` runs the built binary.
- `tests/schema` validates YAML fixtures against `schema.json`.
- `make test` runs the unit tests with the race detector.

UNCORS is for local development only. Don't expose it to the internet.
