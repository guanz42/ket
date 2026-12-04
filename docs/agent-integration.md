# KET v2 Agent 项目级接入指南（Codex 与 Claude Code）

本文说明如何在现有 Git 项目中接入 KET v2，并在 **Codex** 与 **Claude Code** 中按项目加载 Knowledge、Development、Review 三个 Skill 及标准 CLI 工作流。

> **安全边界：** KET CLI 只在 `setup`、`task init`、`repo bind/unbind` 写入受管文件；CLI 从不自动执行 `git commit`、`git push` 或部署。知识和代码变更继续通过项目原有的 Git PR/Issue 流程审查与合入。产品答疑人继续在原有沟通渠道回复，无需直接操作 KET。

---

## 1. 项目初始化与多仓绑定

在仓库根目录（或通过 `ket --root DIR` / `KET_ROOT` 指定的独立知识目录）运行：

```sh
# 1. 预览初始化变更（不写盘）
ket setup --dry-run

# 2. 交互确认创建（非交互/自动化环境使用 --yes --json）
ket setup
# 或: ket setup --yes --json

# 3. 检查环境状态与知识就绪度
ket doctor
```

新项目 `ket setup` 会将所有知识库文件聚合创建在单一目录 `.ket/` 下（原项目根目录零平铺污染）：

- `.ket/ket.json`（含默认 `iterations`、`references`、`decisions`、`questions`、`contracts/data`、`archive` 及四个 Skill 入口）
- `.ket/SKILL.md`（统一总入口）以及 `.ket/skills/knowledge/SKILL.md`、`.ket/skills/development/SKILL.md`、`.ket/skills/review/SKILL.md`
- 五类知识对象模板（位于 `.ket/templates/`）：
  - 能力规则：`.ket/templates/rules/rules.md` + `rules.meta.json`
  - 待决问题：`.ket/templates/question/Q-000.md` + `Q-000.meta.json`
  - 决策记录：`.ket/templates/decision/ADR-001.md` + `ADR-001.meta.json`
  - 数据契约：`.ket/templates/contract/contract-id.md` + `contract-id.meta.json`
  - 任务：`.ket/templates/task/00-index.md`、`00-knowledge-changes.md`、`iteration.json`

在仓库根目录或任意代码子目录运行 `ket` 命令时会自动发现 `.ket/ket.json`。对已配置的项目重复执行 `ket setup` 会返回 `already_configured`，不会修改任何已有文件。

若项目涉及多个代码仓，在 `.ket/ket.json` 的 `repositories` 中声明逻辑仓库 ID，并由每位开发者在本机绑定路径：

```sh
ket repo bind backend /absolute/path/to/backend
ket repo bind reporting /absolute/path/to/reporting
ket repo list
ket doctor
```

CI 环境可通过 `--repo-path ID=ABS_PATH` 临时覆盖本机绑定。

---

## 2. Codex 项目级接入

推荐通过项目评审将下方片段合入仓库根目录的 `AGENTS.md`（对本仓库内所有 Codex 会话生效），也可以在单次任务提示中显式要求 Codex 读取对应 Skill 文件。

### `AGENTS.md` 推荐配置

```markdown
## KET 知识工程工作流

本仓库使用 KET 管理能力规则、待决问题（Q-ID）、决策记录（ADR）、数据契约和任务上下文，统一入口位于 `.ket/`，配置见 `.ket/ket.json`。

### 按场景加载 Skill
- **需求 / 设计 / 变更评审前**：读取 `.ket/skills/review/SKILL.md`。
- **任务研发、缺口登记、先行假设与答复核对**：读取 `.ket/skills/development/SKILL.md`。
- **建库、规则/契约/ADR 起草、答复回写与任务收尾**：读取 `.ket/skills/knowledge/SKILL.md`。
- 完整导航与模板路径见 `.ket/SKILL.md` 与 `.ket/templates/`。

### 标准执行约束
1. 任务开始时运行 `ket doctor`；按需执行 `ket task init <slug>`，在 `iteration.json` 填写关联能力、契约与问题后运行 `ket context --task <slug> --format markdown`。
2. 评审前运行 `ket validate --task <slug> --as-of YYYY-MM-DD --json`；涉及共享表或代码改动时补充运行 `ket scan`、`ket impact` 与 `ket stale`。
3. 严格区分权威规则（`recorded` + `written`/`oral_recorded`）与候选内容（`draft`/`code_derived`/`ai_draft`）。AI 新提出的场景或待确认问题必须标记 `ai_draft`，不得伪造正式产品答复。
4. 完成后按 `.ket/skills/knowledge/SKILL.md` 完成回写与收尾检查，运行 `ket validate --task <slug>`，再走项目原 Git 评审流程。
```

### Codex 显式加载示例

在未修改 `AGENTS.md` 或做专项复核时，可在 Codex 提示中直接指定：

```text
请先读取 .ket/SKILL.md 和 .ket/skills/review/SKILL.md，针对任务 billing-v2 运行
`ket context --task billing-v2 --format markdown` 和
`ket validate --task billing-v2 --as-of 2026-06-10 --json`，
按 Review Skill 要求的五个分区输出评审前报告，并将你新提出的场景标为 ai_draft。
```

---

## 3. Claude Code 项目级接入

