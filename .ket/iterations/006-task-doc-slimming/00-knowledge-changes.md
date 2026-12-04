# 知识变更记录

> 收尾状态、处置方式（`closure.disposition`）、摘要与引用路径以 `iteration.json` 为唯一真相源；无需在此重复抄写 JSON 字段。

## 可复用发现与回写理由

- 瘦身 `skills/templates/task/{00-index.md,00-knowledge-changes.md}` 及本仓自举副本，确立「JSON 为结构化 SSOT、Markdown 仅记增量理由」分工，并新增只读 `ket task status <slug>` 提供实时任务看板。
- 在 4 份嵌入式 Skill 与自举副本中显式沉淀「Agent-Executed, Human-Decided」协作模式、ADR 克制原则及 Issue #3/#4 新能力指引。
- 按 ADR 克制原则，本次迭代未新增 ADR，仅将规则边界回写至 `knowledge-lifecycle` 与 `protocol-config` 能力规则。

## 遗留风险与后续跟进

- 无遗留阻塞项；已同步放宽 `ket.json` 的 `cli-task` 映射规则至 `internal/cli/task*.go` 以覆盖 `task_status.go`。
