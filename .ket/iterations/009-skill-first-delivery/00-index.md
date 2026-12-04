# 009-skill-first-delivery

[知识变更记录](00-knowledge-changes.md)

> 结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源；运行 `ket task status 009-skill-first-delivery` 可实时查看任务汇总。

## 背景与范围补充

- 2026-12-04，用户确认将可安装的 `ket` Skill 作为 Agent 的默认入口，并要求在 KET 仓库自举。

## 实现取舍与上下文笔记

- 仓库通过 `.agents/skills/ket/` 集成自身交付的入口。入口通过 `ket doctor --json` 定位实际知识根，再按意图加载项目已有的场景工作流。这样项目定制与 Skill 分发各自沿用对应的 Git 历史。
- CLI 缺失或不兼容时停止安装，由用户确认源码提交与可执行文件目录后再处理。兼容性检查使用 CLI 版本、JSON 协议版本和 `.ket/` 知识根发现行为，固定快照和 CI 校验继续走相同的 CLI 命令。
- Codex 使用 `.agents/skills/ket/` 入口，Claude Code `2.1.277` 或更新版本使用共享 `AGENTS.md`；仓库不再维护重复的 `CLAUDE.md`。
