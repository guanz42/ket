# 阶段 1.1 基线核对评审报告（`013-baseline-reconciliation`）

## 1. 触发条件与范围（Triggers & Scope）

- **任务 slug：** `013-baseline-reconciliation`
- **实施前固定知识/代码基线 SHA：** `2ca6d76f14e221c2bd975a2fcdcc04bd60f47620`（`main`，工作树干净）
- **受影响能力：** `protocol-config`、`snapshot-storage`、`knowledge-lifecycle`、`cross-repo-governance`
- **数据契约 / 共享表：** 无（本仓为自托管单仓 CLI，无共享业务表）
- **关联仓库：** `main`（`location: "self"`）
- **实施前基线检查结果（`2ca6d76f14e221c2bd975a2fcdcc04bd60f47620`）：**
  - `ket doctor --json`（退出码 `0`）：`READY` / `knowledge_readiness: USABLE` / `governance_status: UNVERIFIED`（0 diagnostics）
  - `ket validate --scope baseline --knowledge-rev 2ca6d76f14e221c2bd975a2fcdcc04bd60f47620 --as-of 2026-12-07 --json`（退出码 `0`）：`completed`（0 errors, 0 warnings, 0 review_required）
  - `ket stale --json`（退出码 `0`）：`cross-repo-governance`（4 个测试文件变动）与 `snapshot-storage`（1 个测试文件变动）报 `STALE_CANDIDATE`（均为 `2d2a6c2..2ca6d76` 间面向 `README.md` / 编号 slug / `.agents/skills/ket` 的测试更新，无运行时实现变更）
  - `go test -count=1 ./...`（退出码 `0`）：全部通过（`atomicfs`、`cli`、`gitlocal`、`snapshot`、`schemas/v2`）
- **候选工作树校验证据（修订并登记 `Q-006` 后实测）：**

| 命令 | 结果与诊断摘要 | 退出码 |
| --- | --- | ---: |
| `ket validate --task 013-baseline-reconciliation --as-of 2026-12-07 --json` | `status: completed`、`scope: worktree`、`as_of: 2026-12-07 (explicit)`、`errors: 0`、`warnings: 0`、`review_required: 0`、`not_run: 4`、`diagnostics: []` | `0` |
| `ket validate --json` | `status: completed`、`scope: worktree`、`as_of: 2026-12-07 (local_today)`、`errors: 0`、`warnings: 0`、`review_required: 0`、`not_run: 4`、`diagnostics: []` | `0` |
| `ket validate --scope baseline --knowledge-rev 2ca6d76f14e221c2bd975a2fcdcc04bd60f47620 --as-of 2026-12-07 --json` | `status: completed`、`scope: baseline`、`errors: 0`、`warnings: 0`、`review_required: 0`、`not_run: 4`、`diagnostics: []` | `0` |
| `ket context --task 013-baseline-reconciliation --json` | `status: completed`、`Discovery: COMPLETE`、`Known omissions: 0`、`Rule coverage: enabled (4/4 recorded rule(s))`、`Open questions: 1`（定向叠加工作树 `Q-006 [direct] [worktree]`，提示设计尚未收敛）、`Pending writebacks: 0` | `0` |
| `ket impact --base 2ca6d76f14e221c2bd975a2fcdcc04bd60f47620 --worktree --json` | `status: completed_with_issues`、`9 paths (18 knowledge) \| mapping PARTIAL`；命中能力 `knowledge-lifecycle`（`.agents/skills/ket/**` 3 文件）；18 个 `.ket/{iterations,questions,references}/**` 归入 `knowledge_files`；6 条 `REVIEW_REQUIRED KET_IMPACT_UNMAPPED`（`.ket/ket.json`、`AGENTS.md`、`README.md`、`docs/agent-integration.md`、`docs/quick-start.md`、`docs/spec-v2.md`） | `0` |
| `ket task status 013-baseline-reconciliation` | `Task 013-baseline-reconciliation [closed] (task_worktree)`（`Closure: deferred`，关联 `https://github.com/guanz42/ket/issues/8`）；4 项能力均 `declared, recorded=1/1, coverage=1, verified_against=1`；`Questions (1 open, 0 overdue, 0 pending writeback): Q-006 [open, worktree] owner=guanz42 due=2026-12-14` | `0` |
| `ket stale --json` | `status: completed_with_issues`（仍基于已提交 `2ca6d76`）：`knowledge-lifecycle` / `protocol-config` 为 `NO_MAPPED_CHANGE`，`cross-repo-governance` / `snapshot-storage` 为 `STALE_CANDIDATE`（收尾提交生成后按该提交复核） | `0` |
| `go vet ./...` 与文档/Skill 回归测试、`git diff --check` | `go vet` 通过，4 项文档/Skill/模板回归测试通过，`git diff --check` 无格式错误 | `0` |

