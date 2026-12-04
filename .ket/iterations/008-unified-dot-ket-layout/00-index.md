# 任务 — 008-unified-dot-ket-layout

[知识变更记录](00-knowledge-changes.md) | [技术设计](01-design.md) | [评审前报告](02-review.md)

> 结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源；运行 `ket task status 008-unified-dot-ket-layout` 可实时查看任务汇总。

## 背景与范围补充

- 对应 Issue：`https://github.com/guanz42/ket/issues/7`。
- 解决原默认布局在项目根目录平铺 `ket.json`、`SKILL.md`、`knowledge/`、`development/`、`review/` 共 5 个条目、容易与原业务代码目录混淆的问题，统一收拢至单一 `.ket/` 目录；除本仓外尚无存量外部项目，移除旧 `knowledge/*` 默认布局兼容分支，保持实现干净。

## 实现取舍与上下文笔记

- 采纳方案 B（单一 `.ket/` 目录），内部平铺 `ket.json`、`SKILL.md`、`skills/{knowledge,development,review}/SKILL.md`、`templates/` 及 6 个受管目录，保留「1 总入口 + 3 场景 Skill」的按需加载结构。
- 通过 `detectConfigRoot` 统一支持向上发现与显式 `--root` / `KET_ROOT` 自动识别 `<dir>/.ket/ket.json` 及显式目录内 `ket.json`，并显式拒绝同目录双配置歧义与 `.ket` 符号链接/文件占用；统一使用 `templatesDir = "templates"` 与精简 `layout.defaults()`，零 Schema v2 破坏且不保留旧 `knowledge/*` 兼容分支。
- 自举狗食测试期间修复了 `internal/cli/scaffold.go` 在 `.ket/` 尚未提交到 `HEAD`（`headTree == nil`）时的 typed-nil 接口 panic。
