---
status: active
paths: ["**"]
tags: [workflow]
summary: KET 按路径组装 Git 项目知识，保持五个命令与最小写入边界。
---
# 项目通用约定

- KET 为单个 Git 工作树按目标路径组装项目知识，提供 `init`、`add`、`context`、`check`、`ls`。
- `init` 和 `add` 可以在 `.ket/` 下新增文件。提交、推送和合并遵循项目原有 Git 流程。
- 先用 `ket context --files <paths>` 或 `ket context --worktree` 查阅规则，再用 `ket check --worktree` 核对改动。准备提交时运行 Go 测试和 `go vet`。

依据见 [KET v3 规格](../../docs/spec-v3.md)。
