# 评审前检查报告 — 003-context-worktree-questions

## 1. 触发条件与范围（Triggers & Scope）

- **任务标识：** `context-worktree-questions`（Issue #2：`ket context --task` 默认支持读取当前任务工作树新建的 `Q-ID`）
- **来源引用：** https://github.com/guanz42/ket/issues/2
- **固定知识基线 SHA：** `0d6e66120fa7f692b6fad7dcacfe86113845c301`
- **固定代码基线 SHA（`main`）：** `0d6e66120fa7f692b6fad7dcacfe86113845c301`
- **受影响能力：** `knowledge-lifecycle`（`internal/cli/context.go`、`internal/cli/context_output.go`、`internal/cli/context_v2_test.go`）
- **受影响数据契约 / 共享表：** 无（单仓 CLI 工具，无数据库共享表）
- **受影响仓库：** `main`
- **确定性 KET 检查结果（`2026-12-03`）：**
  - `ket doctor`：`KET READY | knowledge USABLE | governance UNVERIFIED`。
  - `ket context --task context-worktree-questions --format markdown`：`Discovery: COMPLETE`，`Known omissions: 0`，`Rule coverage: enabled (3/3 recorded rule(s))`，`Open questions: 0`，`Pending writebacks: 0`；`Readiness notices` 提示无关联数据契约（单仓 CLI 正常）。
  - `ket validate --task context-worktree-questions --as-of 2026-12-03 --json`：`status: "completed"`，`0 errors, 0 warnings, 0 review_required`（`governance_status: "UNVERIFIED"`，13 项本地检查全部 `PASS`）。
  - `ket impact --base HEAD --worktree --json`：`status: "completed"`，`mapping_coverage: "NO_CHANGES"`，`unmapped_files: []`，当前工作树 7 个未提交知识文件（本任务 3 个 + 预登记的 Issue #3/#4 问题 `Q-004`、`Q-005` 共 4 个）均正确归入 `knowledge_files`。
  - `ket stale --json`：`status: "completed"`，4 份能力规则均为 `NO_MAPPED_CHANGE`（0 条过期候选）。
- **省略或未检索范围：** 无（单仓本地基线完整可读）。

## 2. 已有权威依据（Existing Evidence）

- **权威规则（`recorded` + `written`）：**
  - `knowledge/references/knowledge-lifecycle/rules.md`（来源：`docs/spec-v2.md`、`docs/agent-integration.md`、`Q-001`、`Q-003`）：
    - `task-draft-default`：默认 `ket context --task <slug>` 将长期知识固定在 `HEAD`，并仅将当前任务的工作树草案载入上下文；其他任务的工作树草案严格隔离。
    - `task-draft-pinned-only`：显式 `--knowledge-rev <full-SHA>` 仅回放该不可变提交，不包含任何工作树草案，支持可复现评审回放。
    - `task-draft-pinned-worktree`：`--knowledge-rev <full-SHA> --include-worktree` 仅将当前任务的工作树草案叠加到固定提交之上，并记录路径与 SHA-256 内容指纹。
    - `candidate-rules`：非权威对象默认在 `CANDIDATE` 分区仅列出引用，仅 `--format markdown --include-candidates` 展开正文；CLI 协议分区标题/摘要/诊断保持英文（`Q-001`、`ADR-004`）。
- **已采纳 ADR（`accepted`）：**
  - `ADR-001`：仅支持 `schema_version: 2`。
  - `ADR-002`：`ket context` 严格只读，离线 `governance_status` 保持 `UNVERIFIED`。
  - `ADR-003`：Fail-Loud 评审前缺口发现，避免真实盲区被静默吞掉。
  - `ADR-004`：CLI 协议输出（含 `ket context` Markdown 分区头与摘要）保持英文。
  - `ADR-005`：离线 `ket context` 顶层 `result.governance_status = "UNVERIFIED"`，不刷屏逐条 `KET_GOVERNANCE_UNVERIFIED`。
