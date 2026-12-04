# 设计方案 — 001-zh-cn-knowledge-docs

## 1. 已确认范围与决策（来源：`Q-001`、`Q-002`）

1. **产物中文化边界（`Q-001` 确认）：**
   - **嵌入式 Skill（`skills/**`）：** 全面改为简体中文，并显式约束 Coding Agent 在生成或维护知识对象（能力规则、待决问题、ADR、数据契约、任务笔记）与评审前报告时默认使用简体中文；同时保留协议字段名、JSON 枚举值（如 `recorded`、`written`、`oral_recorded`、`code_derived`、`ai_draft`、`open`/`answered`/`dropped`）、命令名、路径与代码标识符。
   - **5 类对象模板（`skills/templates/**`）：** Markdown 正文模板全部改为简体中文，严格对齐 `docs/spec-v2.md`「五类模板的正文骨架」；JSON 元数据模板中仅中文化面向人类阅读的示例描述字段（`summary`、`note`、`interim_assumption`、`description`、`change_rules`、`title`），所有 Schema 键名、枚举值与正则 ID（如 `example-capability`、`Q-000`、`ADR-001`、`contract-id`、`example-task`）保持合规。
   - **`ket task init` 任务脚手架（`internal/cli/task.go`）：** 将 `taskFiles()` 默认生成的 `00-index.md`、`00-knowledge-changes.md` 改为简洁中文骨架，与 `skills/templates/task/` 风格保持一致（保留相对链接 `[知识变更记录](00-knowledge-changes.md)` 和各 stage 文件生成逻辑）。
   - **本仓自举副本与既有知识文档同步：** 同步更新根 `SKILL.md`、`knowledge/SKILL.md`、`development/SKILL.md`、`review/SKILL.md`、`knowledge/templates/**`，并将本仓既有 4 份能力 `index.md` / `rules.md` 与 `ADR-001~003.md` 统一改为中文（保持 `.meta.json` 结构与场景 ID 不变）。
   - **保持英文不变：** `ket context --format markdown` 的协议标题与摘要、CLI 诊断码/诊断消息、JSON Envelope 与 Schema 键名/枚举保持英文，确保下游自动化与协议解析兼容。
2. **零 Schema 扩展（`Q-002` 确认）：**
   - 不修改 `schemas/v2/config.schema.json`，不新增 `ket.json` 语言字段或 `--lang` CLI 参数。
   - 需要英文或其他语言模板的项目继续通过 `ket setup` 既有自定义模板复用机制（预置 `knowledge/templates/**` 后 `setup` 标记 `reuse` 且不覆盖）满足。

## 2. 关键实现细节与兼容性检查

- `internal/cli/setup.go` 中 `checkSetupNavigation()` 依赖 `skills/SKILL.md` 中的 `{{project}}` 占位符，中文化后的 `skills/SKILL.md` 必须保留 `# KET — {{project}}` 与 `{{version}}` 占位符。
- `internal/cli/task.go` 中 `taskFiles()` 生成的 `00-index.md` 和 `00-knowledge-changes.md` 必须保留合法相对 Markdown 链接并通过所有任务初始化、隔离与链接校验测试。
- `internal/cli/setup_v2_test.go` 与 `internal/cli/gap_discovery_regression_test.go` 需同步更新断言：既验证原有的协议关键字、P1–P4 探针、Evidence Gate 和 Schema 校验，也新增中文模板/Skill/`task init` 生成验证。
- 完成后同步新增 `ADR-004` 记录「面向中文用户的默认知识文档语言策略与协议边界」，并将 `Q-001`/`Q-002` 回写至 `ADR-004` 与 `knowledge-lifecycle` / `protocol-config` 能力规则。
