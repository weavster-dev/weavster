# Contributing to Weavster

Thanks for contributing! This guide covers how to set up, build, test, and submit
changes to Weavster — a single-binary, message-oriented integration platform written in Go.

Before writing code, read these (in order of precedence on conflict):

1. `agentic-manifest.json` — the machine-readable build plan (structure).
2. `specs/` — requirements and architecture (semantics).
3. `docs/agent-onboarding.md` — non-ambiguous coding rules (tooling).

If these conflict, **surface the conflict — never resolve it silently.** Open an issue.

## Prerequisites

- Go `>= 1.22`
- `golangci-lint` (uses the repo's `.golangci.yml`)

## Setup

```bash
git clone https://github.com/weavster-dev/weavster.git
cd weavster
go build -o bin/weavster ./cmd/weavster
```

## Build & run

```bash
go build -o bin/weavster ./cmd/weavster    # local build
weavster server 127.0.0.1:8080             # start the server
weavster test --format junit --output artifacts/
```

Keep the cleartext listener on `127.0.0.1` for local development: plain HTTP
sends credentials in cleartext, so use an HTTPS listener (`listen.tlsAddress`,
see [Server configuration](docs/server-config.md)) for anything reachable over
a network. The server warns at startup when the cleartext listener binds all
interfaces (`0.0.0.0`, `::`, or a bare port).

The binary must cross-compile to `linux/amd64`, `linux/arm64`, and `darwin/arm64`
as a single static binary with **zero CGo**:

```bash
GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/weavster
GOOS=linux   GOARCH=arm64 CGO_ENABLED=0 go build ./cmd/weavster
GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build ./cmd/weavster
```

## Hard rules

- **No CGo.** `import "C"` is a build failure.
- **Hexagonal (ports & adapters).** Components depend only on Go interfaces (ports),
  never another component's concrete type. Interface definitions live in the consuming package.
- **Layout.** `cmd/weavster` (entrypoint) · `internal/<module>` (private) · `pkg/` (exported libs only).
- **Simplicity first.** Minimum code that solves the problem; no speculative abstractions.
- **Surgical changes.** Touch only what the task requires; match existing style.
- **Tests never require Postgres.** Use SQLite in-memory (`:memory:`) or temp files. Tests that restart the server need a durable server store (PostgreSQL only, D-55): they run when `WEAVSTER_TEST_POSTGRES_DSN` is set (the `postgres` CI job) and are skipped, or end before the restart, without it.
- **Black-box suites.** `test/e2e/security` and `test/e2e/durability` build the `weavster` binary and run it as its own process (`test/e2e/harness`), using only HTTP and signals: SIGTERM for a clean stop, SIGKILL for a crash. The durability suite needs `WEAVSTER_TEST_POSTGRES_DSN`.

## Development workflow

1. Open an issue (or pick an existing one) — use the issue templates.
2. Create a branch from `main`.
3. Make the change; keep it minimal and focused.
4. Run the full gate before opening a PR:

   ```bash
   gofmt -l .                 # MUST print nothing
   go vet ./...               # MUST pass clean
   golangci-lint run          # MUST pass (fix, don't //nolint)
   go test -race ./...        # MUST pass
   scripts/check-coverage.sh  # MUST pass (every package >= 90%)
   ```

5. Published contracts are generated from their embedded sources. Edit the source, then run
   `go generate ./...` to refresh the copy in `agent-docs/`; tests fail when the two differ:

   | Contract | Edit | Published copy |
   |---|---|---|
   | REST API | `internal/gateway/openapi.yaml` | `agent-docs/openapi.yaml` |
   | Flow definition schema | `internal/flowdef/flow.schema.json` | `agent-docs/schemas/flow.schema.json` |

   A new API route must be added to `openapi.yaml`: tests check that every route is documented,
   that the document validates with kin-openapi (OpenAPI 3.0 rules; keep to constructs valid in
   both 3.0 and 3.1, for example no `type` lists), and that every documented operation reaches its
   handler and answers only statuses it documents.
   CLI output is pinned by golden files in `cmd/weavster/testdata/golden/`: `TestCLIGolden` runs
   each case in `cmd/weavster/golden_test.go` against one server and compares stdout, stderr, and
   the exit code. A new CLI command needs a case there (the test fails when a command or subcommand listed by
   `help` or a `flow` subcommand has none). After an intended output change, rewrite the files and
   review the diff:

   ```bash
   go test ./cmd/weavster -run TestCLIGolden -update
   git diff cmd/weavster/testdata/golden
   ```
6. Add a `CHANGELOG.md` entry under `[Unreleased]` (Added/Changed/Fixed/Removed).
7. Ensure `README.md` reflects what exists now — never aspirational.
8. Open a pull request using the PR template and reference the issue (`Closes #N`).

## Commit style

Lowercase imperative summary, no scope noise:

```
add issue templates
fix HL7 v2 segment parsing
```

## Questions?

Open an issue or ask in the repository discussions.
