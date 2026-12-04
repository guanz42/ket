# 知识变更记录

> 本任务的 `closure.disposition`、摘要与 `closure.knowledge_refs` 以 `iteration.json` 为唯一真相源。本文档仅记录可复用结论的回写理由与遗留风险。

## 可复用发现与回写理由

- **沉淀 `decisions/ADR-008.md` + `ADR-008.meta.json`：** 记录默认知识库目录聚合至单一 `.ket/` 入口、自动发现与冲突边界、统一 `templates/` 路径且不保留旧 `knowledge/*` 兼容分支的长期架构决策。
- **更新 `references/protocol-config/rules.{md,meta.json}`：** 补充单一 `.ket/` 默认落点、`detectConfigRoot` 自动发现优先级、双配置冲突退 `2`、`.ket` 非目录/符号链接安全拒绝。
- **更新 `references/knowledge-lifecycle/rules.{md,meta.json}`：** 补充脚手架统一使用 `templates/**` 以及未提交知识树（`headTree == nil`）安全跳过 `headTree` 扫描的边界。
- **更新 `references/cross-repo-governance/rules.{md,meta.json}`：** 补充 `ket impact` 在 `.ket/` 前缀下基于 `templates/**` 归类受管知识路径并继续排除 `.ket/ket.json` 的边界。
- **本仓自举迁移：** 将本仓全部受管知识对象迁移至 `.ket/`，移除根目录旧 `ket.json`、`SKILL.md`、`knowledge/`、`development/`、`review/`，按 `ADR-007` 同步更新历史 `Q-001..Q-005` 回写路径与历史任务 `closure.knowledge_refs` 路径，并同步更新 `AGENTS.md`、`CLAUDE.md` 与 `docs/`。

## 遗留风险与后续跟进

- 本仓 `.ket/` 迁移合入提交前，`ket doctor` 在工作树中报告 `CONFIG_WORKTREE_ONLY` 属预期状态；提交合入 `main` 后即恢复 `READY` + `USABLE`。
