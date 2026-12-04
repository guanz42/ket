# 跨仓分析与 PR 治理（`cross-repo-governance`）

覆盖 `data_table` 数据契约、跨仓静态表引用扫描（`ket scan`）、路径级与启发式表级变更影响分析（`ket impact`）、核对点过期检查（`ket stale`），以及受保护 PR 门禁校验（`ket validate --governance-baseline`）。

## 受管文档

- [能力规则](rules.md)
- [ADR-002：本地优先离线快照与最小 CLI 写入边界](../../decisions/ADR-002.md)
- [ADR-003：Fail-Loud 评审前缺口发现与运行时表扫描过滤](../../decisions/ADR-003.md)

## 代码与规格锚点

- `docs/spec-v2.md`（KET v2 需求规格）
- `docs/v2-acceptance.md`（KET v2 工程验收记录）
- `examples/github-actions/README.md`（GitHub Actions 受保护 PR 示例）
- `internal/cli/{contracts,scan,impact,impact_table,stale,validate_pr}.go`、`examples/github-actions/**`
