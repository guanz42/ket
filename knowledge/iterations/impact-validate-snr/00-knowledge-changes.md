# 知识变更记录

## 可复用发现与回写

- **新增决策记录（已提交 `eb221c9654f8b98184111097e6c21443845f1b4d`）：**
  - `knowledge/decisions/ADR-005.md` + `ADR-005.meta.json`（`product` / `oral_recorded` / `accepted`，关联 `source_questions: ["Q-003"]`）：明确 `ket impact` 在 `self` 仓内对受管知识路径的归类边界（排除 `ket.json`、兼容子目录前缀、显式 `impact_rules` 优先、纯知识改动返回 `NO_CHANGES`、不绕过 `policy.ci.declaration_required_paths`），以及离线 `ket validate` / `ket context` 统一以 `governance_status: "UNVERIFIED"` 降噪同时保留受保护 PR 门禁前置 ADR 审查项。
- **更新能力规则（已提交 `eb221c9654f8b98184111097e6c21443845f1b4d`）：**
  - `knowledge/references/cross-repo-governance/rules.md` + `rules.meta.json`：更新 `impact-partial` 场景与「边界与异常」中的受管知识路径归类边界及来源引用（关联 Issue #1、`ADR-005`）；核对点 `verified_against` 已刷新至 `eb221c9654f8b98184111097e6c21443845f1b4d`。
  - `knowledge/references/knowledge-lifecycle/rules.md` + `rules.meta.json`：补充离线 `governance_status: "UNVERIFIED"` 降噪边界及来源引用（关联 `Q-003`、`ADR-005`）；核对点 `verified_against` 已刷新至 `eb221c9654f8b98184111097e6c21443845f1b4d`。
- **待决问题回写核对：**
  - `Q-003`（`answered`）`written_back_to` → `knowledge/decisions/ADR-005.md`、`knowledge/references/knowledge-lifecycle/rules.md#边界与异常`。

## 收尾评估（Closure）

- **处置方式（Disposition）：** `updated`（`status: "closed"`）
- **摘要与理由（Summary）：** 已按 `Q-003` 方案 A1 与评审确认结论完成 `ket impact` 受管知识路径单独归类（排除 `ket.json`、纯知识改动返回 `NO_CHANGES`、保留 `policy.ci` 门禁）及离线 `ket validate` / `ket context` 治理状态降噪（保留受保护 PR 前置 ADR 门禁），沉淀 `ADR-005` 并回写至 `cross-repo-governance` 与 `knowledge-lifecycle` 能力规则，全量 Go 测试与 KET 校验通过。
- **预期评审人：** `guanz42`（常规 Git PR 评审）
- **已提交回写证据（`closure.knowledge_refs`）：**
  - `eb221c9654f8b98184111097e6c21443845f1b4d` · `knowledge/decisions/ADR-005.md`
  - `eb221c9654f8b98184111097e6c21443845f1b4d` · `knowledge/references/cross-repo-governance/rules.md`
  - `eb221c9654f8b98184111097e6c21443845f1b4d` · `knowledge/references/knowledge-lifecycle/rules.md`
