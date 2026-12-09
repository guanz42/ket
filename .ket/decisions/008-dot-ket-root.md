---
status: active
paths: ["internal/cli/**", "internal/doc/**", ".ket/**"]
tags: [layout]
summary: 项目知识存放在 Git 工作树根的 .ket/ 下，配置可选。
---
# ADR-008：统一知识根

项目知识收拢在 Git 工作树根的 `.ket/`。执行命令时从当前目录定位 Git 工作树，也可用 `--root` 或 `KET_ROOT` 直接指定根。固定快照在各自的 Git 树中定位 `.ket/`。v3 使用 `rules/`、`decisions/`、`questions/` 和可选的 `config.yaml`。

来源为 v2 的 ADR-008（`git show 4719f58:.ket/decisions/ADR-008.md`）与 [v3 布局](../../docs/spec-v3.md#2-目录结构)。