- **基线代码核对（Step 2 Spec-to-Baseline Audit）：**
  - `internal/cli/context.go:165-174, 222-233`：`s.draft` 仅在 `a.revision == "" || a.includeWorktree` 时创建（`source.task = true`）；显式 `--knowledge-rev` 且不带 `--include-worktree` 时 `s.draft == nil`，天然保证纯提交回放零工作树访问。
  - `internal/cli/context.go:243-288`：`seedTask()` 已支持同时从 `s.fixed` 和 `s.draft` 读取当前任务 `iteration.json` 并汇总 `Capabilities`、`Contracts`、`Questions`、`Knowledge`（已验证安全：工作树新建任务或在工作树修改 `related_questions` 均已进入 `s.directQuestions`）。
  - `internal/cli/context.go:294, 353-383, 576-614`：`loadContextQuestions()` 仅扫描 `s.fixed.reader` 下的 `questions_directory`；`seedRelated()` 处理 `directQuestions` 时只查 `s.questionsByID[qid]`：
    - 若未命中，记录 `missing_question`、`s.limited = true` 并报 `REVIEW_REQUIRED KET_EVIDENCE_INCOMPLETE`；
    - 若命中，仅以 `source: s.fixed` 入队，忽略工作树对该 `Q-ID` 的最新修改（如刚录入答复）。
  - `internal/cli/context.go:652-654, 660, 732-741, 780-790, 917-918, 939-957`：
    - `s.byKey` 的主键为 `(path, source)`；
    - `itemBody()`（780-790 行）已对任意 `seed.source.task == true` 的条目统一标注 `SourceKind: "task_worktree"`、`Verification: "worktree"`、`Evidence: "UNVERIFIED"`、`ContentSHA: sha256`、`Overrides: &overrides`；
    - 但 `selectItem()` 第 733-734 行与 `classifyEligibility()` 第 918 行仅按路径单键查询 `s.questionsByPath[path]` 并写入 `s.selectedQuestions[q.ID]`。
  - `internal/cli/context.go:748-751, 909-910` & `internal/cli/decisions.go:33-43`：`dec.lacksOralEvidence(s.questionsByID)` 与 `formatRuleRecordingSource()` / `formatDecisionRecordingSource()` 直接依赖 `s.questionsByID` 判定固定提交中口头产品 ADR 的 `AUTHORITATIVE` 资格及录制来源。
  - `internal/cli/context.go:624-629, 827-846`：`scope()` 与 `expand()` 已强制阻止跨任务目录路径与链接（返回 `KET_CONTEXT_SCOPE`）（已验证安全：跨任务链接隔离已就位）。
  - `internal/cli/context_output.go:100-135, 188-219`：`formatMarkdownItem()` 已在头部输出 `source_kind` 与 `sha256:<ContentSHA>`；`markdownHeader()` 渲染 `Open questions` 与 `Pending writebacks` 行，当前不含工作树来源标记。

## 3. 冲突、覆盖缺口与跨仓触点（Conflicts, Coverage Gaps & Cross-Repo Touchpoints）

- **P1 · 归属隔离与信任边界泄漏风险：**
  1. **未关联工作树 `Q-ID` 泄漏（真实工作树现成反例）：** 当前本仓工作树中正存在未提交的 `knowledge/questions/Q-005`（`capability: "knowledge-lifecycle"`，归属 Issue #4，**不在**当前任务 `related_questions` 中）。若实现时粗暴扫描整个工作树 `questions_directory` 并合入 `s.questionsByID`，`context.go:376-383` 的 `capability_question` 就会把其他迭代的未提交 `Q-005` 泄漏进当前任务上下文与摘要。
  2. **未提交工作树答复污染固定提交 ADR 权威资格：** `context.go:909` 通过 `dec.lacksOralEvidence(s.questionsByID)` 决定口头产品 ADR 是 `AUTHORITATIVE` 还是 `CANDIDATE`。若将工作树 `Q-ID` 写回 `s.questionsByID`，未提交的本地草稿答复可能意外抬升固定提交 ADR 的 `AUTHORITATIVE` 资格。工作树 `Q-ID` 必须存放在独立的 `draftQuestionsByID` / `draftQuestionsByPath` 映射中，绝不污染 `s.questionsByID`。
