# KET v2 需求规格

> 历史记录。当前 CLI 与知识格式见 [v3 规格](spec-v3.md)，原文件可从 v2 Git 基线 `4719f58` 查阅。

本文定义 KET v2 的配置、知识对象、CLI 行为和试点验收。

## Problem Statement · 问题陈述

多团队长期维护的项目往往在开发、联调或测试时才发现规则缺口。例如订阅积分的起算日受渠道、短月、时区和生命周期共同影响，评审只覆盖常见组合时，研发需要重新找产品确认并修改实现。口头答复若只反映在代码里，下一次需求无法知道这条规则的来源和适用条件。多个仓库直接读写同一张表时，修改 migration 的开发者也可能漏掉报表仓和其他使用方。

研发需要在评审前看到可追溯的规则、仍待确认的问题及相关仓库和维护人，在答复到达后把结论回写到可复用的知识。试点用评审后规则遗漏、临时设计变更、跨仓遗漏、同迭代回写率衡量收益，同时记录维护人时、重复讨论和误报复核耗时。

## Solution · 解决方案

KET 在现有 Git 仓库中管理能力规则、待决问题、决策记录、数据契约和任务。开发者在评审前读取任务上下文，按能力定位已记录规则、待答复或待回写的问题，以及相关表、仓库与 owner。研发登记缺口和先行假设，收到答复后核对实现，回写规则或 ADR。下一个任务从固定知识提交读取这条结论及其来源。

Knowledge、Development、Review 三个 Skill 分别支持建库和收尾、研发过程中的缺口登记和回写、评审前检查。CLI 负责可重复的读取、校验和报告。共享表的人工声明、代码静态扫描和核对提交一起提供跨仓复核线索。产品在原渠道答疑，研发 owner 记录并核对，PR 评审和 Issue 跟踪继续由原平台处理。

## User Stories · 用户故事

1. 作为首次接入的开发者，我希望预览初始化变更并确认后执行，以便安全接入已有 Git 项目。
2. 作为项目维护者，我希望配置、任务和 ADR 采用同一版 Schema，以便编辑器和 CI 一致地校验。
3. 作为首次接入的开发者，我希望 `doctor` 分别报告环境状态和知识就绪度，以便知道该补仓库绑定、配置还是知识。
4. 作为开发者，我希望用一个任务 slug 开始工作，以便在关联信息尚未齐备时也能初始化任务。
5. 作为开发者，我希望明确关联能力、问题、契约和已有知识，以便让评审使用与任务有关的材料。
6. 作为开发者，我希望初始化后马上读到当前任务的草案，以便在提交前检查关联和评审资料。
7. 作为 Reviewer，我希望用固定知识提交复现评审上下文，以便核对当时可见的结论。
8. 作为协同开发者，我希望上下文隔离其他任务的草案，以便避免引用并行任务的临时决定。
9. 作为新接手者，我希望首屏看到能力、未决问题数、表、仓库和 owner，以便知道下一步读什么、找谁。
10. 作为 Coding Agent，我希望映射不足时看到 `LIMITED` 及原因，以便准确说明搜索范围。
11. 作为 Coding Agent，我希望在有需要时展开带来源的候选正文，以便用推断生成问题而不误用为既定规则。
12. 作为研发 owner，我希望用模板整理状态流转、决策表、异常和跨能力约束，以便不同团队复用同一套规则。
13. 作为研发 owner，我希望记录规则来源和最后核对的代码提交，以便接手人追溯结论并安排复核。
14. 作为 Reviewer，我希望对已登记的维度检查缺失组合，以便评审时追问具体边界。
15. 作为 Reviewer，我希望得到规则冲突、覆盖缺口、跨仓触点和应到场人的清单，以便组织评审。
16. 作为 Coding Agent，我希望给自己提出的场景标记 `ai_draft`，以便参会者区分已有材料和新发现。
17. 作为开发者，我希望从场景描述和关联能力快速起草一个有稳定 ID 的问题，以便评审和 PR 引用同一个缺口。
18. 作为 Reviewer，我希望看到直接关联任务的 open 问题及责任人、期限，以便指出尚未收敛的设计。
19. 作为开发者，我希望记录先行实现的假设并在 PR 引用 Q-ID，以便实际答复到达时对照当前实现。
20. 作为产品答疑人，我希望继续使用原沟通渠道，以便研发记录答复，无需我另行操作 KET。
21. 作为研发 owner，我希望记录口头答复的答复人、时间、渠道和记录人，以便以后追溯到真实来源。
22. 作为维护者，我希望看到已答复但待回写的问题，以便及时把结论纳入长期知识。
23. 作为维护者，我希望问题能链接到规则场景或 ADR，以便从答复追到实际生效的结论。
24. 作为开发者，我希望关闭任务时记录已提交的回写证据、无需更新的理由或延期目标，以便交接后续工作。
25. 作为 Reviewer，我希望在指定日期检查仍 open 的到期问题，以便重跑历史报告并得到一致结果。
26. 作为表 owner，我希望声明表的业务含义和读写方，以便相关团队理解字段语义和变更约定。
27. 作为多仓开发者，我希望用仓库 ID 绑定本机副本并固定检索提交，以便团队成员各自配置路径并复现结论。
28. 作为表 owner，我希望按表、契约或仓库扫描静态引用，以便核对人工声明并发现遗漏。
29. 作为表 owner，我希望从 migration 和 DDL 中发现尚未建档的表，以便补录数据契约。
30. 作为 Reviewer，我希望扫描报告明确列出未检索仓库、预算省略和方法局限，以便正确解读没有命中的声明。
31. 作为修改 migration 的开发者，我希望同时查询变更前后的表名以及其他仓库的引用，以便通知受影响的维护人。
32. 作为研发 owner，我希望看到核对提交之后触及规则或契约映射的代码变更，以便知道哪些知识值得重读。
33. 作为 CI 维护者，我希望固定输入得到稳定的 JSON、诊断和退出码，以便在 PR 展示可复核的报告。
34. 作为受保护 PR 的维护者，我希望在固定治理基线上校验变更声明，以便执行发布门禁。
35. 作为试点负责人，我希望对照历史案例并观察两个连续真实需求，以便判断问题发现和知识回写是否减少返工。
36. 作为试点负责人，我希望对同一批提交保存共享表的人工清单、扫描和复核结果，以便度量命中、漏报和误报。

