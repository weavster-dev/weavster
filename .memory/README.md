# Correction capture

A log of corrections made to agent work, so the same mistake is not repeated next session. This directory is capture, not authority: `AGENTS.md` and `CONTRIBUTING.md` remain the rules. When a correction is durable, promote it into `AGENTS.md`, `CONTRIBUTING.md`, or the relevant docs in a reviewed PR and note `"status": "promoted"` here; do not treat an entry in this log as a rule on its own.

## When to append

Append one line to `corrections.jsonl` in the same change when a human reviewer, an issue, or a test corrects an agent's assumption or output — for example a wrong convention, a missed gate, or a misread spec. Skip trivia and one-off preferences that do not generalize.

## Format

One JSON object per line (JSON Lines), UTF-8. No comments in the `.jsonl` file; explain the format here instead. Required fields:

| Field | Meaning |
|---|---|
| `date` | ISO date of the correction, `YYYY-MM-DD` |
| `source` | Where it came from: issue/PR number, review, or `human` |
| `correction` | What was wrong and what the correct rule/behavior is, in one or two sentences |

Optional: `applies_to` (repo path or glob the correction applies to) and `status` (`recorded` by default, or `promoted` once folded into the authoritative docs).

Example line (illustration only — not a real entry):

```json
{"date":"2026-12-14","source":"#123","correction":"Tests must not require PostgreSQL; use SQLite in memory or temp files (AGENTS.md).","applies_to":"**/*_test.go","status":"promoted"}
```

## What never goes here

No secrets, credentials, tokens, patient/health data (PHI), raw message payloads, or large diffs. Summarize the correction; link the issue or PR that carries the detail. If a correction cannot be written without sensitive content, record only its existence and source.
