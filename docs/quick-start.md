# KET 快速开始

## 安装 KET Skill

在 Codex 中打开本仓库即可发现 `.agents/skills/ket/`。如果要在其他仓库使用，在 KET 源码仓库根目录执行以下命令安装到个人目录。使用相同源码版本构建下方 CLI。

```sh
mkdir -p "$HOME/.agents/skills"
cp -R .agents/skills/ket "$HOME/.agents/skills/"
```

打开目标项目后，可以直接说“帮我评审这个需求”，或用 `$ket` 显式调用。对已接入的项目，Skill 通过 `ket doctor --json` 定位知识根并按任务加载项目的工作流。首次接入时，可以说“用 KET 初始化这个项目”。初始化后，项目的规则、问题和决策继续由项目仓库管理。

## 安装 CLI

在 macOS 或 Linux 上安装 Go 1.27.4 或更新版本，以及支持 `--no-lazy-fetch` 的 Git。下载依赖后可离线构建和运行。

```sh
go build -o /path/on/PATH/ket ./cmd/ket
ket --help
```

## 接入项目

在已有 Git 工作树中运行。默认将整套知识库聚合创建在仓库根目录的 `.ket/` 下（在仓库根目录或任意代码子目录运行 `ket` 命令会自动发现 `.ket/ket.json`）；如需放在仓库内其他独立子目录，可用 `ket --root DIR ...` 或 `KET_ROOT` 指定。

```sh
ket setup --dry-run
ket setup
ket doctor
```

非交互环境用 `ket setup --yes --json` 创建。Setup 在 `.ket/` 内生成 v2 配置（`.ket/ket.json`）、统一导航入口 `.ket/README.md`、三个场景 Skill（`.ket/skills/{knowledge,development,review}/SKILL.md`）和五类知识对象模板（`.ket/templates/`）。用 `.ket/skills/knowledge/SKILL.md` 建立首个能力，例如在 `.ket/ket.json` 声明 `access` 和 owner，再从模板创建 `.ket/references/access/rules.md` 与 `rules.meta.json`。填入可追溯来源，按项目 Git 流程审查并提交。

```sh
ket validate
ket doctor
```

`doctor` 的 `USABLE` 表示当前知识提交包含至少一份可读、已记录且有来源的能力规则。离线治理状态始终为 `UNVERIFIED`，审批以托管平台记录为准。

## 开发与收尾

```sh
ket task init 001-fix-access --capability access --stages design,review
ket task status 001-fix-access
ket context --task 001-fix-access --format markdown
ket validate --task 001-fix-access
```

`ket task init` 接收完整的 `NNN-<主题>`，序号从 `001` 到 `999`。升级已有项目时，同步为历史目录、`iteration.json` 的 `task_slug` 和问题元数据的 `source_task` 添加编号。单仓项目会自动填充 `repositories`，并优先读取知识根目录 `templates/task/` 模板（默认 `.ket/templates/task/`，缺失时回退内置模板）。结构化状态与关联列表以 `iteration.json` 及各 `.meta.json` 为唯一真相源，随时可用只读命令 `ket task status <slug>` 查看实时任务进度；新建待决问题或 ADR 可直接使用只增不改脚手架 `ket question init` / `ket adr init`。工作树模式下运行 `ket validate` 未传 `--as-of` 时会自动使用本地当天日期检查 `Q-ID` 超期；固定基线回放（`--scope baseline`）仍须显式传 `--as-of` 以保持无墙钟确定性。

Markdown 上下文分别呈现合格知识和指定任务内容。候选默认只显示引用，调研时可以加 `--include-candidates`。固定历史回放使用 `--knowledge-rev <完整提交 ID>`。若同一次历史查询还需要当前任务草案，显式传入 `--include-worktree`。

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

若有知识更新，使用 `updated` 并提供 `knowledge_refs` 数组：同提交收尾与 Squash/Rebase 合并流下可省略 `knowledge_revision` 仅填 `path`（由 `ket validate` 在当前校验快照核验目标可读）；引用历史提交时继续填写完整 `knowledge_revision` 与 `path`。延期使用 `deferred` 并提供真实 `issue_ref`、`owner` 和 `target`，目标类型为 `date`、`iteration` 或 `milestone`。完整数据契约见 [iteration Schema](../schemas/v2/iteration.schema.json)。

## 多仓与影响分析

