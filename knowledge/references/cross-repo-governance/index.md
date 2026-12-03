# Cross-Repo Analysis & PR Governance (`cross-repo-governance`)

Covers `data_table` contracts, cross-repo static table reference scanning (`ket scan`), path and heuristic table impact analysis (`ket impact`), checkpoint staleness checks (`ket stale`), and protected PR gate validation (`ket validate --governance-baseline`).

## Managed Documents

- [Capability Rules](rules.md)
- [ADR-002: Local-First Offline Snapshots and Minimal CLI Write Boundary](../../decisions/ADR-002.md)
- [ADR-003: Fail-Loud Pre-Review Gap Discovery and Runtime-Only Scan Filtering](../../decisions/ADR-003.md)

## Code & Spec Anchors

- `docs/spec-v2.md` (KET v2 Specification)
- `docs/v2-acceptance.md` (KET v2 Engineering Acceptance Record)
- `examples/github-actions/README.md` (GitHub Actions Protected PR Example)
- `internal/cli/{contracts,scan,impact,impact_table,stale,validate_pr}.go`, `examples/github-actions/**`
