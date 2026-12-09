# KET v3 Specification (KISS Edition)

**Status**: Active (v0.3.0)\
**Schema / Format Version**: `v3` (Single-file Markdown + YAML Frontmatter)\
**Target**: Git 仓库内、面向 Coding Agent 与开发者的按路径路由、权威分级、带体积预算的知识上下文引擎。

## 1. 设计原则（KISS）

1. **单一职责**：只解决“按变更或目标路径给 Agent / 开发者组装准确、可信、可控体积的项目知识”这一件事。不做多仓表扫描、不做企业级 PR 审批治理、不做迭代任务管理系统。
2. **零配置可用**：只要仓库根存在 `.ket/` 目录即可运行，无需强制维护集中式 `ket.json` 或路由表。
3. **单文件即真相**：每条规则、决策或问题只对应 1 个 Markdown 文件，元数据写在文件顶部 YAML Frontmatter 中，彻底废除 `.md + .meta.json` 双文件与 10 个 JSON Schema。
4. **路径就地声明**：由每篇知识文档自己通过 `paths` glob 声明管辖代码范围，规则与代码目录同生共死。
5. **权威与草稿硬隔离**：只有**已提交 Git 快照 + `status: active`** 的文档进入 `AUTHORITATIVE` 区块；`draft` 与未提交工作树内容归入 `DRAFT`，绝不混入权威依据。
6. **离线确定性**：默认从固定 Git 提交读取知识快照（禁用 Git 传输协议与 lazy fetch），保证评审与复现结果确定。
7. **克制使用依赖**：选用成熟、可维护的库来替代自写复杂逻辑。引入前权衡代码简化收益、传递依赖和维护成本，保留单二进制交付与离线执行。

## 2. 目录结构

仓库根目录下的 `.ket/` 仅保留 3 个顶层目录（均为可选，按需存在）：

```text
.ket/
  rules/        # 项目规则、架构红线、接口与数据契约
  decisions/    # 架构决策记录（ADR）
  questions/    # 当前未决问题（Q-NNN）
  config.yaml   # 可选：仅用于覆盖默认预算或全局忽略路径
```

- 取消 `ket.json`、`references/`、`contracts/data/`、`iterations/`、`archive/`。
- `rules/` 下允许按模块建立 1 层子目录（如 `.ket/rules/engine/state-atomicity.md`），不强求按固定“能力 ID”建目录。
- `decisions/` 推荐命名 `NNN-<slug>.md`（如 `002-offline-snapshots.md`）。
- `questions/` 推荐命名 `Q-NNN-<slug>.md`（如 `Q-001-feishu-rate-limit.md`）。

## 3. 文档格式契约（YAML Frontmatter）

所有 `.ket/{rules,decisions,questions}/**/*.md` 必须以标准 `---` 包裹的 YAML Frontmatter 开头，仅允许以下 5 个字段（未知字段在 `ket check` 中报 error，防止拼写静默失效）：

```yaml
---
status: active          # 必填；枚举见下表
paths:                  # 必填（rules/decisions）；questions 可选
  - internal/engine/**
  - internal/state/**
verified_at: a1b2c3d    # 可选；上次与代码核对的 Git 提交 SHA（短或完整）
tags:                   # 可选；字符串数组，用于 ls 过滤
  - concurrency
summary: 一句话摘要      # 可选；在预算截断或 ls 列表时优先展示
---
```

### 字段语义与枚举

| 字段 | 适用目录 | 必填 | 允许值 / 规则 |
| :--- | :--- | :--- | :--- |
| `status` | 全部 | 是 | `rules`: `active \| draft \| archived`<br>`decisions`: `active \| draft \| superseded`<br>`questions`: `open \| resolved` |
| `paths` | `rules`, `decisions` 必填；`questions` 可选 | 条件必填 | 非空相对 POSIX glob 数组（不支持 `..` 或绝对路径）；`["**"]` 表示全局生效；`questions` 省略时匹配所有目标文件 |
| `verified_at` | 全部 | 否 | 合法 Git commit SHA（7–40 位十六进制）；`ket check` 用其检测对应 `paths` 是否在之后发生变更 |
| `tags` | 全部 | 否 | 小写字母/数字/连字符组成的短标签数组 |
| `summary` | 全部 | 否 | 单行字符串（≤ 160 字符），用于 `ket ls` 与预算省略摘要 |

