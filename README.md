# Knowledge Engineering Toolkit (KET)

KET 为编码 Agent 和开发者按目标路径组装 Git 项目知识。规则、ADR 和待决问题各用一篇 Markdown，存放在工作树根的 `.ket/`。默认离线读取固定 Git 提交，优先装入与改动最相关的知识。

## 构建与快速开始

需要 macOS 或 Linux、Go 1.26.0 或更高版本及可信 Git（当前 CLI 版本 `0.3.0`）。

```sh
go build -o ./ket ./cmd/ket
./ket --help
```

将 `ket` 放入 `PATH` 后，在目标 Git 工作树中初始化并管理知识：

```sh
ket init
ket add rule package-boundary --paths 'src/**' --draft --summary '模块调用边界'
ket ls --status draft
```

在正文写明规则、适用条件与来源，复核后将 `status` 改为 `active` 并按常规 Git 流程提交。仓库已有至少一个提交后即可按路径组装上下文或执行检查：

```sh
ket context --files 'src/main.go' --include-drafts
ket context --worktree
ket context --base HEAD~1 --head HEAD --json
ket check --worktree
ket check --strict
```

常用说明：

- 只有固定提交中的 `active` 规则和 ADR 进入 `AUTHORITATIVE`；预览未提交改动或草稿时加 `--include-drafts`。
- `context --files '**'` 查询全局文档；未声明 `paths` 的开放问题适用于所有目标文件。
- `--rev SHA` 固定知识提交。用于 `check` 时，工作树仍接受格式校验，过期检查、影响和覆盖均使用该提交的知识快照。
- `verified_at` 填写最后核对的提交 SHA。过期检查对比 `verified_at` 与目标提交的文件差异：`ls` 与默认 `check` 的目标为当前 `HEAD`，`check --rev SHA` 与 `context` 的目标为所选知识提交。
- `check --strict` 遇到过期文档或本次检查范围内有开放问题时退出 `1`；缺失 Git 修订或输入错误退出 `2`。
- `.ket/config.yaml` 可选，可用 `default_max_bytes` 覆盖 16 KiB 的默认 Markdown 预算，用 `ignore_paths` 排除覆盖提示中的路径。

## Agent 与集成

- **Agent 接入**：安装单文件 [KET Skill](.agents/skills/ket/SKILL.md)，或在项目 `AGENTS.md` 中约定改动前执行 `ket context`、评审时使用 `--base`/`--head`（必要时配合 `--rev` 固定知识快照）、完成后执行 `ket check --worktree`。机器读取加 `--json`（`context --json` 同时返回受 `--max-bytes` 约束的 `markdown` 字段与完整结构化清单）。
- **Fuga 接入**：`pre_context` 与 `pre_code_review` 标准命令见 [v3 规格 §7](docs/spec-v3.md#7-与-fuga-的标准集成契约)。

## 开发与验证

```sh
go vet ./...
go test -race -count=1 ./...
go build -o ./ket ./cmd/ket
./ket check --strict
```

## 规格与迁移

- 完整目录结构、YAML Frontmatter 契约、CLI 语义与安全边界见 [KET v3 规格](docs/spec-v3.md)。
- **从 v2 迁移**：将仍有效的规则、ADR 和问题转换为单文件 Markdown 放入 `.ket/{rules,decisions,questions}/`，把路径映射、状态、`verified_at` 与来源写入 Frontmatter 和正文（仅已确认的规则和 ADR 设为 `active`）；移除 `ket.json`、配对 `.meta.json` 和迭代目录后运行 `ket check` 与 `ket context --files '**'` 验证，并更新 Agent 与 CI 调用。v2 历史文档与双文件结构可从 Git 基线 `4719f58` 查阅。
