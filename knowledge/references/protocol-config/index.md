# Protocol & Configuration (`protocol-config`)

Covers KET v2 protocol schema (`schema_version: 2`), strict JSON decoding, `setup` / `doctor` / `repo` commands, CLI write boundaries, and exit code precedence.

## Managed Documents

- [Capability Rules](rules.md)
- [ADR-001: Retire KET v1 and Standardize on v2-Only Protocol](../../decisions/ADR-001.md)
- [ADR-002: Local-First Offline Snapshots and Minimal CLI Write Boundary](../../decisions/ADR-002.md)

## Code & Spec Anchors

- `docs/spec-v2.md` (KET v2 Specification)
- `docs/quick-start.md` (KET Quick Start)
- `schemas/v2/**`, `cmd/ket/**`, `internal/cli/{cli,project,setup,doctor,repo,terminal}.go`
