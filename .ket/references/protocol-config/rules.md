# 能力规则 — protocol-config

## 适用范围与状态流转

覆盖 KET v2 协议（仅 `schema_version: 2`）、严格 JSON 配置与对象解码、知识根发现优先级（`--root` > `KET_ROOT` > 从当前目录向上遍历至 Git 顶层；每层通过 `detectConfigRoot` 自动识别 `<dir>/.ket/ket.json` 与显式目录内的 `<dir>/ket.json`，两者并存时报 `KET_ROOT_UNAVAILABLE` 拒绝静默择一）、仓库路径解析优先级（`--repo-path` > 本机 `repo-bindings-v2.json` > `location: "self"`）、幂等 `ket setup`（默认落点 `<repo-root>/.ket/`）、三轴 `ket doctor` 诊断，以及 CLI 写入与退出码契约。

### `doctor` 三轴状态

- `environment_state`：`NOT_INITIALIZED` | `CONFIG_CONFLICT` | `CONFIG_WORKTREE_ONLY` | `NEEDS_MAPPING` | `READY` | `GIT_UNAVAILABLE`
- `knowledge_readiness`（基于已提交 `HEAD` 评估）：`EMPTY` | `CANDIDATE` | `USABLE`（要求至少存在一份可读的已提交 `recorded` 能力规则，且来源为 `written` 或 `oral_recorded`）
- `governance_status`：离线状态恒为 `UNVERIFIED`（审批真相保留在 Git 托管平台）

## 决策表

| 场景 ID | 触发条件 | 预期行为 / 待确认内容 | 来源 / Q-ID |
| --- | --- | --- | --- |
| `write-managed-valid` | `command_class=write_managed`, `input_state=valid` | 仅 `setup`、`task init`、`question init`、`adr init`、`repo bind/unbind` 使用原子原语写入受管文件；CLI 永不覆盖已有知识文件、永不原地修改既有受管知识文档，也永不执行 `git commit` 或 `git push`。在已配置项目重复执行 `ket setup` 返回 `already_configured` 且不改动任何文件；`setup` 不创建也不覆盖知识根下的自定义 `templates/**`，由脚手架命令在运行时优先读取。 | `docs/spec-v2.md`、`internal/cli/setup.go`、`internal/cli/scaffold.go`、`Q-002`、`Q-004`、`ADR-006`、`ADR-010` |
| `read-only-valid` | `command_class=read_only`, `input_state=valid` | `doctor`、`task status`、`context`、`validate`、`scan`、`impact` 与 `stale` 均为严格只读，绝不修改工作树文件或本机绑定。必要检查完成时退出 `0`，状态为 `completed` 或 `completed_with_issues`（存在 `WARNING` / `REVIEW_REQUIRED`）；非 `--json` 终端输出遵循 `ADR-004` 英文协议边界，在保留首行摘要兼容的同时提供分层明细与 `Next steps`。 | `docs/spec-v2.md`、`docs/quick-start.md`、Issue #5、Issue #6 |
| `deterministic-error` | `command_class=*`, `input_state=deterministic_error` | 确定性校验失败（Schema 错误、重复键/ID/表声明、缺配对文件、setup 冲突、收尾证据非法、缺少必选 PR 变更声明）退出 `1`（`status: "failed"`）。 | `docs/spec-v2.md`、`internal/cli/cli.go` |
| `incomplete-precedence` | `command_class=*`, `input_state=unavailable_or_invalid_config` | 非法 CLI 参数、无效或非 v2 的 `ket.json`，或必需 Git 提交/证据不可读时退出 `2`（`status: "incomplete"`）。退出码 `2` 优先于 `1` 和 `0`，同时保留已收集诊断与部分结果。 | `docs/spec-v2.md`、`internal/cli/cli.go` |

## 边界与异常

