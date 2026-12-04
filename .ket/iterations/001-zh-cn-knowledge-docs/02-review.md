# 评审前检查报告 — 001-zh-cn-knowledge-docs

## 1. 触发条件与范围（Triggers & Scope）

- **任务标识：** `001-zh-cn-knowledge-docs`（生成知识文档主要面向中文用户）
- **固定知识基线 SHA：** `74fa1c9fe8e5cb7505b3b3b95e9ba66e34ec8be7`
- **固定代码基线 SHA（`main`）：** `74fa1c9fe8e5cb7505b3b3b95e9ba66e34ec8be7`
- **受影响能力：** `knowledge-lifecycle`（嵌入式 Skill、5 类对象模板、`ket task init`）、`protocol-config`（`ket setup`、`ket.json` Schema 边界）
- **受影响数据契约 / 共享表：** 无（单仓 CLI 工具，无数据库共享表）
- **受影响仓库：** `main`
- **Context Readiness 与 Discovery 说明：**
  - `ket context --task zh-cn-knowledge-docs --format markdown` 返回 `Discovery: LIMITED`（原因：`Q-001` 与 `Q-002` 为当前工作树新建待决问题，尚未提交到 `HEAD`）；`Rule coverage: enabled (4/4 recorded rule(s))`。
  - `ket validate --task zh-cn-knowledge-docs --as-of 2026-12-03 --json` 返回 `0 errors, 0 warnings, 3 review_required`（3 项均为离线常态 `KET_GOVERNANCE_UNVERIFIED`）。

## 2. 已有权威依据（Existing Evidence）

- **权威规则（`recorded` + `written`）：**
  - `knowledge/references/protocol-config/rules.md`（来源：`docs/spec-v2.md`、`internal/cli/setup.go`）：`ket setup` 幂等且不覆盖已存在的自定义模板；`ket.json` 与五类元数据采用严格 Draft 2020-12 Schema（`additionalProperties: false`）；仅 `setup`、`task init`、`repo bind/unbind` 写入受管文件。
  - `knowledge/references/knowledge-lifecycle/rules.md`（来源：`docs/spec-v2.md`、`internal/cli/context.go`）：`recorded` 规则必须区分 `written`/`oral_recorded` 与 `draft`/`code_derived`/`ai_draft`；`ket context` 按 `AUTHORITATIVE` / `TASK_ONLY` / `CANDIDATE` / `HISTORICAL` 分区。
- **已采纳 ADR（`accepted` + `written`）：**
  - `ADR-001`：仅支持 `schema_version: 2`。
  - `ADR-002`：本地离线快照与最小 CLI 写入边界，不自动提交。
  - `ADR-003`：Fail-loud 评审前缺口发现、`--runtime-only` 扫描与 `review/SKILL.md` P1–P4 探针及 Evidence Gate。
- **基线代码核对（Step 2 Spec-to-Baseline Audit）：**
  - `docs/spec-v2.md:163-171` 已用中文定义「五类模板的正文骨架」。
  - `skills/SKILL.md`、`skills/{knowledge,development,review}/SKILL.md` 与 `skills/templates/**` 当前均为英文。
  - `internal/cli/setup.go:174-190`（`checkSetupNavigation`）通过 `{{project}}` 占位符前后文本比对识别冲突，修改 `skills/SKILL.md` 时只需保留 `{{project}}` 与 `{{version}}` 占位符即可兼容（已核对安全）。
  - `internal/cli/task.go:188-204`（`taskFiles`）硬编码生成英文 `00-index.md`（`[Knowledge changes](00-knowledge-changes.md)`）和 `00-knowledge-changes.md`（`# Knowledge changes\n\nRecord reusable findings...`）。
  - `internal/cli/setup_v2_test.go:81-171`、`internal/cli/gap_discovery_regression_test.go:355-393` 对嵌入式 Skill 和模板文案存在关键词断言；`internal/cli/context_v2_test.go:549` 断言 `ket context --format markdown` 包含 `\n## Eligible project knowledge`。
  - `AGENTS.md` 约束 4 明确要求修改 `skills/` 后同步核对本仓自举副本（`SKILL.md`、`knowledge/SKILL.md`、`development/SKILL.md`、`review/SKILL.md`、`knowledge/templates/`）。

## 3. 冲突、覆盖缺口与跨仓触点（Conflicts, Coverage Gaps & Cross-Repo Touchpoints）

- **现状冲突：** `README.md`、`docs/spec-v2.md`、`docs/quick-start.md`、`docs/user-manual.md`、`AGENTS.md` 已全面面向中文用户，但 KET 实际生成的知识模板、任务脚手架及指导 Coding Agent 生成文档的 4 份嵌入式 Skill 仍为全英文，导致中文项目初始化和 Agent 撰写知识文档时默认产出英文文档。
- **受保护路径提示：** `ket.json` 将 `schemas/v2/**` 列入 `policy.ci.declaration_required_paths`；若引入语言配置项将触及 `schemas/v2/config.schema.json`，否则零 Schema 变更。
- **对称路径一致性（P4 核对）：** 若调整 `skills/templates/task/00-index.md` 与 `00-knowledge-changes.md`，须与 `internal/cli/task.go` 的 `taskFiles()` 生成结果保持一致，并同步更新本仓自举副本与 `setup_v2_test.go` / `gap_discovery_regression_test.go` 测试断言。

## 4. 待确认问题（Questions to Confirm）

- **`Q-001`（`open`，`ai_draft` 提出）：** 面向中文用户的知识文档生成覆盖范围。
  - **触发条件：** 涉及嵌入式 Skill + 5 类模板、`ket task init`、本仓既有英文自举规则/ADR、以及 `ket context --format markdown` 四层产物。
  - **基线依据：** `skills/**`、`internal/cli/task.go:188-191`、`internal/cli/context_output.go:148-264`、`knowledge/references/*/rules.md`、`knowledge/decisions/ADR-001~003.md`。
  - **待确认行为：** 确认是否采用「全量生成侧 + 本仓自举知识同步中文化，CLI 协议输出保持英文」，还是仅改生成侧或连同 `ket context` 输出一并中文化。
- **`Q-002`（`open`，`ai_draft` 提出）：** 是否需要可配置语言开关（`ket.json` / `--lang`）还是默认面向中文。
  - **触发条件：** `schemas/v2/config.schema.json` 严格禁止未知字段且属 `declaration_required_paths`。
  - **基线依据：** `schemas/v2/config.schema.json:6`、`internal/cli/setup.go:109-123`（已存在自定义模板自动 `reuse` 机制）。
  - **待确认行为：** 确认是「中文优先默认、不改 Schema/CLI 参数」，还是新增语言配置项与双语模板。

## 5. 参与人、责任人与截止日期（Required Participants, Owners & Due Dates）

- **需参与确认人：** `guanz42`（`knowledge-lifecycle` 与 `protocol-config` owner）
- **待决项排期：**
  - `Q-001`：owner `guanz42`，due `2026-12-10`
  - `Q-002`：owner `guanz42`，due `2026-12-10`