## Implementation Decisions · 实现决策

### 交付范围与版本

- **阶段 0 业务试点。** 人工整理一个能力的规则、待决问题和共享表清单，补录有依据的历史结论，盲回放需求评审并取得基线。
- **知识闭环。** `setup`、`doctor`、`task init`、`task status`、`question init`、`adr init`、`context` 和 `validate` 支持五类知识对象和三个工作流（随可安装 `ket` Agent Skill 分发），覆盖问题登记、答复回写和下一任务复用。
- **跨仓复核。** 通过仓库绑定、scan 和路径级及表级 impact 定位影响，把表级影响与 stale 提示接入受保护 PR 报告。Reviewer 在原平台处理待复核项。
- 配置、任务、知识对象、本机绑定、变更声明和 JSON 输出使用 `schema_version: 2`。缺省目录和入口采用 v2 默认值，未创建的对象目录按空集合处理。已有配置的项目重复执行 setup 返回 `already_configured`。
- 项目共享配置保存能力 ID、owner、路径映射和扫描配置。本机绑定保存仓库位置，临时参数可覆盖本机位置。共享配置中的路径相对于知识根或对应代码仓根，避免记录个人绝对路径、密钥和配置自身的提交 SHA。
- 默认将知识库聚合在仓库根下的 `.ket/`（`knowledge_prefix: ".ket"`），从当前目录向上遍历至 Git 顶层自动发现 `.ket/ket.json`（同层同时存在 `ket.json` 与 `.ket/ket.json` 时报 `KET_ROOT_UNAVAILABLE` 退 `2`，显式 `--root` 优先选直属 `ket.json`），固定提交读取在各自快照树内独立定位知识根；保持非交互模式、`setup` 确认和原子发布。CLI 写入限于 `setup`、`task init`、`question init`（只增不改）、`adr init`（只增不改）与 `repo bind/unbind`（永不覆盖已有文件、不原地修改既有 `iteration.json`、不执行 Git 提交；其中 `question init`/`adr init` 通过 `PublishFilePair` 依次对 `.meta.json` 与 `.md` 执行单文件独占发布，第二步报错时尽力删除首文件，两文件之间并非跨文件原子——若进程在两次发布之间中断或删除失败可能残留单个文件，该实现与 `ADR-006`「零半成品」承诺的边界差异已登记 `Q-006` 待决）。对象正文由人或 Skill 在授权工作区编辑，知识和实现变更经原 Git 流程提交。
- 知识文档语言采用简体中文默认策略，且不扩展 `ket.json` Schema v2 或新增语言开关：Agent Skill、CLI 模板、任务脚手架默认使用简体中文，协议字段名、枚举值与代码标识符保持原样；`ket context --format markdown` 协议标题/摘要、诊断码、终端摘要与 JSON Envelope 保持英文。需要其他语言模板的项目可在知识根 `templates/` 存放自定义模板覆盖默认脚手架。
- 选择 Go 单二进制、本地 Git 和现有 SnapshotReader。沿用 macOS/Linux 构建、路径边界、固定对象读取和禁用 lazy fetch 的约束。扫描只读取普通文本文件，输出引用位置、分类和计数。
- Context 根据固定知识提交、长期知识目录、对象状态与来源判定权威资格。受保护的 PR 使用显式 `--governance-baseline` 和 `--change-declaration`。CLI 版本通过 `ket version` 或 `ket --version` 查询。

