# 设计方案 — 003-context-worktree-questions

## 1. 已确认决策与范围（来源：Issue #2 与 `guanz42` 2026-12-03 评审确认）

1. **激活条件与纯提交回放语义保护：**
   - 仅当 `s.draft != nil`（即默认模式 `ket context --task <slug>` 或显式 `--knowledge-rev <SHA> --include-worktree`）时，允许加载当前任务 `related_questions` 引用的工作树 `Q-ID`。
   - 显式 `--knowledge-rev <SHA>`（不带 `--include-worktree`）时 `s.draft == nil`，保持纯不可变提交回放语义，绝不读取工作树 `Q-ID`。
   - 严格限定于当前任务 `related_questions` 显式引用的 ID（按 ID 定向读取 `<questions_directory>/<Q-ID>.meta.json`），不扫描工作树中未关联的其他 `Q-ID`（如其他迭代草稿 `Q-005`），保持跨任务与未关联工作树草稿严格隔离。

2. **工作树实质变更判定与单条替代策略（方案 A）：**
   - 若某 `related_questions` 引用的 `Q-ID` 在固定提交（`s.fixed`）中不存在、但在工作树中存在，直接激活工作树版本（`overrides_snapshot: false`）。
   - 若该 `Q-ID` 在固定提交中已存在，对比固定提交与工作树的 `.meta.json` 与 `.md` 内容 SHA-256（及路径）：
     - 两者完全一致（未改动）：继续使用 `s.fixed`（`git_tree`、`Evidence: VERIFIED`），避免把未修改的已提交问题误标为 `task_worktree`。
     - 任一文件发生变化（如录入答复、更新状态/假设或修改正文）：激活工作树版本并采用**单条替代**（`source_kind: "task_worktree"`、`verification_scope: "worktree"`、`evidence_status: "UNVERIFIED"`、`content_sha256`、`overrides_snapshot: true`、`revision: null`）；`rule_scenario_question`、`capability_question` 及当前任务文档中的相对 Markdown 链接（如 `00-index.md` 指向 `../../questions/Q-NNN.md`）均复用同一工作树条目，不再额外入队旧的 `git_tree` 版本。
   - 当任一工作树 `Q-ID` 被激活时，确保 `snapshot_consistency` 标记为 `"best_effort"`。

3. **权威资格隔离（Fail-Safe 不变量）：**
   - 工作树 `Q-ID` 存放在独立的 `draftQuestionsByID` / `draftQuestionsByPath` 映射中，绝不写入 `s.questionsByID`。
   - 固定提交中 `accepted` 口头产品 ADR 的 `lacksOralEvidence(s.questionsByID)` 与规则/ADR 的 `recording_source` 仅读取固定提交 `s.questionsByID`，防止未提交草稿答复意外抬升固定提交 ADR 的 `AUTHORITATIVE` 资格。

4. **`eligibility` 分区与首屏 `Summary` 标注（方案 A + 第 3 项推荐）：**
   - 工作树 `Q-ID` 保持 `eligibility: "CANDIDATE"`，并按工作树元数据计算 `eligibility_reason`（`open_question`、`answered_pending_writeback`、`answered_written_back`、`dropped_question`）；默认仅在首屏 `Summary` 与 `Candidate references` 头部展示，传入 `--include-candidates` 时展开 `.md` 正文。
   - 在 `summaryOpenQuestion` 与 `summaryWritebackItem` 新增可选字段 `source_kind`（`json:"source_kind,omitempty"`，仅工作树问题输出 `"task_worktree"`，固定提交省略以保持向后兼容）。
   - Markdown 首屏 `Summary` 中，工作树问题行附加 `[worktree]` 标签（如 `Q-006 [direct] [worktree] (...)`、`Q-006 (...) owner=... [worktree] ...`）。

5. **异常与畸形工作树元数据（Fail-Loud）：**
   - 若工作树 `Q-NNN.meta.json` Schema 非法或 `question_id`/`document` 与文件名不匹配，发出 `KET_SCHEMA_INVALID` / `KET_QUESTION_INVALID`（`ERROR`，导致 `discovery_status: "LIMITED"`），不再叠加误导性的 `missing_question`。
   - 若工作树 `Q-NNN.meta.json` 合法但配对 `Q-NNN.md` 缺失，由 `selectItem()` 的 `Stat()` 正常发出 `KET_LINK_BROKEN` 并置 `discovery_status: "LIMITED"`，不将其写入 `selectedQuestions`。

## 2. 修改文件清单与测试计划

- **代码改动：**
  - `internal/cli/context.go`：
    - `contextSelection` 新增 `draftQuestionsByID`、`draftQuestionsByPath`、`questionSourceByID`。
    - 新增 `loadDraftTaskQuestions(directIDs []string) map[string]bool` 与 `sameQuestionSnapshot(...)`，定向读取并比对工作树 `Q-ID`。
    - 更新 `seedRelated()`：按 `draftQuestionsByID` 优先、单条替代语义入队 `task_question` / `rule_scenario_question` / `capability_question`，并在 `taskContext()` 与 `expand()` 中将指向已激活工作树 `Q-ID` 的链接重定向至 `s.draft`。
    - 更新 `selectItem()`、`classifyEligibility()` 与 `buildSummary()`：按 `source` 读取对应问题映射并填充 `source_kind`。
  - `internal/cli/context_output.go`：
    - `markdownHeader()` 为工作树来源的 `Open questions` 与 `Pending writebacks` 附加 `[worktree]` 标签。
- **回归测试（`internal/cli/context_v2_test.go`）：**
  1. 默认模式读取当前任务 `related_questions` 引用的新建未提交 `Q-ID`（含 `00-index.md` 链接该 `Q-ID`）：`Discovery: COMPLETE`、0 `KET_EVIDENCE_INCOMPLETE` / `KET_LINK_BROKEN`、`open_question_count` 与 `design_converged: false` 准确、带 `task_worktree` / `worktree` / `UNVERIFIED` / `content_sha256` / `overrides_snapshot: false` / `[worktree]` 标注，且 `--include-candidates` 才展开正文。
  2. 工作树更新已提交 `Q-ID` 为 `answered`（待回写，且同时命中 `capability_question` / `rule_scenario_question`）：单条替代（`overrides_snapshot: true`，无旧 `git_tree` 重复条）、`open_question_count` 减少、`pending_writeback_count` 增加、Markdown 显示 `[worktree]`；且不抬升固定提交中缺少口头证据的 `accepted` 口头产品 ADR 资格。
  3. 已提交 `Q-ID` 在工作树中未改动时，保持 `git_tree` / `VERIFIED` 且摘要不输出 `source_kind` 或 `[worktree]`。
  4. 同能力下未被当前任务 `related_questions` 引用的其他未提交工作树 `Q-ID`（以及其他任务的未提交 `Q-ID`）严格隔离不泄漏。
  5. 显式 `--knowledge-rev <SHA>`（不带 `--include-worktree`）纯提交回放不泄漏工作树新建/修改的 `Q-ID`；追加 `--include-worktree` 后正确叠加工作树 `Q-ID` 且 `snapshot_consistency: "best_effort"`。
- **知识回写计划：**
  - 更新 `knowledge/references/knowledge-lifecycle/rules.md` 与 `rules.meta.json`（更新 `task-draft-default`、`task-draft-pinned-worktree` 场景与「边界与异常」中的工作树 `Q-ID` 叠加与隔离规范）。
  - 更新 `knowledge/iterations/context-worktree-questions/00-index.md` 与 `00-knowledge-changes.md`。
