# 能力规则 — knowledge-lifecycle

## 适用范围与状态流转

覆盖 KET 四类知识对象（能力规则、待决问题 `Q-NNN`、决策记录 `ADR-NNN`、任务迭代）的完整生命周期、通用 Skill、对象模板与任务脚手架的默认中文文档生成约定，以及固定版本任务上下文组装（`ket context`）与确定性校验（`ket validate`）。

### 对象生命周期状态

- **能力规则：** `draft` → `recorded`（`recorded` 要求 `owners` 非空、`sources` 非空且 `provenance` 为 `written | oral_recorded`；`code_derived` 与 `ai_draft` 必须保持 `draft`）。
- **待决问题（`Q-NNN`）：** `open`（无 `answer`，可选 `due` 与 `interim_assumption`）→ `answered`（必填 `answer`：`summary`、`answered_by`、`answered_on`、`channel`、`recorded_by`；缺 `trace_ref` 触发 `WARNING`；`written_back_to` 为空触发 `KET_QUESTION_WRITEBACK_PENDING`）或 `dropped`（必填 `dropped_reason`）。
- **决策记录（`ADR-NNN`）：** `proposed` → `accepted` → `superseded`（`supersedes` 不可成环；`review_evidence` 为空的口头产品决策要求 `source_questions` 至少关联一条已答复 `Q-ID`）。
- **任务（`iteration.json`）：** `in_progress` → `closed`，收尾 `closure.disposition` 取值为 `updated | no_update_needed | deferred`。

## 决策表

| 场景 ID | 触发条件 | 预期行为 / 待确认内容 | 来源 / Q-ID |
| --- | --- | --- | --- |
| `authoritative-rules` | `object_provenance=written_or_oral_recorded`, `context_mode=*` | 固定知识提交（`HEAD` 或 `--knowledge-rev`）中已提交的 `recorded` 规则（`written`/`oral_recorded`）与 `accepted` ADR 进入 `AUTHORITATIVE` 分区，其中 `oral_recorded` 规则保留 `answered_by`/`recorded_by` 归属记录。 | `docs/spec-v2.md`、`internal/cli/context.go` |
| `candidate-rules` | `object_provenance=code_derived_or_ai_draft`, `context_mode=*` | `code_derived` 与 `ai_draft` 对象必须保持 `status: "draft"`；`ket context` 默认仅在 `CANDIDATE` 分区列出引用，仅当 `--format markdown` 且显式传入 `--include-candidates` 时展开其 Markdown 正文。 | `docs/spec-v2.md`、`internal/cli/context.go` |
| `task-draft-default` | `object_provenance=task_draft`, `context_mode=default_head` | 默认 `ket context --task <slug>` 将长期知识固定在 `HEAD`，仅将当前任务的工作树草案载入 `TASK_ONLY` 分区，并定向叠加当前任务 `related_questions` 引用且在工作树新建或实质修改的 `Q-ID`（`source_kind: "task_worktree"`、`CANDIDATE` 分区）；其他任务及未关联的工作树 `Q-ID` 严格隔离。 | `docs/spec-v2.md`、`internal/cli/context.go`、Issue #2 |
| `task-draft-pinned-only` | `object_provenance=task_draft`, `context_mode=pinned_rev_only` | 显式 `--knowledge-rev <full-SHA>` 仅回放该不可变提交，不包含任何工作树任务草案或工作树 `Q-ID`，以支持可复现的评审回放。 | `docs/spec-v2.md`、`internal/cli/context.go` |
| `task-draft-pinned-worktree` | `object_provenance=task_draft`, `context_mode=pinned_rev_with_worktree` | `--knowledge-rev <full-SHA> --include-worktree` 仅将当前任务的工作树草案及其 `related_questions` 引用的工作树新建/修改 `Q-ID` 叠加到固定提交之上，并记录路径、`task_worktree` 来源与 SHA-256 内容指纹。 | `docs/spec-v2.md`、`internal/cli/context.go`、Issue #2 |

## 边界与异常

