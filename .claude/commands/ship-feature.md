---
description: Run the plan, code, review, fix loop for a Stitch feature
argument-hint: "[feature idea, or empty to let the planner choose]"
---
Drive the Stitch agent loop for: $ARGUMENTS

1. Invoke the `planner` subagent. Show me its plan summary. If it proposed several candidates and I did not pick one, stop and ask me which.
2. Invoke the `coder` subagent with the plan path.
3. Invoke the `reviewer` subagent.
4. If the verdict is CHANGES REQUESTED, invoke the `fixer`, then the `reviewer` again. Repeat at most 3 rounds; if blockers remain, stop and report them to me.
5. When APPROVED, summarise: plan, changes, review findings and their resolutions, test results. Then ask whether to push and open a PR. Never push without asking.

Keep each subagent's output short in this conversation; the detail lives in `.claude/runs/<slug>/`.
