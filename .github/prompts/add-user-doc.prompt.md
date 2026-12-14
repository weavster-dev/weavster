---
description: Write user-facing docs for a Weavster feature, per AGENTS.md Documentation
agent: agent
---

Document the attached feature in `docs/`, following the Documentation section of `AGENTS.md` (authoritative). Check `docs/documentation.md` for how the MkDocs site is built before adding a page; if a page is added, add it to the `nav` in `mkdocs.yml`.

Rules:

- Write for a user/operator: how they use the tool — CLI flags and subcommands, config YAML/JSON keys and values, API endpoints and request/response shapes, UI screens and workflows, adapter/connector setup.
- Every feature gets a concrete example (command-line invocation, config snippet, or API call), the expected output or behavior, and notes on common pitfalls.
- No godocs, no architecture diagrams, no interface descriptions in user docs — those belong in Go doc comments and ADRs.
- Verify every command, flag, key, endpoint, and error string you quote against the actual binary/source; do not document aspirational behavior. Where a test already pins doc contents (for example golden CLI output or config-key coverage), keep the doc consistent with it and run the relevant test.
- Keep README.md descriptive of what exists now; never add roadmap or "coming soon" text there.