- **快速上下文：** `ket context --worktree`、`--files` 和 `--base REV [--head REV]` 以固定知识提交的 `impact_rules` 选择能力和契约，复用来源分区、已采纳 ADR 和关联问题查询。快查隔离任务目录和工作树知识。工作树只用于发现目标路径，返回 `best_effort`。区间使用两个本地代码提交的差异，返回 `fixed_git_commits`，默认代码仓 `HEAD` 为区间终点。代码提交与知识提交独立解析。空目标或部分路径无映射时，返回 `LIMITED` 并提供导航。见 `docs/spec-v2.md` 和迭代 `016`、`018`。
- **Markdown 预算：** 默认 256 KiB，`--max-bytes` 设定 1024–262144 字节的渲染预算。稳定地优先保留权威规则、契约和 ADR，随后是当前任务、候选和历史引用。正文按整篇省略，摘要和导航完整保留。`Budget-omitted paths` 提示按需单读的文档。见 `docs/spec-v2.md` 和迭代 `018`。
- **受控脚手架与模板加载边界（`Q-004`、`ADR-006`、`ADR-008`、Issue #3、Issue #7）：** `ket task init`、`ket question init` 与 `ket adr init` 均从受 `os.OpenRoot` 约束的工作树 `templates/**` 读取自定义模板，仅在模板文件不存在时回退嵌入式 `skills.Files`。`ket task init` 在单仓项目中默认填充 `repositories`，并支持可重复且去重保序的 `--repo`、`--capability`、`--contract`、`--question` 强校验参数（未声明仓库/能力或缺失契约/问题退 `1`，非法格式退 `2`）。`ket question init` 与 `ket adr init` 同时扫描工作树与已提交 `HEAD`（若尚未提交知识树则安全跳过 `headTree` 扫描）自动分配下一个未占用编号，并通过 `atomicfs.PublishFilePair` 依次独占发布 `.meta.json` 与 `.md` 配对文件（第二步报错时尽力删除首文件；两文件之间并非跨文件原子，进程在两次发布间中断或删除失败可能残留单文件，与 `ADR-006`「零半成品」承诺的差异已登记 `Q-006`；永不覆盖已有文件、不原地修改已有 `iteration.json`）。
- **工作树 `Q-ID` 叠加与隔离边界（Issue #2）：** 在默认模式及 `--knowledge-rev <SHA> --include-worktree` 模式下，`ket context --task <slug>` 仅按当前任务 `related_questions` 定向读取工作树 `<questions_directory>/<Q-ID>.meta.json`（不扫描同能力下其他未关联的工作树 `Q-ID`）。若 `Q-ID` 在固定提交已存在且 `.meta.json` 与 `.md` 的 SHA-256 均未变化，继续保持 `git_tree` / `VERIFIED`；仅当固定提交缺失或任一文件发生实质修改时才激活工作树版本，采用单条替代（`source_kind: "task_worktree"`、`verification_scope: "worktree"`、`evidence_status: "UNVERIFIED"`、`content_sha256`、`overrides_snapshot`、`snapshot_consistency: "best_effort"`），同时保持 `CANDIDATE` 分区与默认折叠行为，在 `summary.open_questions[]`/`pending_writebacks[]` 补充 `source_kind: "task_worktree"` 并在 Markdown 首屏附加 `[worktree]` 标签。工作树 `Q-ID` 物理隔离于固定提交 `questionsByID`，绝不参与固定提交 ADR/规则的 `lacksOralEvidence()` 或 `recording_source` 权威资格判定；工作树元数据畸形时直接报 `KET_SCHEMA_INVALID`/`KET_QUESTION_INVALID`（不再误报 `missing_question`）。

