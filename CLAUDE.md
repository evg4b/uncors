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
- `internal/supervisor`: builds generations and owns the server, the config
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

- `cmd` defines the cobra flags; `internal/config` (`Manager`) loads the file with
  yaml.v3 and applies the flag overrides. Validation is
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

## Diagnostics

Never write diagnostics to the terminal: only the UI/printer renders there.
Failures the user must act on are published as `events.Notice`.