- **约束边界：** 仅收敛 Git 仓内当前有效工程契约、能力规则、索引与使用文档，并按 KET 工作流登记发现的未确认设计与实现冲突；不新增功能、不修改 Go 源码与 JSON Schema、不修改历史决策（`ADR-001`–`ADR-010`）/历史问题正文（`Q-001`–`Q-005`）/历史验收记录（`docs/stage-0.md`、`docs/v2-acceptance.md`）、不修改 Notion、不自动提交。

## 2. 已有权威依据（Existing Evidence）

- **已采纳 ADR（`accepted`）：**
  - [ADR-001](../../decisions/ADR-001.md)（v2 单协议，退役 v1 与 `public_ref`）
  - [ADR-002](../../decisions/ADR-002.md)（离线确定性快照、文件安全边界与初始最小写入边界）
  - [ADR-003](../../decisions/ADR-003.md)（Fail-Loud 覆盖/契约告警、`--runtime-only` 与 `path_kind`、基线代码核查 + P1–P4 探针 + Evidence Gate）
  - [ADR-004](../../decisions/ADR-004.md)（中文默认知识文档、英文 CLI 协议边界、零 Schema 扩展语言策略，来源 [Q-001](../../questions/Q-001.md)、[Q-002](../../questions/Q-002.md)）
  - [ADR-005](../../decisions/ADR-005.md)（`ket impact` 受管知识路径归类与离线 `governance_status: UNVERIFIED` 降噪，来源 [Q-003](../../questions/Q-003.md)）
  - [ADR-006](../../decisions/ADR-006.md)（修订 `ADR-002` 写入白名单，新增只增不改 `ket question init` / `ket adr init` 及 `atomicfs.PublishFilePair`，来源 [Q-004](../../questions/Q-004.md)）
  - [ADR-007](../../decisions/ADR-007.md)（同提交任务收尾、`self` 仓 `verified_against` 动态锚定与浅克隆 `shallow_history` 降级，来源 [Q-005](../../questions/Q-005.md)）
  - [ADR-008](../../decisions/ADR-008.md)（统一 `.ket/` 目录布局、自动发现、双配置冲突退 `2` 与每快照独立定位）
  - [ADR-009](../../decisions/ADR-009.md)（三位序号任务标识 `NNN-<主题>` 与历史迁移）
  - [ADR-010](../../decisions/ADR-010.md)（分离项目知识 `.ket/`、可安装 Agent Skill `.agents/skills/ket/` 与 CLI 内置模板 `skills/`）
- **其他已确认迭代决策与源码依据：** Issue #2（`context` 工作树 `Q-ID` 定向叠加）、Issue #5（任务文档 JSON SSOT 瘦身与 `ket task status`）、Issue #6（`validate` worktree 默认本地当天、`impact --worktree` 默认 `--base HEAD` 及终端可读输出）、`009-skill-first-delivery`（可安装 `ket` Skill 薄入口与共享 `AGENTS.md`）、`011-preserve-task-template`（保留任务模板结构）。
- **核查结论：** 对照 `schemas/v2/*.json` 与 `internal/{cli,atomicfs,snapshot,gitlocal,pathguard}/` 源码，发现 1 项未确认的设计承诺与实现边界差异（`ADR-006`「零半成品」vs `atomicfs.PublishFilePair` 两步逐文件发布，已登记 [Q-006](../../questions/Q-006.md)）；其余各项均与已确认决策及测试行为一致。

