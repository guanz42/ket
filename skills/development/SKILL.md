---
name: ket-development
description: Use KET task context, fast Q-ID gap tracking, interim assumptions, and answer verification to plan, implement, and hand off development work.
---

# Development Skill

## Start a task and load context

1. Start from an explicit user task or authorized issue. Run `ket doctor` to check environment and knowledge readiness, and create a scoped workspace with `ket task init <slug>` when needed.
2. Record explicitly known `related_capabilities`, `related_contracts`, `related_questions`, and `knowledge_refs` in `knowledge/iterations/<slug>/iteration.json`.
3. Run `ket context --task <slug> --format markdown`. Read authoritative `recorded` rules (`written` and `oral_recorded`), accepted ADRs, declared data contracts, linked open/pending-writeback questions, and this task's local notes.
   - Keep task drafts isolated to their own task directory.
   - Use `--include-candidates` only when investigating `draft`, `code_derived`, or `ai_draft` material, and never treat candidates as confirmed rules.
   - For historical replay, supply a full `--knowledge-rev` (and `--public-rev` when applicable); add `--include-worktree` only when inspecting the current task draft alongside a fixed commit.

## Fast Q-ID lookup and creation (target <= 2 minutes)

1. Whenever a rule gap, ambiguity, or edge case surfaces during review, design, or coding, check existing questions in `<questions_directory>/` and the current `ket context` output first so you reuse an existing Q-ID instead of duplicating it.
2. If no Q-ID exists, copy `knowledge/templates/question/Q-000.md` and `Q-000.meta.json` into `<questions_directory>/Q-NNN.md` and `Q-NNN.meta.json` using the next unused `Q-NNN` ID.
3. Fill the required fields (`question_id`, `document`, `capability`, `status: "open"`, `raised_by`, `raised_on`, `owner`) plus `asked_to`, `due` (`YYYY-MM-DD`), `impact_repositories`, and `source_task`, and add the Q-ID to `iteration.json` `related_questions`.

## Interim assumptions and PR references

1. If implementation must proceed before product confirms the answer, record the temporary behavior in `interim_assumption` inside `Q-NNN.meta.json` and document the chosen option and trade-off in `Q-NNN.md`.
2. Reference the `Q-NNN` ID explicitly in the PR description, code comments where helpful, and review notes so code reviewers and follow-ups link directly to the same open gap.

## Record answers and verify implementation

1. Product and stakeholders continue answering in their existing communication channels; do not ask them to edit KET files directly.
2. When an answer arrives (via `oral`, `meeting`, `chat`, or `other`), post a concise summary back in the original channel for confirmation when practical, then update `Q-NNN.meta.json`:
   - Set `status: "answered"` and populate `answer` with `summary`, `answered_by`, `answered_on` (`YYYY-MM-DD`), `channel` (`oral` | `meeting` | `chat` | `other`), `recorded_by`, and `trace_ref` (omitting `trace_ref` emits a `WARNING`).
   - If the question is no longer relevant, set `status: "dropped"` with a non-blank `dropped_reason`.
3. Immediately compare the confirmed answer against the current implementation and any `interim_assumption`. If the implementation differs, update the code and tests or file explicit follow-up work before closing.
4. Keep `status: "answered"` without `written_back_to` until the conclusion is written into a long-term rule or ADR so pending writebacks remain visible.

## Handoff and task closure

1. Use the [Knowledge Skill](../knowledge/SKILL.md) to write back reusable rules/ADRs, update `written_back_to`, and complete `iteration.json` closure (`updated`, `no_update_needed`, or `deferred`).
2. Run `ket validate --task <slug>` (and `ket validate --as-of YYYY-MM-DD` to verify no open questions are overdue) and deliver changes through normal Git review.

## Minimal example and handoff

For `billing-v2`, add `"billing"` to `related_capabilities`, run `ket context --task billing-v2 --format markdown`, open `Q-001` for short-month renewal dates with `interim_assumption` and reference `Q-001` in the PR, record the `meeting` answer when confirmed, verify code matches the answer, then hand off changed files, test results, Q-ID/writeback status, and open review items.
