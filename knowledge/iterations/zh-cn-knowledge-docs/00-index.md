# zh-cn-knowledge-docs

[知识变更记录](00-knowledge-changes.md) · [设计方案](01-design.md) · [评审前报告](02-review.md)

## 需求与任务信息

- **任务标识（Task slug）：** `zh-cn-knowledge-docs`
- **需求摘要：** 使用 KET 自举完成下一个需求开发：生成知识文档主要面向中文用户。

## 关联能力与待决问题

- **关联能力：** `knowledge-lifecycle`、`protocol-config`
- **待决问题（Q-ID）：**
  - [`Q-001`](../../questions/Q-001.md)：面向中文用户的知识文档生成覆盖范围（`answered`，已回写至 `ADR-004` 与 `knowledge-lifecycle/rules.md`）
  - [`Q-002`](../../questions/Q-002.md)：是否需要可配置语言开关（`ket.json` / `--lang`）还是默认面向中文（`answered`，已回写至 `ADR-004` 与 `protocol-config/rules.md`）

## 知识与规则基线版本

- **固定知识基线（`knowledge_base_sha`）：** `74fa1c9fe8e5cb7505b3b3b95e9ba66e34ec8be7`
- **权威规则：**
  - `knowledge/references/knowledge-lifecycle/rules.md`
  - `knowledge/references/protocol-config/rules.md`
- **已采纳 ADR：** `ADR-001`、`ADR-002`、`ADR-003`、`ADR-004`

## 采用的知识与实现选择

- 遵循 `ADR-001`（v2 单协议）、`ADR-002`（离线快照与最小写入边界）、`ADR-003`（Fail-Loud 评审前探针与 Evidence Gate）及本次确认并沉淀的 `ADR-004`（中文优先默认、零 Schema 扩展、CLI 协议保持英文）。
- 全部嵌入式 Skill（`skills/**`）、5 类对象模板（`skills/templates/**`）、`internal/cli/task.go` 的 `ket task init` 任务脚手架，以及本仓自举副本（根 `SKILL.md`、`{knowledge,development,review}/SKILL.md`、`knowledge/templates/**`、4 份能力规则与 `ADR-001~003`）已统一改为简体中文，并新增 `TestSetupV2AndTaskInitGenerateChineseKnowledgeDocs` 回归测试。

## 已提交更新证据或收尾理由

- 知识回写文件已全部落盘（`ADR-004`、`knowledge-lifecycle/rules.md`、`protocol-config/rules.md`、`Q-001`、`Q-002`），待常规 Git 提交获得目标提交 SHA 后，可按 `00-knowledge-changes.md` 将 `iteration.json` 标记为 `status: "closed"`（`disposition: "updated"`）。
