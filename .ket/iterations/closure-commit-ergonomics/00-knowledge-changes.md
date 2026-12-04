# 知识变更记录

## 可复用发现与回写

- 新增 [ADR-007.md](../../decisions/ADR-007.md)（+ `ADR-007.meta.json`）：记录向后兼容扩展 `schema_version: 2`，支持同提交任务收尾（省略 `closure.knowledge_refs[].knowledge_revision`）与 `location: "self"` 仓 `verified_against[].revision` 动态锚定（含浅克隆 `shallow_history` 降级与 `external` 仓强校验）。
- 更新 [knowledge-lifecycle/rules.md](../../references/knowledge-lifecycle/rules.md)（+ `rules.meta.json`）：补充同提交任务收尾与 Squash/Rebase 兼容边界，并升级 `verified_against` 为本仓自动锚定模式。
- 更新 [cross-repo-governance/rules.md](../../references/cross-repo-governance/rules.md)（+ `rules.meta.json`）：补充自托管仓 `verified_against` 自动锚定与 `shallow_history` 降级边界，并升级 `verified_against` 为本仓自动锚定模式。
- 同步将本次修改涉及的 [protocol-config/rules.meta.json](../../references/protocol-config/rules.meta.json) 与 [snapshot-storage/rules.meta.json](../../references/snapshot-storage/rules.meta.json) 的 `verified_against` 更新为本仓自动锚定模式。
- 更新 [Q-005.md](../../questions/Q-005.md)（+ `Q-005.meta.json`）：录入 `guanz42` 确认答复及 `written_back_to`。

## 受保护路径变更声明提示（`policy.ci.declaration_required_paths`）

- 本迭代修改了受保护路径 `schemas/v2/iteration.schema.json` 与 `schemas/v2/common.schema.json`：
  - **变更分类：** `compatible_contract`（向后兼容放宽可选字段，不破坏任何既有 v2 载荷与历史 SHA 校验）
  - **关联决策与问题：** `ADR-007`、`Q-005`
  - **PR 合并门禁说明：** 若通过受保护 PR 工作流合并，按 `schemas/v2/change-declaration.schema.json` 附上 `change_class: "compatible_contract"` 与 `knowledge_refs: ["knowledge/decisions/ADR-007.md"]` 即可通过门禁。

## 收尾评估（Closure）

- **处置方式（Disposition）：** `updated`（采用本次落地的同提交收尾引用，无需第二笔提交）
- **摘要与理由（Summary）：** 已按 `Q-005` 方案 B + B1 + V1 完成 Schema 扩展、同提交 `closure` 校验、`self` 仓 `verified_against` 动态锚定与浅克隆安全降级、回归测试及知识回写。
- **预期评审人：** `guanz42`
