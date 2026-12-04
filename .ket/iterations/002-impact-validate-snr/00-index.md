# 002-impact-validate-snr

[知识变更记录](00-knowledge-changes.md) · [设计方案](01-design.md) · [评审前报告](02-review.md)

## 需求与任务信息

- **任务标识（Task slug）：** `002-impact-validate-snr`
- **来源 Issue：** https://github.com/guanz42/ket/issues/1 （`[迭代 1] 降低 ket impact 知识自身改动噪声与离线 validate 告警疲劳`）
- **需求摘要：**
  1. `ket impact` 识别 `ket.json` 声明的受管知识目录、`entrypoints` 与 `knowledge/templates/**`（仅限 `self` 仓，排除 `ket.json`），将其自身改动单独归类为 `knowledge_files`，不与未映射业务代码混报 `KET_IMPACT_UNMAPPED`。
  2. `ket validate` 与 `ket context` 按 `Q-003` 方案 A1 统一在 `result` 报告 `governance_status: "UNVERIFIED"`，移除离线逐条 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED` 诊断，保持受保护 PR 门禁（`--governance-baseline`）不变。
  3. 补充单元测试与回归测试并回写长期知识。

## 关联能力与待决问题

- **关联能力：** `cross-repo-governance`、`knowledge-lifecycle`
- **待决问题（Q-ID）：**
  - [`Q-003`](../../questions/Q-003.md)：离线 `ket validate` 下 `KET_GOVERNANCE_UNVERIFIED` 的报告粒度与严重级别（`answered`，已回写至 `ADR-005` 与 `knowledge-lifecycle/rules.md#边界与异常`）

## 知识与规则基线版本

- **固定知识基线（`knowledge_base_sha`）：** `f5271178c3eabdb62a09361af0f119eca696956c`
- **权威规则：**
  - `knowledge/references/cross-repo-governance/rules.md`
  - `knowledge/references/knowledge-lifecycle/rules.md`
- **已采纳 ADR：** `ADR-001`、`ADR-002`、`ADR-003`、`ADR-004`、`ADR-005`

## 采用的知识与实现选择

- 遵循 `ADR-001`~`ADR-004` 与本次确认并沉淀的 [`ADR-005`](../../decisions/ADR-005.md)：
  - `internal/cli/impact.go`：新增 `isManagedKnowledgePath()`（`location == "self"` + `p.prefix` 归一化 + `directories()` / `Entrypoints` / `knowledge/templates/**`，排除 `ket.json`）、`result.knowledge_files`、`changedFile.Knowledge`、纯知识改动 `mapping_coverage: "NO_CHANGES"`，同时保留 `analysis.paths` 覆盖 `policy.ci.declaration_required_paths`。
  - `internal/cli/validate.go`、`internal/cli/context.go`、`internal/cli/context_output.go`：`result` 统一输出 `governance_status: "UNVERIFIED"`，移除离线逐条 `KET_GOVERNANCE_UNVERIFIED` 诊断，保留 `validate_pr.go` 的 `validatePrerequisiteADR()` 受保护 PR 审查项。
  - `internal/cli/impact_snr_test.go`：补充 8 组单元与回归测试覆盖全部边界与门禁行为。

## 已提交更新证据或收尾理由

- 已通过提交 `eb221c9654f8b98184111097e6c21443845f1b4d` 完成 `knowledge/decisions/ADR-005.md`、`knowledge/references/cross-repo-governance/rules.md` 与 `knowledge/references/knowledge-lifecycle/rules.md` 回写，任务已以 `status: "closed"`（`disposition: "updated"`）收尾（详见 [00-knowledge-changes.md](00-knowledge-changes.md) 与 [iteration.json](iteration.json)）。