- **严格 JSON 解析：** 所有 Draft 2020-12 v2 Schema 均拒绝未知字段（`additionalProperties: false`）、重复键、无效 UTF-8、尾随 JSON 对象、非 v2 `schema_version` 以及不安全/逃逸路径（禁止 `..`、`.git` 以及要求相对路径处的绝对路径）。
- **默认知识根、每快照独立定位与安全边界（Issue #7、`ADR-008`、`ADR-010`）：** 新项目 `ket setup` 在未显式指定独立非根子目录时默认在 `<repo-root>/.ket/` 下生成 `ket.json`、唯一默认入口 `README.md` 及 6 个受管目录（`iterations`、`references`、`decisions`、`questions`、`contracts/data`、`archive`），`--dry-run` 不创建 `.ket/` 目录；若 `.ket` 被普通文件或符号链接占用（无论默认运行还是显式 `--root`/`KET_ROOT` 指向 `.ket`），均报 `KET_PATH_UNSAFE`（退 `1`）；并发首次 `setup` 遇到已创建的真实 `.ket/` 目录时自动重开并幂等收敛。自动发现时同目录 `ket.json` 与 `.ket/ket.json` 并存显式退 `2` 报错，显式 `--root <dir>` 优先选用直属 `ket.json` 以支持二选一。读取固定 Git 提交时通过 `resolveGitTree` 在各自快照树内定位知识根，保证历史回放与迁移 PR 正常执行。入口文件以 `ket.json` 的 `knowledge.entrypoints` 为准，已配置项目仍可保留 `SKILL.md` 自定义入口而不被 `setup` 改写。不保留旧 `knowledge/*` 默认布局兼容分支。
- **默认中文模板与零 Schema 扩展（`Q-002`、`ADR-004`、`ADR-010`）：** 通用工作流和手工建档模板随 Agent Skill 分发，任务、问题和 ADR 的脚手架默认使用 CLI 内置模板。项目可在知识根 `templates/**` 存放定制，`setup` 保留这些文件。语言定制通过项目模板完成。
- **受管目录隔离：** `ket.json` 中的受管目录（`task_directory`、`references_directory`、`decisions_directory`、`questions_directory`、`contracts_directory`、`archive_directory`）之间不得重叠或互相包含。
- **保留标识符与任务 slug（`ADR-009`）：** 仓库 `id` 不得为 `"knowledge"`。任务 slug（目录名、`task_slug`、`source_task` 与 CLI 参数）须满足 `^[0-9]{3}-[a-z0-9]+(?:-[a-z0-9]+)*$`（序号 `001`–`999`，拒绝 `000-` 与无编号格式）、最长 64 字符。阶段文件名排除 Windows 保留设备名。
- **非交互安全保护：** `ket setup` 除非传入 `--yes` 或 `--dry-run`，否则要求交互式终端确认；传入 `--json` 时 stdout 始终输出符合 `envelope.schema.json` 的结构化载荷。

## 跨能力约束

- 依赖 `snapshot-storage` 完成离线 Git 发现、`os.OpenRoot` 工作树访问，以及 `setup` 与 `repo bind/unbind` 的原子写入。
- 向 `knowledge-lifecycle` 与 `cross-repo-governance` 提供配置加载、根解析、Schema 解码以及 JSON Envelope / 退出码不变量。

## 来源与未知项

- **权威来源（`written` / `oral_recorded`）：** `docs/spec-v2.md`、`docs/stage-0.md`、`docs/quick-start.md`、提交 `d758e76a5623a31148f73a0b1c42562ef9568b7e`（v2 单协议）与 `bfcc528ec2ca5e95d943f4500a6f22aa3323be95`、已答复问题 `Q-002` / `Q-004`、Issue #5 / #6 / #7，以及 `ADR-001`、`ADR-002`、`ADR-004`、`ADR-006`、`ADR-007`、`ADR-008`、`ADR-009`、`ADR-010`。
- 核对基线：`main` 提交 `2ca6d76f14e221c2bd975a2fcdcc04bd60f47620`（`2026-12-07`；`verified_against` 由 `self` 仓动态锚定提交）。
