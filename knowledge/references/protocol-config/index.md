# 协议与配置（`protocol-config`）

覆盖 KET v2 协议 Schema（仅 `schema_version: 2`）、严格 JSON 解码、`setup` / `doctor` / `repo` 命令、CLI 写入边界与退出码优先级。

## 受管文档

- [能力规则](rules.md)
- [ADR-001：退役 KET v1 并统一采用 v2 单协议](../../decisions/ADR-001.md)
- [ADR-002：本地优先离线快照与最小 CLI 写入边界](../../decisions/ADR-002.md)
- [ADR-004：面向中文用户的默认知识文档语言与零 Schema 扩展策略](../../decisions/ADR-004.md)

## 代码与规格锚点

- `docs/spec-v2.md`（KET v2 需求规格）
- `docs/quick-start.md`（KET 快速开始）
- `schemas/v2/**`、`cmd/ket/**`、`internal/cli/{cli,project,setup,doctor,repo,terminal}.go`
