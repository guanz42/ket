# 设计方案 — 002-impact-validate-snr

## 1. 已确认决策与范围（来源：`Q-003` 与 `guanz42` 2026-12-03 评审确认）

1. **离线 `ket validate` 降噪（`Q-003` 方案 A1）：**
   - `ket validate` 的 `result` 统一包含 `"governance_status": "UNVERIFIED"`（与 `ket doctor` 及 `validatePR` 语义一致）。
   - 移除 `internal/cli/validate.go` 中 `validateDecisions()` 针对每份 `accepted` ADR 逐条发出的 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED` 诊断；当不存在其他决策错误/待审项时，`decisions` 检查返回 `PASS`，健康的离线校验呈现干净的 `status: "completed"`（`0 errors, 0 warnings, 0 for review`）。
   - 保持 `schemas/v2/envelope.schema.json` 零改动（不新增 `INFO` 严重级别）。
   - 受保护 PR 门禁（`--governance-baseline`）行为完全保留：`validatePrerequisiteADR()`（`internal/cli/validate_pr.go:451`）继续对 `breaking_contract` 的前置 `accepted` ADR 发出 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED` 并进入 `review_items`（且仓库内无关的 `accepted` ADR 不再借由 `validateDecisions()` 混入 `review_items`）。

2. **对称路径 `ket context` 同步降噪：**
   - `ket context` 的 JSON `result` 顶层补充 `"governance_status": "UNVERIFIED"`（各 item 既有 `governance_status: "UNVERIFIED"` 与 Markdown 头部 `Governance approval stays UNVERIFIED.` 保持不变）。
   - 移除 `internal/cli/context.go:752` 在加载每份 ADR 时逐条发出的 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED` 诊断，使健康的 `ket context` 不再在 stderr/diagnostics 末尾刷屏。

3. **`ket impact` 受管知识路径识别范围（仅限 `self` 仓，排除 `ket.json`）：**
   - 仅当目标仓库配置为 `entry.Location == "self"` 时识别受管知识路径；外部业务仓（`location == "external"`）不应用此规则，防止误分类同名目录或 `SKILL.md`。
   - 支持知识根目录位于 Git 仓库子目录（`p.prefix != "."`）：先按 `p.prefix + "/"` 归一化为相对知识根的路径，再判断是否命中以下任一受管知识集合：
     - `cfg.Knowledge.directories()` 下的任意文件（`task_directory`、`references_directory`、`decisions_directory`、`questions_directory`、`contracts_directory`、`archive_directory`）；
     - `cfg.Knowledge.Entrypoints` 中声明的入口文件（如 `SKILL.md`、`{knowledge,development,review}/SKILL.md`）；
     - `knowledge/templates/**`（`ket setup` 生成的对象模板目录）。
   - **显式排除 `ket.json`：** `ket.json` 变更直接影响治理配置与规则，若无显式 `impact_rule` 覆盖，继续作为未映射路径提示 `KET_IMPACT_UNMAPPED`。

4. **`ket impact` 输出契约与 `mapping_coverage` 口径（纯知识改动返回 `NO_CHANGES`）：**
   - **优先级：** 先执行既有 `matchImpacts()` 匹配显式 `impact_rules`。若用户为某知识路径显式声明了 `impact_rule`，仍按规则命中并输出 `candidate_impacts`。
   - **单独归类：** 仅对未命中 `impact_rules` 的受管知识路径归入新增字段 `result.knowledge_files`（按字典序排序的 `[]string`），并在 `changed_files[]` 对应条目上标记 `"knowledge": true`（仅对归类为知识文件的条目输出 `omitempty`，重命名跨知识/代码边界时仅知识侧路径计入 `knowledge_files`，代码侧路径按常规映射或未映射处理），不计入 `unmapped_files`、不触发 `KET_IMPACT_UNMAPPED`。
   - **受保护 PR 门禁安全不变量：** `analysis.paths` 仍保留全部有效变更路径，确保 `validate_pr.go` 中的 `declarationPaths(cfg, v.repoID, analysis.paths)` 不会因知识归类而绕过 `policy.ci.declaration_required_paths`。
   - **覆盖率与文本摘要：**
     - `codePaths = len(analysis.paths) - len(knowledgeFiles)`，`mapping_coverage = mappingCoverage(codePaths, len(unmapped))`。
     - 当所有变更均为受管知识文件（`codePaths == 0`）时，`mapping_coverage` 返回 `"NO_CHANGES"`，且无 `KET_IMPACT_UNMAPPED` 诊断（`status: "completed"`）。
     - 文本输出在 `len(knowledgeFiles) == 0` 时保持现有格式 `<repo> impact | <N> paths | mapping <COV>` 完全兼容；当 `len(knowledgeFiles) > 0` 时显示 `<repo> impact | <codePaths> paths (<K> knowledge) | mapping <COV>`。

## 2. 修改文件清单与测试计划

- **代码改动：**
  - `internal/cli/impact.go`：新增 `isManagedKnowledgePath()`、`result["knowledge_files"]`、`changedFile.Knowledge`、`codePaths` 覆盖率口径与文本摘要格式化；保持 `analysis.paths` 完整。
  - `internal/cli/validate.go`：`result["governance_status"] = "UNVERIFIED"`；移除 `validateDecisions()` 中离线逐条 `KET_GOVERNANCE_UNVERIFIED` 诊断。
  - `internal/cli/context.go` & `internal/cli/context_output.go`：移除 `context.go:752` 逐条 `KET_GOVERNANCE_UNVERIFIED` 诊断；在 JSON `result` 中补充 `"governance_status": "UNVERIFIED"`。
- **单元与回归测试：**
  - `internal/cli/impact_snr_test.go`（新增）：
    1. `self` 仓纯知识改动（含 `knowledge/**`、`entrypoints`、`knowledge/templates/**`）：全部进入 `knowledge_files`，`unmapped_files` 为空，0 条 `KET_IMPACT_UNMAPPED`，`mapping_coverage == "NO_CHANGES"`，`status == "completed"`。
    2. `self` 仓混合改动（知识 + 已映射代码 + 未映射代码 + `ket.json`）：知识文件归入 `knowledge_files`，`ket.json` 与未映射代码进入 `unmapped_files` 并触发 `KET_IMPACT_UNMAPPED`，`mapping_coverage == "PARTIAL"`。
    3. 显式 `impact_rule` 覆盖某知识路径时优先命中 `candidate_impacts`，不重复归入 `knowledge_files`。
    4. 重命名跨越知识与代码边界（`knowledge/questions/Q-001.md` → `src/app.go`）：仅代码侧进入 `unmapped_files`；同在知识目录内重命名则两侧均进入 `knowledge_files`。
    5. `external` 仓中同名 `SKILL.md` / `knowledge/foo.md` **不会**被误归类为受管知识，仍报 `KET_IMPACT_UNMAPPED`。
    6. 子目录知识根（`p.prefix != "."`，通过 `--root <repo>/sub`）下 `sub/knowledge/...` 正确识别，根目录无关 `knowledge/...` 不误判。
    7. 受保护 PR 门禁（`--governance-baseline`）下若 `policy.ci.declaration_required_paths` 覆盖了受管知识路径，仍强制要求 `--change-declaration`（不绕过策略）。
    8. 离线 `ket validate` 与 `ket context` 在存在多份 `accepted` ADR 时返回 `status == "completed"`、`governance_status == "UNVERIFIED"`、`decisions == "PASS"`、0 条 `KET_GOVERNANCE_UNVERIFIED`；同时受保护 PR 门禁对 `breaking_contract` 前置 ADR 仍产出 `REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED` 及稳定 `review_items`（且仓库内其他无关 `accepted` ADR 不污染 `review_items`）。
- **知识回写计划：**
  - 新增 `knowledge/decisions/ADR-005.md` + `ADR-005.meta.json`（记录 `ket impact` 知识路径归类与离线 `governance_status` 降噪决策，关联 `source_questions: ["Q-003"]`）。
  - 更新 `knowledge/references/cross-repo-governance/rules.md` + `rules.meta.json` 与 `knowledge/references/knowledge-lifecycle/rules.md` + `rules.meta.json`，并回写 `Q-003.meta.json` 的 `written_back_to`。