> Frontmatter 仅接受简单标量与字符串列表。YAML 解析由 `go.yaml.in/yaml/v3` 完成，KET 负责校验字段、形状及语义。嵌套对象、锚点、别名和显式类型标签超出文档格式契约。

### 权威性分级（Eligibility）

| 区块 | 准入条件 | 默认是否输出 |
| :--- | :--- | :--- |
| `AUTHORITATIVE` | 来自固定 Git 提交（`--rev`，默认 `HEAD`）且 `status == active`（仅 `rules` / `decisions`） | 是 |
| `OPEN_QUESTIONS` | 来自固定 Git 提交且位于 `questions/`、`status == open` | 是（单列区块，提醒风险，不算权威规则） |
| `DRAFT` | 来自固定 Git 提交且 `status == draft`，或来自工作树未提交/已修改文件（开启 `--include-drafts` 时） | 否（需显式 `--include-drafts`） |
| 忽略 | `archived`、`superseded`、`resolved` | 否 |

## 4. 可选配置 `.ket/config.yaml`

文件不存在时全部使用内置默认值：

```yaml
default_max_bytes: 16384    # context 默认 Markdown 输出字节预算（范围 1024..262144）
ignore_paths:               # 计算未映射文件时忽略的代码路径 glob
  - "**/*_test.go"
  - "docs/**"
  - ".ket/**"
```

## 5. CLI 契约（5 个子命令）

全局参数：`--root <dir>`（覆盖仓库根探测，也支持 `KET_ROOT`）、`--json`（所有命令均支持统一 JSON 输出）、`--version`、`--help`。

### 统一退出码

| 退出码 | 含义 |
| :---: | :--- |
| `0` | 成功（无阻断错误） |
| `1` | 检查未通过（如 `ket check` 发现 Frontmatter 非法、路径语法错误、或启用 `--strict` 时存在过期规则/开放问题） |
| `2` | 输入参数错误、非 Git 仓库、Git 修订不可用、或 `.ket/` 未初始化 |

### 5.1 `ket init`

```sh
ket init [--force]
```

- 在当前 Git 仓库根目录幂等创建 `.ket/rules/`、`.ket/decisions/`、`.ket/questions/`。
- 若 `.ket/rules/` 为空，写入 1 份 `00-global-conventions.md` 示例（`status: draft`，`paths: ["**"]`）。
- 永不自动 `git add` / `git commit`。

### 5.2 `ket add`

```sh
ket add <rule|adr|q> <slug> [--paths "glob1,glob2"] [--draft] [--summary "TEXT"]
```

- `rule` 创建 `.ket/rules/<slug>.md`，也接受 `module/slug` 并按需创建一层模块目录。默认 `status: active`，带 `--draft` 为 `draft`。未传 `--paths` 时默认 `["**"]`。
- `adr`：扫描 `.ket/decisions/` 现有最大编号，创建 `.ket/decisions/<NNN>-<slug>.md`（默认 `status: active`，`--draft` 为 `draft`）。
- `q`：扫描 `.ket/questions/` 现有最大编号，创建 `.ket/questions/Q-<NNN>-<slug>.md`（固定 `status: open`）。
- 目标文件已存在时拒绝覆盖（退出码 `2`），创建完成后输出新建文件相对路径。

### 5.3 `ket context`

```sh
ket context --base <REV> [--head <REV>] [--rev <SHA>] [--max-bytes N] [--include-drafts] [--json]
ket context --worktree [--rev <SHA>] [--max-bytes N] [--include-drafts] [--json]
ket context --files <p1,p2,...> [--rev <SHA>] [--max-bytes N] [--include-drafts] [--json]
```

- **目标文件集合解析**（三选一，互斥）：
  - `--base REV [--head REV]`：取 Git 提交区间变更文件（`--head` 省略时默认 `HEAD`）。
  - `--worktree`：取当前工作树相对 `HEAD` 的已追踪变更 + 未追踪文件。
  - `--files p1,p2`：显式指定相对路径列表（支持传入 `**` 拉取全局规则）。
- **知识快照**：固定读取 `--rev`（默认 `HEAD`）上的 `.ket/` 树；仅当开启 `--include-drafts` 时叠加工作树中的未提交/草稿文件并标记 `source: worktree`。
- **路径路由与排序**：
  1. 用每篇文档的 `paths` glob 匹配目标文件集合。
  2. 输出排序优先级：**精确/更具体的规则** > **全局规则（`**`）** > **ADR** > **Open Questions** > **Drafts**（同优先级按路径字典序稳定排序）。
