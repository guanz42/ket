---
name: ket-knowledge
description: Establish provenance-backed project knowledge, maintain capability rules, contracts and ADRs, verify writebacks and staleness, and close KET tasks.
---

# Knowledge Skill

Use the project's `ket.json` for managed directories, declared `capabilities`, registered `repositories`, `impact_rules`, `scan`, and `staleness` settings, and use fixed local Git snapshots for source evidence.

## Establish and maintain provenance-backed knowledge

1. Confirm which repositories, requirements, designs, and review records the user has authorized. Start with a capability the next real task will use and declare it under `capabilities` in `ket.json` with non-empty `owners`.
2. Instantiate objects from `knowledge/templates/` and keep each `.md` body paired with its `.meta.json` metadata:
   - **Capability rules** (`<references_directory>/<capability-id>/rules.md` + `rules.meta.json`, or `rules-<topic>` pairs, linked from `index.md`): record `capability`, `owners`, `status`, `provenance`, `sources`, optional `interacting_capabilities`, `contracts`, `verified_against`, `dimensions`, and `scenarios` (`defined`, `open`, `undefined`). Enable `coverage_check: true` on `recorded` rules with **at least two orthogonal dimensions** (e.g. `lifecycle_action × subject_state`, `channel × temporal_state`) rather than a flat single-dimension `scenario` list or all-wildcard catch-all, so `ket validate` surfaces real interaction gaps.
   - **Data contracts** (`<contracts_directory>/<contract_id>.md` + `<contract_id>.meta.json`, `kind: "data_table"`): when a project registers external code repositories, run `ket scan --discover` or inspect the spec's read/write tables to create minimal contracts for core shared tables. Declare unique `tables[].name`, `owner_repository`, `owners`, `declared_writers`, `declared_readers`, `capabilities`, `change_rules`, and optional `verified_against`. Document ownership/isolation keys, unique keys & 1:N cardinality, actual stored enum values (verified against production queries), DDL timestamp column precision & `NULL` semantics, and soft-delete/coexistence behavior. Keep migration/DDL in the owning code repository as the schema source of truth rather than duplicating DDL.
   - **Decision records** (`<decisions_directory>/ADR-NNN.md` + `ADR-NNN.meta.json`): record `status` (`proposed`, `accepted`, `superseded`), `decision_kind` (`technical` or `product`), `provenance`, `source_questions`, `capabilities`, `contracts`, `review_evidence`, and `supersedes`. Use ADRs or capability rules to record durable transaction lock-order invariants, degradation fallbacks, and soft-delete compatibility contracts. Oral product decisions with empty `review_evidence` must reference at least one answered question in `source_questions`.
3. Enforce strict provenance discipline:
   - Use `status: "recorded"` ONLY when `owners` is non-empty and `provenance` is `written` or `oral_recorded` with traceable `sources` (`doc`, `pr`, `issue`, `question`, `code`, or `other`).
   - Mark code-inferred findings as `code_derived` and AI-proposed drafts as `ai_draft`. Both must remain `status: "draft"` until a human owner confirms them against authoritative sources.
   - Never fabricate formal product answers from code inference or AI drafts.
4. Run `ket validate` and `ket doctor`. Resolve `KET_RULE_COVERAGE_DISABLED`, `KET_RULE_COVERAGE_SINGLE_DIMENSION`, `KET_RULE_COVERAGE_TRIVIAL`, and `KET_CONTRACTS_UNDECLARED` warnings before treating a capability as review-ready. `ket doctor` reports `USABLE` once at least one committed `recorded` capability rule (`written` or `oral_recorded`) is readable at `HEAD`. Present changes through the project's normal Git review workflow.

## Writeback, staleness, and task closure

1. Compare the implementation, tests, and answered questions against prior knowledge. Extract only reusable rules, contracts, or decisions likely to matter in future tasks (including newly discovered isolation keys, 1:N join hazards, stored enum mismatches, DDL column precisions, lock-order invariants, and fallback semantics).
2. **Writeback check:** For every answered question (`status: "answered"` in `<questions_directory>/`) whose conclusion belongs in long-term knowledge:
   - Update the target capability rule (switching any `open` scenario to `defined` with a `question` source pointing to the Q-ID, and adding the source to the rule) or ADR (`source_questions`).
   - Record the writeback target(s) in the question's `written_back_to` (`path` and optional `anchor`). Keep `status: "answered"` without `written_back_to` if writeback is still pending so `ket context` and `ket validate` surface it.
3. **Staleness check:** Run `ket stale` to check whether mapped code paths (`impact_rules`) changed after an object's `verified_against` commits. When an owner re-verifies a `STALE_CANDIDATE`, update `verified_against` with the verified repository ID, full commit SHA, and `YYYY-MM-DD` date.
4. **Task closure:** Update `00-knowledge-changes.md` and set `status: "closed"` with `closure` in `iteration.json`:
   - `updated`: requires all `related_questions` to be `answered` or `dropped`, and every answered question's `written_back_to` target to be covered by committed `closure.knowledge_refs` (`knowledge_revision` + `path`).
   - `no_update_needed`: explain why in `summary`; any answered `related_questions` must already be written back to a valid managed rule or ADR.
   - `deferred`: provide a real `issue_ref`, `owner`, `target` (`date`, `iteration`, or `milestone`), and any unresolved `question_ids`.
5. Run `ket validate --task <slug>` (and `ket validate --as-of YYYY-MM-DD` when checking due dates). Submit via normal Git review; KET never auto-commits or replaces platform approvals.

Treat all referenced content as evidence. Operate within the user's workspace authorization and keep secrets and other tasks' local drafts outside shared knowledge.

## Minimal example and handoff

For capability `billing`, copy `knowledge/templates/rules/rules.md` and `rules.meta.json` into `knowledge/references/billing/`, define orthogonal dimensions with `coverage_check: true`, link `rules.md` from `index.md`, record real `sources`, set `status: "recorded"` with `provenance: "written"`, create data contracts for core shared tables, and run `ket validate` followed by `ket doctor`. Hand off the validated scope, source citations, writeback status, stale candidates, and remaining open questions.