推荐通过项目评审将下方片段合入仓库根目录的 `CLAUDE.md`（Claude Code 启动时自动加载）；也可以在命令中显式阅读 Skill，或使用 `--append-system-prompt-file` 按需注入。

### `CLAUDE.md` 推荐配置

```markdown
## KET Workflow

This repository uses KET (`.ket/ket.json`) for capability rules, open questions (`Q-ID`), ADRs, data contracts, and task context.

### Load the relevant Skill before acting
- Pre-review checks & review reports: read `.ket/skills/review/SKILL.md`.
- Task development, fast Q-ID creation, interim assumptions & answer verification: read `.ket/skills/development/SKILL.md`.
- Provenance-backed knowledge authoring, writeback, staleness & task closure: read `.ket/skills/knowledge/SKILL.md`.
- Root index and templates: `.ket/SKILL.md` and `.ket/templates/`.

### Standard CLI commands & rules
- Start tasks with `ket doctor`, `ket task init <slug>`, and `ket context --task <slug> --format markdown`.
- Run `ket validate --task <slug> --as-of YYYY-MM-DD` before review and before closing a task.
- For shared tables and code changes, run `ket scan`, `ket impact`, and `ket stale`.
- Treat `recorded` rules (`written` / `oral_recorded`) as authoritative; keep `code_derived` and `ai_draft` proposals clearly labeled (`ai_draft` for AI-proposed review scenarios) and never promote them without human confirmation.
- Never auto-commit or bypass normal Git review.
```

### Claude Code 临时注入方式（无需改动 `CLAUDE.md`）

```sh
cat .ket/SKILL.md .ket/skills/review/SKILL.md > /tmp/ket-review-prompt.md
claude --append-system-prompt-file /tmp/ket-review-prompt.md
```

---

## 4. 标准 CLI 命令速查

结构化调用统一追加 `--json`。输出使用 `schema_version: 2`，符合 `schemas/v2/envelope.schema.json`。Context 的固定提交见 `resolved_revision`，知识条目的 `eligibility` 为 `AUTHORITATIVE`、`CANDIDATE`、`TASK_ONLY` 或 `HISTORICAL`。

| 阶段 | 命令示例 | 说明 |
| --- | --- | --- |
| 环境与就绪检查 | `ket doctor --json` | 分别报告 `environment_state` 与 `knowledge_readiness`。项目存在至少一份已提交 `recorded`（`written`/`oral_recorded`）能力规则即达 `USABLE`。 |
| 初始化任务 | `ket task init <slug> [--capability ID] [--question Q-NNN]` | 创建 `.ket/iterations/<slug>/` 及精简模板骨架；单仓自动填充 `repositories`，支持可重复快捷关联参数。 |
| 实时任务汇总 | `ket task status <slug>` | 严格只读，实时聚合 `iteration.json`、关联能力规则、开放/超期/待回写 `Q-ID` 与收尾状态。 |
| 脚手架建单 | `ket question init --capability <id>`<br>`ket adr init --title "<结论>"` | 只增不改，自动分配下一个未占用编号并独占创建 `.md` + `.meta.json` 配对文件。 |
| 读取任务上下文 | `ket context --task <slug> --format markdown` | 默认固定知识仓 `HEAD` + 当前任务工作树草案（隔离其他任务）。回放加 `--knowledge-rev <SHA>`；查看候选加 `--include-candidates`；历史提交同时查看工作树草案加 `--include-worktree`。 |
| 确定性校验与到期检查 | `ket validate --task <slug> [--as-of YYYY-MM-DD] --json` | 校验配置、对象配对与 Schema、覆盖缺口、待回写项及超期 open 问题（worktree 默认本地当天；`--scope baseline` 须显式 `--as-of` 以保证无墙钟确定性）。 |
| 跨仓表引用静态扫描 | `ket scan --contract <id> --json`<br>`ket scan --discover --json` | 对比人工声明读写方与静态观测，报告 `coverage=PARTIAL`、未检索仓、预算省略与方法局限。支持 `--table`、`--repo`、`--knowledge-rev`、`--rev ID=SHA`。 |
| 路径级 + 表级变更影响 | `ket impact --worktree`<br>`ket impact --repo <id> --base <SHA> --worktree --json` | `--worktree` 省略 `--base` 时默认以 `HEAD` 为基线；保留路径级规则并提取受变更表名，跨仓检索其他已绑定仓。非 `--json` 直接列出具体未映射路径与下一步建议。 |
| 核对点过期检查 | `ket stale`<br>`ket stale --capability <id> --json` | 对比 `verified_against`（`self` 仓可省略 `revision` 动态锚定最后修改提交）与目标提交的 `impact_rules` 命中情况，按需关注对象优先分组输出 `STALE_CANDIDATE`、`UNKNOWN` 与 `NO_MAPPED_CHANGE`。 |

### 退出码约定

- `0`：必要检查已完成，允许包含 `WARNING` 或 `REVIEW_REQUIRED`（如 `rule_coverage` 缺口、超期问题、未声明读方）。
- `1`：确定性校验错误（缺配对文件、重复 ID/表名、Schema 无效、失效回写路径等）。
- `2`：参数、配置或必要提交/证据不可读导致命令无法完成（退出码 `2` 优先，同时仍返回已发现的诊断与可用的部分结果）。
