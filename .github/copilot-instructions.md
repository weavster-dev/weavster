# Copilot instructions — Weavster

Weavster is a Go, single-static-binary, message-oriented integration platform (HL7/MLLP and other formats). Go version is in `go.mod` (`1.22`).

Authoritative sources, in precedence order on conflict: `AGENTS.md`, then `CONTRIBUTING.md`, `agentic-manifest.json`, `specs/`, and `docs/agent-onboarding.md`. If they conflict, surface the conflict instead of resolving it silently. This file is a pointer summary for Copilot; do not let it drift from `AGENTS.md` — update both together when rules change.

## Hard rules

- **No CGo.** `import "C"` is a build failure. The binary must cross-compile with `CGO_ENABLED=0` to `linux/amd64`, `linux/arm64`, and `darwin/arm64` as one static binary.
- **Hexagonal (ports & adapters).** A component depends only on a Go interface (port), never another component's concrete type. Interface definitions live in the consuming package.
- **Layout:** entrypoint in cmd/weavster, private packages under internal, exported libs only under pkg.
- **Surgical changes.** Touch only what the task requires; match existing style; no speculative features or abstractions.
- **Tests never require PostgreSQL.** Use the in-memory store or SQLite in-memory/temp files. Server-restart tests need PostgreSQL only (D-55) and run when WEAVSTER_TEST_POSTGRES_DSN is set, otherwise they are skipped. Table-driven tests using Go testing package.
- **Generated contracts.** Edit embedded source then run go generate ./... to refresh agent-docs copies (see CONTRIBUTING.md table for OpenAPI and flow schema).

## Gates before done

Run and pass: gofmt -l . (prints nothing), go vet ./..., golangci-lint run (fix findings, do not add //nolint), go test -race ./..., scripts/check-coverage.sh (every package at least 90%).

## Docs, changelog, commits

- User docs in docs/ explain how to use the tool with concrete examples; no godocs or architecture in user docs. Docs land alongside code changes.
- Add a CHANGELOG.md entry under Unreleased for user-visible changes, and keep README.md describing what exists now, never aspirational.
- Commit style: lowercase imperative summary, no scope noise (e.g. "fix HL7 v2 segment parsing"). Recent commits use Signed-off-by; use git commit -s.