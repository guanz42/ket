# Capability Rules — snapshot-storage

## Scope & State Transitions

Covers KET's low-level storage and Git isolation primitives across macOS (APFS) and Linux (overlayfs):

1. **`GitTreeReader` (`internal/snapshot/git.go`, `internal/gitlocal/`):** Pinned read-only access to SHA-1 and SHA-256 Git commits without network access.
2. **`WorktreeReader` (`internal/snapshot/worktree.go`, `internal/pathguard/`):** Root-confined (`os.OpenRoot`) worktree reading with SHA-256 content fingerprints and best-effort status boundaries.
3. **`atomicfs` (`internal/atomicfs/`):** Exclusive directory publishing (`Publish`) and lock-protected read-modify-write (`Update`) for task workspaces and local repository bindings.

## Decision Table

| Scenario ID | Trigger Conditions | Expected Behavior / To Confirm | Source / Q-ID |
| --- | --- | --- | --- |
| `git-tree-normal` | `reader_mode=git_tree_pinned`, `boundary_condition=normal_file` | Pins `HEAD` or explicit full commit OID via `--no-lazy-fetch` and reads deterministically in stable walk order; unaffected if `HEAD` advances or index/worktree changes during reads. | `docs/stage-0.md`, `internal/snapshot/git.go` |
| `git-tree-violation` | `reader_mode=git_tree_pinned`, `boundary_condition=violation_or_limit` | Rejects missing partial-clone blobs with zero network fetches, rejects repository `include`/alternates/replace refs, enforces 4 MiB blob limit with no partial body returned, and blocks symlinks, gitlinks, nested repos, and traversal/limit breaches. | `docs/stage-0.md`, `internal/gitlocal/git.go` |
| `worktree-normal` | `reader_mode=worktree`, `boundary_condition=normal_file` | Reads files strictly within `os.OpenRoot` knowledge boundary, returning actual bytes, SHA-256 digest, and best-effort worktree identity in stable order. | `docs/stage-0.md`, `internal/snapshot/worktree.go` |
| `worktree-violation` | `reader_mode=worktree`, `boundary_condition=violation_or_limit` | Rejects clean/process filters on status checks, disables fsmonitor and external diff hooks, blocks symlinks, nested repos, `.git` path segments, backslashes/NUL bytes, and traversal depth/entry/byte limits. | `docs/stage-0.md`, `internal/pathguard/path.go` |
| `atomic-publish-normal` | `reader_mode=atomic_publish`, `boundary_condition=normal_file` | Stages inside the opened parent directory fd and atomically publishes via `renameatx_np(RENAME_EXCL)` (macOS) or `renameat2(RENAME_NOREPLACE)` (Linux); updates serialize via a private lockfile and local `flock`. | `docs/stage-0.md`, `internal/atomicfs/publish.go` |
| `atomic-publish-violation` | `reader_mode=atomic_publish`, `boundary_condition=violation_or_limit` | Under concurrent races, exactly one publisher succeeds and existing targets remain intact; volumes lacking exclusive rename or lock support (e.g., Linux `procfs`) fail explicitly; killed lock-holders leave prior bytes intact and release lock for recovery. | `docs/stage-0.md`, `internal/atomicfs/update.go` |

## Boundaries & Exceptions

- **Blob size cap regression guard:** The 4 MiB output limit must cover the entire read path (never expose `bytes.Buffer.ReadFrom` bypasses via `io.Copy`) so oversized blobs fail without leaking partial bytes.
- **Git trust boundary:** Requires a trusted `git` executable on `PATH` supporting `--no-lazy-fetch`; aborts initialization before repository reads if `--no-lazy-fetch` is unsupported.
- **Platform scope:** Verified on macOS arm64 (APFS) and Linux arm64 (overlayfs, network-disabled read-only mount); Windows, linked worktrees, separated `.git` dirs, and power-loss fsync guarantees on arbitrary filesystems remain outside verified Stage 0 scope.

## Cross-Capability Constraints

- Underpins every CLI command in `protocol-config`, `knowledge-lifecycle`, and `cross-repo-governance`.
- Guarantees read-only commands never alter Git index bytes or execute repository hooks/filters.

## Sources & Unknowns

- Authoritative sources (`written`): `docs/stage-0.md`, `docs/v2-acceptance.md`, and commit `485777a6007d5fe3175af64ca91aebe86bcbce47`.
- Verified against `main` commit `bfcc528ec2ca5e95d943f4500a6f22aa3323be95` on `2026-12-03`.
