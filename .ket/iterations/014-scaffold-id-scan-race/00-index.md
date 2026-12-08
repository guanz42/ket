# 014-scaffold-id-scan-race

[知识变更记录](00-knowledge-changes.md)

> 结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源；运行 `ket task status 014-scaffold-id-scan-race` 可实时查看任务汇总。

## 背景与范围补充

- 补充背景：阶段 2.1 工程验收复核（提交 `a69d92d`）在 Linux `-race` 回归中发现，并发执行 `ket adr init` 时 `WorktreeReader.list` 会枚举到其他进程尚未重命名的 `.ket-stage-*` 临时文件，随后该文件被重命名导致 `Fstatat` 返回 `ENOENT`，进而中断 `nextSequentialNumber` 并误报 `KET_PATH_UNSAFE`。
- 本次范围：修复 `internal/snapshot/worktree.go` 中工作树目录遍历对并发消失条目的处理，补充 `internal/snapshot` 与 `internal/cli`（ADR 与 Q-ID）的并发编号分配及路径边界回归测试。
- 本次不做：不调整协议 Schema、CLI 参数或错误码契约；不改动 `PublishFilePair` 两步发布模型（仍由 `Q-006` / Issue #8 独立跟踪）。

## 实现取舍与上下文笔记

- 在 `WorktreeReader.list`（`BestEffort: true`）中仅对 `Readdirnames` 之后 `r.entry` 返回的 `fs.ErrNotExist` 跳过当前条目，而非按 `.ket-stage-` 前缀盲目跳过或吞掉全部错误：
  - 正常并发发布的 `.ket-stage-*` 文件/目录重命名、冲突清理及 `PublishFilePair` 回滚删除均不再导致编号扫描中断；
  - `entryPath` 路径合法性校验、`Fstatat(AT_SYMLINK_NOFOLLOW)` 对符号链接（含悬空符号链接）的识别、`openAt` 将 `ELOOP`/`ENOTDIR` 映射为 `ErrBoundary`、`EACCES` 权限错误以及 `Stat`/`ReadFile` 的显式缺失错误均保持 fail-closed 不变。
- 在 `internal/snapshot/snapshot_test.go` 与 `internal/cli/scaffold_test.go` 中新增高并发 `.ket-stage-*` 抖动回归与符号链接/普通文件目标目录边界回归，并记录失败 worker 的 stdout/stderr 以便直接定位。
