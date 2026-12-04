# 评审前检查报告 — 002-impact-validate-snr

## 1. 触发条件与范围（Triggers & Scope）

- **任务标识：** `002-impact-validate-snr`（Issue #1：降低 `ket impact` 知识自身改动噪声与离线 `validate` 告警疲劳）
- **来源引用：** https://github.com/guanz42/ket/issues/1
- **固定知识基线 SHA：** `f5271178c3eabdb62a09361af0f119eca696956c`
- **固定代码基线 SHA（`main`）：** `f5271178c3eabdb62a09361af0f119eca696956c`
- **受影响能力：** `cross-repo-governance`（`ket impact`、受保护 PR 门禁 `validate_pr`）、`knowledge-lifecycle`（`ket validate`、`decisions`、`ket context`）
- **受影响数据契约 / 共享表：** 无（单仓 CLI 工具，无数据库共享表）
- **受影响仓库：** `main`
- **确定性 KET 检查结果（`2026-12-03`）：**
  - `ket doctor`：`KET READY | knowledge USABLE | governance UNVERIFIED`。
  - `ket context --task impact-validate-snr --format markdown`：`Discovery: LIMITED`（原因：`Q-003` 位于当前工作树、尚未提交至 `HEAD`）；`Rule coverage: enabled (4/4 recorded rule(s))`；`Readiness notices` 提示无关联数据契约（单仓 CLI 正常）；末尾额外输出 4 条 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED`（对应 `ADR-001`~`ADR-004`）。
  - `ket validate --task impact-validate-snr --as-of 2026-12-03 --json`：`status: "completed_with_issues"`，`0 errors, 0 warnings, 4 review_required`（全部 4 项均为离线常态 `KET_GOVERNANCE_UNVERIFIED`，致使 `decisions` 检查为 `NEEDS_REVIEW`）。
  - `ket stale --json`：`status: "completed"`，4 份能力规则均为 `NO_MAPPED_CHANGE`（0 条过期候选）。
  - `ket impact --base HEAD --worktree --json`：当前工作树 11 个新建知识文件（本任务 5 个 + 未跟踪 `Q-003`~`Q-005` 共 6 个）全部被标记为 `KET_IMPACT_UNMAPPED`（`REVIEW_REQUIRED`），`mapping_coverage: "NONE"`。
  - 历史回放 `ket impact --base 74fa1c9 --head f527117 --json`（`001-zh-cn-knowledge-docs` 迭代）：56 个变更文件中 39 个触发 `KET_IMPACT_UNMAPPED`（`REVIEW_REQUIRED`），逐一核对全部为受管知识路径（`entrypoints` 4 个、`knowledge/{decisions,iterations,questions,references}/**` 25 个、`knowledge/templates/**` 10 个），无任何未映射业务代码。

## 2. 已有权威依据（Existing Evidence）

- **权威规则（`recorded` + `written` / `oral_recorded`）：**
  - `knowledge/references/cross-repo-governance/rules.md`（来源：`docs/spec-v2.md`、`internal/cli/impact.go`、`internal/cli/validate_pr.go`）：`impact-complete` / `impact-partial` 要求按 `impact_rules` 匹配变更路径（重命名同时匹配旧/新路径）并列出未映射变更路径（`KET_IMPACT_UNMAPPED`）；受保护 PR 门禁从 `--governance-baseline` 读取受保护规则与 `policy.ci.declaration_required_paths`，对 `breaking_contract` 要求 `accepted` ADR 并输出稳定 `review_items` ID。
  - `knowledge/references/knowledge-lifecycle/rules.md`（来源：`docs/spec-v2.md`、`internal/cli/context.go`、`Q-001`、`ADR-004`）：`accepted` ADR 进入 `AUTHORITATIVE` 分区；CLI 协议输出与 JSON Envelope 保持英文。
- **已采纳 ADR（`accepted`）：**
  - `ADR-001`：仅支持 `schema_version: 2`。
  - `ADR-002`：离线 `governance_status` 恒为 `UNVERIFIED`，Git 托管平台保持唯一审批真相源。
  - `ADR-003`：Fail-Loud 评审前缺口发现，避免真实盲区静默放行，同时通过分类与过滤（如 `--runtime-only` + 透明计数）降低噪声。
  - `ADR-004`：CLI 协议/诊断输出保持英文；尽量零 Schema 扩展。
- **基线代码核对（Step 2 Spec-to-Baseline Audit）：**
  - `schemas/v2/envelope.schema.json:20`：`diagnostics[].severity` 枚举仅为 `"ERROR" | "WARNING" | "REVIEW_REQUIRED"`，**不存在 `"INFO"`**；且 `schemas/v2/**` 列于 `ket.json` 的 `policy.ci.declaration_required_paths`。
  - `internal/cli/cli.go:90-99`：`Run()` 中只要 `len(a.response.Diagnostics) != 0`（不论是 `WARNING` 还是 `REVIEW_REQUIRED`），顶层 `response.Status` 即为 `"completed_with_issues"`；仅当 `Diagnostics` 为空且 `code == 0` 时返回 `"completed"`。
  - `internal/cli/validate.go:85, 126-144, 398-400`：`validateDecisions()` 对每个 `status == "accepted"` 的 ADR 调用 `v.review("KET_GOVERNANCE_UNVERIFIED", ...)`，直接把 `decisions` 检查置为 `NEEDS_REVIEW`。
  - `internal/cli/validate_pr.go:83, 157-164, 437-459, 535-554`：受保护 PR 门禁通过 `validatePrerequisiteADR()`（第 451 行）为 `breaking_contract` 所需的 `accepted` ADR 单独发出 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED`（回归测试覆盖于 `internal/cli/validate_pr_test.go:116`）；而 `reviewItems()` 会汇总本次 `validate` 产生的全部 `REVIEW_REQUIRED` 诊断。
  - `internal/cli/context.go:742-753`（对称路径核对）：`ket context` 加载每份 ADR 时，同样在第 752 行逐条调用 `s.review("KET_GOVERNANCE_UNVERIFIED", seed.path, ...)`，尽管 Markdown 正文头部与每个文档头已标注 `Governance approval stays UNVERIFIED` / `governance UNVERIFIED`。
  - `internal/cli/doctor.go:13, 18`：`ket doctor` 通过 `result["governance_status"] = "UNVERIFIED"` 与文本头 `governance UNVERIFIED` 表达离线未验证状态，不向 `diagnostics` 写入 `KET_GOVERNANCE_UNVERIFIED`。
  - `internal/cli/impact.go:151-164, 230-288, 338-349`：`mapChanges()` 目前对全部 `analysis.paths` 统一匹配 `impact_rules`，凡未命中规则均加入 `unmapped_files` 并发出 `KET_IMPACT_UNMAPPED`，再按 `mappingCoverage(len(analysis.paths), len(unmapped))` 计算 `mapping_coverage`。
  - `internal/cli/project.go:38-41, 229-231, 280-285` 与 `internal/cli/setup.go:40-52`：`cfg.Knowledge.directories()` 包含 6 个受管目录（`Tasks`、`References`、`Decisions`、`Questions`、`Contracts`、`Archive`），`cfg.Knowledge.Entrypoints` 包含入口 Skill，但 `setup` 生成的 `knowledge/templates/**` 不在 `layout.directories()` 中；此外知识根目录可能位于 Git 仓库子目录（`p.prefix != "."`）。
  - `internal/cli/validate_pr.go:110-119`：`validatePR()` 复用 `analyzeImpact()` 并将 `analysis.paths` 传给 `declarationPaths(cfg, v.repoID, analysis.paths)` 校验 `policy.ci.declaration_required_paths`（已核对：若将知识路径单独归类，**必须继续保留在 `analysis.paths` 中**，确保不绕过受保护 PR 策略）。

## 3. 冲突、覆盖缺口与跨仓触点（Conflicts, Coverage Gaps & Cross-Repo Touchpoints）

- **与 `Q-003` 备选方案的基线规格冲突（Step 2 关键发现）：**
  - `Q-003.md` 方案 A 设想将 `KET_GOVERNANCE_UNVERIFIED` 降级汇总为 1 条 `WARNING` 或 `INFO` 以避免长期停留在 `completed_with_issues`。但基线代码表明：
    1. Schema v2（`schemas/v2/envelope.schema.json:20`）没有 `INFO` 枚举值；
    2. 即使汇总为 1 条 `WARNING`，`internal/cli/cli.go:95-96` 仍会使顶层 `status` 保持 `completed_with_issues`（且 `decisions` 检查为 `WARN` 而非 `PASS`）。
  - 因此若要让健康的离线 `ket validate` 呈现干净的 `completed`，必须参照 `doctor.go:13` 在 `result` 中提供 `governance_status: "UNVERIFIED"` 字段而不在离线 `validateDecisions()` 写入诊断；或者接受保留 1 条 `WARNING` 且 `status` 仍为 `completed_with_issues`。
- **P4 对称路径一致性风险：**
  1. `ket context`（`internal/cli/context.go:752`）与 `ket validate`（`internal/cli/validate.go:399`）当前以相同方式逐条发出 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED`；若只调整 `validate` 而保留 `context`，日常运行 `ket context --task <slug> --format markdown` 仍会在末尾刷屏 N 条 `REVIEW_REQUIRED`。
  2. `ket validate --governance-baseline`（受保护 PR 模式）会先运行 `validateDecisions()` 再运行 `validatePR()` 并通过 `reviewItems()` 收集所有 `REVIEW_REQUIRED`；当前仓库中无关的 `accepted` ADR 也会借由 `validateDecisions()` 混入 `review_items`，而 `validatePrerequisiteADR()`（`validate_pr.go:451`）已专门负责为 `breaking_contract` 的前置 ADR 生成 `KET_GOVERNANCE_UNVERIFIED` 审查项。
- **P1 归属与路径范围边界风险（`ket impact`）：**
  1. 多仓项目中，外部业务仓（`repository.location == "external"`）不应将碰巧同名的 `SKILL.md` 或 `knowledge/` 路径误识别为 KET 知识目录；仅 `location == "self"`（且需考虑 `p.prefix != "."` 子目录部署）适用受管知识路径识别。
  2. `knowledge/templates/**` 在 `001-zh-cn-knowledge-docs` 中贡献了 10/39 条误报，但并未出现在 `cfg.Knowledge.directories()` 中（硬编码于 `setup.go:40-52`）；同时 `ket.json` 也不在 `impact_rules` 内。
  3. 需保护现有 `TestWorktreeImpactPreservesLayersAndGitlinks`（`mvp_b_test.go:179`，使用 `glob: "**"`）等测试：若 `impact_rules` 显式匹配了某知识路径，应优先保留规则匹配语义，避免破坏显式规则配置。

## 4. 待确认问题（Questions to Confirm）

### 4.1 既有未决问题

- **[`Q-003`](../../questions/Q-003.md)（`open`，owner：`guanz42`，due：`2026-12-17`）：** 离线 `ket validate` 下 `KET_GOVERNANCE_UNVERIFIED` 的报告粒度与严重级别。
  - **结合 Step 2 基线核对的细化选项（`ai_draft` 补充）：**
    - **选项 A1（推荐，零 Schema 变更 + 干净 `completed`）：** `ket validate` 的 `result` 统一包含 `governance_status: "UNVERIFIED"`（与 `ket doctor`、`validatePR` 一致）；离线 `validateDecisions()` 不再发出 `KET_GOVERNANCE_UNVERIFIED` 诊断（让无真实缺口的离线校验返回 `status: "completed"`、`decisions: "PASS"`、`0 for review`）；受保护 PR 门禁仍由 `validatePrerequisiteADR()`（`validate_pr.go:451`）对 `breaking_contract` 前置 ADR 发出 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED` 进入 `review_items`。
    - **选项 A2（汇总 1 条 `WARNING`）：** 离线 `validateDecisions()` 在存在 ≥1 份 `accepted` ADR 时仅发出 1 条汇总 `WARNING KET_GOVERNANCE_UNVERIFIED`（不改 Schema，`review_required` 降为 0，但顶层 `status` 仍为 `completed_with_issues`、`decisions` 为 `WARN`）。
    - **选项 B（维持现状）：** 保持每份 `accepted` ADR 逐条报 `REVIEW_REQUIRED`，仅调整摘要展示。

### 4.2 新增 `ai_draft` 待确认项

1. **`ai_draft` — `ket context` 对称路径是否同步降噪：**
   - **触发条件：** 任务关联能力存在多份 `accepted` ADR 时运行 `ket context --task <slug> --format markdown` 或 `--json`。
   - **基线证据：** `internal/cli/context.go:752` 对每份选中的 ADR 发出 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED`（本次运行输出 4 条），而 `context_output.go` 已在正文顶部和每条文档头标明 `Governance approval stays UNVERIFIED` / `governance UNVERIFIED`。
   - **待确认行为：** 确认 `ket context` 是否按与 `Q-003` 一致的策略同步消除逐条 `REVIEW_REQUIRED` 噪声，还是保持原样仅改 `ket validate`。

2. **`ai_draft` — `ket impact` 受管知识路径识别范围（`knowledge/templates/**` 与 `ket.json`）：**
   - **触发条件：** 在 `location == "self"` 仓库（含 `p.prefix != "."` 子目录部署）中修改 `knowledge/**`、`entrypoints`、`knowledge/templates/**` 或 `ket.json` 后运行 `ket impact`。
   - **基线证据：** `internal/cli/project.go:229-231`（6 个受管目录）与 `Entrypoints` 未包含 `internal/cli/setup.go:40-52` 生成的 `knowledge/templates/**`（在 `74fa1c9..f527117` 中占 10/39 条误报）及根目录 `ket.json`。
   - **待确认行为：** 确认受管知识路径归类集合是否为 `layout.directories()` + `Entrypoints` + `knowledge/templates/**`（仅限 `location == "self"`，按 `p.prefix` 拼接），以及 `ket.json` 是保持为未映射/需显式 `impact_rule`（因修改配置会影响治理规则），还是一并归类为受管知识文件？

3. **`ai_draft` — `ket impact` 输出字段与纯知识提交的 `mapping_coverage` 语义：**
   - **触发条件：** 变更中仅包含受管知识文件（0 个业务代码文件，如 `f527117`）或同时包含代码文件与知识文件；以及用户同时为某知识路径配置了显式 `impact_rules`。
   - **基线证据：** `internal/cli/impact.go:269-288`、`impact.go:338-349`（`mappingCoverage` 返回 `NO_CHANGES | FULL | PARTIAL | NONE`）与 `internal/cli/validate_pr.go:114`（`declarationPaths` 依赖 `analysis.paths`）。
   - **待确认行为：**
     - 显式 `impact_rules` 优先匹配；未命中规则的受管知识路径归入 `result.knowledge_files`（并在 `changed_files[]` 标记），不进入 `unmapped_files`、不触发 `KET_IMPACT_UNMAPPED`，同时保留在 `analysis.paths` 中以免绕过 `policy.ci.declaration_required_paths`。
     - `mapping_coverage` 仅按非知识路径（或未被归类为知识文件的路径）计算：纯知识改动（0 个未归类代码路径）时返回 `NO_CHANGES`（推荐，兼容现有枚举）还是返回 `FULL` / 新枚举？

## 5. 参与人、责任人与截止日期（Required Participants, Owners & Due Dates）

- **需参与确认人：** `guanz42`（`cross-repo-governance` 与 `knowledge-lifecycle` owner）
- **待决项排期：**
  - `Q-003`（含 `A1` / `A2` / `B` 细化与 `ket context` 对称路径确认）：owner `guanz42`，due `2026-12-17`
  - `ket impact` 范围与输出契约 2 项 `ai_draft` 确认（如需独立留痕，确认后可直接沉淀至 `01-design.md` 或新建 `Q-006`）：owner `guanz42`，due `2026-12-10`
