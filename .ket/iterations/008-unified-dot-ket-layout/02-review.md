# 评审前报告 — 008-unified-dot-ket-layout

## 1. 触发条件与范围（Triggers & Scope）

- **任务 Slug：** `008-unified-dot-ket-layout`（来源：`https://github.com/guanz42/ket/issues/7`）
- **固定知识提交 / 代码基线：** `86783a80db46ea25bb0847aedfa8dd7469feea38`（`main`）
- **受影响能力：** `protocol-config`、`knowledge-lifecycle`、`cross-repo-governance`
- **关联仓库：** `main`（`location: "self"`，无外部共享数据表契约）
- **就绪状态：** 三个关联能力均已建立 `recorded` 规则且 `coverage_check: true`（0 覆盖缺口）。

## 2. 已有权威依据（Existing Evidence）

- `protocol-config` 规则（`written` + `oral_recorded` / `Q-002`、`ADR-004`、`ADR-006`）：
  - 严格 JSON Schema v2（`additionalProperties: false`），不破坏存量配置格式；
  - `ket setup` 幂等、不覆盖已有文件/自定义模板、非交互须 `--yes`/`--dry-run`、支持并发独占原子发布；
  - 路径安全边界：拒绝符号链接逃逸、`.git` 路径段与嵌套仓库（`internal/pathguard/path.go:11-21`、`internal/snapshot/worktree.go:187-215`）。
- `knowledge-lifecycle` 规则（`Q-001`、`Q-004`、`Q-005`、`ADR-004`、`ADR-006`、`ADR-007`）：
  - 嵌入式 Skill 与 5 类模板默认简体中文，CLI 协议与诊断保持英文；
  - 脚手架优先读取工作树自定义模板、缺失时回退嵌入式模板；
  - `closure.knowledge_refs[].knowledge_revision` 可省略以在当前校验快照核验路径（`ADR-007`）。
- `cross-repo-governance` 规则（`ADR-005`、`ADR-007`）：
  - `ket impact` 仅在 `location == "self"` 按 `p.prefix` 归一化识别受管知识路径并排除 `ket.json`（`internal/cli/impact.go:373-396`）；
  - `ket stale` 自托管仓动态锚定已支持 `p.prefix` 拼接（`internal/cli/stale.go:450-453`）。

## 3. 冲突、覆盖缺口与跨仓触点（Conflicts, Coverage Gaps & Cross-Repo Touchpoints）

- **基线代码已核对的 4 处硬编码耦合点：**
  1. `internal/cli/project.go:202-227`：`defaultConfig` 与 `layout.defaults()` 硬编码 `knowledge/*` 与根级 `{knowledge,development,review}/SKILL.md`。
  2. `internal/cli/setup.go:40-52`、`internal/cli/task.go:228-232`、`internal/cli/scaffold.go:228,407`、`internal/cli/impact.go:395`：硬编码 `knowledge/templates/...`。
  3. `internal/cli/context.go:1613`：`taskDirForHints` 回退硬编码 `knowledge/iterations`。
  4. `examples/github-actions/protected_pr.py:134` 与 `ket-protected-pr.yml:57`：CI 向 `--root` 传递仓库顶层目录，要求 `--root <repo>` 能透明解析 `<repo>/.ket/ket.json` 与存量 `<repo>/ket.json`。
- **本仓历史元数据迁移触点：**
  - `Q-001..Q-005.meta.json` 的 `written_back_to[].path` 与 `iterations/*/iteration.json` 的 `closure.knowledge_refs[].path` 当前均以 `knowledge/` 开头；其中 3 条早期迭代记录了迁移前的显式 `knowledge_revision`（该提交树中尚无 `.ket/`）。按 `ADR-007` 省略迁移前 `knowledge_revision` 并将路径同步为 `.ket/` 相对路径后，全仓 `ket validate` 与 `Q-ID` 回写覆盖核验可保持闭环一致。

## 4. 待确认问题（Questions to Confirm）

- 用户已于 2026-12-04 明确确认采用 **方案 B（单一 `.ket/` 目录）并创建 Issue #7 自举实现**，无新增未决 `Q-ID`。
- 明确边界（已由设计收口）：
  - 同一目录下同时存在 `ket.json` 与 `.ket/ket.json` 时显式报错（退 `2` / `KET_ROOT_UNAVAILABLE`），避免静默歧义；
  - `.ket` 若为普通文件或符号链接，`ket setup` 报 `KET_PATH_UNSAFE`（退 `1`），绝不穿透符号链接写入。

## 5. 参与人、责任人与截止日期（Required Participants, Owners & Due Dates）

- **责任人 / 拍板人：** `guanz42`（`protocol-config`、`knowledge-lifecycle`、`cross-repo-governance` owner）
- **执行与验证：** Coding Agent 负责实现、全量测试、本仓 `.ket/` 自举迁移与文档同步，完成后交付 `guanz42` 审阅并走项目 Git 提交流程。
