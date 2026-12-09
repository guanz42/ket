# 018-context-budget-and-range

[知识变更记录](00-knowledge-changes.md)

> 结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源；运行 `ket task status 018-context-budget-and-range` 可实时查看任务汇总。

## 背景与范围补充

让评审 Hook 和 PR 检查可以直接按提交差异获取关联知识，并为 Markdown 消费方控制文档体积。同步给普通开发补充按路径快查、首次接入和单条知识回写的 Skill 流程。

## 实现取舍与上下文笔记

- 区间走 `impact` 共用的代码端点解析与本地 Git 差异读取，可用 `--knowledge-rev` 独立固定知识版本。
- 预算优先保留权威规则和完整页首，单篇放不下时继续检查较小的文档。显式设置 Markdown 预算时可选择用 JSON 查看省略明细。
