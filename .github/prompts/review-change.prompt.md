---
description: Review a Weavster diff against AGENTS.md hard rules
agent: ask
---

Review the attached diff or PR against `AGENTS.md` and `CONTRIBUTING.md`. Report findings by severity, each with file and line; say plainly if there are none. Do not rewrite the change.

Check, in this order:

1. Correctness: does it do what the issue/PR claims, including error and edge paths? Are tests covering the acceptance criteria, and do they fail without the change?
2. Hard rules: no CGo; hexagonal ports (interface in the consuming package, no concrete cross-component dependency); layout (`cmd/weavster`, internal packages, `pkg/` only for exported libraries).
3. Tests never require PostgreSQL except D-55 restart tests gated on `WEAVSTER_TEST_POSTGRES_DSN`; in-memory store or SQLite in memory/temp files elsewhere.
4. Generated contracts: embedded-source edits refreshed into `agent-docs/` via `go generate ./...`; new API routes documented in `internal/gateway/openapi.yaml`; new CLI commands have golden-file cases.
5. Scope: surgical changes only — flag adjacent refactors, speculative configurability, and error handling for impossible cases. Flag `//nolint` additions.
6. Docs and changelog: user-visible changes have a `CHANGELOG.md` `[Unreleased]` entry and, where needed, a `docs/` entry with a concrete example; README stays descriptive, never aspirational.
7. Gates evidence: confirm `gofmt -l .` is clean, `go vet ./...` and `golangci-lint run` pass, `go test -race ./...` passes, coverage stays at or above 90% per package. Call out any gate the author claims but did not run.