- **P2 / P4 · 已提交 `Q-ID` 在工作树中的「未修改副本」与「已修改覆盖」歧义：**
  1. **未修改副本误标风险：** Git 工作树磁盘上本来就存在所有已提交 `Q-NNN.md` 与 `Q-NNN.meta.json` 的副本。若仅因文件存在于 `s.draft` 就直接走工作树读取，会导致所有未修改的已提交 `related_questions` 都被错误标成 `task_worktree` + `Evidence: UNVERIFIED` + `overrides_snapshot: true`，破坏既有测试（如 `TestV2ContextFirstScreenSummaryQuestionsContractsAndLimited`）与语义真实性。必须对比固定提交与工作树中 `.meta.json` 和 `.md` 两者的内容 SHA-256，仅当固定提交缺失或任一文件发生实质修改时才激活工作树版本。
  2. **多路入队覆盖导致 Summary 回退风险：** 当已提交 `Q-NNN`（原状态 `open`）在工作树被更新为 `answered` 且属于当前任务 `related_questions` 时，同一 `Q-NNN` 还会经由 `rule_scenario_question`（`context.go:369`）或 `capability_question`（`context.go:376`）以 `source: s.fixed` 再次入队；若不协调优先级，`selectItem()` 第 734 行后执行的 `s.fixed` 会把 `s.selectedQuestions[q.ID]` 静默覆盖回旧的 `open` 状态。
  3. **`snapshot_consistency` 对称边界：** 若仅在 `--knowledge-rev <SHA> --include-worktree` 模式下任务元数据来自固定提交、而 `Q-NNN` 来自工作树，需确保 `s.consistent` 同步标记为 `"best_effort"`（即使 `queueTask` 未命中工作树任务目录）。
- **规则覆盖与知识回写触点：**
  - `knowledge/references/knowledge-lifecycle/rules.md` 与 `rules.meta.json` 中 `task-draft-default`、`task-draft-pinned-worktree` 场景及「边界与异常」将在实现完成后同步更新，记录工作树 `Q-ID` 叠加与隔离规则。

## 4. 待确认问题（Questions to Confirm）

### 4.1 既有未决问题

- 本任务暂无直接关联的既有 `Q-ID`（工作树中未提交的 `Q-004`、`Q-005` 分别归属 Issue #3 与 Issue #4，与本任务无关）。

### 4.2 新增 `ai_draft` 待确认项

1. **`ai_draft` — 工作树修改已提交 `Q-ID` 时，`items[]` 采用「单条覆盖」还是「双条并存」：**
   - **触发条件：** 任务 `related_questions` 引用了已提交的 `Q-NNN`，且开发者在工作树中修改了 `Q-NNN.meta.json`（如录入答复或更新 `interim_assumption`）或 `Q-NNN.md`（未改动则继续直接读取 `git_tree`，不走工作树）。
   - **基线证据：** `internal/cli/context.go:660, 732-741` 中任务文档（`00-index.md`）在覆盖时同时保留 `git_tree` 与 `task_worktree`（`overrides_snapshot: true`）两条 item（`context_v2_test.go:141-155`）；但问题对象同时参与 `s.selectedQuestions[q.ID]` 单值聚合以及 `rule_scenario_question`/`capability_question` 多路入队（`context.go:354-383`）。
   - **待确认行为：**
     - **方案 A（推荐 — 工作树单条替代）：** 当当前任务 `related_questions` 引用的 `Q-NNN` 在工作树存在实质改动时，以 `s.draft`（`source_kind: "task_worktree"`, `overrides_snapshot: true`）替代 `s.fixed`（`rule_scenario_question` / `capability_question` 对该 ID 复用同一工作树条目，不再额外入队旧的 `git_tree` 版本），保证 `items[]`、Markdown 与 `summary` 单一真相、无旧状态干扰。
     - **方案 B（双条并存）：** 仿照任务文件，在 `items[]` 中同时保留 `git_tree` 与 `task_worktree`（`overrides_snapshot: true`）两条条目，并强制 `s.selectedQuestions[q.ID]` 以 `task_worktree` 为准。

