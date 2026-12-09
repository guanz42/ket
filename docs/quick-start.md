# KET 快速开始

将构建好的 `ket` 放在 `PATH`。在 Git 工作树中初始化知识目录，创建第一篇规则草稿。

```sh
ket init
ket add rule package-boundary --paths 'src/**' --draft --summary '模块调用边界'
ket ls --status draft
```

在新文件正文里写明规则、适用条件和来源。复核后将 `status` 改为 `active` 并通过普通 Git 流程提交。已有至少一个提交时，可以用 `--include-drafts` 预览尚未提交的知识。

```sh
ket context --files 'src/main.go' --include-drafts
ket context --worktree
ket context --base HEAD~1 --head HEAD --json
ket check --worktree
ket check --strict
```

- `context --files '**'` 查询全局文档。未声明路径的开放问题适用于所有目标文件。
- `--rev SHA` 固定知识提交。用于 `check` 时，工作树仍接受格式和过期校验，影响和覆盖使用该提交的知识。
- `verified_at` 填写最后核对的提交 SHA。过期检查对比该提交和目标提交的文件差异。`check` 与 `ls` 的目标为当前 `HEAD`，`context` 的目标为所选知识提交。
- `check --strict` 遇到过期文档或本次检查范围内有开放问题时退出 `1`。缺失 Git 修订或输入错误退出 `2`。
- `.ket/config.yaml` 可选。用 `default_max_bytes` 覆盖 16 KiB 的 Markdown 默认预算，用 `ignore_paths` 排除覆盖提示中的路径。预算非常紧时，Markdown 汇总未能列出的省略文档，JSON 仍提供完整清单。

## 从 v2 迁移

把需要继续使用的 `references/` 规则转换到 `.ket/rules/`，将仍有效的 ADR 和问题放入对应目录。把路径映射移到每篇文档的 `paths`，将旧元数据中的状态、核对点和来源转写到 Frontmatter 与正文。只把已确认的规则和 ADR 转为 `active`。格式示例见 [v3 规格](spec-v3.md)。

移除旧配对元数据、`ket.json` 和迭代目录前，确认可从 Git 历史找回需保留的记录。用 `ket check` 校验新格式。提交迁移后用 `ket context --files '**'` 验证权威输出，更新 Agent 和 CI 中的旧版调用。[集成指南](agent-integration.md)