- **字节预算（`--max-bytes`，默认 `16384`）**：
  - 始终保留页首元信息（知识提交 SHA、目标文件数、未映射文件提示）。
  - 按优先级装入完整正文；单篇超出剩余预算时跳过该篇并继续尝试装入后续更小的文档，将跳过项记录到页尾 `Omitted (budget)` 列表（附路径与 `summary`）。预算非常紧时，Markdown 汇总未能逐条列出的省略文档，JSON 仍提供完整 `omitted_docs` 清单；若预算连元信息与省略汇总都无法容纳则退出 `2`。
- **输出模式**：
  - 默认输出干净的 Markdown，可直接注入 Prompt。
  - 加 `--json` 时返回结构化 JSON，**同时包含 `markdown` 正文字段**及 `knowledge_rev`、`target_files`、`unmapped_files`、`matched_docs`、`omitted_docs`、`open_questions`、`stale_docs`（不再互斥）。其中 `stale_docs` 针对已匹配的 `AUTHORITATIVE` 文档，对比 `verified_at` 与所选知识提交（`--rev`，默认 `HEAD`）。
  - 启用 `--include-drafts` 时，同一路径的已提交 `active` 规则和工作树修改版可同时出现在 `matched_docs` 中。下游索引使用 `(path, source)` 作为键，已提交版的 `source` 为 `git_tree`，工作树版为 `worktree`。

### 5.4 `ket check`

```sh
ket check [--base <REV> [--head <REV>] | --worktree] [--rev <SHA>] [--strict] [--json]
```

一次执行 3 项确定性检查：
1. **结构校验**：检查工作树中 `.ket/` 下所有 `.md` 的 Frontmatter 合法性（必填字段、状态枚举、glob 语法、重复编号、无未知字段）。结构错误始终返回退出码 `1`。
2. **过期检查（Staleness）**：默认读取工作树文档并对比 `verified_at..HEAD`；传入 `--rev <SHA>` 时读取该提交的知识快照并对比 `verified_at..<SHA>`（工作树仍接受格式校验）。带 `verified_at` 的 `active` 文档在其 `paths` 命中改动时标记为 `stale`。默认给出警告，启用 `--strict` 时遇到过期文档或本次检查范围内有开放问题返回退出码 `1`。
3. **影响与缺口提示**（当指定 `--base` 或 `--worktree` 时）：输出受影响的 `active` 规则/ADR、关联的 `open` 问题、以及未命中任何规则的 `unmapped_files`。

### 5.5 `ket ls`

```sh
ket ls [--status active|draft|open|archived|superseded|resolved] [--stale] [--tag <tag>] [--json]
```

列出工作树 `.ket/` 下所有知识文档的类型、路径、状态、`paths` 摘要、`verified_at` 是否过期（对比 `verified_at..HEAD`）以及 `summary`。

## 6. 底层安全与工程边界（沿用 v2 成果）

- 继续复用 `internal/snapshot`、`internal/gitlocal`、`internal/pathguard`、`internal/atomicfs`。
- 始终禁用 Git 传输协议（`GIT_ALLOW_PROTOCOL=""`、`--no-lazy-fetch`），绝不访问网络。
- 所有路径经 `pathguard.Valid` 校验，拒绝符号链接越界、绝对路径与 `..` 逃逸。
- `ket` CLI 仅在 `init` 和 `add` 时写文件，绝不自动执行 `git commit` / `git push`。
- 直接第三方依赖限于解析 Frontmatter 和配置的 `go.yaml.in/yaml/v3`，以及提供底层文件系统原语的 `golang.org/x/sys`。KET 负责字段和语义校验。构建需要 Go 1.26.0 或更高版本，工具链和依赖已在本地时可离线构建与测试。CLI 仍以单二进制交付。

## 7. 与 Fuga 的标准集成契约

- `pre_context`：`ket context --files "${FUGA_TARGET_FILES:-**}" --max-bytes 16384`
- `pre_code_review`：
  1. `ket context --base "$FUGA_BASE_SHA" --head "$FUGA_CHECKPOINT_SHA" --max-bytes 16384`
  2. `ket check --base "$FUGA_BASE_SHA" --head "$FUGA_CHECKPOINT_SHA"`
- `ket` 输出天然控制在下限内且带 `Omitted (budget)` 摘要，直接适配 `fuga` 钩子的 16 KiB 默认输出预算。
