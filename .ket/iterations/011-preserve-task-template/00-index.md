# 011-preserve-task-template

[知识变更记录](00-knowledge-changes.md)

> 结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源；运行 `ket task status 011-preserve-task-template` 可实时查看任务汇总。

## 背景与范围补充

- 2026-12-05 核对 Fuga 的 M3 开发记录时，确认 `007`–`009` 均由 `ket task init` 按项目模板创建。后续整份写入 Markdown 时，模板小节和部分导航链接被覆盖。
- 本迭代调整 KET 的任务编写和收尾指引，覆盖内置 Skill 和本仓自举副本。

## 实现取舍与上下文笔记

- 以创建迭代时实际采用的模板为准，兼容项目自定义模板和内置回退模板。验收或实测长记录可放在当前迭代的阶段笔记，索引保留原有导航。
