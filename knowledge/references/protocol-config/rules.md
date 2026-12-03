# Capability Rules — protocol-config

## Scope & State Transitions

Covers the KET v2 protocol (`schema_version: 2` only), strict JSON configuration and object decoding, knowledge root discovery (`--root` > `KET_ROOT` > cwd walk to Git top-level), repository path resolution (`--repo-path` > local `repo-bindings-v2.json` > `location: "self"`), idempotent `ket setup`, three-axis `ket doctor` diagnostics, and CLI write/exit-code contracts.

### `doctor` State Axes

- `environment_state`: `NOT_INITIALIZED` | `CONFIG_CONFLICT` | `CONFIG_WORKTREE_ONLY` | `NEEDS_MAPPING` | `READY` | `GIT_UNAVAILABLE`
- `knowledge_readiness` (evaluated from committed `HEAD`): `EMPTY` | `CANDIDATE` | `USABLE` (requires at least one committed, readable `recorded` capability rule with `written` or `oral_recorded` provenance)
- `governance_status`: always `UNVERIFIED` offline (approval truth stays on the Git hosting platform)

## Decision Table

| Scenario ID | Trigger Conditions | Expected Behavior / To Confirm | Source / Q-ID |
| --- | --- | --- | --- |
| `write-managed-valid` | `command_class=write_managed`, `input_state=valid` | Only `setup`, `task init`, and `repo bind/unbind` write managed files (using atomic primitives); CLI never runs `git commit` or `git push`. Repeated `ket setup` on an already configured project returns `already_configured` without modifying files. | `docs/spec-v2.md`, `internal/cli/setup.go` |
| `read-only-valid` | `command_class=read_only`, `input_state=valid` | `doctor`, `context`, `validate`, `scan`, `impact`, and `stale` are strictly read-only and never mutate worktree files or local bindings. Exit `0` with `status: "completed"` or `status: "completed_with_issues"` (`WARNING` / `REVIEW_REQUIRED`). | `docs/spec-v2.md`, `docs/quick-start.md` |
| `deterministic-error` | `command_class=*`, `input_state=deterministic_error` | Deterministic validation failures (Schema errors, duplicate keys/IDs/tables, missing paired files, setup conflicts, invalid closure, missing required PR change declaration) exit `1` (`status: "failed"`). | `docs/spec-v2.md`, `internal/cli/cli.go` |
| `incomplete-precedence` | `command_class=*`, `input_state=unavailable_or_invalid_config` | Invalid CLI arguments, invalid or non-v2 `ket.json`, or unreadable required Git commits/evidence exit `2` (`status: "incomplete"`). Exit `2` takes precedence over `1` and `0` while retaining collected diagnostics and partial results. | `docs/spec-v2.md`, `internal/cli/cli.go` |

## Boundaries & Exceptions

- **Strict JSON parsing:** All Draft 2020-12 v2 schemas reject unknown fields (`additionalProperties: false`), duplicate keys, invalid UTF-8, trailing JSON objects, non-v2 `schema_version`, and unsafe/escaping paths (`..`, `.git`, absolute paths where relative paths are required).
- **Managed directory isolation:** Managed directories in `ket.json` (`task_directory`, `references_directory`, `decisions_directory`, `questions_directory`, `contracts_directory`, `archive_directory`) must not overlap or contain one another.
- **Reserved identifiers:** Repository `id` cannot be `"knowledge"`. Task slugs must match `^[a-z0-9]+(?:-[a-z0-9]+)*$`, max 64 chars, excluding Windows reserved device names.
- **Non-interactive safety:** `ket setup` requires interactive confirmation unless `--yes` or `--dry-run` is passed; `--json` always emits a valid `envelope.schema.json` payload on stdout.

## Cross-Capability Constraints

- Depends on `snapshot-storage` for offline Git discovery, `os.OpenRoot` worktree access, and atomic writes during `setup` and `repo bind/unbind`.
- Provides configuration, root resolution, schema decoding, and envelope/exit-code invariants to `knowledge-lifecycle` and `cross-repo-governance`.

## Sources & Unknowns

- Authoritative sources (`written`): `docs/spec-v2.md`, `docs/stage-0.md`, `docs/quick-start.md`, and commits `d758e76a5623a31148f73a0b1c42562ef9568b7e` (v2-only protocol) and `bfcc528ec2ca5e95d943f4500a6f22aa3323be95`.
- Verified against `main` commit `bfcc528ec2ca5e95d943f4500a6f22aa3323be95` on `2026-12-03`.
