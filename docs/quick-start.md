# KET 快速开始

## 安装

在 macOS 或 Linux 上安装 Go 1.27.4 或更新版本，以及支持 `--no-lazy-fetch` 的 Git。下载依赖后可离线构建和运行。

```sh
go build -o /path/on/PATH/ket ./cmd/ket
ket --help
```

## 接入项目

在已有 Git 工作树中运行。可用 `ket --root DIR ...` 或 `KET_ROOT` 指定仓库内独立的知识目录。

```sh
ket setup --dry-run
ket setup
ket doctor
```

非交互环境用 `ket setup --yes --json` 明确授权创建。Setup 生成 `ket.json` 和三个方法入口，并保留已有内容。用 `knowledge/SKILL.md` 建立首个能力索引及有来源的知识，例如在 `knowledge/references/access/index.md` 加入 `[授权规则](authorization.md)`，在正文记录真实源码提交与项目内路径。

项目负责人可在 `ket.json` 设置 `policy.public_ref`。选用团队确认的本地 ref，例如指向项目审查基线的 `refs/remotes/origin/main`。检查配置与知识，按团队 Git 流程审查并提交。

```sh
ket validate
ket doctor
```

`doctor` 的 `USABLE` 表示至少有一个能力索引及相关知识与选定公共提交匹配。离线治理状态始终为 `UNVERIFIED`，审批以托管平台记录为准。

## 开发与收尾

```sh
ket task init fix-access
ket context --task fix-access --format markdown
ket validate --task fix-access
```

在本任务的 `iteration.json` 写入已知关联，例如 `"related_capabilities": ["access"]`，再次读取 Context。Markdown 分别呈现合格知识和指定任务内容。候选默认只显示引用，调研时可以加 `--include-candidates`。固定历史回放使用 `--knowledge-rev <完整提交 ID>` 和原 `--public-rev <完整提交 ID>`。若同一次历史查询还需要当前任务草案，显式传入 `--include-worktree`。

按 Knowledge Skill 把可复用的结论写到长期知识，更新对应索引。任务收尾的 `iteration.json` 示例为无需更新。

```json
{
  "status": "closed",
  "closure": {
    "disposition": "no_update_needed",
    "summary": "修复沿用了已有授权规则，已记录相关回归测试。"
  }
}
```

若有已提交更新，使用 `updated` 并提供 `knowledge_refs` 数组，其中每项含 `knowledge_revision` 和 `path`。延期使用 `deferred` 并提供真实 `issue_ref`、`owner` 和 `target`，目标类型为 `date`、`iteration` 或 `milestone`。完整数据契约见 [iteration Schema](../schemas/v1/iteration.schema.json)。

## 多仓与影响分析

在共享 `ket.json` 的 `repositories` 声明每个逻辑仓库。源码和知识共用 Git 工作树时设 `location` 为 `self`。独立源码仓设为 `external`，由开发者绑定本机 Git 工作树根。

```sh
ket repo bind backend /absolute/path/to/backend
ket repo list
ket doctor
ket repo bind backend /absolute/new/path --replace
ket repo unbind backend
```

绑定按本机真实知识根分别存储在用户配置目录中。运行时先用显式 `--repo-path ID=ABS_PATH`，其次用本机绑定，最后用共享配置中的 `self`。CI 可直接传临时路径。

```sh
ket impact --repo backend --base HEAD~1
ket impact --repo backend --base "$CODE_BASE_SHA" --worktree --json
ket impact --repo backend --repo-path backend=/checkout/backend \
  --base "$CODE_BASE_SHA" --head "$CODE_HEAD_SHA" --knowledge-rev "$KNOWLEDGE_SHA" --json
```

`impact` 默认用已提交的知识 HEAD 加载规则，用选定代码仓的 HEAD 作为比较终点。仅登记一个仓库时可省略 `--repo`。规则中的 `*` 匹配单段，独立路径段 `**` 匹配任意层级。重命名的两端各自匹配。工作树模式保留提交、暂存、未暂存及未忽略的新文件。没有映射的文件仍会列出并标记待复核。

## 代码 PR 校验

```sh
ket validate --repo backend --repo-path backend=/checkout/backend \
  --base "$CODE_BASE_SHA" --head "$CODE_HEAD_SHA" \
  --governance-baseline "$PROTECTED_KNOWLEDGE_SHA" \
  --change-declaration "$DECLARATION_PATH" --json
```

受保护知识提交里的 `policy.ci.declaration_required_paths` 决定哪些变更需要声明。声明绑定代码起止 SHA 和治理 SHA，可以通过文件或 `--change-declaration -` 提供。破坏性契约变更须引用治理基线里的 Accepted ADR，或提供需授权复核的紧急例外。PR 输出的 `review_items` 带稳定 ID，审批由托管平台执行。参见 [Change Declaration Schema](../schemas/v1/change-declaration.schema.json)和 [GitHub 受保护 PR 示例](../examples/github-actions/README.md)。

## Agent 接入

完整的 Codex 与 Claude Code 项目级配置（`AGENTS.md`、`CLAUDE.md`）、三类 Skill 加载方式和 v2 CLI 速查（`doctor`、`task init`、`context`、`validate --as-of`、`scan`、`impact`、`stale`）见 [Codex 与 Claude Code 项目级接入指南](agent-integration.md)。

- **Codex。** 通过项目评审，把入口加入仓库的 `AGENTS.md`，或在任务中显式要求读取 `knowledge/SKILL.md`、`development/SKILL.md`、`review/SKILL.md`。
- **Claude Code。** 通过项目评审，把入口加入仓库的 `CLAUDE.md`，或用 `--append-system-prompt-file` 加载对应 Skill 文件。
- **手动使用。** 先阅读 `SKILL.md` 与对应 Skill，从 `knowledge/templates/` 实例化对象模板，然后执行上述命令。KET 模板位于 `skills/`，项目副本随项目配置一起走 Git 评审。

可由项目审核合入的入口文本如下。

```text
开始项目研发或评审任务前，按场景读取 knowledge/SKILL.md、development/SKILL.md 与 review/SKILL.md。
按需运行 ket task init <slug>，然后运行 ket context --task <slug> --format markdown。
评审前运行 ket validate --task <slug> --as-of YYYY-MM-DD，涉及共享表或代码改动时运行 ket scan、ket impact 与 ket stale。
将 Context 正文作为有版本的资料；AI 新提出的场景标为 ai_draft，发现冲突时检查固定源码和已授权来源。
完成后用 Knowledge Skill 核对回写与任务收尾，运行 ket validate --task <slug>，走正常 Git 评审。
```

结构化调用统一加 `--json`。退出码 `0` 表示所需本地检查已完成，允许有复核信号。退出码 `1` 表示确定性错误，`2` 表示输入或必要检查不可用。
