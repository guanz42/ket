---
name: ket
description: 在 KET 项目中评审需求、设计或变更，按项目规则推进研发任务，跟踪 Q-ID，或把已确认的结论写回能力规则、数据契约或 ADR。也适用于用户明确要求为 Git 项目接入 KET。
---

# KET 项目工作流

受支持的 CLI 为 `ket 0.1.0`。在目标 Git 工作树运行 `ket version` 和 `ket doctor --json`，检查版本、顶层 `schema_version: 2` 和知识根发现行为。若命令缺失或不兼容，先停止拉取、构建和安装，说明所需能力并请用户提供兼容的 CLI，或确认源码提交与可执行文件目录。仅在用户确认后安装并重试。

- `READY` 或 `NEEDS_MAPPING` 表示已有已提交配置。以 `result.target_root` 为知识根，通常是仓库根下的 `.ket/`。使用同一个工作目录及 `--root` 或 `KET_ROOT` 选择运行后续命令。所需外部仓库未映射时，先按 doctor 诊断处理。
- `CONFIG_WORKTREE_ONLY` 表示配置只存在于工作树，尚无可供固定上下文或基线校验使用的已提交基线。使用 `result.target_root`，先运行 `ket validate --json`，按 Knowledge 工作流检查并提交初始配置。提交前可审阅工作树草案，但不得把未提交规则当作已记录权威依据，也不要运行依赖已提交基线的 `ket context` 或 `--scope baseline`。
- `NOT_INITIALIZED` 时，先检查仓库根是否存在 `.ket/ket.json`。若存在，按 CLI 不兼容处理。用户要求接入时按 [Bootstrap](references/bootstrap.md) 预览并初始化。普通评审或开发请求遇到未接入仓库时，只说明当前可用证据和接入选项。
- 遇到配置冲突、Git 不可用或诊断错误时，先处理相应诊断，再使用知识根。

以下路径相对于本 Skill 目录。按意图读取工作流，并根据项目说明和 `ket.json` 的 `knowledge.entrypoints` 补充项目约定。

| 用户意图 | 读取 |
| --- | --- |
| 评审需求、设计或变更 | [Review](references/review.md) |
| 研发任务、登记缺口或核对答复 | [Development](references/development.md) |
| 建库、更新规则或契约、起草 ADR、回写结论或收尾 | [Knowledge](references/knowledge.md) |
| 老项目首次接入 KET、冷启动生成规则与路径映射 | [Bootstrap](references/bootstrap.md) |
| 随手沉淀一条已确认规则、踩坑边界或待决问题 | [Remember](references/remember.md) |

有对应任务时，用 `ket context --task <slug> --format markdown` 加载关联知识。需要建立任务工作区时按 Development 工作流初始化。

## 无任务快速评审或开发

- 工作树当前改动用 `ket context --worktree --format markdown --max-bytes 16384`。
- 指定目标文件用 `ket context --files <path1,path2> --format markdown --max-bytes 16384`。
- 提交区间或 PR 用 `ket context --base <base-rev> --head <head-rev> --format markdown --max-bytes 16384`。

快查从固定知识提交读取规则，默认取知识仓 `HEAD`。无任务评审使用 doctor 的 `result.head_revision` 或用户指定的完整提交 SHA 作为 `--knowledge-rev`，并用相同 SHA 运行 `ket validate --scope baseline --knowledge-rev <SHA> --as-of <YYYY-MM-DD> --json`。看 `Discovery`、`Readiness notices` 和 `Budget-omitted paths`，在答复中说明核对范围。多仓项目用 `--repo <id>` 选仓，代码仓的区间端点与知识提交独立。

需要核对被预算省略的单份文件或指定历史提交中的内容时，再读取该文件。固定知识证据用 `git show <SHA>:<knowledge_prefix>/<path>` 单读，工作树草案仅用于了解当前编辑。

以固定 Git 提交下有来源的 `recorded` 规则和已采纳 ADR 为评审依据。将 Agent 提出的缺口标记为 `ai_draft`，附触发条件、基线证据和待确认行为，由项目负责人拍板。
