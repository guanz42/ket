# KET 快速开始

## 安装 KET Skill

在 Codex 中打开本仓库即可发现 `.agents/skills/ket/`。如果要在其他仓库使用，在 KET 源码仓库根目录执行以下命令安装到个人目录。使用相同源码版本构建下方 CLI。

```sh
mkdir -p "$HOME/.agents/skills"
cp -R .agents/skills/ket "$HOME/.agents/skills/"
```

团队也可以把完整的 `.agents/skills/ket/` 安装在目标仓库中。打开目标项目后，用 `$ket` 显式调用。Skill 通过 `ket doctor --json` 定位知识根，再按任务读取 Skill 包中的工作流和项目约定。首次接入时，可以说“用 KET 初始化这个项目”。

## 安装 CLI

在 macOS 或 Linux 上安装 Go 1.27.4 或更新版本，以及可信的 Git。KET 会探测 `--no-lazy-fetch`，并始终禁用 Git 传输协议。下载依赖后可离线构建和运行。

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

非交互环境用 `ket setup --yes --json` 创建。`.ket/` 内生成 v2 配置、`README.md` 导航和项目知识目录。用已安装 Skill 中的 Knowledge 工作流建立首个能力。例如在 `.ket/ket.json` 声明 `access` 和 owner，从 Skill 的 `assets/templates/rules/` 复制 `rules.md` 与 `rules.meta.json` 到 `.ket/references/access/`，填入可追溯来源后走项目 Git 评审。

```sh
ket validate
ket doctor
```

`doctor` 的 `USABLE` 表示当前知识提交包含至少一份可读、已记录且有来源的能力规则。离线治理状态始终为 `UNVERIFIED`，审批以托管平台记录为准。

## 开发与收尾

日常编码时可以直接用路径装配上下文。

```sh
ket context --worktree --format markdown --max-bytes 16384
ket context --files src/access.go,db/access.sql --format markdown --max-bytes 16384
ket context --base HEAD~1 --head HEAD --format markdown --max-bytes 16384
```

`--worktree` 选取暂存、未暂存及未被忽略的新文件，`--files` 接收仓库相对路径，可重复传参。`--base` 比较两个本地代码提交，省略 `--head` 时取代码仓 `HEAD`。三种快查模式都按固定知识提交的 `impact_rules` 装配知识并隔离任务草案。多仓项目用 `--repo ID` 选仓，外部仓可用 `--repo-path ID=ABS_PATH` 临时指定。

Markdown 默认预算为 256 KiB，可用 `--max-bytes` 调整。预算不足时优先保留权威规则，按整篇文档省略，路径见 `Budget-omitted paths`。`--json` 可查看 `target_files`、`unmapped_files` 及区间解析后的 `base_revision`、`head_revision`。需要机器读取 Markdown 的裁剪明细时，将 `--json` 与 `--format markdown --max-bytes N` 同用。

需要跟踪待决问题、草案或知识回写时使用任务模式。

```sh
ket task init 001-fix-access --capability access
ket task status 001-fix-access
ket context --task 001-fix-access --format markdown
ket validate --task 001-fix-access
```

`ket task init` 接收完整的 `NNN-<主题>`，序号从 `001` 到 `999`。升级已有项目时，同步为历史目录、`iteration.json` 的 `task_slug` 和问题元数据的 `source_task` 添加编号。单仓项目会自动填充 `repositories`，并优先读取知识根目录 `templates/task/` 模板（默认 `.ket/templates/task/`，缺失时回退内置模板）。结构化状态与关联列表以 `iteration.json` 及各 `.meta.json` 为唯一真相源，随时可用只读命令 `ket task status <slug>` 查看实时任务进度；新建待决问题或 ADR 可直接使用只增不改脚手架 `ket question init` / `ket adr init`。工作树模式下运行 `ket validate` 未传 `--as-of` 时会自动使用本地当天日期检查 `Q-ID` 超期；固定基线回放（`--scope baseline`）仍须显式传 `--as-of` 以保持无墙钟确定性。

Markdown 上下文分别呈现合格知识和指定任务内容；默认模式与 `--knowledge-rev <SHA> --include-worktree` 还会按当前任务 `related_questions` 定向叠加工作树中新建或修改的 `Q-ID`（标记 `[worktree]` 且保持 `CANDIDATE` 分区，隔离其他未关联工作树 `Q-ID`）。候选默认只显示引用，调研时可以加 `--include-candidates`。固定历史回放使用 `--knowledge-rev <完整提交 ID>`。若同一次历史查询还需要当前任务草案，显式传入 `--include-worktree`。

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

`impact` 默认用已提交的知识 HEAD 加载规则，用选定代码仓的 HEAD 作为比较终点；带 `--worktree` 且省略 `--base` 时默认以 `HEAD` 为基线（显式 `--base` 始终优先）。仅登记一个仓库时可省略 `--repo`。规则中的 `*` 匹配单段，独立路径段 `**` 匹配任意层级。重命名的两端各自匹配。在 `location: "self"` 仓内，未命中显式 `impact_rules` 的受管知识路径（6 个受管目录、`entrypoints` 与 `templates/**`，排除 `ket.json`）会单独归入 `knowledge_files`，不计入 `unmapped_files`。工作树模式保留提交、暂存、未暂存及未忽略的新文件；非 `--json` 终端输出会直接分组列出具体未映射路径与下一步建议。

涉及共享数据表或核对点检查时，可继续运行静态表扫描与过期检查：

```sh
ket scan --runtime-only --json
ket scan --discover --json
ket stale
```

`ket scan --runtime-only` 过滤测试与文档路径噪声（保留 `scan.table_sources` 并在 `omitted` 中透明记录过滤计数），结果恒为 `coverage=PARTIAL`。`ket stale` 检查 `verified_against` 核对点之后映射代码路径是否变动（`location: "self"` 仓可省略 `revision`，由 `ket stale` 动态锚定 `.meta.json` 的最后修改提交；浅克隆截断时安全降级为 `UNKNOWN`）。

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
- **手动使用。** 先阅读 `.ket/README.md` 与对应工作流。任务、问题和 ADR 用 CLI 创建，默认模板由 CLI 内置。手工起草能力规则或契约时，可复制 `ket` Skill 的 `assets/templates/` 中的样例。团队定制模板存放于 `.ket/templates/`。

可由项目审核合入的入口文本如下。

```text
开始项目研发或评审任务前，加载已安装的 ket Skill，按其入口选择工作流，并阅读 .ket/README.md。
按需运行 ket task init <slug>，然后运行 ket context --task <slug> --format markdown。
评审前运行 ket validate --task <slug> --as-of YYYY-MM-DD，涉及共享表或代码改动时运行 ket scan --runtime-only、ket impact 与 ket stale。
将 Context 正文作为有版本的资料；AI 新提出的场景标为 ai_draft，发现冲突时检查固定源码和已授权来源。
完成后用 Knowledge Skill 核对回写与任务收尾，运行 ket validate --task <slug>，走正常 Git 评审。
```

结构化调用统一加 `--json`。退出码 `0` 表示所需本地检查已完成，允许有复核信号。退出码 `1` 表示确定性错误，`2` 表示输入或必要检查不可用。
