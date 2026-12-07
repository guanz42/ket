# 知识变更记录

> 收尾状态、处置方式（`closure.disposition`）、摘要与引用路径以 `iteration.json` 为唯一真相源；无需在此重复抄写 JSON 字段。

## 可复用发现与回写理由

- 同步更新 `docs/spec-v2.md`、`README.md`、`AGENTS.md`、`docs/quick-start.md`、`docs/agent-integration.md`，使其与 `ADR-001`–`ADR-010` 及 Issue #1–#7 实际实现保持一致，明确 `PublishFilePair` 两步逐文件发布边界与 `impact` 仅在所有变更路径均归入 `knowledge_files` 时返回 `NO_CHANGES`（显式 `impact_rules` 优先），为后续 Notion 设计基线重构提供唯一可信的 Git 工程契约基线。
- 同步修正 `.ket/references/{protocol-config,snapshot-storage,knowledge-lifecycle,cross-repo-governance}/` 下全部 4 份能力规则、元数据（补齐 `ADR-006`/`ADR-009`/`Q-006` 来源与 `task status` 只读摘要、刷新 `verified_on: 2026-12-07`）与 `index.md`（补齐 `ADR-005`–`ADR-010` 链接及 `scaffold.go`/`task_status.go` 锚点）。
- 登记待决问题 [Q-006](../../questions/Q-006.md) 记录 `ADR-006`「零半成品」承诺与 `internal/atomicfs/publish.go:157` 实现之间的崩溃窗口差异；同步微调 `.ket/ket.json` 两条过时描述以及 `.agents/skills/ket/` 三处精确表述；本次未新增 ADR。

## 遗留风险与后续跟进

- 开放问题 [Q-006](../../questions/Q-006.md)（`ai_draft`，`due: 2026-12-14`）已关联跟进单 [Issue #8](https://github.com/guanz42/ket/issues/8)，本任务以 `deferred` 收尾；待人工决策并回写 `Q-006` 后按常规流程关闭该 Issue。
- `ket stale` 在本次修改提交前仍基于旧 `HEAD`（`2ca6d76`）对 `cross-repo-governance` 与 `snapshot-storage` 报告 `STALE_CANDIDATE`（已核对均为 `2d2a6c2..2ca6d76` 间的测试适配变动，无实现漂移）；本次修改合入后 `self` 仓 `verified_against` 将自动锚定新提交并收敛为 `NO_MAPPED_CHANGE`。
- `skills/README.md` 暂未追加 `## 迭代命名` 以保持与已编译二进制一致，如团队希望新项目默认 `.ket/README.md` 也包含该小节，可在后续连同 CLI 构建一并调整。
