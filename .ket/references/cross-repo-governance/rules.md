# 能力规则 — cross-repo-governance

## 适用范围与状态流转

覆盖跨仓库静态分析与 PR 治理工作流：

1. **数据契约（`data_table`）：** 项目内唯一表声明、归属仓、维护人、已声明读写方（仓库级或路径级）与变更通知规则。声明了 `external` 仓库但未建任何数据契约的项目会触发 `KET_CONTRACTS_UNDECLARED`（`WARNING`）。
2. **静态表扫描（`ket scan`）：** 在固定提交（`HEAD` 或 `--rev ID=SHA`）上跨已绑定仓库比对声明使用方与静态代码观测，支持 `--discover` 与 `--runtime-only`。
3. **变更影响分析（`ket impact`）：** 评估路径级 `impact_rules`，并在配置 `scan.table_sources` 且未传 `--no-table-impact` 时补充启发式表级跨仓触点。
4. **知识过期检查（`ket stale`）：** 经 `impact_rules` 过滤比对 `verified_against` 核对点与目标提交，判定为 `STALE_CANDIDATE`、`NO_MAPPED_CHANGE` 或 `UNKNOWN`。
5. **受保护 PR 门禁（`ket validate --repo ... --governance-baseline ...`）：** 从 `--governance-baseline` 读取受保护规则与 `policy.ci.declaration_required_paths`，校验变更声明与 ADR 要求，整合表影响与过期报告，并输出稳定的 `review_items` ID 供托管平台审批。

## 决策表

| 场景 ID | 触发条件 | 预期行为 / 待确认内容 | 来源 / Q-ID |
| --- | --- | --- | --- |
| `scan-complete` | `analysis_mode=table_scan`, `evidence_completeness=complete_bound` | 恒定报告 `coverage=PARTIAL` 并列出静态局限（动态 SQL、视图/触发器/存储过程、ETL/同步任务、隐式 ORM）。未声明使用方标记 `REVIEW_REQUIRED`（`KET_SCAN_UNDECLARED_CONSUMER`），未观测到的声明角色标记 `WARNING`（`KET_SCAN_DECLARED_ROLE_UNOBSERVED`），`--runtime-only` 过滤计数透明记录在 `omitted`（`runtime_only_filter`）。 | `docs/spec-v2.md`、`internal/cli/scan.go` |
| `scan-partial` | `analysis_mode=table_scan`, `evidence_completeness=partial_or_unmapped` | 透明列出未绑定/未检索仓库及预算省略（`max_files`、`max_file_bytes`、`max_total_bytes`）；范围不完整时抑制 `KET_SCAN_DECLARED_ROLE_UNOBSERVED`；显式 `--rev` 不可读时退出 `2` 并保留已完成仓库的结果。 | `docs/spec-v2.md`、`internal/cli/scan.go` |
| `impact-complete` | `analysis_mode=change_impact`, `evidence_completeness=complete_bound` | 按 `impact_rules` 匹配变更路径（重命名同时匹配旧/新路径）。命中 `scan.table_sources` 时提取表名（新增读新侧、删除读旧侧、修改/重命名读两侧）并在其余已绑定仓检索，标记 `extraction=heuristic` 与 `impact_assessment=UNDETERMINED`。 | `docs/spec-v2.md`、`internal/cli/impact_table.go` |
| `impact-partial` | `analysis_mode=change_impact`, `evidence_completeness=partial_or_unmapped` | 列出未映射非知识变更路径（`KET_IMPACT_UNMAPPED`）；在 `self` 仓内显式 `impact_rules` 始终优先匹配，仅未命中显式规则的受管知识路径（6 个受管目录、`entrypoints` 与 `templates/**`，排除 `ket.json`）单独归入 `knowledge_files`（仅当所有变更路径均归入 `knowledge_files` 时返回 `mapping_coverage=NO_CHANGES`；若知识文件命中显式 `impact_rules` 则计入已映射路径，如全命中返回 `FULL`），将无法提取表名的 `table_sources` 差异记入 `unknown_tables`（`KET_IMPACT_TABLE_UNKNOWN`、`REVIEW_REQUIRED`），并说明未检索仓库及原因。 | `docs/spec-v2.md`、`internal/cli/impact.go`、`ADR-005`、`ADR-008` |
| `stale-pr-complete` | `analysis_mode=stale_and_pr_gate`, `evidence_completeness=complete_bound` | `ket stale` 将 `verified_against` 之后的映射变更判为 `STALE_CANDIDATE`（`REVIEW_REQUIRED`）或 `NO_MAPPED_CHANGE`。受保护 PR 门禁核验绑定到 base/head/governance SHA 的变更声明，对 `breaking_contract` 要求 `accepted` ADR（或授权 `emergency_exception`），并生成稳定 `review_items` ID。 | `docs/spec-v2.md`、`internal/cli/stale.go`、`internal/cli/validate_pr.go` |
| `stale-pr-partial` | `analysis_mode=stale_and_pr_gate`, `evidence_completeness=partial_or_unmapped` | `ket stale` 对缺绑定、缺 `impact_rules` 或提交不可读判为 `UNKNOWN`（计数留空并给原因）。受保护 PR 门禁在缺少/过期声明或缺 ADR 时退出 `1`，治理基线或提交不可读时退出 `2`。 | `docs/spec-v2.md`、`internal/cli/stale.go`、`internal/cli/validate_pr.go` |

