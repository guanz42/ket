# 知识变更记录

## 可复用发现与回写

- 新增 [ADR-006.md](../../decisions/ADR-006.md)（+ `ADR-006.meta.json`）：显式修订 `ADR-002` 最小写入边界，纳入只增不改（create-only）的 `ket question init` / `ket adr init` 对象脚手架命令与 `atomicfs.PublishFilePair` 并发原子发布契约。
- 更新 [protocol-config/rules.md](../../references/protocol-config/rules.md)（+ `rules.meta.json`）：在 `write-managed-valid` 场景中补充 `question init` / `adr init` 及工作树自定义模板优先约定，记录 `Q-004` 来源。
- 更新 [knowledge-lifecycle/rules.md](../../references/knowledge-lifecycle/rules.md)（+ `rules.meta.json`）：补充受控脚手架、单仓默认 `repositories`、快捷参数强校验与工作树模板优先边界，记录 `Q-004` 来源。
- 更新 [Q-004.md](../../questions/Q-004.md)（+ `Q-004.meta.json`）：录入 `guanz42` 确认答复及 `written_back_to`。
- 更新 `ket.json`：新增 `cli-scaffold` 影响规则映射 `internal/cli/scaffold*.go`。

## 收尾评估（Closure）

- **处置方式（Disposition）：** `updated`
- **摘要与理由（Summary）：** 已按 `Q-004` 方案 B 及三项设计边界方案 A 完成 `ket task init` 增强与 `ket question init`/`ket adr init` 只增不改脚手架命令、并发原子配对发布、回归测试及知识回写。
- **预期评审人：** `guanz42`
