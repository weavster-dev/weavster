---
description: Implement a Weavster issue surgically, with tests and gates
agent: agent
---

Implement the issue I attach, end to end, following `AGENTS.md` and `CONTRIBUTING.md` (authoritative on any conflict).

1. Restate your assumptions and success criteria; if the issue is ambiguous, name the interpretation you chose.
2. Make the minimum change that satisfies the issue. No speculative features, no adjacent refactoring, no new abstractions for single uses.
3. Hard rules: no CGo (`import "C"` fails the build; the binary cross-compiles `CGO_ENABLED=0`); hexagonal — depend only on interfaces defined in the consuming package; entrypoint in `cmd/weavster`, private code under the internal directory, exported libraries only under `pkg/`.
4. Tests: table-driven, Go `testing` package; never require PostgreSQL — use the in-memory store or SQLite in memory/temp files (server-restart tests need PostgreSQL only, D-55, and run only when `WEAVSTER_TEST_POSTGRES_DSN` is set). Cover the issue's acceptance criteria.
5. If you touch a published contract, edit its embedded source then run `go generate ./...` to refresh `agent-docs/` (table in `CONTRIBUTING.md`).
6. Verify before claiming done: `gofmt -l .` prints nothing, `go vet ./...`, `golangci-lint run` (fix findings; no new `//nolint`), `go test -race ./...`, `scripts/check-coverage.sh` (every package at least 90%). Report exact commands run and results — never claim a check you did not run.
7. Add a `CHANGELOG.md` entry under `[Unreleased]` for user-visible changes; land any user-doc update in `docs/` alongside the code. Commit message: lowercase imperative summary, signed off (`git commit -s`).
