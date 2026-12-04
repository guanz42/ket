# 010-iteration-directory-order

[知识变更记录](00-knowledge-changes.md)

> 结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源；运行 `ket task status 010-iteration-directory-order` 可实时查看任务汇总。

## 背景与范围补充

- 2026-12-04，用户确认采用三位序号，随后要求迁移前序迭代并停止接受无编号格式。

## 实现取舍与上下文笔记

- 序号由研发工作流在任务登记时确定，作为完整 slug 的一部分传入 `ket task init`，后续命令沿用同一标识。固定宽度使目录可按名称排序。
- 前序迭代按 Git 主线首次提交排列，同批任务按对应 Issue 编号排序。原目录、`task_slug` 和相关 `source_task` 一并迁移，Git 中原有的提交证据保持原样。