### 共享配置增量

| 字段 | 约定 |
| --- | --- |
| `knowledge.questions_directory`、`knowledge.contracts_directory` | 分别默认 `questions` 和 `contracts/data`（相对 `.ket/` 知识根目录）。新管理目录与其他管理目录互不包含。 |
| `capabilities[]` | 各项 `id` 唯一，`owners` 为非空字符串数组，可填写描述。缺省能力列表为空。 |
| `scan.table_sources[]` | 每项包含已登记的 `repository` 和 `globs`。缺省表来源为空。 |
| `scan.extra_patterns[]` | 可选。每项包含 `id`、RE2 `regex` 和指定表名捕获组的 `group`。 |
| `scan.ignore_globs` | 排除与表检索无关的路径。已声明的表来源仍须纳入读取范围。 |
| `scan.limits` | 通过 `max_files`、`max_file_bytes` 和 `max_total_bytes` 限制读取。基准起点为 100,000 个文件、单文件 1 MiB、总计 256 MiB，实际初值随性能基准校准。 |
| `staleness.enabled` | 缺省启用，控制 stale 的默认检查范围。validate 独立执行。 |

### 对象、状态和来源

- 增量对象使用 Markdown 正文及配对 JSON 元数据。规则、问题与契约以同名文件配对。使用 Draft 2020-12、`schema_version: 2` 和相对路径。严格拒绝未知字段、重复键、未知版本、无效 UTF-8 和尾随对象。问题 ID 使用 `Q-` 加至少三位数字，日期用 `YYYY-MM-DD`。仓库引用使用登记 ID，人员标识作为记录。
- **能力规则。** 整份规则记录能力、维护人、状态和 `provenance`，可选记录交互能力、契约和 `verified_against`。`recorded` 要求 owner 非空且有可追溯的 `written` 或 `oral_recorded` 来源。代码推断和 AI 起草分别标为 `code_derived` 和 `ai_draft`，保留 `draft`。
- **规则场景。** 可声明维度和场景。场景状态为 `defined`、`open` 或 `undefined`，分别记录来源、关联待处理 Q-ID 或在正文说明暂不定义的原因。待回写期间允许 open 场景指向已有答复的问题。启用覆盖检查时，按维度取值组合展开通配，缺口记 `REVIEW_REQUIRED`（`KET_RULE_COVERAGE_GAP`），组合超过 10,000 时记 `NOT_RUN`。对 `recorded` 规则关闭覆盖检查、仅含单维度或全部使用全通配兜底场景时，Fail-Loud 分别发出 `KET_RULE_COVERAGE_DISABLED`、`KET_RULE_COVERAGE_SINGLE_DIMENSION`、`KET_RULE_COVERAGE_TRIVIAL`（`WARNING`）。
- **待决问题。** 最小记录含 Q-ID、正文、能力、状态、提出人、提出日期和 owner。状态为 `open`、`answered`、`dropped`。open 可记录期限和先行假设，dropped 须有原因。answered 须有摘要、答复人、日期、渠道和记录人。缺 `trace_ref` 为 `WARNING`。口头答复展示 `oral_recorded`，并保留研发记录的出处。Skill 从场景描述和关联能力起草，创建目标为两分钟内。
- **回写。** `written_back_to` 指向本次快照或工作树中可读的受管理规则或 ADR 正文，可附场景锚点。缺回写为待复核，失效的显式回写路径为错误。回写规则时同步更新场景状态及来源。先前实现与答复冲突时由研发登记修正工作。
- **决策记录。** ADR 使用 `proposed`、`accepted`、`superseded`，显式记录 `decision_kind` 和 `provenance`，可填写 `source_questions`。口头产品决策可通过已答问题追溯答复人及日期。平台记录审核事实。
- **数据契约。** 首期为 `data_table`，记录唯一的表声明、归属仓、owners、声明读写方、能力、变更约定和可选核对提交。读写方可限定路径。正文解释业务含义、状态、读写依赖和通知验证方式，原代码仓的 migration/DDL 保持结构定义来源。若项目声明了 `external` 代码仓但未建任何数据契约，Fail-Loud 发出 `KET_CONTRACTS_UNDECLARED`（`WARNING`）。
- **任务。** 沿用 `related_capabilities`、`related_contracts` 和 `knowledge_refs`，新增可选 `related_questions`。`ket task init` 单仓自动填充 `repositories`，支持可重复强校验的 `--repo`、`--capability`、`--contract`、`--question` 参数，并优先读取知识根 `templates/task/` 自定义模板。只读命令 `ket task status <slug>` 实时聚合 `iteration.json`、关联规则、待决/超期/待回写问题与收尾状态。以 `updated` 收尾要求关联问题已处理，已答问题对应的回写目标被 `closure.knowledge_refs` 覆盖且可读；`closure.knowledge_refs[].knowledge_revision` 为可选字段——省略或为 `null` 时由 `ket validate` 在当前校验快照（工作树或 `--scope baseline` 固定提交树）核验目标路径可读以支持同提交收尾与 Squash/Rebase，显式填写完整 SHA 时校验对应历史提交树。`deferred` 记录既有 Issue、owner、目标和遗留 Q-ID。`no_update_needed` 给出理由，关联答复须已回写。
- 核对点使用仓库 ID、核对日期及可选 Git 对象 ID：`location: "external"` 外部代码仓仍强制必填完整 40/64 位 `revision`；`location: "self"` 自托管仓允许省略 `revision`，由 `ket stale` 在 `knowledge_revision` 上动态锚定该 `.meta.json` 的最后修改提交以兼容单提交与 Squash/Rebase。尚未核对的对象可省略核对点，owner 在实际复核后更新。受保护 PR 的 `change_declaration.knowledge_refs` 仍强制填写完整 `knowledge_revision`。