## 3. 冲突、覆盖缺口与基线核对矩阵（Conflicts, Coverage Gaps & Reconciliation Matrix）

| 核对项 | 决策来源 | 当前实现依据 | 存在差异的文档及位置 | 差异分类 | 处理方案 | 处理结果 |
| --- | --- | --- | --- | --- | --- | --- |
| 1. v2 单协议及 v1 / `public_ref` 退役 | `ADR-001` | `schemas/v2/common.schema.json`（`const: 2`）、无 v1 代码/Schema | 无有效文档残留 v1/`public_ref`（仅 `ADR-001` 与历史记录提及） | 历史记录，无需修改 | 核验确认有效文档无过时描述 | 已核实一致 |
| 2. 离线快照、文件安全与原子发布原语（含 `PublishFilePair` 崩溃窗口差异） | `ADR-002`、`ADR-006`（L18） | `internal/snapshot/*`、`internal/gitlocal/*`、`internal/pathguard/*`、`internal/atomicfs/publish.go:157-172`（`PublishFilePair` 逐个调用 `d.save(..., false)`，第二步失败时 `_ = unix.Unlinkat(...)` 尽力回滚） | `ADR-006.md:18` 承诺「零半成品」，但 `PublishFilePair` 在两次发布间进程中断或 `Unlinkat` 失败时可能残留单个 `.meta.json`；`docs/spec-v2.md:65`、`.ket/references/snapshot-storage/rules.md`（L9、L19、L35–L36）、`rules.meta.json` 与 `.ket/references/knowledge-lifecycle/rules.md:26` 原先遗漏或夸大了跨文件原子性 | 未确认的设计与实现冲突（`ADR-006` vs `PublishFilePair`）；已确认设计变更导致的文档滞后（原漏列 `PublishFile`/`PublishFilePair`） | 登记待决问题 [Q-006](../../questions/Q-006.md)（`ai_draft`）记录证据与备选方案（不修改 Go 源码或历史 `ADR-006`）；在 `docs/spec-v2.md`、`snapshot-storage/rules.md` + `rules.meta.json`、`knowledge-lifecycle/rules.md` 如实写清两步逐文件独占发布与崩溃残留边界；刷新 `verified_on` | 已修订文档并登记 `Q-006`（`ai_draft`，待人工决策） |
| 3. Fail-Loud 覆盖/契约告警、`--runtime-only`、`path_kind`、P1–P4 与 Evidence Gate | `ADR-003` | `internal/cli/rules.go`（L376–L408）、`contracts.go`（L220）、`context.go`（L1286–L1287）、`scan.go`（L115、L913）、`.agents/skills/ket/references/review.md` | `docs/spec-v2.md`（L85、L89、L108、L113、L118–L120、L125 缺失上述全部能力）；`docs/agent-integration.md`（L98 `ket scan` 速查漏 `--runtime-only`）；`docs/quick-start.md`（L117 未提示 `--runtime-only` 且缺少 `scan`/`stale` 使用节） | 已确认设计变更导致的文档滞后 | 修订 `docs/spec-v2.md` 补齐 ADR-003 契约；修订 `docs/agent-integration.md` 与 `docs/quick-start.md` 补齐 `--runtime-only` 说明 | 已修订 |
| 4. 中文知识文档默认策略、英文 CLI 协议边界与零 Schema 扩展 | `ADR-004`、`Q-001`、`Q-002` | `.agents/skills/ket/**`、`skills/**`、`internal/cli/task.go`、`context_output.go`、`schemas/v2/config.schema.json` | `docs/spec-v2.md`（未记载默认简体中文知识文档、英文 CLI 协议边界与零 Schema 语言策略）；`ADR-004.md` 提及历史文件 `docs/user-manual.md` 与 `knowledge/templates/**` | 已确认设计变更导致的文档滞后（`spec-v2.md`）；历史记录，无需修改（`ADR-004.md`） | 在 `docs/spec-v2.md` 补写语言策略与协议边界；保留 `ADR-004.md` 历史原文不动 | 已修订 |
| 5. `ket impact` 知识文件归类、显式映射优先与离线 `governance_status` 降噪 | `ADR-005`、`Q-003`、Issue #1、`ADR-008` | `internal/cli/impact.go`（L328–L344、L373–L396）、`impact_snr_test.go:125-150`（知识文件 `.ket/README.md` 命中显式 `impact_rules` 时返回 `FULL`）、`validate.go`（L76、L435–L467）、`validate_pr.go`（L451）、`context.go` | `docs/spec-v2.md`（L108–L112、L121–L122 原缺失离线降噪与 `knowledge_files` 归类，且初稿将 `NO_CHANGES` 写为过宽的「纯知识改动」）；`.ket/references/cross-repo-governance/rules.md`（L20 残留 `knowledge/templates/**` 且 `NO_CHANGES` 条件过宽、L42–L43 来源与核对基线滞后）；`cross-repo-governance/rules.meta.json`（L136 同上，`ket stale` 报 `STALE_CANDIDATE`） | 已确认设计变更导致的文档滞后 | 修订 `docs/spec-v2.md` 与 `cross-repo-governance/rules.md` + `rules.meta.json`：明确显式 `impact_rules` 优先，仅当所有变更路径均归入 `knowledge_files` 时返回 `NO_CHANGES`（命中显式规则的知识文件计入已映射路径），修正 `templates/**` 并刷新 `verified_on` | 已修订 |
| 6. `question init`、`adr init` 及完整 CLI 写入白名单 | `ADR-006`、`Q-004`、Issue #3 | `internal/cli/cli.go`（L316–L376）、`scaffold.go`、`task.go`、`atomicfs/publish.go` | `docs/spec-v2.md`（L61、L65 仍写 `CLI 写入限于 setup、task init、repo bind/unbind`）；`docs/agent-integration.md`（L5 安全边界仍写旧白名单，与 L95 自相矛盾）；`AGENTS.md`（L11、L13 能力代码锚点漏 `scaffold*.go` 与 `task*.go`）；`ADR-002.md` 保留历史初版表述 | 已确认设计变更导致的文档滞后（有效文档）；历史记录，无需修改（`ADR-002.md`） | 更新 `docs/spec-v2.md`、`docs/agent-integration.md`、`AGENTS.md` 完整写入白名单与代码锚点；保留 `ADR-002.md` 历史事实不动 | 已修订 |
| 7. 同提交任务收尾、`self` 仓核对点动态锚定与浅克隆降级 | `ADR-007`、`Q-005`、Issue #4 | `schemas/v2/{iteration,common}.schema.json`、`internal/cli/{validate,rules,contracts,stale}.go`、`internal/gitlocal/git.go`（`LastCommitForPath` / `ErrShallowHistory`） | `docs/spec-v2.md`（L90–L91、L100、L123 仍将 `knowledge_revision` 与 `verified_against[].revision` 写为始终必填，未写动态锚定与浅克隆 `shallow_history` 降级）；`.agents/skills/ket/assets/templates/rules/rules.md`（L30 未注明 `self` 仓可省略 `revision`） | 已确认设计变更导致的文档滞后 | 修订 `docs/spec-v2.md` 对应条款（并注明受保护 PR `change_declaration.knowledge_refs` 仍需完整 `knowledge_revision`）；补充 `.agents/skills/ket/assets/templates/rules/rules.md` L30 说明 | 已修订 |
| 8. `.ket/` 统一知识目录与自动发现 | `ADR-008`、Issue #7 | `internal/cli/project.go`（L27、L237–L331、L358–L430）、`setup.go`、`impact.go` | `docs/spec-v2.md`（L65、L106 未明确 `.ket/` 默认落点、自动发现双配置冲突退 `2` 与每快照独立定位）；`.ket/references/protocol-config/rules.md`（L17 残留 `knowledge/templates/**`）；`.ket/references/cross-repo-governance/rules.md`（L20 残留 `knowledge/templates/**`）；`Q-001`–`Q-005.md` 正文残留历史 `knowledge/...` 路径（`.meta.json` 已迁移） | 已确认设计变更导致的文档滞后（有效文档）；历史记录，无需修改（`Q-001`–`Q-005.md`） | 更新 `docs/spec-v2.md` 与两份能力规则；保留历史问题正文不动 | 已修订 |
| 9. 三位序号任务标识（`NNN-<主题>`）及历史迁移 | `ADR-009`、迭代 `010` | `schemas/v2/common.schema.json`（`taskSlug`）、`internal/cli/project.go`（L35、L680）、`cli.go`（L462）、`validate.go`（L241） | `.ket/references/protocol-config/rules.md`（L28 仍写旧正则 `^[a-z0-9]+(?:-[a-z0-9]+)*$`）；`.ket/references/protocol-config/rules.meta.json`（`sources` 漏 `ADR-009`）；`.ket/references/knowledge-lifecycle/rules.md` 与 `rules.meta.json`（未记载三位序号任务标识与 `011-preserve-task-template`） | 已确认设计变更导致的文档滞后 | 修正 `protocol-config/rules.md` L28 正则与边界说明，补充 `knowledge-lifecycle/rules.md` 及两份 `rules.meta.json` 来源 | 已修订 |
| 10. 项目知识、Agent Skill 与 CLI 通用资源分发边界 | `ADR-010`、迭代 `012` | `internal/cli/setup.go`、`skills/resources.go`、`skills/README.md`、`skills/templates/*`、`.agents/skills/ket/**`、`internal/cli/setup_v2_test.go` | `README.md`（L5 仍写 `Knowledge、Development 和 Review 三个 Skill 随 CLI 分发`）；`.ket/references/protocol-config/rules.md`（L17 仍写 `setup` 将 `knowledge/templates/**` 标记 `reuse`）；`.ket/ket.json`（L37 写 `embedded skills`、L103 写 `skill/template scaffolding`）；`.ket/references/{protocol-config,knowledge-lifecycle,cross-repo-governance}/index.md`（受管文档清单停留在 `ADR-001`–`004`，漏 `ADR-005`–`010` 与 `scaffold.go`/`task_status.go`） | 已确认设计变更导致的文档滞后 | 修订 `README.md`、`protocol-config/rules.md`、4 份 `index.md` 与 `.ket/ket.json` 描述文案 | 已修订 |
| 11. Skill-first 接入方式及最新 Agent 使用指南 | 迭代 `009`、`ADR-010`、commit `2bc418b` | `.agents/skills/ket/SKILL.md`、`.ket/README.md`、`AGENTS.md` | `docs/spec-v2.md`（L113 未同步 Skill-first 入口与共享 `AGENTS.md`）；`docs/agent-integration.md`（L3 仍写按项目加载三个 Skill、L96 漏 `context` 工作树 `Q-ID` 叠加、L98 漏 `--runtime-only`）；`docs/quick-start.md`（缺 `scan`/`stale` 简明示例与 `context` 工作树 `Q-ID` 叠加说明） | 已确认设计变更导致的文档滞后 | 同步修订 `docs/spec-v2.md`、`docs/agent-integration.md` 与 `docs/quick-start.md` | 已修订 |
| 12. `task status`、`--runtime-only`、`validate` 默认日期、`impact` 默认参数、`context` 工作树 `Q-ID` 叠加与模板保留 | Issue #2、#5、#6、迭代 `011` | `internal/cli/task_status.go`、`validate.go`（L61–L68）、`impact.go`（L214–L217、L262–L265）、`context.go`、`.agents/skills/ket/references/{development,knowledge}.md` | `docs/spec-v2.md`（L61、L107、L111 直接冲突：`未传日期时该检查为 NOT_RUN`、L121、L171 旧版任务模板骨架）；`.ket/references/protocol-config/rules.meta.json`（L112 `read-only-valid` 摘要漏 `task status`）；`.ket/references/knowledge-lifecycle/rules.md`（L45–L46 来源与核对基线滞后、漏记 `011` 模板保留规则）；`.agents/skills/ket/references/development.md`（L47）与 `knowledge.md`（L36）未区分 worktree 默认当天与 baseline/固定日期需显式 `--as-of` | 已确认设计变更导致的文档滞后 | 修订 `docs/spec-v2.md`、`protocol-config/rules.meta.json`、`knowledge-lifecycle/rules.md`、`.agents/skills/ket/references/{development,knowledge}.md` | 已修订 |
| 13. 历史验收记录与历史任务工作区 | 阶段 0、v2 验收、迭代 `001`–`012` | `docs/stage-0.md`、`docs/v2-acceptance.md`、`.ket/iterations/001`–`012` | 记录了执行时的路径（如旧 `knowledge/`、`CLAUDE.md`、无编号 slug `renewal-check`） | 历史记录，无需修改 | 严格保留历史事实与历史验收结果不修改 | 已核实保留 |