- **默认中文知识文档生成边界（`Q-001`、`ADR-004`）：** 可安装 Skill（`.agents/skills/ket/**`）、CLI 脚手架模板（`skills/templates/**`）、`ket task init` 生成的 `00-index.md` / `00-knowledge-changes.md` 及本仓自举知识文档默认面向简体中文用户，同时保留协议字段名、JSON 枚举值、命令行参数与代码标识符原样；`ket context --format markdown` 的协议分区标题/摘要与 CLI 诊断输出保持英文以兼容协议解析与下游自动化。
- **离线治理未验证降噪边界（`Q-003`、`ADR-005`）：** 离线 `ket validate` 与 `ket context` 在 `result` 中统一报告 `governance_status: "UNVERIFIED"`（Markdown 正文保留 `Governance approval stays UNVERIFIED.` 提示），不再针对每份 `accepted` ADR 逐条发出 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED` 诊断，使健康的离线检查呈现干净的 `status: "completed"`（`decisions: PASS`）；受保护 PR 门禁（`--governance-baseline`）继续通过 `validatePrerequisiteADR()` 对 `breaking_contract` 前置 ADR 发出 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED` 进入 `review_items`。
- **规则覆盖与就绪度告警：** 当 `coverage_check: true` 时，`ket validate` 展开 `dimensions` 笛卡尔积并将缺失组合报告为 `KET_RULE_COVERAGE_GAP`（`REVIEW_REQUIRED`）；组合数超过 `10,000` 时将 `rule_coverage` 标记为 `NOT_RUN`。若 `recorded` 规则关闭覆盖检查、仅含单维度或全通配场景，将发出 `KET_RULE_COVERAGE_DISABLED`、`KET_RULE_COVERAGE_SINGLE_DIMENSION` 或 `KET_RULE_COVERAGE_TRIVIAL` 告警，同时 `ket context` 在摘要中呈现 `rule_coverage_summary` 与 `readiness_notices`。
- **到期检查边界（`--as-of YYYY-MM-DD`，Issue #6）：** `due < as-of` 的 `open` 问题触发 `KET_QUESTION_OVERDUE`（`REVIEW_REQUIRED`）；`due == as-of` 仍处于有效窗口期内。在 `--scope worktree` 下未显式传入 `--as-of` 时默认使用本地当天日期执行到期检查（JSON 透明记录 `as_of` 与 `as_of_source: "local_today"`）；`--scope baseline` 未传 `--as-of` 时严格保持无墙钟依赖的确定性 `NOT_RUN`。
- **任务 SSOT、三位序号命名、模板保留与只读汇总（Issue #5、`ADR-009`、迭代 `011`）：** 迭代目录名、`task_slug`、问题的 `source_task` 与 CLI 任务参数统一采用 `NNN-<主题>`（序号 `001`–`999`，拒绝 `000-` 与无编号格式），由研发工作流按当前最大序号加一分配。结构化任务状态、关联列表与收尾引用以 `iteration.json` / `.meta.json` 为唯一真相源；任务模板 `00-index.md` / `00-knowledge-changes.md` 仅保留增量背景、实现取舍与回写理由，填写与收尾时保留模板的标题、说明、小节和导航链接；只读命令 `ket task status <slug>` 实时聚合任务、关联能力规则、`Q-ID` 与收尾进度。可安装 Skill 显式约定「Agent-Executed, Human-Decided」协作模式与 ADR 克制沉淀原则。
- **可安装 Agent 入口边界（`ADR-010`）：** `.agents/skills/ket/SKILL.md` 是面向 Coding Agent 的入口。它须先验证 `ket 0.1.0`、`schema_version: 2` 与知识根发现行为，再按意图读取 Skill 包中的通用工作流，并按项目说明加载 `knowledge.entrypoints` 中的项目约定。`CONFIG_WORKTREE_ONLY` 仅进入工作树校验，初始配置提交后才启用固定上下文与基线校验。无任务评审优先用 `ket context` 快查固定知识提交，按需从同一提交单读被省略的规则或历史文件。Bootstrap 将源码观察保留为 `draft` / `code_derived`，Remember 按真实来源回写已确认结论或登记待决问题。CLI 缺失或不兼容时不得推测源码版本或擅自安装。
- **任务收尾约束（`Q-005`、`ADR-007`）：** `updated` 要求所有 `related_questions` 为 `answered` 或 `dropped`，且每条已答复问题的 `written_back_to` 目标被可读的 `closure.knowledge_refs` 覆盖；`closure.knowledge_refs[].knowledge_revision` 为可选字段——省略或为 `null` 时由 `ket validate` 在当前校验快照（工作树或 `--scope baseline` 固定提交树）核验目标路径可读，支持单提交收尾与 Squash/Rebase 兼容，显式填写完整 SHA 时继续校验对应历史提交树；`no_update_needed` 要求 `knowledge_refs` 为空且已答复问题已完成有效回写；`deferred` 要求填写非空 `issue_ref`、`owner` 与带类型 `target`（`date` | `iteration` | `milestone`）。
- **受管链接边界：** 受管目录内的 Markdown 链接不得跨任务目录越界（`KET_CONTEXT_SCOPE`）、断链（`KET_LINK_BROKEN`）或成环（`KET_LINK_CYCLE`）。

## 跨能力约束

- 依赖 `protocol-config` 提供严格 Draft 2020-12 Schema 解码，依赖 `snapshot-storage` 提供固定 Git 树与工作树隔离能力。
- 向 `cross-repo-governance`（`ket stale` 与受保护 PR 门禁）提供带 `verified_against` 的规则、能力声明与已采纳 ADR。

## 来源与未知项

- **权威来源（`written` / `oral_recorded`）：** `docs/spec-v2.md`、`docs/agent-integration.md`、`.agents/skills/ket/SKILL.md`、提交 `8dddbd9c8d3d6611791090b36220dca8ee5b5c41`、`064efd68951bab12eeb81124fa2cf3e1c10ecfbf`、`bfcc528ec2ca5e95d943f4500a6f22aa3323be95`、Issue #2 / #5 / #6 / #7、已答复问题 `Q-001` / `Q-003` / `Q-004` / `Q-005`，以及 `ADR-001`、`ADR-003`、`ADR-004`、`ADR-005`、`ADR-006`、`ADR-007`、`ADR-008`、`ADR-009`、`ADR-010` 与迭代 `011-preserve-task-template`。
- 核对基线：`main` 提交 `2ca6d76f14e221c2bd975a2fcdcc04bd60f47620`（`2026-12-07`；`verified_against` 由 `self` 仓动态锚定提交）。