| 对象 | 放置与字段约定 |
| --- | --- |
| 能力规则 | 在参考资料目录下对应能力的目录维护 `rules.md` 和 `rules.meta.json`。可用 `rules-<topic>` 同名配对拆分主题。元数据的 `capability` 与目录一致。每个 defined 场景填写自身来源。recorded 的规则须有至少一条 `sources`，每条用 `type` 与 `ref` 指向文档、PR、Issue、Q-ID 或代码。 |
| 待决问题 | 问题目录下用 Q-ID 命名配对文件。元数据必填 `question_id`、`document`、`capability`、`status`、`raised_by`、`raised_on`、`owner`。可填 `asked_to`、`due`、`impact_repositories`、`source_task` 和 `interim_assumption`。找不到显式来源任务时待复核。 |
| 问题答复 | `answer` 包含 `summary`、`answered_by`、`answered_on`、`channel`、`recorded_by`，可填 `trace_ref`。渠道为 `oral`、`meeting`、`chat`、`other`。open 阶段省略 answer，dropped 阶段填 `dropped_reason`。`written_back_to[]` 每项含 `path` 和可选 `anchor`。 |
| 决策记录 | 在决策目录中用稳定 ID 和正文路径配对，例如 `ADR-001`。口头产品决策的 `review_evidence` 可为空，此时 `source_questions` 至少关联一条已答问题。 |
| 数据契约 | 用 `contract_id` 命名配对文件，`document` 指向同名正文。`kind` 为 `data_table`，包含 `tables[].name`、`owner_repository`、`owners`、`declared_writers`、`declared_readers`、`capabilities` 和 `change_rules`。读写数组允许为空，每项含登记的 `repository_id`，省略或留空 `paths` 表示仓库级使用。recorded 要求非空 owners 和书面或口头记录来源，依据记在正文。 |
| 任务与核对点 | 任务目录名、`task_slug`、问题的 `source_task` 以及 CLI 的任务参数均使用 `NNN-<主题>`，例如 `001-fix-access`。序号范围是 `001` 到 `999`（拒绝 `000-` 与无编号格式），主题由小写字母、数字及分隔用连字符组成，完整 slug 最长 64 个字符。`related_questions` 为去重的 Q-ID 列表，缺省为空。`closure.knowledge_refs[]` 含必填 `path` 与可选 `knowledge_revision`（省略表示当前校验快照）。`verified_against[]` 含必填 `repository_id`、`verified_on` 与可选 `revision`（仅 `location: "self"` 仓允许省略，`external` 仓必填完整 OID）。 |

场景用稳定 ID 定位。场景的 `when` 键必须属于声明的维度，取值来自该维度的唯一值列表或通配符 `*`。完成问题回写时一并更新场景状态，并用 Q-ID 追溯答复。覆盖检查统计场景登记情况，规则语义由研发 owner 核对。

