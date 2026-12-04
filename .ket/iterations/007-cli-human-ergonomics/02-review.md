# 评审前检查报告 — 007-cli-human-ergonomics

## 1. 触发条件与范围（Triggers & Scope）

- **任务标识：** `007-cli-human-ergonomics`（Issue #6：优化日常 CLI 命令智能默认值与面向人类的终端输出体验）
- **来源引用：** https://github.com/guanz42/ket/issues/6
- **固定知识基线 SHA：** `06ea5fb778595466c6d8031ce7b83f87bc71ec28`
- **固定代码基线 SHA（`main`）：** `06ea5fb778595466c6d8031ce7b83f87bc71ec28`
- **受影响能力：** `protocol-config`、`cross-repo-governance`、`knowledge-lifecycle`
- **受影响代码与文档路径：** `internal/cli/cli.go`、`internal/cli/impact.go`、`internal/cli/validate.go`、`internal/cli/questions.go`、`internal/cli/stale.go`、对应单元测试与回归测试、`docs/quick-start.md`、`docs/user-manual.md`
- **受影响数据契约 / 共享表：** 无（单仓 CLI 工具）
- **受影响仓库：** `main`
- **确定性 KET 检查结果（`2026-12-03`）：**
  - `ket doctor`：`KET READY | knowledge USABLE | governance UNVERIFIED`。
  - `ket context --task cli-human-ergonomics --format markdown`：`Discovery: COMPLETE`，`Known omissions: 0`，`Rule coverage: enabled (4/4 recorded rule(s))`，`Open questions: 0`，`Pending writebacks: 0`。
  - `ket validate --as-of 2026-12-03 --json`：`status: "completed"`，`0 errors, 0 warnings, 0 review_required`（13 项本地检查全 `PASS`）。
  - `ket stale --json`：`status: "completed"`，4 份能力规则全部 `NO_MAPPED_CHANGE`。
- **省略或未检索范围：** 无。

## 2. 已有权威依据（Existing Evidence）

- **权威规则（`recorded` + `written`）：**
  - `knowledge/references/protocol-config/rules.md`：只读命令退出码契约、`--json` Envelope 稳定结构。
  - `knowledge/references/knowledge-lifecycle/rules.md`：CLI 协议与诊断保持英文（`Q-001`、`ADR-004`）；离线 `governance_status: UNVERIFIED`（`Q-003`、`ADR-005`）；当前规则第 31 行记录「未传 `--as-of` 时 `question_due_dates` 为 `NOT_RUN`」。
  - `knowledge/references/cross-repo-governance/rules.md`：`ket impact` 受管知识路径归类（`ADR-005`）与 `ket stale` 过期判定（`ADR-007`）。
- **已采纳 ADR（`accepted`）：** `ADR-002`、`ADR-004`（CLI 英文协议边界）、`ADR-005`、`ADR-007`。
- **基线代码核对（Step 2 Spec-to-Baseline Audit）：**
  - `internal/cli/cli.go:500-505`：`validOptions("impact")` 当前在 `a.base == ""` 时一律拒绝（`impact requires --base REV`），即使传入了 `--worktree` 也不默认使用 `HEAD`。
  - `internal/cli/impact.go:125-149`：非 `--json` 文本输出仅打印首行 `<repo> impact | ...` 及 `candidate_impacts` 的 `type\tid`，未展示具体 `unmapped_files` 列表、匹配路径数或建议下一步动作；`internal/cli/impact_snr_test.go:76-79` 断言首行包含 `main impact | 0 paths (... knowledge) | mapping NO_CHANGES\n`。
  - `internal/cli/validate.go:69-71, 121-128` 与 `internal/cli/questions.go:272-298`：
    - `validate` 仅当显式传入 `--as-of` 时执行 `question_due_dates`，否则记录 `NOT_RUN`；
    - 现有回归测试 `internal/cli/questions_test.go:77-83, 810-817` 明确断言默认 `--scope worktree` 且未传 `--as-of` 时 `question_due_dates == NOT_RUN`（且 fixture 中 `due` 为过去日期如 `2026-11-28`）；
    - `validate` 非 `--json` stdout 仅输出单行 `Validated <scope>: N error(s), M warning(s), K for review`，未分组呈现非 `PASS` checks 状态或建议动作。
  - `internal/cli/stale.go:617-647`：`formatStaleText` 按对象顺序平铺全部比较项，顶部缺少状态汇总计数（`STALE_CANDIDATE` / `UNKNOWN` / `NO_MAPPED_CHANGE`），未将需人工关注的对象优先分组或给出具体排查建议。

## 3. 冲突、覆盖缺口与跨仓触点（Conflicts, Coverage Gaps & Cross-Repo Touchpoints）

