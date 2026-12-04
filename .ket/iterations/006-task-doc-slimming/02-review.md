# 评审前检查报告 — 006-task-doc-slimming

## 1. 触发条件与范围（Triggers & Scope）

- **任务标识：** `006-task-doc-slimming`（Issue #5：精简任务工作区文档冗余并明确单一真相源分工）
- **来源引用：** https://github.com/guanz42/ket/issues/5
- **固定知识基线 SHA：** `06ea5fb778595466c6d8031ce7b83f87bc71ec28`
- **固定代码基线 SHA（`main`）：** `06ea5fb778595466c6d8031ce7b83f87bc71ec28`
- **受影响能力：** `knowledge-lifecycle`、`protocol-config`
- **受影响代码与文档路径：** `skills/templates/task/**`、`knowledge/templates/task/**`、`skills/{SKILL.md,{knowledge,development,review}/SKILL.md}`、本仓自举副本（`SKILL.md`、`{knowledge,development,review}/SKILL.md`）、`internal/cli/task.go`、`internal/cli/setup_v2_test.go`、`internal/cli/scaffold_test.go`（如新增 `ket task status` 或增强 `ket context` 纯文本，另涉 `internal/cli/cli.go`、`internal/cli/task_status.go` 或 `internal/cli/context_output.go`）
- **受影响数据契约 / 共享表：** 无（单仓 CLI 工具）
- **受影响仓库：** `main`
- **确定性 KET 检查结果（`2026-12-03`）：**
  - `ket doctor`：`KET READY | knowledge USABLE | governance UNVERIFIED`。
  - `ket context --task task-doc-slimming --format markdown`：`Discovery: COMPLETE`，`Known omissions: 0`，`Rule coverage: enabled (4/4 recorded rule(s))`，`Open questions: 0`，`Pending writebacks: 0`。
  - `ket validate --as-of 2026-12-03 --json`：`status: "completed"`，`0 errors, 0 warnings, 0 review_required`（13 项本地检查全 `PASS`）。
  - `ket stale --json`：`status: "completed"`，4 份能力规则全部 `NO_MAPPED_CHANGE`（自动锚定至 `06ea5fb778595466c6d8031ce7b83f87bc71ec28`）。
- **省略或未检索范围：** 无。

## 2. 已有权威依据（Existing Evidence）

- **权威规则（`recorded` + `written`）：**
  - `knowledge/references/knowledge-lifecycle/rules.md`：默认中文知识文档生成边界（`Q-001`、`ADR-004`）、受控脚手架与工作树模板优先边界（`Q-004`、`ADR-006`）、同提交任务收尾边界（`Q-005`、`ADR-007`）。
  - `knowledge/references/protocol-config/rules.md`：CLI 只读/受管写入边界（`ADR-002`、`ADR-006`）与中文模板零 Schema 扩展（`Q-002`、`ADR-004`）。
- **已采纳 ADR（`accepted`）：** `ADR-002`、`ADR-004`、`ADR-006`、`ADR-007`。
- **基线代码核对（Step 2 Spec-to-Baseline Audit）：**
  - `skills/templates/task/00-index.md:1-25`：当前包含 `Task slug`、`关联能力`、`待决问题`、`knowledge_base_sha`、`已提交的更新证据或收尾理由` 等多处与 `iteration.json` 重复的结构化元数据段落。
  - `skills/templates/task/00-knowledge-changes.md:1-13`：当前要求手工抄写 `Disposition`、`Summary`、`issue_ref`、`owner`、`target`、`question_ids` 等已由 `iteration.json.closure` 机读维护的字段。
  - `internal/cli/task.go:205-227`：`renderTaskIndexTemplate()` 针对当前模板的 `<task-slug>`、`example-task`、`example-capability`、需求与问题占位符执行替换；精简模板时须同步对齐渲染逻辑，保持对用户自定义工作树模板的向后兼容。
  - `internal/cli/setup_v2_test.go:379-380, 395-402`：回归测试断言 `00-index.md` 包含 `[知识变更记录](00-knowledge-changes.md)`、`## 需求与 Issue`、`## 关联能力与待决问题`，且 `00-knowledge-changes.md` 包含 `# 知识变更记录`、`## 可复用发现与回写`、`## 收尾评估（Closure）` 和 `closure`；精简模板后需同步更新这些骨架断言。
  - `internal/cli/context_output.go:14-29`：`ket context --task <slug>` 的默认非 Markdown / 非 JSON 纯文本输出当前仅打印 3 行摘要 + 裸 `items[]` 路径列表，尚未聚合 `iteration.json` 的任务进度、问题明细与收尾状态。
  - `skills/{knowledge,development,review}/SKILL.md`：尚未显式写入「Agent-Executed, Human-Decided」协作定位、JSON vs Markdown 的 SSOT 分工、ADR 克制沉淀标准，也尚未同步 Issue #3（`ket question init` / `ket adr init`、`ket task init` 快捷参数）与 Issue #4（同提交收尾与 `self` 仓 `verified_against` 自动锚定）的新能力指引。

