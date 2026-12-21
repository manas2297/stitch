# Stitch agent loop (dev tooling, not part of the app)

Four Claude Code subagents drive development of Stitch:

| Agent | Job | Writes |
|---|---|---|
| `planner` | Picks/scopes the feature (Stitch holds the human's context; agents do the building) | `plan.md` |
| `coder` | Implements it in small modular changes with tests | code, `implementation.md` |
| `reviewer` | Read-only review: syntax, logic, security, bugs | `review.md` |
| `fixer` | Resolves review findings, re-verifies | code, `fixes.md` |

Run the whole loop with `/ship-feature <idea>` (omit the idea to let the planner propose one). Or call a single agent, e.g. "use the reviewer on this branch".

Artifacts live in `.claude/runs/<slug>/` (gitignored). The loop is plan, code, review, then fix and re-review up to 3 rounds; a human approves before anything is pushed. Edit the agent files to tune behaviour; models are set in each file's frontmatter.
