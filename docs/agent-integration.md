# KET v2 Agent 项目级接入指南（Codex 与 Claude Code）

本文说明如何在现有 Git 项目中接入 KET v2，并在 **Codex** 与 **Claude Code** 中使用可安装的 `ket` Skill（含 Knowledge、Development、Review 三个工作流）及标准 CLI 工作流。

> **安全边界：** KET CLI 只在 `setup`、`task init`、`question init`、`adr init`、`repo bind/unbind` 写入受管文件（对象脚手架严格只增不改，永不覆盖已有文件或原地修改既有 `iteration.json`）；CLI 从不自动执行 `git commit`、`git push` 或部署。知识和代码变更继续通过项目原有的 Git PR/Issue 流程审查与合入。产品答疑人继续在原有沟通渠道回复，无需直接操作 KET。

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

新项目运行 `ket setup` 后，`.ket/` 存放项目知识。

- `.ket/ket.json` 与项目导航 `.ket/README.md`。
- 受管目录 `iterations`、`references`、`decisions`、`questions`、`contracts/data`、`archive`。

评审、研发和知识维护工作流随 `ket` Skill 分发。手工建档模板随 Skill 放在 `assets/templates/`。`ket task init`、`ket question init`、`ket adr init` 优先读取 `.ket/templates/` 的项目定制，缺失时使用 CLI 内置模板。

在仓库根目录或任意代码子目录运行 `ket` 命令时会自动发现 `.ket/ket.json`。对已配置的项目重复执行 `ket setup` 会返回 `already_configured`，不会修改任何已有文件。

已有项目可在更新 CLI 和 Skill 后选择迁移。先核对 `.ket/skills/` 与 `.ket/templates/` 中的项目定制，再同步更新 `knowledge.entrypoints`、`.ket/README.md` 和 `AGENTS.md` 中的引用。保留定制文件，只移除已由 Skill 或 CLI 提供的默认副本。如果已收尾任务引用了将移除的入口文件，在 `closure.knowledge_refs` 中为该引用补上包含原文件的完整 `knowledge_revision`。迁移后运行 `ket validate`。

若项目涉及多个代码仓，在 `.ket/ket.json` 的 `repositories` 中声明逻辑仓库 ID，并由每位开发者在本机绑定路径：

```sh
ket repo bind backend /absolute/path/to/backend
ket repo bind reporting /absolute/path/to/reporting
ket repo list
ket doctor
```

CI 环境可通过 `--repo-path ID=ABS_PATH` 临时覆盖本机绑定。

---

## 2. Codex 与 Claude Code 共享项目级接入

