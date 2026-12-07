# 知识生命周期与上下文（`knowledge-lifecycle`）

覆盖来源纪律、能力规则覆盖率检查、`Q-ID` 待决问题回写、ADR 规则、任务初始化、固定版本任务上下文隔离，以及面向中文用户的可安装 Skill 与 CLI 模板。

## 受管文档

- [能力规则](rules.md)
- [ADR-001：退役 KET v1 并统一采用 v2 单协议](../../decisions/ADR-001.md)
- [ADR-003：Fail-Loud 评审前缺口发现与运行时表扫描过滤](../../decisions/ADR-003.md)
- [ADR-004：面向中文用户的默认知识文档语言与零 Schema 扩展策略](../../decisions/ADR-004.md)
- [ADR-005：`ket impact` 受管知识路径归类与离线 `governance_status` 降噪策略](../../decisions/ADR-005.md)
- [ADR-006：扩展最小 CLI 写入边界以支持只增不改对象脚手架命令](../../decisions/ADR-006.md)
- [ADR-007：支持同提交任务收尾与自托管仓核对点自动锚定以兼容 Squash/Rebase](../../decisions/ADR-007.md)
- [ADR-008：统一 KET 默认知识库目录至单一 `.ket/` 入口并支持自动发现](../../decisions/ADR-008.md)
- [ADR-009：使用三位序号命名迭代](../../decisions/ADR-009.md)
- [ADR-010：分离项目知识与 KET 通用资源](../../decisions/ADR-010.md)

## 代码与规格锚点

- `docs/spec-v2.md`（KET v2 需求规格）
- `docs/agent-integration.md`（Coding Agent 接入指南）
- `.agents/skills/ket/**`、`skills/**`、`internal/cli/{rules,questions,decisions,task,task_status,scaffold,context,context_output,markdown,validate}.go`
