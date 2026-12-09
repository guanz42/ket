---
status: active
paths: ["internal/gitlocal/**", "internal/snapshot/**", "internal/pathguard/**", "internal/atomicfs/**"]
tags: [git, storage]
summary: 沿用本地优先的 Git 快照与最小写入决策。
---
# ADR-002：本地优先的离线快照

KET 使用本地 Git 读取固定提交，工作树访问使用受限路径。Git 传输协议、懒取对象以及可能执行外部代码的差异和状态配置均须被隔离。文件创建使用目录描述符和独占发布。v3 的写入入口为 `init` 和 `add`，提交与推送仍由项目工作流负责。

来源为 v2 的 ADR-002（`git show 4719f58:.ket/decisions/ADR-002.md`）与 [v3 规格 §6](../../docs/spec-v3.md#6-底层安全与工程边界沿用-v2-成果)。
