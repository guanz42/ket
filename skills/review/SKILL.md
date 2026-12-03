---
name: ket-review
description: Run KET pre-review checks using context, validate, scan, impact, and baseline code/DDL inspection to produce an evidence-backed review report with triggers, ai_draft gaps, required participants, owners, and due dates.
---

# Review Skill

Run pre-review checks before requirement, design, or migration reviews so participants see authoritative rules, open questions, coverage gaps, baseline code contradictions, and cross-repository touchpoints up front.

## Step 1 — Gather deterministic KET inputs

1. **Task context:** Run `ket context --task <slug> --format markdown` (add `--include-candidates` when inspecting `draft`, `code_derived`, or `ai_draft` candidates). For reproducible review replay, pin `--knowledge-rev <full-SHA>` (and add `--include-worktree` only when also reviewing the current uncommitted task draft). Pay explicit attention to `Rule coverage` and `Readiness notices` in the summary — `Discovery: COMPLETE` does NOT mean data contracts or dimension coverage exist.
2. **Validation and due-date check:** Run `ket validate --task <slug> --as-of YYYY-MM-DD --json` (using the review date) to detect:
   - Schema, pairing, or broken-link errors.
   - Uncovered scenario combinations from `rule_coverage` (`KET_RULE_COVERAGE_GAP`), or coverage blind spots (`KET_RULE_COVERAGE_DISABLED`, `KET_RULE_COVERAGE_SINGLE_DIMENSION`, `KET_RULE_COVERAGE_TRIVIAL`).
   - Missing data contracts on projects with external repositories (`KET_CONTRACTS_UNDECLARED`).
   - Answered questions still pending writeback (`written_back_to` empty).
   - Overdue open questions (`due < as-of`, flagged `REVIEW_REQUIRED`; items due on `--as-of` remain in-window).
3. **Cross-repo table scan & change impact (when shared tables or code changes apply):**
   - Run `ket scan --runtime-only` (optionally `--contract <id>`, `--table <name>`, `--repo <id>`, or `--discover`) to compare declared writers/readers against static runtime code observations without test/doc noise. Note that `scan` always reports `coverage=PARTIAL` and lists `omitted` repositories/filters/budgets and static `limitations` (dynamic SQL, views, triggers, stored procedures, sync/reporting jobs, ORM mappings).
   - Run `ket impact --repo <id> --base <SHA> --worktree` (or `--head <SHA>`, with `--search-repo` as needed) to see path-level rules plus heuristic table-level touchpoints (`extraction=heuristic`, `impact_assessment=UNDETERMINED`, `unknown_tables`, and unsearched repositories).
4. **Staleness signal (optional):** Run `ket stale` to check whether mapped code paths (`impact_rules`) changed after a rule or contract's `verified_against` commit (`STALE_CANDIDATE`, `NO_MAPPED_CHANGE`, `UNKNOWN`).

## Step 2 — Spec-to-Baseline Code & DDL Audit

Do NOT review a requirement or design document in isolation when the target repository's baseline commit is available. Whenever the spec or ticket:
- **Reuses** an existing function or helper (e.g. "reuse `hasRetainedSeat` / `cleanupScopedMainPackage`"),
- **Expands** an existing branch to a new channel, instance type, or caller (e.g. extending delayed cancellation or lifecycle cleanup),
- **Modifies** an existing query, aggregation, or filtering function (e.g. splitting order types or adding filters), or
- **Reads, writes, or migrates** existing database tables,

inspect those exact files, sibling symmetric paths, existing production queries, and table DDL at the pinned baseline commit before proposing `ai_draft` gaps. Re-run this step whenever requirement scope expands mid-iteration with a new design document or revision.

## Step 3 — Run the Four Cross-Domain Failure-Mode Probes (P1–P4)

Apply each probe whose trigger matches the requirement, using both KET knowledge objects and Step 2 baseline evidence:

- **P1 · Ownership Isolation & Query Cardinality:**
  - Do any queried or joined tables hold shared definitions or cross-tenant/cross-instance rows without a direct isolation key (requiring a join/subquery to scope by tenant, workspace, or instance)?
  - Do any `LEFT JOIN` / `JOIN` queries touch a 1:N child table (multiple supplies, schedules, or associations per snapshot/entity) that can duplicate rows or inflate `COUNT(*)`?
