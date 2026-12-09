---
name: ket-remember
description: 无需新建迭代即可沉淀一条有来源的已确认规则、待决问题或架构决策草案。
---

# Remember（随手沉淀）

适用于小修复后补记长期边界，或把刚确认的一条约定写回知识库。项目的任务研发约束继续适用。

## 1. 定位归属能力

```sh
ket context --worktree --format markdown --max-bytes 16384
```

知道目标路径时改用 `ket context --files <paths> --format markdown --max-bytes 16384`，多仓项目加 `--repo <id>`。从 `Capabilities`、导航和规则文件路径定位对象。若 `Budget-omitted paths` 列出对应规则，按 `Content commit` 单读该文件；编辑前也要核对工作树的正文和配对元数据，保留已有修改。

## 2. 按证据选择落点

### 已确认的业务或工程规则

在配置的 `references_directory` 下找到 `references/<cap>/rules.md` 与 `rules.meta.json`。更新已有对应场景，或追加一条可独立理解的规则，写清触发条件、预期处理和来源。同步元数据的 `sources`，有场景模型时同时更新 `scenarios` 中对应的摘要与来源。

- 书面确认用 `provenance: "written"`，链接真实规格、Issue 或评审记录。
- 口头确认用 `provenance: "oral_recorded"`，记录确认人、日期、出处与记录人。已有答复可用 `sources` 中的 `{"type":"question","ref":"Q-NNN"}` 引用，并在该问题的 `written_back_to` 登记目标路径。
- 权威规则须为 `status: "recorded"`，具有真实 owner 和可追溯来源。若原配对包含不同来源或仍待确认的条目，使用独立的 `rules-<topic>.md` 与 `rules-<topic>.meta.json`，从能力索引链接，保留原文件的来源和状态。

### 尚未确认的边界

先查现有问题和相关上下文，复用对应的 `Q-ID`。需要新建时运行：

```sh
ket question init --capability <cap> --title "<待确认行为>" --owner <owner>
```

保留 `open`，在正文记下触发条件、实际证据和待确认的行为。Agent 提出的缺口在正文标为 `ai_draft`，先行实现按需记入 `interim_assumption`。代码观察用 `code_derived` 标记，禁止根据观察或草案伪造答复。

### 跨模块架构取舍

对于后续工作需要遵守的长期架构决定，创建 ADR 草案：

```sh
ket adr init --title "<架构取舍>" --kind technical --capability <cap> --status proposed --provenance ai_draft
```

在配对正文写备选方案、取舍和影响，按实际来源调整 `provenance`。只有责任人评审通过且有对应证据时才更新为 `accepted`，按 [Knowledge](knowledge.md) 补齐依据。

## 3. 校验并交付

```sh
ket validate --json
```

修复 `ERROR`，列出改动的规则、问题或 ADR 的正文及元数据路径。若还有待确认事项，附上现有 `Q-ID` 和 owner。变更留在工作树，由用户按项目流程提交。
