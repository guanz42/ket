# 设计方案 — 006-task-doc-slimming（Issue #5）

## 1. 已拍板决策摘要（`2026-12-03`）

- **`ai_draft` 1 → 方案 A：** 明确 `iteration.json` 及各 `.meta.json` 为结构化状态与关联列表的唯一真相源（SSOT）；瘦身 `skills/templates/task/00-index.md` 与 `00-knowledge-changes.md` 及本仓自举副本，去掉重复抄写的元数据字段，仅保留阶段链接导航、增量背景/范围补充、实现取舍及回写理由。
- **`ai_draft` 2 → 方案 A：** 新增严格只读的 `ket task status <slug>` 命令，实时聚合 `iteration.json`、关联 `Q-ID` 状态/owner/due/回写目标、关联能力规则覆盖与收尾摘要，提供人类可读一屏看板与 `--json` 结构化输出，不污染 `ket context`。
- **`ai_draft` 3 → 方案 A：** 同步更新 3 份嵌入式 Skill（`skills/{SKILL.md,{knowledge,development,review}/SKILL.md}`）及本仓自举副本，明确「Agent-Executed, Human-Decided」定位、SSOT 分工、ADR 克制沉淀原则，并纳入 Issue #3（`task init` 快捷参数、`question/adr init`）与 Issue #4（同提交收尾、`self` 仓 `verified_against` 自动锚定）的新工作流。

## 2. 模板瘦身与 Skill 同步

1. **`skills/templates/task/00-index.md`（同步至 `knowledge/templates/task/00-index.md`）：**
   - 保留 `# <task-slug>`、`[知识变更记录](00-knowledge-changes.md)` 与简短 SSOT 说明（结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源，运行 `ket task status <task-slug>` 实时查看汇总）；
   - 仅保留 2 个增量章节：`## 背景与范围补充`、`## 实现取舍与上下文笔记`。
2. **`skills/templates/task/00-knowledge-changes.md`（同步至 `knowledge/templates/task/00-knowledge-changes.md`）：**
   - 保留 `# 知识变更记录` 与 SSOT 说明（收尾处置方式 `closure.disposition` / `summary` / `knowledge_refs` / `deferred` 以 `iteration.json` 为唯一真相源）；
   - 仅保留 2 个增量章节：`## 可复用发现与回写理由`、`## 遗留风险与后续跟进`。
3. **`internal/cli/task.go`（`renderTaskIndexTemplate`）：**
   - 替换 `<task-slug>`、`example-task`、`example-capability` 等占位符（继续向后兼容用户已自定义的旧版工作树模板，同时干净渲染精简新版模板）。
4. **嵌入式 Skill 与自举副本：**
   - `skills/SKILL.md`、`skills/knowledge/SKILL.md`、`skills/development/SKILL.md`、`skills/review/SKILL.md` 及仓库根对应副本同步：
     - 显式声明「Agent-Executed, Human-Decided」一等协作模式；
     - 显式声明 JSON SSOT 与 Markdown 增量笔记分工；
     - 明确 ADR 克制沉淀原则（仅记录跨迭代不可逆、高争议或修改协议/治理边界的决策）；
     - 更新 `ket task init` 快捷参数、`ket task status`、`ket question init` / `ket adr init` 与同提交收尾/`self` 仓 `verified_against` 指南。

## 3. 只读命令 `ket task status <slug>`（`internal/cli/task_status.go`, `internal/cli/cli.go`）

- 严格只读（符合 `ADR-002`、`protocol-config/rules.md` `read-only-valid` 场景）。
- 命令行：`ket task status SLUG [--knowledge-rev SHA] [--as-of YYYY-MM-DD] [--json]`
  - 读取任务 `iteration.json`（默认优先工作树，不存在回退 `HEAD`；传 `--knowledge-rev` 时纯固定提交回放，不读工作树）。
  - 汇总输出：
    - 任务基础信息：`task_slug`, `title`, `status`, `owner`, `source_type`, `source`, `stages`, `knowledge_base_sha`, `repositories`, `source_kind`（`task_worktree` / `git_tree`）；
    - 关联能力（`related_capabilities`）与规则状态（已记录/草稿、覆盖检查启用情况、`verified_against` 数量）；
    - 关联契约（`related_contracts`）存在性；
    - 关联问题（`related_questions`）逐条实时状态（`open` / `answered` / `dropped`、`source_kind`、`owner`、`due`、是否超期、待回写 `pending_writeback`、`written_back_to`）；
    - 收尾摘要（`closure`）及下一步推荐命令（`next_steps`）。
  - 纯文本输出遵循 `ADR-004` 英文协议风格，一屏可读。

## 4. 回归测试与知识回写

- 更新 `internal/cli/setup_v2_test.go`（适配瘦身后的任务模板骨架断言，并新增 Skill 关键原则回归断言）；
- 在 `internal/cli/scaffold_test.go` 中新增 `TestTaskStatusReadOnlySummary`（覆盖进行中含工作树 `Q-ID`/待回写/超期、已关闭任务、固定 `--knowledge-rev` 回放、不存在任务退 `1`）；
- 回写至 `knowledge/references/knowledge-lifecycle/rules.md` 与 `knowledge/references/protocol-config/rules.md`（遵循 ADR 克制原则，不额外新增 ADR）。
