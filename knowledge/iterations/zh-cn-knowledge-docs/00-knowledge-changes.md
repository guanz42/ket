# 知识变更记录

## 可复用发现与回写

- **新增决策记录：**
  - `knowledge/decisions/ADR-004.md` + `ADR-004.meta.json`（`product` / `oral_recorded` / `accepted`，关联 `source_questions: ["Q-001", "Q-002"]`）：明确 KET 知识文档默认面向简体中文用户、CLI 协议与 `ket context` 标题保持英文，且不扩展 `ket.json` Schema v2。
- **更新能力规则与索引：**
  - `knowledge/references/knowledge-lifecycle/rules.md` + `rules.meta.json` + `index.md`：补充默认中文知识文档生成边界（关联 `Q-001`、`ADR-004`）并统一中文化。
  - `knowledge/references/protocol-config/rules.md` + `rules.meta.json` + `index.md`：补充默认中文模板与零 Schema 扩展边界（关联 `Q-002`、`ADR-004`）并统一中文化。
  - `knowledge/references/snapshot-storage/{index,rules}.md`、`knowledge/references/cross-repo-governance/{index,rules}.md`、`knowledge/decisions/ADR-001~003.md`：同步本仓既有自举知识文档为简体中文。
- **待决问题回写核对：**
  - `Q-001`（`answered`）`written_back_to` → `knowledge/decisions/ADR-004.md`、`knowledge/references/knowledge-lifecycle/rules.md#边界与异常`。
  - `Q-002`（`answered`）`written_back_to` → `knowledge/decisions/ADR-004.md`、`knowledge/references/protocol-config/rules.md#边界与异常`。

## 收尾评估（Closure）

- **当前状态：** `in_progress`（待 Git 提交生成不可变提交 SHA 后，即可在 `iteration.json` 将 `status` 改为 `"closed"`、`closure.disposition` 设为 `"updated"`，并在 `closure.knowledge_refs` 填入对应提交 SHA 与上述 3 个回写路径）。
- **预期评审人：** `guanz42`（常规 Git PR 评审）
- **待提交后建议补充的 `closure.knowledge_refs` 路径：**
  - `knowledge/decisions/ADR-004.md`
  - `knowledge/references/knowledge-lifecycle/rules.md`
  - `knowledge/references/protocol-config/rules.md`