### 接入、评审和确定性校验

- 新项目的 `setup` 默认在 `.ket/` 创建 `ket.json`、唯一默认入口 `README.md` 和 6 个受管目录（已有配置显式登记的入口继续保留和校验）。通用工作流和规则/契约手工建档模板随可安装 `ket` Agent Skill（`.agents/skills/ket/`）分发，任务/问题/ADR 脚手架默认模板随 CLI（`skills/`）分发且优先读取知识根 `templates/` 自定义模板。`doctor` 保留环境自检。从固定知识提交判断 `EMPTY`、`CANDIDATE` 或 `USABLE`，`USABLE` 要求至少一份符合状态与来源条件的长期规则可读。
- `context --task` 默认一次固定知识仓 `HEAD`，读取当前任务的工作树草案，并按当前任务 `related_questions` 定向叠加工作树中新建或实质修改的 `Q-ID`（标记 `source_kind: "task_worktree"`、保持 `CANDIDATE` 分区与 `[worktree]` 标签，不扫描未关联工作树 `Q-ID` 且不参与固定提交 ADR/规则的权威资格判定）。显式 `--knowledge-rev` 仅读取该提交，加 `--include-worktree` 才补入当前任务草案及关联工作树 `Q-ID`。工作树内容标记路径和 SHA-256 指纹。其他任务草案始终隔离。
- `context --worktree`、`context --files PATH[,PATH...]` 和 `context --base REV [--head REV]` 通过固定知识提交中的 `impact_rules` 选择能力和契约，复用任务模式的来源分区及关联知识查询，并隔离全部任务目录。`--worktree` 按代码仓 `HEAD` 收集暂存、未暂存和未忽略的路径，报告 `best_effort`。`--files` 接收可重复的仓库相对路径，无须检出目标代码仓。`--base` 比较两个本地代码提交的端点差异，`--head` 默认为代码仓 `HEAD`，返回 `mode: "range"`、`snapshot_consistency: "fixed_git_commits"` 及解析出的 `base_revision`、`head_revision`。知识提交由 `--knowledge-rev` 独立控制，默认知识仓 `HEAD`。工作树及区间模式排除受管知识路径。多仓项目用 `--repo ID` 选仓，外部仓可用 `--repo-path ID=ABS_PATH` 定位。三个快查模式与任务模式四选一。快查返回 `task_slug: null`、`repository_id`、有序的 `target_files` 与 `unmapped_files`。目标路径为空或存在未映射路径时输出 `LIMITED` 与导航。
- Context 根据显式关联选择规则、问题、契约和已有知识引用。摘要显示能力、去重后的 open 问题数、待回写项、相关仓库和表、owner、来源统计、`rule_coverage_summary`、`readiness_notices` 与省略原因，并在结果中统一报告 `governance_status: "UNVERIFIED"`。缺映射返回 `LIMITED` 和可用导航。直接关联 open 问题时提示设计尚未收敛。
- 已记录的书面规则和已记录的口头规则进入权威分区，口头规则显示记录来源。候选默认显示引用和原因，`--include-candidates` 展开独立候选正文。Markdown 默认预算为 262144 字节，`--max-bytes N` 要求使用 `--format markdown` 且 `1024 <= N <= 262144`。优先保留权威规则、权威契约、权威 ADR、任务正文、候选（问题优先）和历史引用，同优先级保留原顺序。按整篇省略放不下的文档，始终保留完整摘要、就绪提示和导航，因此仅页首已超预算时返回完整页首。`Budget-omitted paths` 最多列十个路径并提示剩余数量。显式设置预算时可同时使用 `--json` 返回结构化裁剪明细，预算只作用于 Markdown 渲染，`limits.max_markdown_bytes` 与 `omitted_references` 报告预算与已知省略。
- `validate` 默认检查工作树，`--scope baseline` 用同一固定知识提交读取配置、对象和目标，`--task` 限定任务并保留共享配置和依赖检查。离线 `validate` 与 `context` 通过结果字段 `governance_status: "UNVERIFIED"` 透明表达离线未验证状态，不再对每份 `accepted` ADR 逐条发出 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED`（使健康离线校验返回干净的 `completed`）；受保护 PR 门禁（`--governance-baseline`）仍对 `breaking_contract` 前置 ADR 发出 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED` 进入 `review_items`。缺配对文件、重复 ID 或表声明、不完整的答复、显式问题或 ADR 引用失效均为 `ERROR`。未声明能力及路径级影响规则中尚未建档的契约标为 `REVIEW_REQUIRED`。
- `validate --as-of YYYY-MM-DD` 对仍 open 的问题检查期限。期限早于指定日期为 `REVIEW_REQUIRED`（`KET_QUESTION_OVERDUE`），到期当日仍可处理。在 `--scope worktree` 下未传 `--as-of` 时默认使用本地当天日期执行到期检查（记录 `as_of` 与 `as_of_source: "local_today"`）；在 `--scope baseline` 下未传 `--as-of` 时保持无墙钟依赖的确定性 `NOT_RUN`。
- 复用 JSON Envelope 的 `schema_version`、`command`、`status`、`result` 和 `diagnostics`。检查项状态为 `PASS`、`FAIL`、`WARN`、`NEEDS_REVIEW`、`NOT_RUN`。必要检查完成且只有 warning 或 review 时退出 0，确定性错误退出 1，参数、配置或必要证据导致命令无法完成时退出 2。退出 2 优先，已发现的诊断和可用的部分结果继续返回。非 `--json` 终端输出保持英文协议边界，并提供分组明细与 `Next steps`。
- Coding Agent 默认采用 Skill-first 薄入口（`.agents/skills/ket/SKILL.md`）按意图路由至 Review、Development、Knowledge、Bootstrap 或 Remember，团队可通过共享 `AGENTS.md`（Codex 与 Claude Code `2.1.277`+ 在无 `CLAUDE.md` / `CLAUDE.local.md` 时直读）固定项目级约定。Review 工作流强制执行「规格与基线代码/DDL 对照核查 + P1–P4 失效模式探针 + Evidence Gate」，按五段式结构（触发条件与范围、已有权威依据、冲突/覆盖缺口与跨仓触点、待确认问题及 `ai_draft` 标记、参与人/责任人与截止日期）输出中文评审前报告；Development 查找或使用 `ket question init` 建立 Q-ID，登记先行假设，记录实际答复并核对实现，填写新建任务文档时保留模板结构；Knowledge 遵循「Agent 执行、人类拍板」、JSON SSOT 与 ADR 克制沉淀原则，负责带来源起草、回写核对、过期检查与任务收尾。

