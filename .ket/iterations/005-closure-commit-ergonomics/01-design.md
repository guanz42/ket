# 设计方案 — 005-closure-commit-ergonomics（Issue #4）

## 1. 已拍板决策摘要（`2026-12-03`）

- **`Q-005` → 方案 B：** 保持 `schema_version: 2` 完全向后兼容，扩展 Schema 与校验逻辑以消除单提交自引用两步提交税并彻底兼容 Squash & Merge / PR Rebase 工作流；配套新增 `ADR-007` 与受保护路径（`schemas/v2/**`）变更声明。
- **`ai_draft` 4 → 方案 B1：** `closure.knowledge_refs[].knowledge_revision` 改为可选字段（省略或 `null` 时，`ket validate` 在当前被检快照 `v.reader` 验证目标路径可读且覆盖 `written_back_to`；显式填写 40/64 位 SHA 时维持原指定提交树校验）。
- **`ai_draft` 5 → 方案 V1：** `verified_against[].revision` 改为可选字段，且**仅对 `location: "self"` 仓库允许省略**（`location: "external"` 外部代码仓仍由 `ket validate` 强制要求显式 40/64 位 OID）；当 `self` 仓省略 `revision` 时，`ket stale` 动态锚定该 `.meta.json` 文件在 `knowledge_revision` 上的最后修改提交（`git log -n 1 --format=%H <knowledge_rev> -- <meta_path>`），遇浅克隆截断边界时安全降级为 `UNKNOWN (shallow_history)`。

## 2. Schema 变更（受保护路径 `schemas/v2/**`，v2 向后兼容）

1. **`schemas/v2/iteration.schema.json`：**
   - `$defs.closure.properties.knowledge_refs.items`：`required` 调整为 `["path"]`，`knowledge_revision` 允许 `{"anyOf": [{"type": "null"}, {"$ref": "common.schema.json#/$defs/oid"}]}`。
2. **`schemas/v2/common.schema.json`：**
   - `$defs.verifiedAgainst`：`required` 调整为 `["repository_id", "verified_on"]`，`revision` 允许 `{"anyOf": [{"type": "null"}, {"$ref": "#/$defs/oid"}]}`。

## 3. CLI 与 Git 底层变更

1. **`internal/gitlocal/git.go`：**
   - 新增 `ErrShallowHistory` 错误标识与 `Repository.LastCommitForPath(ctx, rev, relPath) (string, error)`：
     - 离线执行 `git --no-lazy-fetch log -n 1 --format=%H <rev> -- <relPath>` 获取文件在固定提交历史中的最后修改提交；
     - 校验浅克隆边界：当 `rev-parse --is-shallow-repository` 为 `true` 且 `rev-list --parents -n 1 <oid>` 仅含 1 个字段、但原始 `cat-file -p <oid>` 存在 `parent ` 行时，返回 `ErrShallowHistory`，避免浅克隆截断产生误判。
2. **`internal/cli/validate.go`（`closure()`）：**
   - 当 `ref.Revision != ""`：维持原逻辑，打开 `v.gitTree(v.project, ref.Revision)` 验证目标路径可读；
   - 当 `ref.Revision == ""`（同提交/同快照引用）：直接在当前被检快照 `v.reader` 与 `v.cfg` 下验证目标路径属于本项目长期知识目录（`References` / `Decisions` / `Contracts` / `Entrypoints`，排除 `archive`）、`safeDocument`、可读且 UTF-8 合法，并登记 `validWritebackRefs[ref.Path] = true` 覆盖 `written_back_to`。
3. **`internal/cli/rules.go` & `internal/cli/contracts.go`：**
   - 校验 `verified_against[]` 时：若 `va.Revision == ""` 且对应仓库 `location != "self"`，报 `1`（`KET_RULE_INVALID` / `KET_CONTRACT_INVALID`）；仅 `location == "self"` 允许省略 `revision`。
4. **`internal/cli/stale.go`：**
   - `staleCandidateObject` 增加 `MetaPath`（`rule.Metadata` / `contract.Metadata`）；
   - 当 `cp.Revision == ""` 时，校验该仓库为 `location == "self"` 并按知识根前缀 `p.prefix` 拼接仓库相对元数据路径，调用 `st.repo.LastCommitForPath(ctx, knowledgeRev, repoMetaPath)`（结果做 per-run 缓存）解析出真实 `verified_revision` 再走常规 `computeStaleDiff`；若返回 `ErrShallowHistory` 则降级 `verdict: "UNKNOWN", reason: "shallow_history"`，不可用则降级 `verified_revision_unavailable`。

## 4. 测试与知识回写计划

- **Schema 测试：** 更新 `schemas/v2/contract_test.go`、`schemas/v2/data_contract_test.go`，验证同提交省略 `knowledge_revision` / `revision` 通过且非法非空 OID 仍被拒绝。
- **CLI 与 Git 回归测试：**
  - `internal/cli/closure_ergonomics_test.go`：覆盖同提交 `closure.knowledge_refs`（worktree 与 baseline 模式、缺失目标/越界路径报错、历史显式 SHA 向后兼容、Squash 模拟下无断链）；覆盖 `self` 仓省略 `verified_against[].revision` 的 `validate`、`stale`（后续映射路径变更触发 `STALE_CANDIDATE`、无变更返回 `NO_MAPPED_CHANGE`、Squash 后仍准确检测、浅克隆截断降级 `UNKNOWN (shallow_history)`）以及 `external` 仓省略 `revision` 被 `validate` 拒绝。
- **知识回写与受保护路径声明：**
  - 新增 `knowledge/decisions/ADR-007.{md,meta.json}`；
  - 更新 `knowledge/references/knowledge-lifecycle/rules.{md,meta.json}` 与 `knowledge/references/cross-repo-governance/rules.{md,meta.json}`；
  - 更新 `Q-005.{md,meta.json}` 的 `written_back_to`；
  - 在任务工作区提供符合 `schemas/v2/change-declaration.schema.json` 的受保护路径变更声明草案说明。
