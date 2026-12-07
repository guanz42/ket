# 013-baseline-reconciliation

[知识变更记录](00-knowledge-changes.md)

> 结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源；运行 `ket task status 013-baseline-reconciliation` 可实时查看任务汇总。

## 背景与范围补充

- 补充范围：基于固定基线 `2ca6d76f14e221c2bd975a2fcdcc04bd60f47620` 核对 `ADR-001`–`ADR-010`、Issue #1–#7、`schemas/v2/` 及 Go CLI 源码，收敛仓内当前有效工程规格、4 份能力规则与索引、用户指南及 Agent Skill 指引。
- 本次不做：不新增产品功能、不修改 Go 源码或 JSON Schema、不篡改历史决策/历史问题正文/历史验收记录、不修改 Notion、不自动提交或推送。

## 实现取舍与上下文笔记

- 完整基线核对矩阵、候选工作树校验证据与五段式评审记录见 [评审报告](02-review.md)。
- 核对发现 1 项「未确认的设计与实现冲突」：`ADR-006` 对配对脚手架的「零半成品」承诺与 `atomicfs.PublishFilePair` 两步逐文件发布实现存在崩溃窗口差异，已按规则登记待决问题 [Q-006](../../questions/Q-006.md)（`ai_draft`）并关联真实跟进单 [Issue #8](https://github.com/guanz42/ket/issues/8)（不自行修改代码或历史 ADR，待人工决策），并在 Spec 与能力规则中如实写明实现边界；其余差异均属「已确认设计变更导致的文档滞后」或「历史记录，无需修改」。
- 保留历史 ADR（`ADR-001`–`ADR-010`）、历史问答正文（`Q-001`–`Q-005.md`）、历史迭代（`001`–`012`）与历史验收记录（`docs/stage-0.md`、`docs/v2-acceptance.md`）原样不动；不修改 `skills/` 内嵌模板以保持与本地二进制一致。
- 按 `deferred` 完成任务收尾，遗留问题 `Q-006` 交由 [Issue #8](https://github.com/guanz42/ket/issues/8)（目标日期 `2026-12-14`）持续跟进。