- **P2 · Stored Values, Time Precision & Soft-Delete Semantics:**
  - Do status/enum constants in code match actual stored database values and existing production `WHERE` clauses (case sensitivity, blank strings, `NULL` vs zero/permanent)?
  - Do written, compared, or readback-checked timestamp columns mix DDL precisions (`DATETIME` vs `DATETIME(3)`/`DATETIME(6)`) or lose sub-second precision across serialization round-trips?
  - How do uniqueness checks, preflight checks, and row locks behave when historical soft-deleted rows (`is_delete != 0`) or coexisting rows from another tenant/owner exist for the same user/entity?
- **P3 · Temporal/Lifecycle States & Transaction Lock Discipline:**
  - Do eligibility and cleanup predicates validate temporal bounds (`effective_at <= now`, `expired_at IS NULL OR expired_at > now`) on BOTH parent records (snapshot/plan) and child records (seat/pool), distinguishing active, future-effective, expired, suspended, and soft-deleted states?
  - Does every reused or modified write transaction acquire locks in the repository's declared lock order, and re-verify candidate row sets after locking (rolling back/retrying instead of reverse-order lock acquisition when concurrent rows appear)?
- **P4 · Error/Degradation Paths & Symmetric Path Consistency:**
  - In every modified function with batch queries, error fallbacks, or empty-set early returns, do failure/degradation branches preserve the same partitioning and fallback semantics as the happy path?
  - Do symmetric flows (e.g. immediate vs delayed cancel, bind vs unbind, suspend vs resume, multiple read entrypoints) handle edge states (such as soft-deleted members still holding active resources) consistently?

## Evidence Gate (Controlling False Positives)

Every `ai_draft` item added to the report MUST include:
1. A concrete **trigger condition** (specific state, input, or concurrency interleaving),
2. **Baseline evidence** citing the exact spec section, contract/rule, or baseline `file:line` / DDL column showing why the gap is real or unverified, and
3. The exact **behavior to confirm**.

Do NOT emit speculative generic checklists without citing a matching trigger in the spec or baseline code. If a probe is triggered and baseline inspection confirms it is already safely handled, record it briefly under Existing Evidence with the `file:line` reference instead of raising an `ai_draft` gap.

## Step 4 — Structure the pre-review report

Always report findings under these five sections:

1. **Triggers & Scope**
   - List the task slug, fixed knowledge commit SHA, fixed code baseline SHA(s), affected capabilities, data contracts/tables, repositories, `Readiness notices`, and whether discovery was `LIMITED` or any repositories were unsearched/omitted.
2. **Existing Evidence**
   - Summarize authoritative `recorded` rules (clearly distinguishing `written` sources from `oral_recorded` sources and citing who answered/recorded them), accepted ADRs, declared data contracts, and any probe checks verified safe in baseline code (`file:line`).
   - Keep `draft`, `code_derived`, and `ai_draft` items separated from authoritative rules.
3. **Conflicts, Coverage Gaps & Cross-Repo Touchpoints**
   - Call out conflicting guidance, missing dimension combinations or coverage warnings reported by `validate`, baseline code/DDL contradictions found in Step 2, undeclared table readers/writers or `unknown_tables` from `scan`/`impact`, and `STALE_CANDIDATE` rules/contracts.
4. **Questions to Confirm**
   - List direct and related open Q-IDs (highlighting overdue items and any `interim_assumption` already in code) and answered questions pending writeback.
   - **Mandatory `ai_draft` marking:** Tag every scenario, edge case, or question newly proposed by the AI/Coding Agent as `ai_draft` (with trigger, baseline citation, and behavior to confirm) so reviewers clearly distinguish existing recorded evidence from newly proposed discussion items. Never present `ai_draft` or `code_derived` proposals as confirmed product rules.
5. **Required Participants, Owners & Due Dates**
   - Name the required participants (capability owners, table owners, affected repository maintainers, and product contact).
   - Assign every unresolved question or action item an explicit `owner` and `due` date (`YYYY-MM-DD`).

## Handoff

- Hand off newly discovered gaps to the [Development Skill](../development/SKILL.md) to look up or create a `Q-NNN` record, register any `interim_assumption`, and track answers from the original communication channel.
- Hand off confirmed review conclusions to the [Knowledge Skill](../knowledge/SKILL.md) for long-term writeback and task closure.
