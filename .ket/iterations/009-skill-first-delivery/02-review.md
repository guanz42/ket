# Skill 交付评审

## 触发条件与范围

核对 KET 自身及其他 Git 项目中的 Skill 发现、CLI 兼容性检查、项目接入和需求评审。知识与代码基线为 `2d2a6c2a80a619c533b5074edb7d34988127e248`，涉及 `main` 仓库的 `knowledge-lifecycle` 能力。任务上下文检索为 `COMPLETE`，已知省略为 0。本次未涉及共享表，未关联数据契约。

## 已有权威依据

`knowledge-lifecycle` 的已记录规则约定从固定 Git 提交读取长期知识，并区分权威记录与候选材料。用隔离仓库中的临时需求验证后，Codex 从普通中文请求发现入口，运行 `doctor`、`context` 和 `validate`，引用既有规则、ADR 与基线代码，另外列出两项有证据的 `ai_draft` 待确认事项。

## 冲突、覆盖缺口与跨仓触点

首轮评审发现四项需修正的边界。入口现已区分 `READY`、`NEEDS_MAPPING` 与 `CONFIG_WORKTREE_ONLY`，初始化后先做工作树校验并在提交前禁止固定基线与上下文操作。CLI 缺失或不兼容时要求用户确认源码和安装目录，并识别已有 `.ket/` 被旧版 CLI 误报的情形。无任务评审改为从完整 SHA 的 `git show` 读取权威知识，避免工作树草案混入。`knowledge-lifecycle` 已回写入口约束、补充索引锚点并刷新 `verified_against` 路径，避免合入后立即产生过期候选。

Claude Code `2.1.277` 起支持直接读取 `AGENTS.md`，但现存 `CLAUDE.md` 会遮蔽该入口。仓库已删除重复文件，并更新接入指南及历史验收说明，使 Codex 与 Claude Code 共用一个项目级入口。

## 待确认问题

本任务没有发现需登记的待决问题。隔离验收中的两项草案只用于检验评审输出。

## 参与人、责任人与截止日期

能力 owner 与变更评审由项目登记的 `guanz42` 负责。此次变更按项目常规 Git 流程评审，未设额外截止日期。