2. **`ai_draft` — 工作树 `Q-ID` 的 `eligibility` 分区与默认 Markdown 展开策略：**
   - **触发条件：** 默认模式或 `--knowledge-rev <SHA> --include-worktree` 加载了工作树新建/修改的 `Q-NNN`，并运行 `ket context --task <slug> --format markdown`（不带 `--include-candidates`）。
   - **基线证据：** `internal/cli/context.go:704-708, 917-918` 与 `internal/cli/context_output.go:129-133` 当前将所有 `question` 分类为 `CANDIDATE`（`open_question` / `answered_pending_writeback` 等），默认仅在首屏 `Summary` 展示关键元数据并在 `Candidate references` 列出头部引用，仅加 `--include-candidates` 才展开正文；而 `TASK_ONLY` 默认展开正文。
   - **待确认行为：**
     - **方案 A（推荐 — 保持 `CANDIDATE`）：** 工作树 `Q-ID` 保持 `eligibility: "CANDIDATE"` 及细粒度 `eligibility_reason`（`open_question` / `answered_pending_writeback` 等），通过 `source_kind: "task_worktree"`、`verification_scope: "worktree"`、`evidence_status: "UNVERIFIED"`、`content_sha256`、`overrides_snapshot` 标明工作树草案；首屏 `Summary` 完整展示状态/owner/due/assumption/答复摘要，加 `--include-candidates` 展开 `.md` 全文。
     - **方案 B（归入 `TASK_ONLY`）：** 将工作树 `Q-ID` 归入 `TASK_ONLY` 使其在默认 Markdown 中直接展开 `.md` 正文（但会改变 `question` 对象的分区语义与 `eligibility_reason`）。

3. **`ai_draft` — 首屏 `Summary` 来源标识与工作树隔离范围确认：**
   - **触发条件：** 当前任务 `related_questions` 引用了工作树新建/修改的 `Q-ID`，且同能力目录下存在其他未提交的无关 `Q-ID`（例如本仓当前工作树中的 `Q-005`）或固定提交中的口头产品 ADR。
   - **基线证据：** `internal/cli/context.go:354-383, 909, 1084-1107` 与 `internal/cli/context_output.go:192-219`。
   - **待确认行为：**
     - 确认工作树 `Q-ID` 加载**严格限定于当前任务 `related_questions` 显式引用的 ID**，不加载未关联的工作树 `Q-ID`，且绝不参与固定提交 `ADR` / 规则的 `lacksOralEvidence()` 与 `recording_source` 计算。
     - 确认在 `summary.open_questions[]` 与 `summary.pending_writebacks[]` 中对工作树来源问题补充可选字段 `source_kind: "task_worktree"`（`omitempty`，固定提交不输出以保持兼容），并在 Markdown 首屏摘要行附加 `[worktree]` 标签（如 `Q-006 [direct] [worktree] (...)`）。

## 5. 参与人、责任人与截止日期（Required Participants, Owners & Due Dates）

- **需参与确认人：** `guanz42`（`knowledge-lifecycle` owner）
- **待决项排期：**
  - 以上 3 项 `ai_draft` 边界确认（确认后可写入 `01-design.md` 并立即实施，如需长期留痕可在确认后沉淀至 `knowledge-lifecycle/rules.md` 或新建 `Q-006` / `ADR-006`）：owner `guanz42`，due `2026-12-10`