### 跨仓静态报告

- `scan` 和 `stale` 从同一固定知识提交读取配置和知识对象，默认知识仓 HEAD，可用 `--knowledge-rev` 指定。代码仓各自默认固定 HEAD，或通过可重复的 `--rev ID=SHA` 显式固定。显式提交不可读时报告仓库并退出 2，保留已完成仓库的结果。
- `scan` 默认检查所有契约表和已登记代码仓。支持按 `--contract` 限定契约、`--table` 补表、`--repo` 选仓、用 `--discover` 从配置的 migration/DDL 路径提取候选，以及用 `--runtime-only` 仅保留运行时代码与 `scan.table_sources` 命中（排除测试/文档噪声并将过滤数量透明记录到 `omitted` 的 `runtime_only_filter`）。去重后按是否存在契约标记 `declared`。表来源和忽略路径沿用路径 glob 规则，补充提取模式采用 RE2 并指定表名捕获组。扫描设文件数、单文件字节数和总字节数上限。
- 按表标识符边界匹配，标注 `path_kind`（`runtime` | `test` | `doc`）并分类为 DDL、疑似读取、疑似写入、ORM 或未知。按可判定角色比较人工声明和观测。未声明使用方给 `REVIEW_REQUIRED`。只有范围完整且未发现声明角色时给 `WARNING`。未绑定、不可读、超预算及 `--runtime-only` 过滤等范围及原因单列。
- scan 向 stdout 报告 `knowledge_revision`、各仓版本、表及契约、声明与观测差异、预算和省略。报告恒为 `coverage=PARTIAL`，说明动态 SQL、视图、触发器、存储过程、同步和报表任务及 ORM 映射等局限。
- `impact` 保留原路径级结果，对匹配表来源配置的变更提取表名。新增读新侧，删除读旧侧，修改和重命名检查相关两侧。用 `--base` 和 `--head` 或 `--worktree` 定义本仓差异（带 `--worktree` 且省略 `--base` 时默认以 `HEAD` 为基线，显式 `--base` 始终优先，JSON 透明记录 `base_requested_revision` 与 `base_revision_source`），其余仓按各自固定提交搜索，可用 `--search-repo` 限定范围。在 `location: "self"` 仓内，显式 `impact_rules` 始终优先匹配；仅未命中显式 `impact_rules` 的受管知识路径（6 个受管目录、`entrypoints` 与 `templates/**`，显式排除 `ket.json`）归入 `knowledge_files`（并在 `changed_files[]` 标记 `knowledge: true`），不计入 `unmapped_files`。`mapping_coverage` 按非 `knowledge_files` 路径计算：仅当所有变更路径均归入 `knowledge_files`（无任何命中显式规则或未映射的非知识路径）时返回 `mapping_coverage: "NO_CHANGES"`；若某受管知识文件命中显式 `impact_rules`（如规则显式映射 `.ket/README.md`），则该路径计入已映射路径（例如全命中时返回 `"FULL"`）。受管知识路径仍保留在 `analysis.paths` 中以免绕过 `policy.ci.declaration_required_paths`。
- 配置了表来源时默认启用表级 impact，默认搜索除被比较仓外的已绑定仓。报告契约、owner、仓库、路径及匹配数，标记 `extraction=heuristic` 和 `impact_assessment=UNDETERMINED`。命中表来源但无法提取表名时，记入 `unknown_tables` 并给 `REVIEW_REQUIRED`。报告列出未检索仓及原因。`--no-table-impact` 关闭表级扩展。
- `stale` 默认比较有核对点的规则和契约，可按能力或契约选择。`staleness.enabled` 默认启用，只控制 stale 默认范围。每仓对比核对点和目标提交，经 `impact_rules` 过滤；对 `location: "self"` 仓省略 `verified_against[].revision` 的对象，离线查询该 `.meta.json` 在 `knowledge_revision` 上的最后修改提交作为核对基线，若仓库为浅克隆且解析提交落于浅克隆截断边界则安全降级为 `UNKNOWN`（`reason: "shallow_history"`、`REVIEW_REQUIRED KET_STALE_UNKNOWN`）。映射命中为 `STALE_CANDIDATE`，完整比较无命中为 `NO_MAPPED_CHANGE`，缺绑定、缺映射、浅克隆截断或证据不可读为 `UNKNOWN`。报告提交对、样例路径和计数，证据不足时计数留空。语义是否仍适用由 owner 复核。

