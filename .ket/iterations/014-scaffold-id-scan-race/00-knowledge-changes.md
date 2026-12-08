# 知识变更记录

> 收尾状态、处置方式（`closure.disposition`）、摘要与引用路径以 `iteration.json` 为唯一真相源；无需在此重复抄写 JSON 字段。

## 可复用发现与回写理由

- 本次修复使 `WorktreeReader.list` 符合既有 best-effort 工作树读取与 `ADR-006` 并发编号分配契约，未变更协议字段、退出码或能力规则边界，因此按 `no_update_needed` 收尾，保持长期知识文档克制。

## 遗留风险与后续跟进

- `PublishFilePair` 两文件间崩溃残留与 `ADR-006` 表述差异仍由 `Q-006` 与 Issue #8 独立跟踪；本修复提交后可按原流程重新执行阶段 2.1 工程验收复核。
