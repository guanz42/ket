# KET — {{project}}

KET 方法版本 {{version}}

## 内置 Skill

- [Knowledge Skill](knowledge/SKILL.md)：负责可追溯知识建库、能力规则/数据契约/ADR 维护、答复回写、过期检查与任务收尾（`ket validate`、`ket doctor`、`ket stale`）。
- [Development Skill](development/SKILL.md)：负责加载任务上下文、快速检索/登记 `Q-ID` 缺口、记录先行假设与 PR 引用、核对真实答复并衔接知识收尾（`ket context`、`ket validate`）。
- [Review Skill](review/SKILL.md)：负责评审前检查（`ket context`、`ket validate --as-of`、`ket scan --runtime-only`、`ket impact`）、基线代码与 DDL 核对、P1–P4 失效模式探针、结构化评审报告、`ai_draft` 标记与责任归属。

## 对象模板

新建知识对象时，从 `knowledge/templates/` 复制对应模板并保持 `.md` 正文与 `.meta.json` 元数据同名配对：

- 能力规则：`knowledge/templates/rules/rules.md` 与 `knowledge/templates/rules/rules.meta.json`
- 待决问题：`knowledge/templates/question/Q-000.md` 与 `knowledge/templates/question/Q-000.meta.json`
- 决策记录（ADR）：`knowledge/templates/decision/ADR-001.md` 与 `knowledge/templates/decision/ADR-001.meta.json`
- 数据契约（`data_table`）：`knowledge/templates/contract/contract-id.md` 与 `knowledge/templates/contract/contract-id.meta.json`
- 任务工作区：`knowledge/templates/task/00-index.md`、`knowledge/templates/task/00-knowledge-changes.md` 与 `knowledge/templates/task/iteration.json`

## 文档语言约定

- 生成和维护面向团队阅读的知识文档（能力规则、待决问题、决策记录、数据契约、任务笔记）及评审前报告时，**默认使用简体中文**撰写。
- 保留 KET 协议字段名、JSON 枚举值（如 `recorded`、`written`、`oral_recorded`、`code_derived`、`ai_draft`）、命令行参数、文件路径、表名及代码标识符原样，不翻译标识符。

项目受管目录、已声明能力、关联仓库、影响规则、扫描配置与过期检查设置以 `ket.json` 为准。
