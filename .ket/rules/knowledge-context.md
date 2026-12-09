---
status: active
paths: ["internal/doc/**", "internal/cli/**", ".agents/skills/ket/**", ".ket/**", "docs/spec-v3.md"]
tags: [context, format]
summary: 文档声明自己的路径，权威内容来自已提交快照，预算按完整正文计入。
---
# 知识格式与上下文

- 规则、ADR 和问题使用单篇 Markdown。Frontmatter 只接受 `status`、`paths`、`verified_at`、`tags`、`summary`。
- 只有固定提交里的 `active` 规则和 ADR 可进入 `AUTHORITATIVE`。已提交的 `open` 问题单独显示。工作树新增与修改内容须显式开启 `--include-drafts`，并进入 `DRAFT`。
- 具体规则优先于全局规则，接着是 ADR、开放问题和草稿。预算放不下单篇时跳过该篇，继续尝试后续文档，并在输出中标记省略。
- `check` 负责工作树格式校验、`verified_at` 核对点过期检查，以及按目标路径提示影响和覆盖缺口。

依据见 [KET v3 规格](../../docs/spec-v3.md)。
