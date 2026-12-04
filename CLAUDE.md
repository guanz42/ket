# CLAUDE.md — ket

## KET Workflow

This repository self-hosts KET v2 under `.ket/` (`.ket/ket.json`) for capability rules (`protocol-config`, `snapshot-storage`, `knowledge-lifecycle`, `cross-repo-governance`), open questions (`Q-ID`), ADRs, and task context.

### Load the relevant Skill before acting

- Pre-review checks & review reports: read `.ket/skills/review/SKILL.md`.
- Task development, fast Q-ID creation, interim assumptions & answer verification: read `.ket/skills/development/SKILL.md`.
- Provenance-backed knowledge authoring, writeback, staleness & task closure: read `.ket/skills/knowledge/SKILL.md`.
- Root index and templates: `.ket/SKILL.md` and `.ket/templates/`.

### Standard CLI commands & rules

- Start tasks with `ket doctor`, `ket task init <slug>`, and `ket context --task <slug> --format markdown`.
- Run `ket validate --task <slug> --as-of YYYY-MM-DD` before review and before closing a task.
- For code changes, run `ket impact --base <SHA> --worktree` and `ket stale` (plus `ket scan --runtime-only` when shared tables apply).
- Treat `recorded` rules (`written` / `oral_recorded`) and `accepted` ADRs as authoritative; keep `code_derived` and `ai_draft` proposals clearly labeled (`ai_draft` for AI-proposed review scenarios) and never promote them without human confirmation.
- Verify changes with `go vet ./...`, `go test -count=1 ./...`, and `ket validate`. Never auto-commit or bypass normal Git review.
