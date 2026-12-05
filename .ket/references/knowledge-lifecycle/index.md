# 知识生命周期与上下文（`knowledge-lifecycle`）

覆盖来源纪律、能力规则覆盖率检查、`Q-ID` 待决问题回写、ADR 规则、任务初始化、固定版本任务上下文隔离，以及面向中文用户的可安装 Skill 与 CLI 模板。

## 受管文档

- [能力规则](rules.md)
- [ADR-001：退役 KET v1 并统一采用 v2 单协议](../../decisions/ADR-001.md)
- [ADR-003：Fail-Loud 评审前缺口发现与运行时表扫描过滤](../../decisions/ADR-003.md)
- [ADR-004：面向中文用户的默认知识文档语言与零 Schema 扩展策略](../../decisions/ADR-004.md)

## 代码与规格锚点

- `docs/spec-v2.md`（KET v2 需求规格）
- `docs/agent-integration.md`（Coding Agent 接入指南）
- `.agents/skills/ket/**`、`skills/**`、`internal/cli/{rules,questions,decisions,task,context,context_output,markdown,validate}.go`