scan 的 `repositories[]` 为每个目标记录仓库 ID 及实际 revision 或未检索原因。`tables[]` 为每张表记录名称、是否已声明、可空的契约 ID、声明读写方、匹配和差异。匹配记录含仓库、路径、`path_kind`、分类、行号和匹配数。差异记录含仓库、角色、观测与声明依据。`limits`、`omitted[]` 和 `limitations[]` 分别记录实际预算、省略范围与原因（含 `runtime_only_filter`）、静态方法的局限。

stale 的 `objects[]` 按能力或契约 ID 排序，每项包含对象类型、ID、路径和 `comparisons[]`。每次比较记录 `repository_id`、`verified_revision`、`target_revision`、判定、匹配文件数和样例路径，无法比较时记录原因。

## Testing Decisions · 测试决策

- **主测试入口为 CLI。** 沿用现有临时 Git 仓测试和 CLI 执行入口，用真实提交与工作树验证 Markdown、JSON、诊断、退出码及文件状态。沿用 Schema fixture 覆盖结构约束，使用已有 Reader 和原子发布用例验证离线与文件边界。
- **协议与门禁。** 校验 v2 配置、对象、JSON 输出和 CLI 版本。验证重复 setup、doctor 对空库与候选的判定，以及受保护 PR 校验的失败路径。
- **Context。** 新建任务后立即读取，固定到任务创建前的提交后分别开关 `--include-worktree`。混合已记录书面规则、口头规则、候选和其他任务草案，验证来源分区、候选开关、映射不足时的摘要、预算省略提示和任务隔离。
- **问题回写。** 一个 Q-ID 覆盖 open、answered、回写和收尾。校验缺答复、缺沟通引用、待回写、无效路径、延期和已提交的回写证据，以及超期前一天、当日和未指定日期的边界。验证工作树、固定基线和选定任务依赖。
- **跨仓。** 固定知识仓和两个业务仓的提交，构造一张共享表，覆盖新增、修改、删除、重命名、旧表引用、未声明读方、默认范围内未绑定仓、动态 SQL 和预算省略。断言部分结果和原因、稳定排序、显式无效提交的退出码、路径级结果，以及三种 stale 判定。固定输入复跑，同步检查只读命令的文件状态。
- **工程验收。** macOS 和 Linux 复跑已有安全、快照、Schema 和 CLI 回归。沿用当前性能基线的测量方式，新增约五万文件的固定仓扫描基准。10 秒为待校准的初始目标，记录硬件、提交、预算、耗时和省略范围。
- **阶段 0 验收。** 取过去一至两个迭代为基线，建议至少十个已有确认依据的缺口。回放只提供当时可见的输入，再逐项核对命中、漏报、误报。试点团队在揭示答案前确认阈值，建议初值为命中率至少 70%、误报率至多 30%。小样本同时记录分子、分母和逐例依据。
- **知识闭环验收。** 同一能力连续两个真实需求走完评审前检查、缺口登记、答复回写。保存第二次需求实际复用的规则或 Q-ID，以及它影响的评审或实现选择。按同一口径比较基线指标，未观察到改善时记录根因并调整试点范围。
- **跨仓复核验收。** 至少一张真实多仓共用表，固定提交对照人工使用方清单并记录命中、漏报和误报。用真实 migration 验证通知触点，在真实迭代保留 stale 处理证据，在真实 PR 运行报告并保存 Reviewer 处理记录。

