---
name: ket-bootstrap
description: 为首次接入 KET 的 Git 项目建立知识骨架，根据源码起草首批能力规则与路径映射。
---

# Bootstrap（老项目首次接入）

## 1. 核对目标仓库

在用户授权的 Git 工作树中运行 `ket doctor --json`，核对 `git_top_level`、`target_root` 和 `environment_state`。

- `NOT_INITIALIZED` 时确认仓库根及选定知识根确实没有配置。存在配置却无法发现时，先排查版本或知识根选择。
- 刚初始化的 `CONFIG_WORKTREE_ONLY` 或 `READY` 且 `knowledge_readiness: EMPTY` 可复用已有骨架，直接进入扫描。
- 已有规则的项目按 [Knowledge](knowledge.md) 补充缺口。配置冲突或仓库映射缺失时，按 doctor 的诊断处理后继续。

## 2. 预览并初始化骨架

使用稳定的项目 ID，例如 `billing`，预览写入范围。

```sh
ket setup --dry-run --project-id <id> --json
```

把目标知识根、项目 ID 和计划新建的文件列给用户。用户确认该预览后，用相同工作目录、知识根和项目 ID 执行：

```sh
ket setup --yes --project-id <id> --json
ket doctor --json
```

后续命令沿用同一个知识根。配置尚未提交时，用工作树校验审阅骨架，固定快查等首次知识提交可读后再执行。

## 3. 扫描并提出能力划分

1. 快速列出顶层模块目录、构建和依赖配置、核心入口，以及持久化、迁移和表定义路径。
2. 阅读代表性实现，记下仓库、相对路径和证据对应的提交。工作树里新写的实现可单独记录为待核对线索。
3. 提议 3–6 个核心能力域及其 `impact_rules`。每项给出能力 ID、职责、已知维护人、仓库 ID、代表性 glob 和匹配理由。
4. 用实际入口或代码路径核对 glob 的覆盖范围。若同一张表明显被多个模块或仓库共享，列出发现的 DDL 和读写方，提出可选的契约草案。

## 4. 写入首批规则草案

在 `.ket/ket.json`（或 doctor 发现的知识根）更新 `capabilities` 与 `impact_rules`，沿用已有 `repositories` ID。使用归属仓库的相对 glob，例如 `src/billing/**`。`capabilities[].owners` 填真实维护人。需要确认归属时，把对应条目标为待确认并列入交付清单。

按配置的 `references_directory` 为每个能力创建 `references/<cap>/rules.md` 和 `rules.meta.json`。正文写现有职责、观察到的路径或行为，以及尚缺的证据。复用 [正文模板](../assets/templates/rules/rules.md) 和 [元数据模板](../assets/templates/rules/rules.meta.json)，替换示例字段。元数据的最小结构如下，路径和维护人取自实际项目。

```json
{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "billing",
  "owners": ["billing-maintainer"],
  "status": "draft",
  "provenance": "code_derived",
  "sources": [{"type": "code", "ref": "src/billing/renew.go"}]
}
```

在 `sources` 记录实际读取的源码路径，按需在 `note` 补上提交。AI 新提出的规则或场景保持 `ai_draft`，与源码观察分开记录。提升为权威规则需 owner 对照真实书面依据或可追溯口头答复确认，再填写 `recorded` 和 `written` 或 `oral_recorded`。禁止从实现反推正式产品答复。

## 5. 校验并交给 owner 确认

```sh
ket validate --json
```

修复配置、配对和链接错误，确认 `diagnostics` 中 `ERROR` 为零。列出能力及映射、规则配对路径、候选契约和仍缺的来源。请 owner 指定可升级为 `recorded` 的条目及其依据，由用户按项目 Git 流程自行提交。提交后运行 `ket doctor --json` 核对就绪度。
