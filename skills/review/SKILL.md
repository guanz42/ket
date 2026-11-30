---
name: ket-review
description: Run KET pre-review checks using context, validate, scan, and impact to produce a structured review report with triggers, evidence, ai_draft proposals, required participants, owners, and due dates.
---

# Review Skill

Run pre-review checks before requirement, design, or migration reviews so participants see authoritative rules, open questions, coverage gaps, and cross-repository touchpoints up front.

## Gather deterministic inputs

1. **Task context:** Run `ket context --task <slug> --format markdown` (add `--include-candidates` when inspecting `draft`, `code_derived`, or `ai_draft` candidates). For reproducible review replay, pin `--knowledge-rev <full-SHA>` (and add `--include-worktree` only when also reviewing the current uncommitted task draft).
2. **Validation and due-date check:** Run `ket validate --task <slug> --as-of YYYY-MM-DD --json` (using the review date) to detect:
   - Schema, pairing, or broken-link errors.
   - Uncovered scenario combinations from `rule_coverage` (`coverage_check: true`).
   - Answered questions still pending writeback (`written_back_to` empty).
   - Overdue open questions (`due < as-of`, flagged `REVIEW_REQUIRED`; items due on `--as-of` remain in-window).
3. **Cross-repo table scan & change impact (when shared tables or code changes apply):**
   - Run `ket scan` (optionally `--contract <id>`, `--table <name>`, `--repo <id>`, or `--discover`) to compare declared writers/readers against static code observations. Note that `scan` always reports `coverage=PARTIAL` and lists `omitted` repositories/budgets and static `limitations` (dynamic SQL, views, triggers, stored procedures, sync/reporting jobs, ORM mappings).
   - Run `ket impact --repo <id> --base <SHA> --worktree` (or `--head <SHA>`, with `--search-repo` as needed) to see path-level rules plus heuristic table-level touchpoints (`extraction=heuristic`, `impact_assessment=UNDETERMINED`, `unknown_tables`, and unsearched repositories).
4. **Staleness signal (optional):** Run `ket stale` to check whether mapped code paths changed after a rule or contract's `verified_against` commit (`STALE_CANDIDATE`, `NO_MAPPED_CHANGE`, `UNKNOWN`).

## Structure the pre-review report

Always report findings under these five sections:

1. **Triggers & Scope**
   - List the task slug, fixed knowledge commit SHA, affected capabilities, data contracts/tables, repositories, and whether discovery was `LIMITED` or any repositories were unsearched/omitted.
2. **Existing Evidence**
   - Summarize authoritative `recorded` rules (clearly distinguishing `written` sources from `oral_recorded` sources and citing who answered/recorded them), accepted ADRs, and declared data contracts.
   - Keep `draft`, `code_derived`, and `ai_draft` items separated from authoritative rules.
3. **Conflicts, Coverage Gaps & Cross-Repo Touchpoints**
   - Call out conflicting guidance, missing dimension combinations reported by `rule_coverage`, undeclared table readers/writers or `unknown_tables` from `scan`/`impact`, and `STALE_CANDIDATE` rules/contracts.
4. **Questions to Confirm**
   - List direct and related open Q-IDs (highlighting overdue items and any `interim_assumption` already in code) and answered questions pending writeback.
   - **Mandatory `ai_draft` marking:** Tag every scenario, edge case, or question newly proposed by the AI/Coding Agent as `ai_draft` so reviewers clearly distinguish existing recorded evidence from newly proposed discussion items. Never present `ai_draft` or `code_derived` proposals as confirmed product rules.
5. **Required Participants, Owners & Due Dates**
   - Name the required participants (capability owners, table owners, affected repository maintainers, and product contact).
   - Assign every unresolved question or action item an explicit `owner` and `due` date (`YYYY-MM-DD`).

## Handoff

- Hand off newly discovered gaps to the [Development Skill](../development/SKILL.md) to look up or create a `Q-NNN` record, register any `interim_assumption`, and track answers from the original communication channel.
- Hand off confirmed review conclusions to the [Knowledge Skill](../knowledge/SKILL.md) for long-term writeback and task closure.
