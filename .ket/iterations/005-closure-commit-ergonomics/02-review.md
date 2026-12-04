# 评审前检查报告 — 005-closure-commit-ergonomics

## 1. 触发条件与范围（Triggers & Scope）

- **任务标识：** `005-closure-commit-ergonomics`（Issue #4：优化任务收尾 `closure` 两步提交体验及 Squash/Rebase 兼容性）
- **来源引用：** https://github.com/guanz42/ket/issues/4
- **固定知识基线 SHA：** `6178ae48587735ae9c058984c51c132983bd0cdc`
- **固定代码基线 SHA（`main`）：** `6178ae48587735ae9c058984c51c132983bd0cdc`
- **受影响能力：** `knowledge-lifecycle`、`protocol-config`、`cross-repo-governance`（若 `verified_against` 解析需新增 Git 提交定位原语，另涉 `snapshot-storage`）
- **受影响代码与 Schema 路径：**
  - 若 `Q-005` 选方案 A（维持严格 SHA）：`skills/{knowledge,development}/SKILL.md`、自举副本及 `docs/user-manual.md`；
  - 若 `Q-005` 选方案 B（支持同提交收尾与 Squash 兼容）：`schemas/v2/iteration.schema.json`（**受保护路径** `policy.ci.declaration_required_paths`）、可选 `schemas/v2/common.schema.json`、`internal/cli/validate.go`、`internal/cli/stale.go`、`internal/cli/rules.go`、`internal/gitlocal/**`、对应测试、Skill 与新 ADR。
- **受影响数据契约 / 共享表：** 无（单仓 CLI 工具，无数据库共享表）
- **受影响仓库：** `main`
- **确定性 KET 检查结果（`2026-12-03`）：**
  - `ket doctor`：`KET READY | knowledge USABLE | governance UNVERIFIED`。
  - `ket context --task closure-commit-ergonomics --format markdown`：`Discovery: COMPLETE`，`Known omissions: 0`，`Rule coverage: enabled (4/4 recorded rule(s))`，`Open questions: 1`（`Q-005 [direct] [worktree] (knowledge-lifecycle) owner=guanz42 due=2026-12-17`），`Pending writebacks: 0`；同在工作树的 `task-init-scaffolding` 草案与 `Q-004` 严格隔离。
  - `ket validate --task closure-commit-ergonomics --as-of 2026-12-03 --json`：`status: "completed"`，`0 errors, 0 warnings, 0 review_required`（`governance_status: "UNVERIFIED"`，13 项本地检查全部 `PASS`）。
  - `ket stale --json`：`status: "completed"`，4 份能力规则全部 `NO_MAPPED_CHANGE`。
- **省略或未检索范围：** 无（单仓本地基线完整可读）。

## 2. 已有权威依据（Existing Evidence）

- **权威规则（`recorded` + `written`）：**
  - `knowledge/references/knowledge-lifecycle/rules.md`：
    - 任务收尾约束：`updated` 要求所有 `related_questions` 为 `answered` 或 `dropped`，且每条已答复问题的 `written_back_to` 目标被可读的已提交 `closure.knowledge_refs` 覆盖；`no_update_needed` 要求 `knowledge_refs` 为空且已答复问题已完成有效回写；`deferred` 要求填写 `issue_ref`、`owner`、`target`。
  - `knowledge/references/protocol-config/rules.md`：
    - 严格 JSON 解析（Draft 2020-12、`additionalProperties: false`、仅支持 `schema_version: 2`）；不可达 Git 提交退 `2`（`KET_GIT_REV_UNAVAILABLE`）。
  - `knowledge/references/cross-repo-governance/rules.md`：
    - `stale-pr-complete` / `stale-pr-partial`：`ket stale` 比对 `verified_against` 核对点与目标提交，提交不可读判为 `UNKNOWN`（`KET_STALE_UNKNOWN`）。
- **已采纳 ADR（`accepted`）：**
  - `ADR-001`：仅支持 `schema_version: 2`（如扩展 Schema 须保持 v2 向后兼容）。
  - `ADR-002`：离线确定性本地快照，CLI 永不自动 `git commit` / `git push`。
- **受保护路径约束（`ket.json:376-383`）：**
  - `policy.ci.declaration_required_paths` 将 `main` 仓库的 `schemas/v2/**` 列为受保护路径；任何对 `schemas/v2/**` 的修改在受保护 PR 门禁下须提供有效变更声明。
