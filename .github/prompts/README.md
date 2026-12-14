# Prompts catalog

Reusable prompts for working in this repository (GitHub Copilot / VS Code prompt files). Each prompt assumes `AGENTS.md` — the authoritative rules — and restates only the repo-specific constraints it needs, so a prompt still works pasted into another agent. If a prompt and `AGENTS.md` disagree, `AGENTS.md` wins; fix the prompt in the same PR.

| Prompt | Use when |
|---|---|
| `implement-issue.prompt.md` | Implementing a GitHub issue end to end |
| `review-change.prompt.md` | Reviewing a diff or PR for correctness and repo fit |
| `add-user-doc.prompt.md` | Documenting a CLI flag, config key, API, or UI workflow |

## Adding a prompt

Keep it short and concrete: state the inputs, the constraints from `AGENTS.md` that apply, and the verification expected. Do not copy whole sections of `AGENTS.md` — link to them so the catalog cannot drift silently. Add a row to the table above.
