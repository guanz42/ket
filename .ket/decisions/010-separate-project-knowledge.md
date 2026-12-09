---
status: active
paths: [".agents/skills/ket/**", "AGENTS.md", ".ket/**"]
tags: [layout]
summary: 项目知识放在 .ket/，通用 Agent 工作流由单文件 Skill 分发。
---
# ADR-010：分离项目知识与 Agent Skill

`.ket/` 随项目 Git 提交管理项目知识。通用的 Agent 操作流程由 `.agents/skills/ket/SKILL.md` 提供，项目通过 `AGENTS.md` 约定何时加载。CLI 的文档脚手架随 `ket add` 使用。

来源为 v2 的 ADR-010（`git show 4719f58:.ket/decisions/ADR-010.md`）、[KET Skill](../../.agents/skills/ket/SKILL.md) 与 [AGENTS.md](../../AGENTS.md)。