- **基线代码核对（Step 2 Spec-to-Baseline Audit）：**
  - `schemas/v2/iteration.schema.json:50-62` & `schemas/v2/common.schema.json:35-38`：`closure.knowledge_refs[]` 强制 `required: ["knowledge_revision", "path"]`，且 `knowledge_revision` 强约束为 40/64 位小写十六进制 `$defs/oid`。
  - `internal/cli/validate.go:295-358`：`closure()` 逐条调用 `v.gitTree(v.project, ref.Revision)` 打开历史提交树并验证目标文件存在、位于本项目长期知识目录且 UTF-8 合法，再写入 `validWritebackRefs[ref.Path]` 供 `updated` 校验核对 `written_back_to`。一旦 `ref.Revision` 在 Squash/Rebase 后变成孤立提交，`validate.go:308` 直接报 `EXIT 2 (incomplete)` + `KET_GIT_REV_UNAVAILABLE`。
  - `schemas/v2/common.schema.json:57-66` & `schemas/v2/{rules,contract}.schema.json:50-55`：`verified_against[]` 强制 `required: ["repository_id", "revision", "verified_on"]`，且 `revision` 同样强约束为 `$defs/oid`。
  - `internal/cli/stale.go:202-239, 435-449, 512-522`：`computeStaleDiff()` 调用 `repo.Resolve(ctx, verifiedRev)` 与 `repo.Changes(ctx, verifiedRev, targetRev, false)`；若 `verifiedRev` 不可达，返回 `verdict: "UNKNOWN"`、`reason: "verified_revision_unavailable"` 并报 `REVIEW_REQUIRED KET_STALE_UNKNOWN`。
  - `internal/cli/rules.go:206-218`：校验 `verified_against` 的 `repository_id` 已登记且 `verified_on` 为合法 `YYYY-MM-DD`，但当前未校验 `revision` 是否在当前提交可达（可达性校验延迟到 `ket stale`）。

## 3. 冲突、覆盖缺口与跨仓触点（Conflicts, Coverage Gaps & Cross-Repo Touchpoints）

- **P4 · 双点强耦合风险（只修 `closure` 不修 `verified_against` 仍存在两步提交税）：**
  - 本仓（`location: "self"`）在过去 3 次自举迭代（`001-zh-cn-knowledge-docs`、`002-impact-validate-snr`、`003-context-worktree-questions`）中，每笔 Commit 2 都同时做了两件事：（1）回填 `iteration.json` 的 `closure.knowledge_refs[].knowledge_revision`；（2）刷新受影响 `rules.meta.json` 的 `verified_against[].revision` 为 Commit 1 的 SHA。
  - 若只放宽 `closure.knowledge_refs` 而保留 `verified_against[].revision` 必须写已提交 SHA，自托管（`self`）仓库在更新规则的同一笔提交里依然无法填写当前提交自身的 SHA，且 PR 内提交的 SHA 在 Squash Merge 后仍会让 `ket stale` 报 `UNKNOWN`（`verified_revision_unavailable`）。
- **P3 · `verified_against` 外部仓 vs 同仓（`self`）的语义不对称：**
  - **外部代码仓（`location: "external"`）：** 代码仓与知识仓分离，外部代码仓合并后已有稳定的目标 SHA，不存在「单提交自引用」问题，且无法从知识仓提交历史反推外部代码仓提交——外部仓仍必须填显式 40/64 位 OID。
  - **同仓自托管（`location: "self"`）：** 若支持免填显式 SHA 的同提交核对点（例如省略 `revision` 或使用显式标记，语义为“以该 `.meta.json` 文件在 `knowledge_revision` 上的最后修改提交为核对基线”，通过 `git log -n 1 --format=%H <knowledge_rev> -- <meta_path>` 解析）：
    1. **Squash / Rebase 天然免疫：** 无论分支经历多少次 Rebase 或 Squash Merge，主干上该 `.meta.json` 的最后修改提交永远指向合入主干后的真实提交，后续代码改动仍能精准触发 `STALE_CANDIDATE`；
    2. **浅克隆边界（P3）：** 在 `git clone --depth=1` 浅克隆仓库中，`git log -n 1` 可能停在浅克隆截断点而非真实历史修改点，需检查浅克隆状态或在文档/诊断中降级为 `UNKNOWN`（`shallow_history`）或明确提示；
    3. **元数据无关改动风险（P4）：** 后续仅改 `rules.meta.json` 格式/文字却未重新核对代码时，最后修改提交会前移（但改动规则元数据本身须经 PR 评审，且显式 40 位 SHA 仍完全兼容保留）。
- **P1 · 受保护路径变更门禁（`schemas/v2/**`）：**
  - 方案 B 修改 `schemas/v2/iteration.schema.json`（及可选 `schemas/v2/common.schema.json`）会命中 `ket.json` 的 `policy.ci.declaration_required_paths`，实施与合并时必须配套受保护路径变更声明与新 ADR，且必须保持现有历史 `iteration.json` / `rules.meta.json` 100% 向后兼容。

## 4. 待确认问题（Questions to Confirm）

### 4.1 既有未决问题

- **`Q-005`（`open`，owner=`guanz42`，due=`2026-12-17`，[Q-005.md](../../questions/Q-005.md)）：任务收尾（`closure`）在两步提交与 Squash/Rebase 合并流下的策略？**
  - **方案 A（维持严格提交 SHA 校验 + 补齐工作流文档）：** `schemas/v2/**` 零变更，维持不可变 SHA 强校验；在 Skill 与用户手册中明确两步提交及 Squash/Rebase 团队「主干合入后再提交收尾 commit / 合并前用 `in_progress` 或 `deferred`」的操作规程。
  - **方案 B（扩展 Schema 与校验，支持同提交收尾与 Squash 兼容 — 推荐）：** 放宽 `closure.knowledge_refs[].knowledge_revision`（可选，向后兼容既有完整 SHA），省略时由 `ket validate` 直接在当前校验快照（工作树 `v.reader` 或 `--scope baseline` 指定的提交树）中核验目标路径可读且覆盖 `written_back_to`；同时保持已填写显式 SHA 的历史记录原样校验。配套新 ADR 与 `schemas/v2/**` 变更声明。

