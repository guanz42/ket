# KET v3 Agent 集成

将仓库的 [KET Skill](../.agents/skills/ket/SKILL.md) 安装为单文件 Skill，或在项目的 `AGENTS.md` 中写明调用方式。项目规则、ADR 和问题仍随项目的 `.ket/` 提交。

- 改动前用 `ket context --files 'path/a,path/b'` 读取相关规则。
- 变更评审用 `ket context --base "$BASE_SHA" --head "$HEAD_SHA"`。评审回放时加 `--rev "$KNOWLEDGE_SHA"` 固定知识来源。
- 完成后用 `ket check --worktree`，关注结构错误、过期规则、开放问题和未被规则覆盖的路径。
- 需要机器读取时加 `--json`。Context JSON 同时包含 `markdown` 和结构化清单，`--max-bytes` 限制其中 Markdown 的字节数。

## Fuga

`pre_context`

```sh
ket context --files "${FUGA_TARGET_FILES:-**}" --max-bytes 16384
```

`pre_code_review`

```sh
ket context --base "$FUGA_BASE_SHA" --head "$FUGA_CHECKPOINT_SHA" --max-bytes 16384
ket check --base "$FUGA_BASE_SHA" --head "$FUGA_CHECKPOINT_SHA"
```