默认使用 [可安装的 `ket` Skill](quick-start.md#安装-ket-skill)。需要在项目中固定团队流程时，可以通过项目评审将下方片段合入仓库根目录的 `AGENTS.md`，也可以在单次任务中显式指定工作流。

Claude Code `2.1.277` 或更新版本支持直接读取 `AGENTS.md`。默认情况下，只要工作目录或任意上级目录存在 `CLAUDE.md`、`.claude/CLAUDE.md` 或 `CLAUDE.local.md`，Claude Code 就只读这些文件并跳过 `AGENTS.md`。因此采用共享入口的项目应移除重复的 `CLAUDE.md`，或把 **Project instructions** 设置为 `claude-md-and-agents-md`。见 [Claude Code 官方项目指令规则](https://code.claude.com/docs/en/memory#agents-md)。

### `AGENTS.md` 推荐配置

```markdown
## KET 知识工程工作流

本仓库使用 KET 管理能力规则、待决问题（Q-ID）、决策记录（ADR）、数据契约和任务上下文，统一入口位于 `.ket/`，配置见 `.ket/ket.json`。

### 按场景加载 Skill
- 加载已安装的 `ket` Skill，并从其 `SKILL.md` 按场景选择 Review、Development 或 Knowledge 工作流。仓库级安装入口为 `.agents/skills/ket/SKILL.md`。
- 项目导航和定制入口见 `.ket/README.md` 与 `ket.json` 的 `knowledge.entrypoints`。

### 标准执行约束
1. 任务开始时运行 `ket doctor`；按需执行 `ket task init <slug>`，在 `iteration.json` 填写关联能力、契约与问题后运行 `ket context --task <slug> --format markdown`。
2. 评审前运行 `ket validate --task <slug> --as-of YYYY-MM-DD --json`；涉及共享表或代码改动时补充运行 `ket scan`、`ket impact` 与 `ket stale`。
3. 严格区分权威规则（`recorded` + `written`/`oral_recorded`）与候选内容（`draft`/`code_derived`/`ai_draft`）。AI 新提出的场景或待确认问题必须标记 `ai_draft`，不得伪造正式产品答复。
4. 完成后按 Knowledge 工作流回写并收尾，运行 `ket validate --task <slug>`，再走项目原 Git 评审流程。
```

### Agent 显式加载示例

在未修改 `AGENTS.md` 或做专项复核时，可在 Codex 或 Claude Code 提示中直接指定：

```text
请先读取 .ket/README.md 和已安装的 ket Skill 中的 Review 工作流，针对任务 001-billing-v2 运行
`ket context --task 001-billing-v2 --format markdown` 和
`ket validate --task 001-billing-v2 --as-of 2026-06-10 --json`，
按 Review Skill 要求的五个分区输出评审前报告，并将你新提出的场景标为 ai_draft。
```

---

## 3. 标准 CLI 命令速查

结构化调用统一追加 `--json`。输出使用 `schema_version: 2`，符合 `schemas/v2/envelope.schema.json`。Context 的固定提交见 `resolved_revision`，知识条目的 `eligibility` 为 `AUTHORITATIVE`、`CANDIDATE`、`TASK_ONLY` 或 `HISTORICAL`。

| 阶段 | 命令示例 | 说明 |
| --- | --- | --- |
| 环境与就绪检查 | `ket doctor --json` | 分别报告 `environment_state` 与 `knowledge_readiness`。项目存在至少一份已提交 `recorded`（`written`/`oral_recorded`）能力规则即达 `USABLE`。 |
| 初始化任务 | `ket task init <slug> [--capability ID] [--question Q-NNN]` | 创建 `.ket/iterations/<slug>/` 及精简模板骨架；单仓自动填充 `repositories`，支持可重复快捷关联参数。 |
| 实时任务汇总 | `ket task status <slug>` | 严格只读，实时聚合 `iteration.json`、关联能力规则、开放/超期/待回写 `Q-ID` 与收尾状态。 |
| 脚手架建单 | `ket question init --capability <id>`<br>`ket adr init --title "<结论>"` | 只增不改，自动分配下一个未占用编号并独占创建 `.md` + `.meta.json` 配对文件。 |
| 读取任务上下文 | `ket context --task <slug> --format markdown` | 默认固定知识仓 `HEAD` + 当前任务工作树草案及 `related_questions` 引用的工作树新建/修改 `Q-ID`（隔离其他任务与未关联工作树 `Q-ID`）。回放加 `--knowledge-rev <SHA>`；查看候选加 `--include-candidates`；历史提交同时查看工作树草案加 `--include-worktree`。 |
| 确定性校验与到期检查 | `ket validate --task <slug> [--as-of YYYY-MM-DD] --json` | 校验配置、对象配对与 Schema、覆盖缺口、待回写项及超期 open 问题（worktree 默认本地当天；`--scope baseline` 须显式 `--as-of` 以保证无墙钟确定性）。 |
| 跨仓表引用静态扫描 | `ket scan --runtime-only --contract <id> --json`<br>`ket scan --discover --json` | 对比人工声明读写方与静态观测，报告 `coverage=PARTIAL`、`path_kind`、未检索仓、预算省略与方法局限。支持 `--runtime-only`（排除测试/文档噪声并保留 `scan.table_sources`）、`--table`、`--repo`、`--knowledge-rev`、`--rev ID=SHA`。 |
| 路径级 + 表级变更影响 | `ket impact --worktree`<br>`ket impact --repo <id> --base <SHA> --worktree --json` | `--worktree` 省略 `--base` 时默认以 `HEAD` 为基线；保留路径级规则并提取受变更表名，跨仓检索其他已绑定仓。非 `--json` 直接列出具体未映射路径与下一步建议。 |
| 核对点过期检查 | `ket stale`<br>`ket stale --capability <id> --json` | 对比 `verified_against`（`self` 仓可省略 `revision` 动态锚定最后修改提交）与目标提交的 `impact_rules` 命中情况，按需关注对象优先分组输出 `STALE_CANDIDATE`、`UNKNOWN` 与 `NO_MAPPED_CHANGE`。 |

### 退出码约定

- `0`：必要检查已完成，允许包含 `WARNING` 或 `REVIEW_REQUIRED`（如 `rule_coverage` 缺口、超期问题、未声明读方）。
- `1`：确定性校验错误（缺配对文件、重复 ID/表名、Schema 无效、失效回写路径等）。
- `2`：参数、配置或必要提交/证据不可读导致命令无法完成（退出码 `2` 优先，同时仍返回已发现的诊断与可用的部分结果）。
