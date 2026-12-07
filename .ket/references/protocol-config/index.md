# 协议与配置（`protocol-config`）

覆盖 KET v2 协议 Schema（仅 `schema_version: 2`）、严格 JSON 解码、`setup` / `doctor` / `repo` 命令、CLI 写入边界与退出码优先级。

## 受管文档

- [能力规则](rules.md)
- [ADR-001：退役 KET v1 并统一采用 v2 单协议](../../decisions/ADR-001.md)
- [ADR-002：本地优先离线快照与最小 CLI 写入边界](../../decisions/ADR-002.md)
- [ADR-004：面向中文用户的默认知识文档语言与零 Schema 扩展策略](../../decisions/ADR-004.md)
- [ADR-006：扩展最小 CLI 写入边界以支持只增不改对象脚手架命令](../../decisions/ADR-006.md)
- [ADR-007：支持同提交任务收尾与自托管仓核对点自动锚定以兼容 Squash/Rebase](../../decisions/ADR-007.md)
- [ADR-008：统一 KET 默认知识库目录至单一 `.ket/` 入口并支持自动发现](../../decisions/ADR-008.md)
- [ADR-009：使用三位序号命名迭代](../../decisions/ADR-009.md)
- [ADR-010：分离项目知识与 KET 通用资源](../../decisions/ADR-010.md)

## 代码与规格锚点

- `docs/spec-v2.md`（KET v2 需求规格）
- `docs/quick-start.md`（KET 快速开始）
- `schemas/v2/**`、`cmd/ket/**`、`internal/cli/{cli,project,setup,doctor,repo,scaffold,terminal}.go`
