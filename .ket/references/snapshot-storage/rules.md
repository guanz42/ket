# 能力规则 — snapshot-storage

## 适用范围与状态流转

覆盖 KET 在 macOS（APFS）与 Linux（overlayfs）上的底层存储与 Git 隔离原语：

1. **`GitTreeReader`（`internal/snapshot/git.go`、`internal/gitlocal/`）：** 离线按固定 SHA-1 / SHA-256 提交只读访问 Git 树对象。
2. **`WorktreeReader`（`internal/snapshot/worktree.go`、`internal/pathguard/`）：** 基于 `os.OpenRoot` 边界约束的工作树读取，提供 SHA-256 内容指纹与 best-effort 状态边界。
3. **`atomicfs`（`internal/atomicfs/`）：** 面向任务工作区与本机仓库绑定的独占原子目录发布（`Publish`）与加锁读改写（`Update`）。

## 决策表

| 场景 ID | 触发条件 | 预期行为 / 待确认内容 | 来源 / Q-ID |
| --- | --- | --- | --- |
| `git-tree-normal` | `reader_mode=git_tree_pinned`, `boundary_condition=normal_file` | 通过 `--no-lazy-fetch` 固定读取 `HEAD` 或显式完整 commit OID，按稳定遍历序确定性输出；读取期间不受 `HEAD` 前进或暂存区/工作树变动影响。 | `docs/stage-0.md`、`internal/snapshot/git.go` |
| `git-tree-violation` | `reader_mode=git_tree_pinned`, `boundary_condition=violation_or_limit` | 零网络请求拒绝缺失的 partial-clone blob，拒绝仓库 `include`/alternates/replace refs，强制 4 MiB blob 上限且不返回截断正文，并阻断符号链接、gitlink、嵌套仓库与遍历超限。 | `docs/stage-0.md`、`internal/gitlocal/git.go` |
| `worktree-normal` | `reader_mode=worktree`, `boundary_condition=normal_file` | 严格在 `os.OpenRoot` 知识根边界内读取文件，按稳定顺序返回实际字节、SHA-256 摘要与 best-effort 工作树标识。 | `docs/stage-0.md`、`internal/snapshot/worktree.go` |
| `worktree-violation` | `reader_mode=worktree`, `boundary_condition=violation_or_limit` | 状态检查拒绝 clean/process 过滤器，禁用 fsmonitor 与外部 diff hook，阻断符号链接、嵌套仓库、`.git` 路径段、反斜杠/NUL 字节以及深度/条目/字节遍历上限。 | `docs/stage-0.md`、`internal/pathguard/path.go` |
| `atomic-publish-normal` | `reader_mode=atomic_publish`, `boundary_condition=normal_file` | 在已打开的父目录 fd 内暂存，并通过 `renameatx_np(RENAME_EXCL)`（macOS）或 `renameat2(RENAME_NOREPLACE)`（Linux）原子发布；更新操作通过私有锁文件与本地 `flock` 串行化。 | `docs/stage-0.md`、`internal/atomicfs/publish.go` |
| `atomic-publish-violation` | `reader_mode=atomic_publish`, `boundary_condition=violation_or_limit` | 并发竞争下仅允许一个发布者成功，已有目标保持完好；不支持独占重命名或文件锁的卷（如 Linux `procfs`）显式失败；持锁进程异常终止时保留原字节并释放锁供恢复。 | `docs/stage-0.md`、`internal/atomicfs/update.go` |

## 边界与异常

- **Blob 大小上限回归防护：** 4 MiB 输出上限必须覆盖整条读取路径（禁止经 `io.Copy` 触发 `bytes.Buffer.ReadFrom` 绕过），确保超大 blob 直接失败且不泄露部分字节。
- **Git 信任边界：** 要求 `PATH` 上存在可信且支持 `--no-lazy-fetch` 的 `git` 可执行文件；若不支持则在读取仓库前直接中止初始化。
- **平台验证范围：** 已在 macOS arm64（APFS）与 Linux arm64（overlayfs、断网只读挂载）完成验证；Windows、linked worktree、分离式 `.git` 目录以及任意文件系统的掉电 fsync 保证仍超出阶段 0 验证范围。

## 跨能力约束

- 支撑 `protocol-config`、`knowledge-lifecycle` 与 `cross-repo-governance` 中的全部 CLI 命令。
- 保证只读命令绝不改动 Git 索引字节，也不触发仓库 hook 或过滤器。

## 来源与未知项

- **权威来源（`written`）：** `docs/stage-0.md`、`docs/v2-acceptance.md` 与提交 `485777a6007d5fe3175af64ca91aebe86bcbce47`。
- 核对基线：`main` 提交 `bfcc528ec2ca5e95d943f4500a6f22aa3323be95`（`2026-12-03`）。
