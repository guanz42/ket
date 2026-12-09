# 能力规则 — snapshot-storage

## 适用范围与状态流转

覆盖 KET 在 macOS（APFS）与 Linux（overlayfs）上的底层存储与 Git 隔离原语：

1. **`GitTreeReader`（`internal/snapshot/git.go`、`internal/gitlocal/`）：** 离线按固定 SHA-1 / SHA-256 提交只读访问 Git 树对象。
2. **`WorktreeReader`（`internal/snapshot/worktree.go`、`internal/pathguard/`）：** 基于 `os.OpenRoot` 边界约束的工作树读取，提供 SHA-256 内容指纹与 best-effort 状态边界。
3. **`atomicfs`（`internal/atomicfs/`）：** 面向初始化与任务工作区的独占原子发布（`PublishFile`、`PublishDirectory`）、面向问题/ADR 配对脚手架的两步逐文件独占发布（`PublishFilePair`，第二步报错时尽力回滚删除首文件），以及面向本机仓库绑定的加锁读改写（`Update`）。

## 决策表

| 场景 ID | 触发条件 | 预期行为 / 待确认内容 | 来源 / Q-ID |
| --- | --- | --- | --- |
| `git-tree-normal` | `reader_mode=git_tree_pinned`, `boundary_condition=normal_file` | 离线固定读取 `HEAD` 或显式完整 commit OID，允许仓库配置 include 和本地对象池 alternates，按稳定遍历序输出。读取期间不受 `HEAD` 前进或暂存区/工作树变动影响。 | `internal/snapshot/git.go`、`internal/gitlocal/git_test.go`、迭代 `016` |
| `git-tree-violation` | `reader_mode=git_tree_pinned`, `boundary_condition=violation_or_limit` | 缺失的 partial-clone blob 在零网络请求下失败，忽略 replace refs 并拒绝历史 grafts。强制 4 MiB blob 上限且不返回截断正文，并阻断符号链接、gitlink、嵌套仓库与遍历超限。 | `docs/stage-0.md`、`internal/gitlocal/git.go` |
| `worktree-normal` | `reader_mode=worktree`, `boundary_condition=normal_file` | 严格在 `os.OpenRoot` 知识根边界内读取文件，按稳定顺序返回实际字节、SHA-256 摘要与 best-effort 工作树标识。 | `docs/stage-0.md`、`internal/snapshot/worktree.go` |
| `worktree-violation` | `reader_mode=worktree`, `boundary_condition=violation_or_limit` | 状态和差异检查允许过滤器配置并禁用外部过滤器、fsmonitor 和外部 diff 执行。知识读取限制符号链接、嵌套仓库、`.git` 路径段、反斜杠/NUL 字节以及深度、条目和字节数。 | `internal/gitlocal/git_test.go`、`internal/pathguard/path.go`、迭代 `016` |
| `atomic-publish-normal` | `reader_mode=atomic_publish`, `boundary_condition=normal_file` | 允许组可写发布目录，`OpenCanonical` 解析父路径后按目录描述符定位。在已打开的父目录内暂存，通过 `renameatx_np(RENAME_EXCL)`（macOS）或 `renameat2(RENAME_NOREPLACE)`（Linux）独占发布。`PublishFilePair` 逐文件独占发布，第二步失败时尽力 `unlinkat` 回滚首文件（崩溃窗口见 `Q-006`）。更新操作通过锁文件与 `flock` 串行化。 | `internal/atomicfs/publish.go`、`internal/atomicfs/update.go`、`ADR-006`、`Q-006`、迭代 `016` |
| `atomic-publish-violation` | `reader_mode=atomic_publish`, `boundary_condition=violation_or_limit` | 并发竞争只允许一个发布者成功并保留已有目标。打开后的内部目录和更新叶子拒绝符号链接，绑定文件和锁限定为非任意用户可写的常规文件。以独占重命名与 `flock` 的实际返回判断卷能力，持锁进程异常终止后保留原字节并释放锁。 | `internal/atomicfs/update.go`、`internal/atomicfs/publish_test.go`、迭代 `016` |

## 边界与异常

- **配对发布崩溃边界与待决差异（`Q-006`）：** `atomicfs.Directory.PublishFilePair` 逐个执行单文件独占发布，第二次发布失败时通过 `unlinkat` 尽力删除首个文件（忽略删除错误）。该实现不具备跨双文件的崩溃原子性：若进程在两次发布之间中断或 `unlinkat` 失败，可能残留单个 `.meta.json` 文件（后续由 `ket validate` 检出）。其与 `ADR-006`「零半成品」表述之间的差异已登记在 `Q-006`，待人工决策是否收敛设计表述或另行改造实现。
- **Blob 大小上限回归防护：** 4 MiB 输出上限必须覆盖整条读取路径（禁止经 `io.Copy` 触发 `bytes.Buffer.ReadFrom` 绕过），确保超大 blob 直接失败且不泄露部分字节。
- **Git 信任边界：** 使用可信 Git 和稳定的仓库元数据。探测到支持 `--no-lazy-fetch` 时启用该选项。所有版本均设置 `GIT_NO_LAZY_FETCH=1` 和空的 `GIT_ALLOW_PROTOCOL`，禁用 Git 传输协议。工作树检查禁用生效配置中的外部过滤器，依赖过滤结果的路径可能在重新检查工作树内容时列为变更。
- **平台验证范围：** 已在 macOS arm64（APFS）与 Linux arm64（overlayfs、断网只读挂载）完成验证；Windows、linked worktree、分离式 `.git` 目录以及任意文件系统的掉电 fsync 保证仍超出阶段 0 验证范围。

## 跨能力约束

- 支撑 `protocol-config`、`knowledge-lifecycle` 与 `cross-repo-governance` 中的全部 CLI 命令。
- 保证只读命令绝不改动 Git 索引字节，也不触发仓库 hook 或过滤器。

## 来源与未知项

- **权威来源（`written`）：** `docs/stage-0.md`、`docs/v2-acceptance.md`、`ADR-002`、`ADR-006` 与提交 `485777a6007d5fe3175af64ca91aebe86bcbce47`、`06ea5fb778595466c6d8031ce7b83f87bc71ec28`。
- 核对基线：`main` 提交 `2ca6d76f14e221c2bd975a2fcdcc04bd60f47620`（`2026-12-07`；`verified_against` 由 `self` 仓动态锚定提交）。