## 3. 冲突、覆盖缺口与跨仓触点（Conflicts, Coverage Gaps & Cross-Repo Touchpoints）

- **P4 · 嵌入式模板与本仓自举副本同步一致性：**
  - 按 `AGENTS.md` 第 4 条，修改 `skills/` 下的嵌入式 Skill 或模板后，必须同步更新本仓自举副本（`SKILL.md`、`{knowledge,development,review}/SKILL.md`、`knowledge/templates/task/**`）并通过 `setup_v2_test.go` 与 `scaffold_test.go` 校验。
- **P4 · 自定义旧模板向后兼容：**
  - `internal/cli/task.go:205-227` 的占位符替换逻辑应继续安全兼容旧格式自定义工作树模板（例如用户早先用旧 `ket setup` 释放并修改的 `knowledge/templates/task/00-index.md`），同时优雅渲染精简后的新模板。

## 4. 待确认问题（Questions to Confirm）

### 4.1 既有未决问题

- 本任务无既有未决 `Q-ID`。

### 4.2 新增 `ai_draft` 待确认项

1. **`ai_draft` — 任务模板瘦身边界（`00-index.md` & `00-knowledge-changes.md`）：**
   - **触发条件：** 执行 `ket setup` 释放任务模板或 `ket task init` 创建任务工作区。
   - **基线证据：** `skills/templates/task/00-index.md:1-25`、`skills/templates/task/00-knowledge-changes.md:1-13`、`internal/cli/setup_v2_test.go:379-402`。
   - **待确认行为：**
     - **方案 A（推荐 — 明确 JSON SSOT，彻底去掉重复抄写字段）：** `iteration.json` / `.meta.json` 作为结构化字段唯一真相源；`00-index.md` 精简为「阶段链接导航 + 需求背景与范围补充 + 实现取舍笔记」；`00-knowledge-changes.md` 精简为「可复用发现与回写理由 + 遗留/风险说明」（不再重复抄写 `task_slug`、`knowledge_base_sha`、`disposition`、`deferred` 详细字段），并同步更新 `setup_v2_test.go` 与 `task.go`。
     - **方案 B：** 保留现有全部章节，仅加注释说明以 `iteration.json` 为准。

2. **`ai_draft` — 只读任务汇总视图形态：**
   - **触发条件：** 开发者或评审人在精简掉 Markdown 冗余抄写后，希望一眼查看任务状态、关联能力、开放/待回写 `Q-ID` 与收尾结论。
   - **基线证据：** `internal/cli/context_output.go:14-29`、`internal/cli/cli.go:175-187`。
   - **待确认行为：**
     - **方案 A（推荐 — 新增只读 `ket task status <slug>` 命令）：** 严格只读，直接从工作树 + `HEAD` 实时聚合 `iteration.json`、关联 `Q-ID` 状态/owner/due/回写目标、关联能力规则与收尾摘要，支持人类可读一屏看板和 `--json` 结构化载荷，不污染 `ket context` 的 Agent 上下文组装职责。
     - **方案 B（仅增强 `ket context --task <slug>` 默认纯文本输出，不新增子命令）：** 保持命令集合不变。
     - **方案 C（暂不新增只读汇总视图）：** 本迭代仅做模板瘦身与 Skill 指引更新。

3. **`ai_draft` — 嵌入式 Skill 同步更新范围：**
   - **触发条件：** 更新 `skills/{SKILL.md,{knowledge,development,review}/SKILL.md}` 及本仓自举副本。
   - **基线证据：** `skills/knowledge/SKILL.md`、`skills/development/SKILL.md`、`skills/review/SKILL.md`、`AGENTS.md`。
   - **待确认行为：** 确认在明确「Agent-Executed, Human-Decided」定位、SSOT 分工与 ADR 克制沉淀原则的同时，一并把 Issue #3（`ket task init` 快捷参数、`ket question init` / `ket adr init`）与 Issue #4（同提交收尾、`self` 仓 `verified_against` 自动锚定）的新实践同步进 3 份 Skill 与本仓副本。

## 5. 参与人、责任人与截止日期（Required Participants, Owners & Due Dates）

- **需参与确认人：** `guanz42`（`knowledge-lifecycle` & `protocol-config` owner）
- **待决项排期：** 以上 3 项 `ai_draft` 边界确认（owner `guanz42`，due `2026-12-10`）。
