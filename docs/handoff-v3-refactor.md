# Handoff: KET v3 KISS 重构实施指南

**目标仓库**：`/Users/gz/workspace/ket`\
**规格基线**：`docs/spec-v3.md`\
**目标**：将 `ket` 从重治理的 v2（10 个 JSON Schema、14 个子命令、双文件结构）精简重构为符合 KISS 原则的 v3（单文件 YAML Frontmatter、5 个子命令、零配置可用），同时保留经过验证的离线 Git 快照与路径安全底座。

## 1. 保留与删除清单（精确到目录/文件）

### 完整保留（复用底座，不做大改）
- `cmd/ket/main.go`（仅按需更新入口调用）
- `internal/snapshot/**`（Git 树与工作树离线读取、`SnapshotReader`）
- `internal/gitlocal` 的离线 Git 底座（禁用传输协议、local diff、rev-parse）
- `internal/pathguard/**`（相对路径校验与边界防护）
- `internal/atomicfs/**`（跨平台原子写与文件发布）

### 直接删除（v2 重治理包袱）
- `schemas/v2/**`（全部 10 个 JSON Schema 及测试）
- `skills/**`（原 v2 复杂模板目录）
- `examples/github-actions/**`（受保护 PR 治理门禁示例）
- `internal/gitlocal/scan.go`、`scan_test.go`（v2 跨仓表扫描）
- `internal/cli/` 下全部 v2 业务文件与测试：
  - `project.go`、`setup.go`、`doctor.go`、`repo.go`
  - `rules.go`、`contracts.go`、`questions.go`、`decisions.go`、`markdown.go`
  - `task.go`、`task_status.go`、`scaffold.go`
  - `scan.go`、`impact.go`、`stale.go`、`validate.go`、`validate_pr*.go`
  - `context.go`、`context_quick.go`
  - 对应的 `*_test.go`

> 提示：执行删除前建议先新建分支（例如 `git checkout -b refactor/v3-kiss`），保留历史提交可追溯。

## 2. 新增 / 重写模块设计

### 2.1 `internal/doc`（新包：Frontmatter 解析、校验与路径匹配）

- `frontmatter.go`：
  - 用维护中的 YAML v3 库解析 YAML 节点，由 KET 严格校验 `---` 分隔块内的标量（`status`, `verified_at`, `summary`）与字符串列表（`paths`, `tags`，支持行内 `[a, b]` 与多行 `- item`）。
  - 拒绝未知键、重复键、非法缩进和复杂 YAML 结构，返回带文件位置的错误。
- `model.go`：
  - 定义 `Kind`（`rule` / `decision` / `question`）、`Doc` 结构体（`Path`, `Kind`, `Status`, `Paths`, `VerifiedAt`, `Tags`, `Summary`, `Body`, `Source`）。
  - 实现 `Validate()`：按 `docs/spec-v3.md §3` 校验枚举、必填 `paths`、`verified_at` 十六进制格式、`summary` 长度与 glob 合法性。
- `glob.go`：
  - 实现标准 POSIX `**` 递归 glob 匹配（如 `internal/engine/**`、`**/*_test.go`、`**`），并提供 `Specificity(pattern)` 评分函数，用于让更具体的规则排在全局 `**` 规则前面。
- `loader.go`：
  - 接收 `snapshot.SnapshotReader`，遍历 `.ket/{rules,decisions,questions}` 下所有 `.md` 文件并解析为 `[]Doc`。
  - 可选读取 `.ket/config.yaml`（`default_max_bytes`、`ignore_paths`）。

### 2.2 `internal/cli`（重写：5 个子命令 + 统一输出）

- `cli.go`：
  - 顶层分发：`init`、`add`、`context`、`check`、`ls`、`version`、`help`。现有命令使用标准库 `flag`。当 Cobra 能明显减少分发、帮助或参数处理代码时，可考虑采用，并保留退出码与 JSON 契约。
  - 全局参数：`--root`（及 `KET_ROOT`）、`--json`。
  - 统一退出码：`0` 成功、`1` 校验失败、`2` 输入/环境错误。
  - 更新 `version = "0.3.0"`（或 `3.0.0-alpha.1`）。