### 试点执行与记录

一轮试点选择一个近期有连续需求的能力，由研发 owner 汇总原始需求、评审记录、PR/Issue 和有依据的产品答复。基线与试点使用相同的计数方式。

| 指标 | 记录口径 |
| --- | --- |
| 评审后规则遗漏 | 按需求统计在开发、联调或测试中首次暴露的缺口。同一需求内同一根因只计一次。 |
| 临时设计变更 | 按实际改方案或代码的事件计数，保留缺口及 PR/Issue 关联。 |
| 跨仓遗漏 | 记录漏掉读写仓或联动仓引起的返工或缺陷，保留证据及与其他指标的关联。 |
| 同迭代回写率 | 当期已答且在期末前回写到可定位目标的问题数，除以当期已答问题数。分母为零时记「无样本」。 |

盲回放先保存评审报告，再揭示历史缺口核对表。命中须指出相同的触发条件和待确认行为。命中率以已确认且去重的历史缺口为分母，误报率以已裁定候选为分母，待核实项单列。每轮保留输入版本、逐项依据、裁定、耗时和调整决定。

真实需求试点保存首次 Context、评审问题清单、Q-ID、回写提交和第二个需求的复用证据。共享表试点先由表 owner 与仓库维护人列出已知读写方、证据路径与提交，再按同一批提交扫描。报告保留 CLI 版本、知识仓和代码仓的 SHA、参数、实际预算和省略范围，并记录 Reviewer 核实新增线索的结果。缺少证据的范围记为未知或未检索。

## Out of Scope · 非目标

- MVP-C 的 integrated/production Context、双快照、Integration/Release Manifest、逐仓集成判定、完整公共资格、更正链、不可变检查和完整 Change Declaration 治理。由明确的审计、追溯或合规需求触发重评。
- Web UI、常驻服务、向量索引、语义检索、在途变更聚合视图和新的审批或任务管理平台。
- 生产数据库连接、审计日志、运行时使用证据采集、执行或上传扫描源码。
- 产品使用 KET、产品签认流程、从代码或 AI 推断生成正式产品答复，以及 CLI 自动提交、推送或部署。

## 五类模板的正文骨架

| 对象 | 模板内容 |
| --- | --- |
| 能力规则 | 适用范围与状态流转、决策表、边界与异常、交互约束、来源与未知项。决策表每行包含场景 ID、触发条件、预期行为或待确认内容、来源或 Q-ID。 |
| 待决问题 | 标题含 Q-ID 和具体问题，正文包含场景与能力、备选理解及影响、先行实现和 PR、实际答复与回写位置。 |
| 决策记录 | 标题含 ADR ID 和结论，正文包含背景和来源问题、备选方案与取舍、决定及依据、受影响的场景和复核条件。 |
| 数据契约 | 表和归属仓、owner、DDL 位置、字段与状态语义、读写场景、变更通知与验证方式、待复核项。 |
| 任务 | 结构化元数据以 `iteration.json` 为唯一真相源（由 `ket task status` 汇总）。`00-index.md` 保留导航链接、SSOT 说明、背景与范围补充、实现取舍与上下文笔记；`00-knowledge-changes.md` 保留 SSOT 说明、可复用发现与回写理由、遗留风险与后续跟进；较长的评审或验收记录置于阶段笔记（如 `02-review.md`）并从索引链接。 |

## 一次需求中的协作示例

Review 读取任务上下文，发现月末订阅的短月起算日未定义，提出具体问题并标出应到场的 owner。Development 复用或新建 Q-ID。研发如需先行实现，在问题中记录暂按月末处理，并在 PR 引用 Q-ID。收到答复后，研发在原沟通渠道回贴摘要供回读，记录真实答复并核对实现。若答复仍待写入长期知识，保留 answered 并显示待回写。

研发更新对应规则场景或 ADR 并登记回写目标。Knowledge 运行 validate，核对回写提交和任务收尾记录。后续任务通过固定提交读取同一条规则，试点记录它实际改变了哪个评审问题、实现或测试。
