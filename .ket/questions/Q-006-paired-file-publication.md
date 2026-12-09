---
status: resolved
paths: ["internal/atomicfs/**", "internal/cli/cmd_add.go"]
tags: [storage]
summary: v3 单文档发布消除了 v2 脚手架的配对文件崩溃窗口。
---
# Q-006：旧脚手架配对发布中断后的行为

旧问题针对 v2 先发布元数据、再发布正文之间的崩溃窗口。v3 将 Markdown 正文和 Frontmatter 合为一个文件，`ket add` 只执行一次独占文件发布。本问题已随 v2 配对脚手架退役。

原始讨论保留在 v2 基线（`git show 4719f58:.ket/questions/Q-006.md`）。v3 方案见[文档格式契约](../../docs/spec-v3.md#3-文档格式契约yaml-frontmatter)。