## 4. 待确认问题（Questions to Confirm）

- **已登记开放问题：**
  - **[Q-006](../../questions/Q-006.md)（`ai_draft`，`open`，`owner: guanz42`，`due: 2026-12-14`，能力 `snapshot-storage`）：** `ADR-006`（`decisions/ADR-006.md:18`）承诺 `PublishFilePair` 实现「零半成品」，但 `internal/atomicfs/publish.go:157-172` 为逐个发布文件并在第二次失败时尽力 `unlinkat` 回滚，若进程在两次发布之间中断或 `unlinkat` 失败仍可能残留单个 `.meta.json`。备选方案：方案 A（收敛设计表述为两步逐文件独占发布 + 最佳努力回滚，依赖 `ket validate` 暴露残留）或方案 B（后续另行立项修改实现/存储结构）。阶段 1.1 不修改 Go 代码，待人工决策。
- **需人工复核与决策的附加事项（`ai_draft` 提示）：**
  - **收尾状态说明：** 经本地复审确认后，已将 `Q-006` 关联至 [Issue #8](https://github.com/guanz42/ket/issues/8) 并以 `deferred`（`owner: guanz42`，`target: 2026-12-14`）完成任务收尾。
  - **`ket stale` 提交后复核：** `ket stale` 对 `self` 仓省略 `revision` 的 `verified_against` 动态锚定在已提交 `HEAD` 上；因此在人工审阅并提交本次修改前，`ket stale` 仍会对照 `2ca6d76` 报告 `cross-repo-governance` 与 `snapshot-storage` 为 `STALE_CANDIDATE`，提交后需按收尾提交复核确认收敛为 `NO_MAPPED_CHANGE`。
  - **CLI 模板边界说明：** 本次修订不修改 `schemas/v2/**`、不修改 Go 源码，也不修改 `skills/README.md` / `skills/templates/**`（保持本地已编译二进制 `./ket` 与内嵌资源字节一致）。

## 5. 参与人、责任人与截止日期（Required Participants, Owners & Due Dates）

- **参与人：** `@guanz42`（全部 4 项能力 owner 与维护者）
- **责任人与事项：**
  - `@guanz42` 复审本次修订 diff、候选工作树校验证据与核对矩阵，确认通过后再启动 Notion 设计基线同步（建议复审日期：`2026-12-10`）。
  - `@guanz42` 决策 [Q-006](../../questions/Q-006.md)（关联 [Issue #8](https://github.com/guanz42/ket/issues/8)，收敛 `ADR-006` 表述或另行排期代码改造，截止日期：`2026-12-14`）。