## 边界与异常

- **`ket impact --worktree` 智能默认基线与终端可读输出（Issue #6）：** `ket impact --worktree` 省略 `--base` 时自动默认以 `HEAD` 为基线（不带 `--worktree` 仍要求显式 `--base`；显式 `--base` 始终优先），JSON 透明记录 `base_requested_revision`（省略时为 `null`）与 `base_revision_source`（`"head"` | `"explicit"`）。非 `--json` 终端输出保留既有首行与 `type\tid` 兼容格式，并在存在 `unmapped_files` 时直接分组展示具体未映射路径（最多前 10 条及省略计数）与 `Next steps`；`ket stale` 非 `--json` 输出在顶部展示状态计数并将 `STALE_CANDIDATE` / `UNKNOWN` 对象优先分组展示。
- **自托管仓 `verified_against` 自动锚定与浅克隆降级边界（`Q-005`、`ADR-007`）：** `verified_against[].revision` 对 `location: "external"` 外部代码仓仍强制必填 40/64 位 OID；仅 `location: "self"` 自托管仓库允许省略，由 `ket stale` 在固定 `knowledge_revision` 上通过离线 `git log -n 1 --format=%H <knowledge_rev> -- <meta_path>` 动态锚定该 `.meta.json` 的最后修改提交（兼容单提交更新与 Squash/Rebase 合并流）。若仓库为浅克隆且解析提交落于浅克隆截断边界，安全降级为 `UNKNOWN`（`reason: "shallow_history"`、`REVIEW_REQUIRED KET_STALE_UNKNOWN`）。
- **受管知识路径归类边界（`ADR-005`、`ADR-008`）：** `ket impact` 仅在 `location == "self"` 且按知识根前缀（`p.prefix`，默认 `.ket`）归一化后识别受管知识路径（`layout.directories()`、`entrypoints` 与 `templates/**`），显式排除 `ket.json`（如 `.ket/ket.json`）与外部仓（`location == "external"`）；显式 `impact_rules` 始终优先匹配（命中显式规则的知识文件计入已映射路径而非 `knowledge_files`，例如仅改知识文件且其中 `.ket/README.md` 命中显式规则时返回 `mapping_coverage: "FULL"`）；仅当所有变更路径均归入 `knowledge_files` 时返回 `mapping_coverage: "NO_CHANGES"`；受管知识路径继续保留在 `analysis.paths` 中以确保 `policy.ci.declaration_required_paths` 门禁不可绕过。
- **表来源优先于 `ignore_globs`：** 声明在 `scan.table_sources` 中的路径即使匹配 `scan.ignore_globs` 或 `--runtime-only` 过滤条件，仍始终纳入扫描。
- **默认扫描预算：** `100,000` 个文件、单文件 `1 MiB`、总计 `256 MiB`（macOS arm64 下 50,000 文件实测 p95 约 0.61 秒，详见 `docs/v2-acceptance.md`）。
- **受保护 PR 不可信分支防护：** 参考 GitHub Actions 工作流（`examples/github-actions/ket-protected-pr.yml`）仅检出受保护目标分支基线与固定 `KET_SOURCE_SHA`，绝不执行不可信 PR 分支脚本，并将评审人 `KET-REVIEW` 审批令牌绑定到精确的 base/head/governance SHA。
- **`staleness.enabled` 作用范围：** 仅控制 `ket stale` 默认筛选范围，不影响 `ket validate`。

## 跨能力约束

- 依赖 `protocol-config` 提供 `impact_rules`、`scan`、`staleness`、`policy.ci` 与仓库路径解析。
- 依赖 `snapshot-storage` 提供离线固定提交 Git diff 与静态扫描。
- 消费由 `knowledge-lifecycle` 维护的 `verified_against` 规则与 `accepted` ADR。

## 来源与未知项

- **权威来源（`written` / `oral_recorded`）：** `docs/spec-v2.md`、`docs/v2-acceptance.md`、`examples/github-actions/README.md`、提交 `b9ac207d74a6660735f500dcaaabe2f18019152a`、`da83500237b609482c4ef5a518e48fe56d5ce60f`、`8ac1fe52abdbbf29cd76c425baec8cdc2d59bb2c`、`bfcc528ec2ca5e95d943f4500a6f22aa3323be95`、Issue #1 / #6 / #7、已答复问题 `Q-005`，以及 `ADR-002`、`ADR-003`、`ADR-005`、`ADR-007`、`ADR-008`。
- 核对基线：`main` 提交 `2ca6d76f14e221c2bd975a2fcdcc04bd60f47620`（`2026-12-07`；`verified_against` 由 `self` 仓动态锚定提交）。
