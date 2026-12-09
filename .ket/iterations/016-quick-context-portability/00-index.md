# 016-quick-context-portability

[知识变更记录](00-knowledge-changes.md)

> 结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源；运行 `ket task status 016-quick-context-portability` 可实时查看任务汇总。

## 背景与范围补充

- 用户提供的《KET v2 无任务快速上下文装配 + 高危过度防御拆除》handoff 要求日常编码按变更路径直接装配知识，并兼容常见的 Git 配置和共享目录。

## 实现取舍与上下文笔记

- `--files` 直接匹配仓库相对路径，`--worktree` 从 Git 收集变更。二者共享路径映射与上下文渲染，始终从固定知识提交读取配置和知识对象，并拒绝读取任何任务目录。
- Git 在支持时使用 `--no-lazy-fetch`，始终禁用传输协议。允许配置中存在外部过滤器，在只读工作树检查时关闭它们。
- 文件系统权限由操作系统判定。发布依靠独占重命名保护已有目标，绑定更新依靠 `flock`，按系统调用的实际返回判断卷能力。
