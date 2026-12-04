# 知识变更记录

## 可复用发现与回写

- **新增决策记录（已提交 `3fe9fef091c4eacf015d7ee2eec8ce5a01a4a29f`）：**
  - `knowledge/decisions/ADR-004.md` + `ADR-004.meta.json`（`product` / `oral_recorded` / `accepted`，关联 `source_questions: ["Q-001", "Q-002"]`）：明确 KET 知识文档默认面向简体中文用户、CLI 协议与 `ket context` 标题保持英文，且不扩展 `ket.json` Schema v2。
- **更新能力规则与索引（已提交 `3fe9fef091c4eacf015d7ee2eec8ce5a01a4a29f`）：**
  - `knowledge/references/knowledge-lifecycle/rules.md` + `rules.meta.json` + `index.md`：补充默认中文知识文档生成边界（关联 `Q-001`、`ADR-004`）并统一中文化；核对点 `verified_against` 已刷新至 `3fe9fef091c4eacf015d7ee2eec8ce5a01a4a29f`。
  - `knowledge/references/protocol-config/rules.md` + `rules.meta.json` + `index.md`：补充默认中文模板与零 Schema 扩展边界（关联 `Q-002`、`ADR-004`）并统一中文化；核对点 `verified_against` 已刷新至 `3fe9fef091c4eacf015d7ee2eec8ce5a01a4a29f`。
  - `knowledge/references/cross-repo-governance/{index,rules}.md` + `rules.meta.json`、`knowledge/references/snapshot-storage/{index,rules}.md`、`knowledge/decisions/ADR-001~003.md`：同步本仓既有自举知识文档为简体中文，并刷新受测试改动触及的 `cross-repo-governance` 核对点至 `3fe9fef091c4eacf015d7ee2eec8ce5a01a4a29f`。
- **待决问题回写核对：**
  - `Q-001`（`answered`）`written_back_to` → `knowledge/decisions/ADR-004.md`、`knowledge/references/knowledge-lifecycle/rules.md#边界与异常`。
  - `Q-002`（`answered`）`written_back_to` → `knowledge/decisions/ADR-004.md`、`knowledge/references/protocol-config/rules.md#边界与异常`。

## 收尾评估（Closure）

- **处置方式（Disposition）：** `updated`（`status: "closed"`）
- **摘要与理由（Summary）：** 已按 `Q-001` 与 `Q-002` 确认结论完成面向中文用户的嵌入式 Skill、5 类模板、`ket task init` 脚手架及本仓自举知识文档中文化，沉淀 `ADR-004` 并回写至 `knowledge-lifecycle` 与 `protocol-config` 能力规则，全量 Go 测试与 KET 校验通过。
- **预期评审人：** `guanz42`（常规 Git PR 评审）
- **已提交回写证据（`closure.knowledge_refs`）：**
  - `3fe9fef091c4eacf015d7ee2eec8ce5a01a4a29f` · `knowledge/decisions/ADR-004.md`
  - `3fe9fef091c4eacf015d7ee2eec8ce5a01a4a29f` · `knowledge/references/knowledge-lifecycle/rules.md`
  - `3fe9fef091c4eacf015d7ee2eec8ce5a01a4a29f` · `knowledge/references/protocol-config/rules.md`
