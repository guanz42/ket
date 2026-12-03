# Capability Rules — cross-repo-governance

## Scope & State Transitions

Covers cross-repository static analysis and PR governance workflows:

1. **Data Contracts (`data_table`):** Unique table declarations per project, owning repository, owners, declared writers/readers (repo-level or path-scoped), and change rules. Projects declaring `external` repositories without any contracts trigger `KET_CONTRACTS_UNDECLARED` (`WARNING`).
2. **Static Table Scan (`ket scan`):** Compares declared table consumers against static observations across bound repositories at pinned commits (`HEAD` or `--rev ID=SHA`), supporting `--discover` and `--runtime-only`.
3. **Change Impact (`ket impact`):** Evaluates path-level `impact_rules` plus heuristic table-level cross-repo touchpoints (when `scan.table_sources` is configured and `--no-table-impact` is not set).
4. **Staleness (`ket stale`):** Evaluates `verified_against` checkpoints against target commits filtered by `impact_rules`, classifying each pair as `STALE_CANDIDATE`, `NO_MAPPED_CHANGE`, or `UNKNOWN`.
5. **Protected PR Gate (`ket validate --repo ... --governance-baseline ...`):** Loads protected rules and `policy.ci.declaration_required_paths` from `--governance-baseline`, checks change declarations and ADR requirements, integrates table-impact/stale reports, and emits stable `review_items` IDs for platform approval.

## Decision Table

| Scenario ID | Trigger Conditions | Expected Behavior / To Confirm | Source / Q-ID |
| --- | --- | --- | --- |
| `scan-complete` | `analysis_mode=table_scan`, `evidence_completeness=complete_bound` | Always reports `coverage=PARTIAL` with static limitations (dynamic SQL, views/triggers/SPs, ETL/sync jobs, implicit ORM). Flags undeclared consumers as `REVIEW_REQUIRED` (`KET_SCAN_UNDECLARED_CONSUMER`), unobserved declared roles as `WARNING` (`KET_SCAN_DECLARED_ROLE_UNOBSERVED`), and `--runtime-only` exclusions in `omitted` (`runtime_only_filter`). | `docs/spec-v2.md`, `internal/cli/scan.go` |
| `scan-partial` | `analysis_mode=table_scan`, `evidence_completeness=partial_or_unmapped` | Lists unbound/unsearched repos and budget omissions (`max_files`, `max_file_bytes`, `max_total_bytes`) transparently; suppresses `KET_SCAN_DECLARED_ROLE_UNOBSERVED` when scope is incomplete; unreadable explicit `--rev` exits `2` while preserving completed repository results. | `docs/spec-v2.md`, `internal/cli/scan.go` |
| `impact-complete` | `analysis_mode=change_impact`, `evidence_completeness=complete_bound` | Matches changed paths against `impact_rules` (both old and new paths on rename). For `scan.table_sources` hits, extracts table names (new side for add, old side for delete, both sides for modify/rename) and searches other bound repos, marking `extraction=heuristic` and `impact_assessment=UNDETERMINED`. | `docs/spec-v2.md`, `internal/cli/impact_table.go` |
| `impact-partial` | `analysis_mode=change_impact`, `evidence_completeness=partial_or_unmapped` | Lists unmapped changed paths (`KET_IMPACT_UNMAPPED`), records unparseable `table_sources` diffs under `unknown_tables` (`KET_IMPACT_TABLE_UNKNOWN`, `REVIEW_REQUIRED`), and reports unsearched repos with reasons. | `docs/spec-v2.md`, `internal/cli/impact.go` |
| `stale-pr-complete` | `analysis_mode=stale_and_pr_gate`, `evidence_completeness=complete_bound` | `ket stale` classifies mapped changes since `verified_against` as `STALE_CANDIDATE` (`REVIEW_REQUIRED`) or `NO_MAPPED_CHANGE`. Protected PR gate verifies change declarations bound to base/head/governance SHAs, requires an `accepted` ADR (or authorized `emergency_exception`) for `breaking_contract`, and emits stable `review_items` IDs. | `docs/spec-v2.md`, `internal/cli/stale.go`, `internal/cli/validate_pr.go` |
| `stale-pr-partial` | `analysis_mode=stale_and_pr_gate`, `evidence_completeness=partial_or_unmapped` | `ket stale` classifies missing bindings, missing `impact_rules`, or unreadable commits as `UNKNOWN` (leaving counts empty with reason). Protected PR gate exits `1` on missing/stale declarations or missing ADR, and exits `2` when governance baseline or commits are unreadable. | `docs/spec-v2.md`, `internal/cli/stale.go`, `internal/cli/validate_pr.go` |

## Boundaries & Exceptions

- **Table source precedence over `ignore_globs`:** Declared `scan.table_sources` paths are always scanned even if they match `scan.ignore_globs` or `--runtime-only` filters.
- **Scan budget defaults:** `100,000` files, `1 MiB` per file, `256 MiB` total bytes (benchmarked at 50,000 files in ~0.61s p95 on macOS arm64; see `docs/v2-acceptance.md`).
- **Protected PR untrusted-branch defense:** Reference GitHub Actions workflow (`examples/github-actions/ket-protected-pr.yml`) checks out only the protected target branch baseline and a pinned `KET_SOURCE_SHA`, never executing untrusted PR branch scripts, and binds reviewer `KET-REVIEW` approval tokens to exact base/head/governance SHAs.
- **`staleness.enabled` scope:** Controls only `ket stale` default selection; does not disable `ket validate`.

## Cross-Capability Constraints

- Depends on `protocol-config` for `impact_rules`, `scan`, `staleness`, `policy.ci`, and repository path resolution.
- Depends on `snapshot-storage` for offline fixed-commit Git diffing and scanning.
- Consumes `verified_against` rules and `accepted` ADRs maintained under `knowledge-lifecycle`.

## Sources & Unknowns

- Authoritative sources (`written`): `docs/spec-v2.md`, `docs/v2-acceptance.md`, `examples/github-actions/README.md`, and commits `b9ac207d74a6660735f500dcaaabe2f18019152a`, `da83500237b609482c4ef5a518e48fe56d5ce60f`, `8ac1fe52abdbbf29cd76c425baec8cdc2d59bb2c`, `bfcc528ec2ca5e95d943f4500a6f22aa3323be95`.
- Verified against `main` commit `bfcc528ec2ca5e95d943f4500a6f22aa3323be95` on `2026-12-03`.
