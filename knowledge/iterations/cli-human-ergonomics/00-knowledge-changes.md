# 知识变更记录

> 收尾状态、处置方式（`closure.disposition`）、摘要与引用路径以 `iteration.json` 为唯一真相源；无需在此重复抄写 JSON 字段。

## 可复用发现与回写理由

- 将日常工作流高频摩擦收敛为安全智能默认值：`ket impact --worktree` 省略 `--base` 自动默认 `HEAD`（透明记录 `base_requested_revision` 与 `base_revision_source`）；`ket validate --scope worktree` 省略 `--as-of` 默认本地当天日期，同时严格保持 `--scope baseline` 无墙钟确定性 `NOT_RUN`。
- 遵循 `ADR-004` 英文协议边界与既有首行断言兼容，增强 `validate` / `impact` / `stale` 非 `--json` 分组输出与 `Next steps`，并同步更新 `docs/quick-start.md` 与 `docs/agent-integration.md`。
- 按 ADR 克制原则，本次迭代未新增 ADR，直接回写至 `protocol-config`、`knowledge-lifecycle` 与 `cross-repo-governance` 能力规则。

## 遗留风险与后续跟进

- 无遗留阻塞项。
