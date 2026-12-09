---
status: active
paths: ["internal/snapshot/**", "internal/gitlocal/**", "internal/pathguard/**", "internal/atomicfs/**"]
tags: [storage, git]
summary: 固定 Git 快照，隔离外部执行和路径边界，独占发布新文件。
---
# 离线快照与原子发布

- Git 对象固定到解析后的提交 ID。保留 `GIT_ALLOW_PROTOCOL=""`、`GIT_NO_LAZY_FETCH=1`，并在支持时传 `--no-lazy-fetch`。缺失对象应报错。
- Git 读操作禁用替换对象、外部 diff、外部过滤器和 fsmonitor。工作树读取尽力保持稳定，Git 树提供固定快照。
- 通过已有 Reader 与路径校验拒绝绝对路径、`..`、符号链接、嵌套仓库和 gitlink 越界，并保留读取与遍历资源上限。
- 新文档在目标目录内原子发布。编号扫描与发布在同一个目录锁内完成，目标已存在时保留原字节。

依据见 [v3 规格 §6](../../docs/spec-v3.md#6-底层安全与工程边界沿用-v2-成果)和[离线快照决策](../decisions/002-offline-snapshots.md)。
