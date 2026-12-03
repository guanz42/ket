# 知识变更记录

## 可复用发现与回写

- **新增决策记录：**
  - `knowledge/decisions/ADR-005.md` + `ADR-005.meta.json`（`product` / `oral_recorded` / `accepted`，关联 `source_questions: ["Q-003"]`）：明确 `ket impact` 在 `self` 仓内对受管知识路径的归类边界（排除 `ket.json`、兼容子目录前缀、显式 `impact_rules` 优先、纯知识改动返回 `NO_CHANGES`、不绕过 `policy.ci.declaration_required_paths`），以及离线 `ket validate` / `ket context` 统一以 `governance_status: "UNVERIFIED"` 降噪同时保留受保护 PR 门禁前置 ADR 审查项。
- **更新能力规则：**
  - `knowledge/references/cross-repo-governance/rules.md` + `rules.meta.json`：更新 `impact-partial` 场景与「边界与异常」中的受管知识路径归类边界及来源引用（关联 Issue #1、`ADR-005`）。
  - `knowledge/references/knowledge-lifecycle/rules.md` + `rules.meta.json`：补充离线 `governance_status: "UNVERIFIED"` 降噪边界及来源引用（关联 `Q-003`、`ADR-005`）。
- **待决问题回写核对：**
  - `Q-003`（`answered`）`written_back_to` → `knowledge/decisions/ADR-005.md`、`knowledge/references/knowledge-lifecycle/rules.md#边界与异常`。

## 收尾评估（Closure）

- **当前状态：** `in_progress`（待代码与知识回写 Commit 1 合入/提交后，按两步提交流程在 Commit 2 填写精确提交 SHA 到 `iteration.json` 的 `closure.knowledge_refs` 并刷新 `cross-repo-governance` 与 `knowledge-lifecycle` 规则的 `verified_against` 核对点后置为 `closed` / `updated`）。
- **预期处置方式：** `updated`
- **预期评审人：** `guanz42`（常规 Git PR 评审）
