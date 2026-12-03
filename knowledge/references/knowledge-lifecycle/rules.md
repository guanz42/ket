# Capability Rules — knowledge-lifecycle

## Scope & State Transitions

Covers the lifecycle of KET's four knowledge object families (capability rules, open questions `Q-NNN`, decision records `ADR-NNN`, and task iterations) plus pinned task context assembly (`ket context`) and deterministic validation (`ket validate`).

### Object Lifecycle States

- **Capability rules:** `draft` -> `recorded` (`recorded` requires non-empty `owners`, non-empty `sources`, and `provenance` in `written | oral_recorded`; `code_derived` and `ai_draft` must remain `draft`).
- **Open questions (`Q-NNN`):** `open` (no `answer`, optional `due` and `interim_assumption`) -> `answered` (required `answer` with `summary`, `answered_by`, `answered_on`, `channel`, `recorded_by`; missing `trace_ref` emits `WARNING`; empty `written_back_to` emits `KET_QUESTION_WRITEBACK_PENDING`) or `dropped` (required `dropped_reason`).
- **Decisions (`ADR-NNN`):** `proposed` -> `accepted` -> `superseded` (acyclic `supersedes` graph; oral product decisions with empty `review_evidence` require at least one `answered` Q-ID in `source_questions`).
- **Tasks (`iteration.json`):** `open` -> `closed` with `closure.disposition` in `updated | no_update_needed | deferred`.

## Decision Table

| Scenario ID | Trigger Conditions | Expected Behavior / To Confirm | Source / Q-ID |
| --- | --- | --- | --- |
| `authoritative-rules` | `object_provenance=written_or_oral_recorded`, `context_mode=*` | Committed `recorded` rules (`written`/`oral_recorded`) and `accepted` ADRs enter the `AUTHORITATIVE` partition from the pinned knowledge commit (`HEAD` or `--knowledge-rev`), with `oral_recorded` rules preserving `answered_by`/`recorded_by` attribution. | `docs/spec-v2.md`, `internal/cli/context.go` |
| `candidate-rules` | `object_provenance=code_derived_or_ai_draft`, `context_mode=*` | `code_derived` and `ai_draft` objects must remain `status: "draft"`; `ket context` places them in `CANDIDATE` as reference-only by default and expands their Markdown body only when `--include-candidates` is passed with `--format markdown`. | `docs/spec-v2.md`, `internal/cli/context.go` |
| `task-draft-default` | `object_provenance=task_draft`, `context_mode=default_head` | Default `ket context --task <slug>` pins long-term knowledge at `HEAD` and includes only the requested task's worktree drafts in `TASK_ONLY`; other tasks' worktree drafts are strictly isolated. | `docs/spec-v2.md`, `internal/cli/context.go` |
| `task-draft-pinned-only` | `object_provenance=task_draft`, `context_mode=pinned_rev_only` | Explicit `--knowledge-rev <full-SHA>` replays only that immutable commit and excludes worktree drafts for reproducible review replay. | `docs/spec-v2.md`, `internal/cli/context.go` |
| `task-draft-pinned-worktree` | `object_provenance=task_draft`, `context_mode=pinned_rev_with_worktree` | `--knowledge-rev <full-SHA> --include-worktree` overlays only the requested task's worktree drafts onto the pinned commit, recording path and SHA-256 content digest. | `docs/spec-v2.md`, `internal/cli/context.go` |

## Boundaries & Exceptions

- **Rule coverage & readiness checks:** When `coverage_check: true`, `ket validate` expands the cartesian product of `dimensions` and reports gaps as `KET_RULE_COVERAGE_GAP` (`REVIEW_REQUIRED`); combination counts above `10,000` mark `rule_coverage` as `NOT_RUN`. Recorded rules with `coverage_check: false`, only 1 dimension, or all-wildcard scenarios emit `KET_RULE_COVERAGE_DISABLED`, `KET_RULE_COVERAGE_SINGLE_DIMENSION`, or `KET_RULE_COVERAGE_TRIVIAL` warnings, and `ket context` surfaces `rule_coverage_summary` and `readiness_notices`.
- **Due-date boundary (`--as-of YYYY-MM-DD`):** Open questions with `due < as-of` emit `KET_QUESTION_OVERDUE` (`REVIEW_REQUIRED`); `due == as-of` is still in-window; omitting `--as-of` marks due-date checks `NOT_RUN`.
- **Closure enforcement:** `updated` requires all `related_questions` to be `answered` or `dropped` and every answered question's `written_back_to` target to be covered by readable, committed `closure.knowledge_refs`; `no_update_needed` requires empty `knowledge_refs` and valid writebacks for answered questions; `deferred` requires non-empty `issue_ref`, `owner`, and typed `target` (`date` | `iteration` | `milestone`).
- **Managed link boundaries:** Markdown links inside managed directories cannot escape across task directories (`KET_CONTEXT_SCOPE`), break (`KET_LINK_BROKEN`), or form cycles (`KET_LINK_CYCLE`).

## Cross-Capability Constraints

- Relies on `protocol-config` for strict Draft 2020-12 schema decoding and `snapshot-storage` for pinned Git tree vs worktree isolation.
- Supplies `verified_against` rules, capabilities, and accepted ADRs to `cross-repo-governance` (`ket stale` and protected PR validation).

## Sources & Unknowns

- Authoritative sources (`written`): `docs/spec-v2.md`, `docs/agent-integration.md`, and commits `8dddbd9c8d3d6611791090b36220dca8ee5b5c41`, `064efd68951bab12eeb81124fa2cf3e1c10ecfbf`, `bfcc528ec2ca5e95d943f4500a6f22aa3323be95`.
- Verified against `main` commit `bfcc528ec2ca5e95d943f4500a6f22aa3323be95` on `2026-12-03`.