### 4.2 新增 `ai_draft` 待确认项（仅当 `Q-005` 采纳方案 B 时生效）

1. **`ai_draft` — `closure.knowledge_refs[]` 同提交引用的 JSON 表达形态：**
   - **触发条件：** 任务在同一次提交内完成代码实现、知识回写与关单（`status: "closed"`, `disposition: "updated"`），填写 `closure.knowledge_refs[]`。
   - **基线证据：** `schemas/v2/iteration.schema.json:50-62` 当前为 `required: ["knowledge_revision", "path"]`，`internal/cli/validate.go:297-333` 按 `ref.Revision` 打开固定 Git 树。
   - **待确认行为：**
     - **方案 B1（推荐 — 将 `knowledge_revision` 设为可选字段）：** 仅填 `{"path": "knowledge/references/.../rules.md"}`（省略或 `null` 表示同快照/当前提交验证），填写 40/64 位 SHA 时继续走指定提交树校验；结构最干净、无魔法字符串，且 100% 兼容历史文件。
     - **方案 B2（使用显式标记值如 `"knowledge_revision": "same_commit"`）：** 保持字段必填，但会改变 `oid` 联合类型并引入特殊哨兵字符串。

2. **`ai_draft` — `verified_against[].revision` 是否同步支持 `self` 仓同提交/Squash 兼容？**
   - **触发条件：** 单仓自托管项目（`location: "self"`，如 `ket` 本身）在同一笔提交中同时修改代码与 `rules.meta.json`，或通过 Squash & Merge 合入主干。
   - **基线证据：** `schemas/v2/common.schema.json:57-66` 强制 `verified_against[].revision` 为 `$defs/oid`；`internal/cli/stale.go:435-449, 512-522` 用该 SHA 做 `git diff`；Issue #4 目标范围明确提示“统筹评估 `closure.knowledge_refs[].knowledge_revision` 与 `verified_against[].revision`，避免只修其中一处导致仍需两步提交”。
   - **待确认行为：**
     - **方案 V1（推荐 — 仅对 `location: "self"` 仓允许省略 `verified_against[].revision`）：**
       - `schemas/v2/common.schema.json` 将 `verifiedAgainst.revision` 改为可选；
       - `ket validate` 校验：当 `repository_id` 对应 `location: "external"` 时仍**强制要求**显式 40/64 位 `revision`（否则报 `KET_RULE_INVALID` / `KET_CONTRACT_INVALID`）；仅当 `location: "self"` 允许省略 `revision`（语义：自动锚定该 `.meta.json` 文件在 `knowledge_revision` 上的最后修改提交 `git log -n 1 --format=%H <knowledge_rev> -- <meta_path>`）；
       - `ket stale` 在 `revision` 省略时动态解析该提交作为 `verified_revision` 执行常规 `impact_rules` 差异比较（并在浅克隆截断不可判定时安全降级为 `UNKNOWN`），实现单提交闭环且彻底兼容 Squash & Merge。
     - **方案 V2（本迭代仅放宽 `closure.knowledge_refs`，`verified_against[].revision` 保持必填 40/64 位 SHA）：** 最小化 `schemas/v2/common.schema.json` 与 `ket stale` 改动，但自托管仓刷新 `verified_against` 时仍需延后一笔提交或接受 `verified_against` 指向前一个提交。

3. **`ai_draft` — 历史 `iteration.json` 的 `knowledge_base_sha` 在 Squash/Rebase 下的校验行为确认：**
   - **触发条件：** 已关闭任务的 `iteration.json` 记录了 `knowledge_base_sha`（开发启动时的基线提交，一般为已合入主干的提交）。
   - **基线证据：** `internal/cli/validate.go:262-264` 仅校验 `knowledge_base_sha` 符合当前仓库 OID 格式，不要求该提交在本地 Git 对象库可达（已验证安全：不会因浅克隆或分支清理误报 `KET_GIT_REV_UNAVAILABLE`）。
   - **待确认行为：** 维持现状，不额外收紧 `knowledge_base_sha` 可达性校验。

## 5. 参与人、责任人与截止日期（Required Participants, Owners & Due Dates）

- **需参与确认人：** `guanz42`（`knowledge-lifecycle`、`protocol-config`、`cross-repo-governance` owner）
- **待决项排期：**
  - `Q-005`（收尾两步提交与 Squash/Rebase 策略）：owner `guanz42`，due `2026-12-17`（建议与 `Q-004` 一并拍板）。
  - 若选方案 B，确认上述 2 项 `ai_draft`（`closure.knowledge_refs` 表达形态、`verified_against` 是否同步支持 `self` 仓自动锚定）：owner `guanz42`，due `2026-12-10`。