- `cmd_init.go`：
  - 幂等创建 `.ket/{rules,decisions,questions}`，仅在 `.ket/rules/` 为空时写入 `00-global-conventions.md`（`status: draft`）。
- `cmd_add.go`：
  - 实现 `ket add <rule|adr|q> <slug> [--paths ...] [--draft] [--summary ...]`。
  - `rule` 接受 `module/slug`，按需创建一层模块目录。
  - `adr` 与 `q` 自动扫描目录取最大编号 `+1`（3 位补零），原子写入新文件，已存在时返回退出码 `2`。
- `cmd_context.go`：
  - 支持互斥三模式：`--base REV [--head REV]`、`--worktree`、`--files a,b`。
  - 通过 `snapshot.OpenGitTree` 固定读取 `--rev`（默认 `HEAD`）下的 `.ket/`；开启 `--include-drafts` 时用 `snapshot.OpenWorktree` 叠加工作树草稿与修改。
  - 按优先级排序（具体 rule > 全局 rule > decision > open question > draft），按 `--max-bytes`（默认 `16384`）贪心装入正文，跳过超大单篇继续装入后续小篇，记录 `omitted_docs`。
  - 无论是否带 `--json`，都生成完整 Markdown；带 `--json` 时返回包含 `markdown`、`knowledge_rev`、`target_files`、`unmapped_files`、`matched_docs`、`omitted_docs`、`open_questions`、`stale_docs` 的 JSON 对象。
- `cmd_check.go`：
  - 校验工作树 `.ket/` 全部文档 Frontmatter 与编号唯一性（出错即退出码 `1`）。
  - 默认使用工作树文档检查 `verified_at..HEAD`。传入 `--rev` 时使用固定提交的文档并比较到该提交。`active` 文档的 `paths` 命中改动时报告 `stale_docs`，启用 `--strict` 时返回退出码 `1`。
  - 若传 `--base` 或 `--worktree`，附带输出受影响文档、关联 `open` 问题与 `unmapped_files`。
- `cmd_ls.go`：
  - 列出所有文档并支持 `--status`、`--stale`、`--tag`、`--json` 过滤。

## 3. Agent Skill 与仓库自举迁移

1. **精简 Skill**：将 `.agents/skills/ket/` 下原有的 `references/*.md` 和 `assets/templates/*` 全部删除，合并为单文件 `.agents/skills/ket/SKILL.md`（不超过 120 行，只覆盖 `init` / `add` / `context` / `check` / `ls` 与权威/草稿纪律）。
2. **更新 `AGENTS.md` 与 `README.md`**：移除 v2 迭代与能力规则约束，改为 v3 的极简工作流说明。
3. **迁移 `ket` 自身的 `.ket/`**：
   - 将现有 `.ket/references/**` 与 `.ket/decisions/**` 中的核心有效规则转换为带 Frontmatter 的单文件放入 `.ket/rules/` 和 `.ket/decisions/`，删除旧 `.meta.json`、`ket.json`、`iterations/`。
   - 运行新建的 `ket check --strict` 和 `ket context --files "**"` 验证自举通过。

## 4. 验收标准与验证命令

### 必须覆盖的单元测试
- `internal/doc`：Frontmatter 合法/非法/未知字段/多行与行内数组解析、glob `**` 匹配与特异性排序。
- `internal/cli`：
  - `init` 幂等性与已有文件不覆盖。
  - `add` 自动编号、重复 slug 拒绝、默认 `paths` 与 `--draft`。
  - `context` 三模式（`--base/--head`、`--worktree`、`--files`）、权威 vs. 草稿隔离、未提交修改不污染默认输出、字节预算跳过超大文档并输出 `Omitted (budget)`、`--json` 同时返回 `markdown` 与结构化字段。
  - `check` 语法错误返回退出码 `1`、`verified_at` 过期检测与 `--strict` 退出码、`unmapped_files` 忽略 `config.yaml` 中 `ignore_paths`。
  - 离线约束：确认所有 Git 调用仍遵循禁用传输协议与 `pathguard` 边界。

### 验收命令
```sh
go vet ./...
go test -race -count=1 ./...
go build -o ./ket ./cmd/ket
./ket check --strict
./ket context --files "internal/cli/cmd_context.go" --max-bytes 16384 --json
```
