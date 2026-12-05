# 012-default-file-layout

[知识变更记录](00-knowledge-changes.md)

> 结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源；运行 `ket task status 012-default-file-layout` 可实时查看任务汇总。

## 背景与范围补充

- fuga 接入 KET 后重复保存了通用工作流和模板。此次调整默认安装布局，并用 KET 自举仓验证。

## 实现取舍与上下文笔记

- [ADR-010](../../decisions/ADR-010.md) 记录知识目录、可安装 Skill 和 CLI 内置模板的归属与升级取舍。
- 迁移自举仓时逐份比对原 `.ket/skills/` 和 `.ket/templates/` 文件与分发源码，只移除字节一致的副本。
- 两项既有迭代的三条收尾引用改用原始知识提交，保留已迁出的工作流作为历史证据。
