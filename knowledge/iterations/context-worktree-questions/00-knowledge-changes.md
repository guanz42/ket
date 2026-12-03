# 知识变更记录

记录可复用发现、来源依据与任务收尾评估（closure）。

## 可复用规则与变更摘要

- **能力规则回写（`knowledge-lifecycle`）：**
  - 更新 `knowledge/references/knowledge-lifecycle/rules.md` 与 `rules.meta.json`：
    - 更新决策表中的 `task-draft-default`、`task-draft-pinned-only` 与 `task-draft-pinned-worktree` 场景，明确默认模式及 `--knowledge-rev <SHA> --include-worktree` 下按当前任务 `related_questions` 定向叠加工作树新建/修改 `Q-ID` 的行为。
    - 在「边界与异常」新增「工作树 `Q-ID` 叠加与隔离边界（Issue #2）」条款，固化 SHA-256 实质变更判定、单条替代（`overrides_snapshot`）、`CANDIDATE` 分区与 `[worktree]`/`source_kind` 首屏标注、未关联工作树 `Q-ID` 严格隔离，以及工作树草稿绝不参与固定提交 ADR/规则权威资格判定的安全不变量。
- **是否需要新增 ADR：** 无需新增 ADR（不改变 `ADR-001`~`ADR-005` 的核心协议或 CLI 写入边界，规则已完整沉淀于 `knowledge-lifecycle` 能力规则）。

## 来源依据

- Issue #2：https://github.com/guanz42/ket/issues/2
- 评审确认：`guanz42` 于 `2026-12-03` 确认采纳 [02-review.md](02-review.md) 中的推荐方案 A + 第 3 项推荐（详见 [01-design.md](01-design.md)）。
- 实现与回归证据：`internal/cli/context.go`、`internal/cli/context_output.go`、`internal/cli/context_v2_test.go`。

## 收尾状态评估

- **收尾结论（`closure.disposition`）：** `updated`（任务状态已置为 `closed`）。
- **已提交知识回写证据：**
  - `6718d745fd057cfa1df1a13901e4c92a22159534` — `knowledge/references/knowledge-lifecycle/rules.md`（及配对 `rules.meta.json`）
- **核对点刷新：** 已将 `knowledge/references/knowledge-lifecycle/rules.meta.json`（及 `rules.md`）的 `verified_against` 刷新至 `main` 提交 `6718d745fd057cfa1df1a13901e4c92a22159534`（`2026-12-03`）。