- **P3 · 墙钟默认值与既有确定性测试冲突（`ket validate` 默认 `--as-of`）：**
  - 若 `--scope worktree` 在省略 `--as-of` 时自动使用本地当天日期，有两个直接影响：
    1. 与当前 `knowledge-lifecycle/rules.md:31` 及 `internal/cli/questions_test.go:81, 812` 的旧约定冲突（旧用例 fixture 含 `due: "2026-11-28"`，需同步修订规则并明确区分：`--scope worktree` 默认本地当天检查超期、`--scope baseline` 未传 `--as-of` 时保持零墙钟依赖的确定性 `NOT_RUN`）；
    2. 在 JSON `result` 中必须透明输出实际使用的 `as_of` 与来源（如 `as_of_source: "local_today"` / `"explicit"`），确保自动化与审计可复现。
- **P4 · 纯文本输出增强与既有断言/英文协议边界兼容（`ADR-004`）：**
  - `impact_snr_test.go:77` 断言首行格式；`ADR-004` 要求 CLI 协议输出保持英文；因此增强 `validate` / `impact` / `stale` 终端文本输出时应**保留既有首行格式与英文协议表述**，在下方追加简洁分层明细与 `Next steps`，绝不破坏 `--json` Envelope 契约。

## 4. 待确认问题（Questions to Confirm）

### 4.1 既有未决问题

- 本任务无既有未决 `Q-ID`。

### 4.2 新增 `ai_draft` 待确认项

1. **`ai_draft` — `ket impact --worktree` 省略 `--base` 的默认行为与 JSON 记录：**
   - **触发条件：** 用户执行 `ket impact --worktree`（省略 `--base`）。
   - **基线证据：** `internal/cli/cli.go:500-505`、`internal/cli/impact.go:190-240`。
   - **待确认行为：**
     - **方案 A（推荐）：** `--worktree` 省略 `--base` 时默认以 `HEAD` 为基线（不带 `--worktree` 时仍要求显式 `--base`；显式 `--base` 始终优先）；JSON `result` 中 `base_requested_revision` 透明记录 `null`（省略时）或显式值，新增 `base_revision_source: "head" | "explicit"`，同时保留完整解析后的 `base_revision` SHA。
     - **方案 B：** 省略时直接将 `base_requested_revision` 记为 `"HEAD"`，不新增 `base_revision_source` 字段。

2. **`ai_draft` — `ket validate` 未传 `--as-of` 时 `question_due_dates` 的默认策略：**
   - **触发条件：** 开发者本地运行 `ket validate`（默认 `--scope worktree` 且未传 `--as-of`），vs CI/回放运行 `ket validate --scope baseline`（未传 `--as-of`）。
   - **基线证据：** `internal/cli/questions.go:273-295`、`internal/cli/questions_test.go:81, 812`、`knowledge/references/knowledge-lifecycle/rules.md:31`。
   - **待确认行为：**
     - **方案 A（推荐 — worktree 默认当天、baseline 保持确定性 `NOT_RUN`）：** `--scope worktree` 省略 `--as-of` 时自动使用本地当天日期执行 `question_due_dates`（JSON 记录 `as_of` 与 `as_of_source: "local_today"`）；`--scope baseline` 省略 `--as-of` 时维持 `NOT_RUN` 不依赖墙钟。同步更新 `knowledge-lifecycle/rules.md` 与 `questions_test.go`。
     - **方案 B（维持两者省略 `--as-of` 均 `NOT_RUN`）：** 不引入墙钟默认行为，仅在非 `--json` 文本输出存在带 `due` 的 `open` 问题时提示运行 `ket validate --as-of YYYY-MM-DD`。

3. **`ai_draft` — 非 `--json` 终端输出增强规范（`validate` / `impact` / `stale`）：**
   - **触发条件：** 人类开发者在本地终端直接运行不带 `--json` 的 `ket validate`、`ket impact`、`ket stale`。
   - **基线证据：** `internal/cli/validate.go:121-128`、`internal/cli/impact.go:130-149`、`internal/cli/stale.go:617-647`、`ADR-004`。
   - **待确认行为：**
     - **方案 A（推荐）：** 遵循 `ADR-004` 保持英文协议输出，保留各命令既有首行摘要兼容测试，在下方按需追加分组明细（`validate`：非 `PASS` checks 分组 + `Next steps`；`impact`：带命中路径数的 `Candidate impacts` + 前 10 条 `Unmapped files` + `Next steps`；`stale`：顶部状态计数 + 优先展示 `STALE_CANDIDATE` / `UNKNOWN` 详情与建议动作），同步更新 `docs/quick-start.md`、`docs/user-manual.md` 与 `ket --help`。

## 5. 参与人、责任人与截止日期（Required Participants, Owners & Due Dates）

- **需参与确认人：** `guanz42`（`protocol-config`、`cross-repo-governance`、`knowledge-lifecycle` owner）
- **待决项排期：** 以上 3 项 `ai_draft` 边界确认（owner `guanz42`，due `2026-12-10`）。