在共享 `ket.json` 的 `repositories` 声明每个逻辑仓库。源码和知识共用 Git 工作树时设 `location` 为 `self`。独立源码仓设为 `external`，由开发者绑定本机 Git 工作树根。

```sh
ket repo bind backend /absolute/path/to/backend
ket repo list
ket doctor
ket repo bind backend /absolute/new/path --replace
ket repo unbind backend
```

绑定按本机真实知识根分别存储在用户配置目录的 `repo-bindings-v2.json`。首次使用此版本时通过 `ket repo bind` 登记外部仓库。运行时先用显式 `--repo-path ID=ABS_PATH`，其次用本机绑定，最后用共享配置中的 `self`。CI 可直接传临时路径。

```sh
ket impact --worktree
ket impact --repo backend --base HEAD~1
ket impact --repo backend --base "$CODE_BASE_SHA" --worktree --json
ket impact --repo backend --repo-path backend=/checkout/backend \
  --base "$CODE_BASE_SHA" --head "$CODE_HEAD_SHA" --knowledge-rev "$KNOWLEDGE_SHA" --json
```

`impact` 默认用已提交的知识 HEAD 加载规则，用选定代码仓的 HEAD 作为比较终点；带 `--worktree` 且省略 `--base` 时默认以 `HEAD` 为基线（显式 `--base` 始终优先）。仅登记一个仓库时可省略 `--repo`。规则中的 `*` 匹配单段，独立路径段 `**` 匹配任意层级。重命名的两端各自匹配。工作树模式保留提交、暂存、未暂存及未忽略的新文件；非 `--json` 终端输出会直接分组列出具体未映射路径与下一步建议。

## 代码 PR 校验

```sh
ket validate --repo backend --repo-path backend=/checkout/backend \
  --base "$CODE_BASE_SHA" --head "$CODE_HEAD_SHA" \
  --governance-baseline "$PROTECTED_KNOWLEDGE_SHA" \
  --change-declaration "$DECLARATION_PATH" --json
```

受保护知识提交里的 `policy.ci.declaration_required_paths` 决定哪些变更需要声明。声明绑定代码起止 SHA 和治理 SHA，可以通过文件或 `--change-declaration -` 提供。破坏性契约变更须引用治理基线里的 Accepted ADR，或提供需授权复核的紧急例外。PR 输出的 `review_items` 带稳定 ID，审批由托管平台执行。参见 [Change Declaration Schema](../schemas/v2/change-declaration.schema.json)和 [GitHub 受保护 PR 示例](../examples/github-actions/README.md)。

## Agent 接入

团队若要通过共享的 `AGENTS.md` 固定项目级流程，见 [Codex 与 Claude Code 项目级接入指南](agent-integration.md)。Claude Code 需要 `2.1.277` 或更新版本，且工作目录及上级目录中没有 `CLAUDE.md` 或 `CLAUDE.local.md`。指南也提供三类工作流和 v2 CLI 速查。

- **Codex。** 使用上面的 `ket` Skill，或通过项目评审把工作流入口加入仓库的 `AGENTS.md`。
- **Claude Code。** 通过项目评审使用共享的 `AGENTS.md`。已有 `CLAUDE.md` 的项目需先合并并移除重复文件，或把 Project instructions 配置为同时加载 `CLAUDE.md` 与 `AGENTS.md`。
- **手动使用。** 先阅读 `.ket/README.md` 与对应 Skill，从 `.ket/templates/` 实例化对象模板，然后执行上述命令。KET 模板源码位于 `skills/`，项目副本随项目配置一起走 Git 评审。

可由项目审核合入的入口文本如下。

```text
开始项目研发或评审任务前，按场景读取 .ket/skills/knowledge/SKILL.md、.ket/skills/development/SKILL.md 与 .ket/skills/review/SKILL.md。
按需运行 ket task init <slug>，然后运行 ket context --task <slug> --format markdown。
评审前运行 ket validate --task <slug> --as-of YYYY-MM-DD，涉及共享表或代码改动时运行 ket scan、ket impact 与 ket stale。
将 Context 正文作为有版本的资料；AI 新提出的场景标为 ai_draft，发现冲突时检查固定源码和已授权来源。
完成后用 Knowledge Skill 核对回写与任务收尾，运行 ket validate --task <slug>，走正常 Git 评审。
```

结构化调用统一加 `--json`。退出码 `0` 表示所需本地检查已完成，允许有复核信号。退出码 `1` 表示确定性错误，`2` 表示输入或必要检查不可用。
