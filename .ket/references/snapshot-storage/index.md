# 离线快照与原子存储（`snapshot-storage`）

覆盖离线确定性 Git 树读取、工作树快照边界、路径安全校验，以及跨平台原子文件系统发布/更新原语。

## 受管文档

- [能力规则](rules.md)
- [ADR-002：本地优先离线快照与最小 CLI 写入边界](../../decisions/ADR-002.md)
- [ADR-006：扩展最小 CLI 写入边界以支持只增不改对象脚手架命令](../../decisions/ADR-006.md)

## 代码与规格锚点

- `docs/stage-0.md`（阶段 0 技术验证报告）
- `docs/v2-acceptance.md`（KET v2 工程验收记录）
- `internal/snapshot/**`、`internal/gitlocal/**`、`internal/pathguard/**`、`internal/atomicfs/**`
