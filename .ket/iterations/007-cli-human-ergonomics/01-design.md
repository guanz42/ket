# 设计方案 — 007-cli-human-ergonomics（Issue #6）

## 1. 已拍板决策摘要（`2026-12-03`）

- **`ai_draft` 4 → 方案 A：** `ket impact --worktree` 省略 `--base` 时自动默认以 `HEAD` 为基线（显式 `--base` 始终优先；不带 `--worktree` 仍要求 `--base`）；JSON `result` 中 `base_requested_revision` 记录 `null`（省略时）或显式值，新增 `base_revision_source: "head" | "explicit"` 与解析后的完整 `base_revision` SHA。
- **`ai_draft` 5 → 方案 A：** `ket validate` 在 `--scope worktree` 省略 `--as-of` 时默认使用本地当天日期执行 `question_due_dates` 检查（JSON 记录 `as_of` 与 `as_of_source: "local_today" | "explicit"`）；`--scope baseline` 省略 `--as-of` 时严格保持无墙钟确定性 `NOT_RUN`。
- **`ai_draft` 6 → 方案 A：** 遵循 `ADR-004` 英文协议边界与 `--json` Envelope 契约稳定，保留既有首行摘要兼容测试，增强 `validate`、`impact`、`stale` 非 `--json` 纯文本终端输出的分层明细与建议下一步动作，并同步更新 `docs/quick-start.md`、`docs/agent-integration.md` 与 `ket --help`。

## 2. 具体代码变更

1. **`internal/cli/cli.go` & `internal/cli/impact.go`：**
   - `validOptions("impact")`：放宽为 `a.base == "" && !a.scanWorktree` 报错（`impact requires --base REV unless --worktree is set`）。
   - `analyzeImpact()`：记录 `baseRequested := optional(a.base)` 与 `baseSource := "explicit"`；当 `a.base == ""` 且 `a.scanWorktree` 时，令实际解析基线为 `"HEAD"`、`baseSource = "head"`；JSON `result` 输出 `base_requested_revision`、`base_revision_source` 与 `base_revision`。
   - `formatImpactText`：保留首行 `<repo> impact | ...` 格式，下方追加：
     - `Candidate impacts:`（每条带 `type`, `id`, 命中文件/规则数）；
     - `Unmapped files (N):`（列出前 10 条具体路径，超出时附 `... and M more`）；
     - 表影响摘要（保持原 `formatTableImpactText`）；
     - 存在 `unmapped_files` 或 `unknown_tables` 时追加简洁 `Next steps:` 提示。
2. **`internal/cli/validate.go` & `internal/cli/questions.go`：**
   - `validate()`：当 `a.scope == "worktree" && a.asOf == ""` 时，取本地当天 `time.Now().Format(time.DateOnly)` 作为有效 `asOf`，JSON `result` 记录 `as_of` 与 `as_of_source: "local_today"`；显式传 `--as-of` 时记录 `as_of_source: "explicit"`；`--scope baseline` 且未传 `--as-of` 时不设置 `as_of`，`question_due_dates` 保持 `NOT_RUN`。
   - `formatValidateText`：保留首行 `Validated <scope>: E error(s), W warning(s), R for review`；存在非 `PASS` 检查项时按状态（`FAIL`、`NEEDS_REVIEW`、`WARN`、`NOT_RUN`）简洁分组输出检查项 ID，并按需补充简短 `Next steps:`（如 baseline 提示传 `--as-of`，或按缺口类型给出建议命令）。
3. **`internal/cli/stale.go`：**
   - `formatStaleText`：保留顶部状态摘要，新增计数概览（`N stale candidate(s), M unknown, K up-to-date`）；将需要人工关注的 `STALE_CANDIDATE` 与 `UNKNOWN` 分组前置展示（含具体 `reason`、`samples`），其余 `NO_MAPPED_CHANGE` 简洁归组；若存在 `STALE_CANDIDATE` 或 `UNKNOWN` 追加简短 `Next steps:`。

## 3. 测试与文档同步

- 调整 `internal/cli/questions_test.go`：将原验证无 `--as-of` 为 `NOT_RUN` 的断言更新为显式验证 `--scope baseline` 保持 `NOT_RUN`，并补充 `--scope worktree` 默认当天自动检测超期与 `as_of_source` 的断言；
- 新增 `internal/cli/cli_ergonomics_test.go`（直接匹配 `ket.json` 的 `cli-core` 规则 `internal/cli/cli*.go`！）：全面测试 `ket impact --worktree` 省略 `--base`（含 JSON `base_requested_revision` / `base_revision_source` 与显式 `--base` 优先）、`ket validate` worktree vs baseline 默认 `--as-of`、以及 `validate` / `impact` / `stale` 纯文本分组输出与 `Next steps`；
- 同步更新 `docs/quick-start.md`、`docs/agent-integration.md`（若适用）与 `knowledge/references/{protocol-config,knowledge-lifecycle,cross-repo-governance}/rules.md`（遵循 ADR 克制原则，不新增 ADR）。
