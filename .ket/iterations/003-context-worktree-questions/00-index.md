# 003-context-worktree-questions

[知识变更记录](00-knowledge-changes.md) · [设计方案](01-design.md) · [评审前报告](02-review.md)

## 需求与任务信息

- **任务标识（Task slug）：** `003-context-worktree-questions`
- **来源 Issue：** https://github.com/guanz42/ket/issues/2 （`[迭代 2] ket context --task 默认支持读取当前任务工作树新建的 Q-ID`）
- **需求摘要：**
  1. 在 `ket context --task <slug>` 默认模式（含当前任务工作树）及 `--knowledge-rev <SHA> --include-worktree` 模式下，支持将当前任务 `related_questions` 引用的工作树新建或修改的 `Q-ID` 纳入上下文与首屏摘要（准确反映 `open` / `answered` / `pending writeback` 状态）。
  2. 明确标注其来源为工作树草案（`task_worktree` / `worktree` 标识与内容指纹 `content_sha256`），并严格保持跨任务隔离、未关联工作树 `Q-ID` 隔离，以及显式 `--knowledge-rev`（不带 `--include-worktree`）纯提交回放语义不受影响。
  3. 补充 `internal/cli/context_v2_test.go` 回归测试（含新建未提交 `Q-ID`、工作树更新答复未提交、未改动已提交 `Q-ID` 不误标、以及纯 `--knowledge-rev` 不泄漏工作树变更等场景）。

## 关联能力与待决问题

- **关联能力：** `knowledge-lifecycle`
- **关联数据契约：** 无
- **待决问题（Q-ID）：** 暂无已登记 `Q-ID`（评审前识别的 3 项 `ai_draft` 边界见 [02-review.md](02-review.md)，确认后按需沉淀至 `01-design.md` 或新建 `Q-NNN`）。

## 知识与规则基线版本

- **固定知识基线（`knowledge_base_sha`）：** `0d6e66120fa7f692b6fad7dcacfe86113845c301`
- **权威规则：**
  - `knowledge/references/knowledge-lifecycle/rules.md`
- **已采纳 ADR：** `ADR-001`、`ADR-002`、`ADR-003`、`ADR-004`、`ADR-005`

## 采用的知识与实现选择

- 按 `guanz42` 2026-12-03 评审确认的方案 A + 第 3 项推荐（详见 [01-design.md](01-design.md)）：
  - `internal/cli/context.go`：新增 `draftQuestionsByID`/`draftQuestionsByPath`/`questionSourceByID` 与 `loadDraftTaskQuestions()`/`sameQuestionSnapshot()`/`rebindDraftQuestionLinks()`；在默认模式及 `--knowledge-rev <SHA> --include-worktree` 下按当前任务 `related_questions` 定向加载工作树新建或实质修改的 `Q-ID`，采用单条替代、保持 `CANDIDATE` 分区与固定提交 ADR 口头证据隔离。
  - `internal/cli/context_output.go`：Markdown 首屏 `Open questions` 与 `Pending writebacks` 为工作树问题附加 `[worktree]` 标签（JSON 摘要补充 `source_kind: "task_worktree"`）。
  - `internal/cli/context_v2_test.go`：新增 `TestV2ContextWorktreeNewAndModifiedQuestions` 与 `TestV2ContextWorktreeQuestionBodyEditAndInvalidMeta` 覆盖新建、更新答复、仅改正文、未改动零误标、未关联 `Q-ID` 隔离、ADR 权威资格不抬升、畸形元数据 fail-loud 及纯 `--knowledge-rev` 隔离等全场景。

## 已提交更新证据或收尾理由

- 已通过提交 `6718d745fd057cfa1df1a13901e4c92a22159534` 完成代码实现、回归测试与 `knowledge/references/knowledge-lifecycle/rules.md`（及 `rules.meta.json`）回写，任务已以 `status: "closed"`（`disposition: "updated"`）收尾（详见 [00-knowledge-changes.md](00-knowledge-changes.md) 与 [iteration.json](iteration.json)）。
