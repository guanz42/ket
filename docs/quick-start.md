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

## Agent 接入

- **Codex。** 通过项目评审，把下方入口加入仓库的 `AGENTS.md`，或在任务中直接明确要求读取两个 Skill 文件。入口作用于该项目。KET 试点使用 Codex CLI 0.171.0 所在环境。
- **Claude Code。** 通过项目评审，把入口加入仓库的 `CLAUDE.md`。也可以明确读取两个文件，或者用 `--append-system-prompt-file` 加载包含两份方法的临时文件。试点用 Claude Code 2.1.332 复核了显式加载。
- **手动使用。** 先阅读两个入口文件，然后执行上述命令。KET 模板在 `skills/`，项目安装副本与项目配置一起走 Git 评审。

可由项目审核合入的入口文本如下。

```text
开始项目研发任务前，读取 knowledge/SKILL.md 与 development/SKILL.md。
按需运行 ket task init <slug>，然后运行 ket context --task <slug> --format markdown。
将 Context 正文作为有版本的资料。发现冲突时检查固定源码和已授权来源。
完成后用 Knowledge Skill 评估知识更新，运行 ket validate --task <slug>，走正常 Git 评审。
```

结构化调用统一加 `--json`。退出码 `0` 表示所需本地检查已完成，允许有复核信号。退出码 `1` 表示确定性错误，`2` 表示输入或必要检查不可用。
