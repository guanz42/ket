# 评审前检查报告 — 004-task-init-scaffolding

## 1. 触发条件与范围（Triggers & Scope）

- **任务标识：** `004-task-init-scaffolding`（Issue #3：`ket task init` 复用嵌入式模板并支持快捷关联参数，及评估对象脚手架命令）
- **来源引用：** https://github.com/guanz42/ket/issues/3
- **固定知识基线 SHA：** `6178ae48587735ae9c058984c51c132983bd0cdc`
- **固定代码基线 SHA（`main`）：** `6178ae48587735ae9c058984c51c132983bd0cdc`
- **受影响能力：** `knowledge-lifecycle`、`protocol-config`（如 `Q-004` 采纳方案 B 且需新增/扩展原子写入原语，还将波及 `snapshot-storage`）
- **受影响代码与模板路径：** `internal/cli/task.go`、`internal/cli/cli.go`、`schemas/v2/protocol.go`（如扩展 `TaskInitRecord`）、`skills/templates/task/**`、`knowledge/templates/task/**`、`internal/cli/*_test.go`（若 `Q-004` 选方案 B，另涉新增 `question`/`adr` 脚手架命令、`internal/atomicfs/**` 与新 ADR）
- **受影响数据契约 / 共享表：** 无（单仓 CLI 工具，无数据库共享表）
- **受影响仓库：** `main`
- **确定性 KET 检查结果（`2026-12-03`）：**
  - `ket doctor`：`KET READY | knowledge USABLE | governance UNVERIFIED`。
  - `ket context --task task-init-scaffolding --format markdown`：`Discovery: COMPLETE`，`Known omissions: 0`，`Rule coverage: enabled (4/4 recorded rule(s))`，`Open questions: 1`（`Q-004 [direct] [worktree] (protocol-config) owner=guanz42 due=2026-12-17`），`Pending writebacks: 0`；未关联的工作树 `Q-005` 已按 Issue #2 规则严格隔离；`Readiness notices` 提示无关联数据契约（单仓 CLI 正常）。
  - `ket validate --task task-init-scaffolding --as-of 2026-12-03 --json`：`status: "completed"`，`0 errors, 0 warnings, 0 review_required`（`governance_status: "UNVERIFIED"`，13 项本地检查全部 `PASS`）。
  - `ket impact --base HEAD --worktree --json`：`status: "completed"`，`mapping_coverage: "NO_CHANGES"`，`unmapped_files: []`，工作树 9 个未提交知识文件（本任务 5 个 + `Q-004`、`Q-005` 共 4 个）均归入 `knowledge_files`。
  - `ket stale --json`：`status: "completed"`，4 份能力规则均为 `NO_MAPPED_CHANGE`（0 条过期候选）。
- **省略或未检索范围：** 无（单仓本地基线完整可读）。

## 2. 已有权威依据（Existing Evidence）

- **权威规则（`recorded` + `written`）：**
  - `knowledge/references/protocol-config/rules.md`：
    - `write-managed-valid`：当前约定仅 `setup`、`task init`、`repo bind/unbind` 使用原子原语写入受管文件；CLI 永不执行 `git commit` 或 `git push`；已存在的自定义 `knowledge/templates/**` 在 `ket setup` 时标记 `reuse` 且不被覆盖。
    - 默认中文模板与零 Schema 扩展（`Q-002`、`ADR-004`）：需要英文或其他语言模板的项目可在初始化前预置或后续修改 `knowledge/templates/**`，利用 `setup` 的 `reuse` 机制保留自定义模板。
    - `deterministic-error`（退出码 `1`）与 `incomplete-precedence`（非法 CLI 参数/配置退 `2`，优先于 `1` 与 `0`）。
  - `knowledge/references/knowledge-lifecycle/rules.md`：
    - 默认中文知识文档生成边界（`Q-001`、`ADR-004`）：嵌入式 Skill、5 类对象模板、`ket task init` 生成的 `00-index.md` / `00-knowledge-changes.md` 默认简体中文；CLI 协议输出与诊断保持英文。
- **已采纳 ADR（`accepted`）：**
  - `ADR-001`：仅支持 `schema_version: 2`。
  - `ADR-002`：本地优先离线快照与最小 CLI 写入边界（CLI 写入严格限定于 `setup`、`task init`、`repo bind/unbind`，受管写入采用独占原子重命名与 `flock` 串行化更新，永不执行 Git 提交）。
  - `ADR-004`：默认中文知识文档生成、零 Schema 语言开关与 CLI 英文协议边界。
- **基线代码核对（Step 2 Spec-to-Baseline Audit）：**
  - `internal/cli/task.go:183-191`：`taskFiles()` 直接硬编码了极简版 `00-index.md` 与 `00-knowledge-changes.md`，未复用 `skills/templates/task/`；且 `Repositories` 恒初始化为空切片 `[]v2.TaskRepository{}`，即使 `ket.json` 仅声明单个仓库（如本仓 `main`）也不自动填充。
  - `schemas/v2/protocol.go:5-16` 与 `internal/cli/task.go:23-30, 79, 120-128`：`v2.TaskInitRecord` 仅包含基础必填字段，缺少 `related_capabilities`、`related_contracts`、`related_questions`、`knowledge_refs`、`closure`；序列化校验使用 `schemas/v2/iteration.schema.json`（已支持这些可选字段，且 `additionalProperties: false`）。
  - `internal/cli/cli.go:208-255`：`task init` 当前仅支持 `--title`、`--source-type`、`--source`、`--owner`、`--stages`、`--knowledge-rev`；同文件 `scan`/`stale` 已实现可重复的 `stringSliceFlag` 解析辅助。
  - `skills/resources.go:6-7` 与 `internal/cli/setup.go:40-52`：`skills.Files` 已嵌入 `templates/task/{00-index.md,00-knowledge-changes.md,iteration.json}`，`setup` 会将其释放至 `knowledge/templates/task/` 并保留用户自定义副本（`reuse`）。
  - `internal/cli/setup_v2_test.go:391-409`：回归测试断言 `ket task init` 生成的中文 `00-index.md` 包含 `[知识变更记录](00-knowledge-changes.md)` 且 `00-knowledge-changes.md` 包含中文脚手架并能通过 `ket validate`。
  - `internal/atomicfs/publish.go:150-199` 与 `internal/atomicfs/update.go:17-31, 83-92`：现有原子写入仅支持单文件独占创建 `PublishFile` 与整目录独占创建 `PublishDirectory`；`Update()` 的 `flock` 原地更新强制要求目录权限为 `0700`（`checkPrivate()`），当前专供本机私有 `repo-bindings-v2.json`，不适用于普通 `0755` 工作树目录（如 `knowledge/iterations/<slug>/iteration.json`）的原地修改。

## 3. 冲突、覆盖缺口与跨仓触点（Conflicts, Coverage Gaps & Cross-Repo Touchpoints）

- **架构边界冲突（`Q-004` vs `ADR-002` 与 `atomicfs` 语义）：**
  - `ADR-002` 明确限定 CLI 写入仅限 `setup`、`task init`、`repo bind/unbind`（三者均不原地修改已有工作树知识文档）。
  - 若 `Q-004` 采纳方案 B（新增 `ket question init` / `ket adr init`）：
    1. 属于对 `ADR-002` 写入边界的显式扩展，须新增 ADR（如 `ADR-006`）修订 `ADR-002` 并同步更新 `protocol-config/rules.md`（`write-managed-valid`）；
    2. 同一目录下并发创建 `.meta.json` + `.md` 双文件配对并自动分配下一个编号，无法直接套用 `PublishDirectory`，需要通过独占抢占 `.meta.json` + 创建 `.md`（失败清理）或受管锁避免双文件半成品与编号竞争；
    3. 若支持 `--task <slug>` 自动反向回写 `iteration.json` 的 `related_questions`，则会首次引入「CLI 原地修改既有工作树知识 JSON」，触及 `atomicfs.Update()` 的 `0700` 私有目录限制与非私有目录安全边界（见 `internal/atomicfs/update.go:83-92`）。
- **自定义模板一致性缺口（P4 · 对称路径一致性）：**
  - `ket setup` 承诺通过 `knowledge/templates/**` 的 `reuse` 机制支持用户自定义模板语言/格式（`Q-002`、`protocol-config/rules.md:25`）；若 `ket task init` 只读二进制内嵌 `skills.Files` 而忽略工作树 `knowledge/templates/task/`，则用户自定义的英文或团队模板在 `ket task init` 中不会生效。
- **与后续迭代 Issue #5（`006-task-doc-slimming`）的共享模板触点：**
  - `skills/templates/task/00-index.md`（25 行）与 `00-knowledge-changes.md`（13 行）目前包含 `example-task`、`example-capability` 示例占位符以及部分与 `iteration.json` 重复的字段提示；Issue #5 计划精简这两份模板并明确 JSON 为结构化 SSOT。需确认本迭代对模板的改动边界，避免反复返工。

## 4. 待确认问题（Questions to Confirm）

### 4.1 既有未决问题

- **`Q-004`（`open`，owner=`guanz42`，due=`2026-12-17`，[Q-004.md](../../questions/Q-004.md)）：是否扩展 `ADR-002` 的 CLI 写入边界以支持对象脚手架命令？**
  - **方案 A（仅增强 `ket task init`，保持 `ADR-002` 最小写入边界不变）：** `ket task init` 复用模板并支持自动填充单仓 `repositories` 及 `--repo` / `--capability` / `--contract` / `--question` 快捷参数；`Q-ID` / `ADR` 继续由人或 Skill 复制模板创建。
  - **方案 B（在增强 `ket task init` 基础上，新增受控对象脚手架命令，如 `ket question init` / `ket adr init`）：** 支持自动分配下一个未占用编号、原子创建 `.md` + `.meta.json` 配对文件（永不覆盖已有文件、永不执行 Git 提交）；同步新增 `ADR-006` 修订 `ADR-002`。若选方案 B，还需明确是否包含 `--task <slug>` 原地修改 `iteration.json`（会引入受管工作树文件原地原子更新），或先仅限「只创建新配对文件、在输出中提示可加入 `iteration.json`」以保持只增不改语义。

### 4.2 新增 `ai_draft` 待确认项

1. **`ai_draft` — `ket task init` 的模板来源优先级与占位符渲染：**
   - **触发条件：** 项目工作树存在自定义修改后的 `knowledge/templates/task/{00-index.md,00-knowledge-changes.md}`（或不存在该目录），执行 `ket task init <slug>`。
   - **基线证据：** `internal/cli/setup.go:49-51`、`protocol-config/rules.md:25`（`Q-002` 自定义模板 `reuse` 承诺）、`internal/cli/task.go:188-191`、`skills/templates/task/00-index.md:1-25`。
   - **待确认行为：**
     - **方案 A（推荐 — 工作树模板优先，缺失回退嵌入式 `skills.Files`）：** 通过受 `os.OpenRoot` 保护的工作树快照优先读取 `knowledge/templates/task/{00-index.md,00-knowledge-changes.md}`，不存在时回退嵌入式 `skills.Files`，并将 `<task-slug>` / `example-task` / `example-capability` 等占位符替换为本次真实参数（无残留示例脏数据）。
     - **方案 B（仅读取嵌入式 `skills.Files`）：** 忽略工作树 `knowledge/templates/task/`，始终按内置模板渲染。

2. **`ai_draft` — `ket task init` 快捷关联参数的校验严格度与传参形态：**
   - **触发条件：** 执行 `ket task init <slug>` 传入 `--repo`、`--capability`、`--contract`、`--question`（或单仓项目省略 `--repo`）。
   - **基线证据：** `internal/cli/cli.go:208-255`（`stringSliceFlag`）、`internal/cli/task.go:183-187`、`schemas/v2/iteration.schema.json:25-37`。
   - **待确认行为：**
     - **方案 A（推荐）：**
       - 未传 `--repo` 且 `ket.json` 仅声明 1 个仓库时自动填充 `repositories: [{"id": "<only-repo>"}]`；多仓未传时保持 `[]`（支持重复 `--repo` 指定）。
       - `--capability`、`--contract`、`--question`、`--repo` 均支持重复传参（并兼容逗号分隔或严格按 `scan`/`stale` 的可重复参数风格），自动去重保序，ID 格式非法退 `2`（`KET_INPUT_REQUIRED`）。
       - `--repo` 与 `--capability` 须在 `ket.json` 中已声明（否则退 `1` 报 `KET_TASK_METADATA_INVALID`）；`--contract` 与 `--question` 校验其在当前工作树或 `HEAD` 中真实存在（不存在则退 `1`，防止建任务时写错 ID）。
     - **方案 B：** 仅校验 ID 格式及 `ket.json` 声明（`--repo`/`--capability`），不检查 `--contract`/`--question` 文件是否已存在（允许先占位、后创建对象）。

3. **`ai_draft` — `skills/templates/task/` 模板内容与 Issue #5（`006-task-doc-slimming`）的分工：**
   - **触发条件：** Issue #3 接入 `skills/templates/task/` 模板复用，而 Issue #5 紧接着要对同一批模板做 SSOT 瘦身。
   - **基线证据：** `skills/templates/task/00-index.md:1-25`、`skills/templates/task/00-knowledge-changes.md:1-13`、`internal/cli/setup_v2_test.go:391-409`。
   - **待确认行为：**
     - **方案 A（推荐 — Issue #3 先保持现有模板结构与占位符替换，瘦身留给 Issue #5）：** 严守单迭代单一职责，Issue #3 聚焦 `ket task init` 复用机制与快捷参数，Issue #5 统一处理 SSOT 规范、模板瘦身与 Skill 指引。
     - **方案 B（在 Issue #3 中顺带精简 `skills/templates/task/`）：** 提前去掉模板中的重复元数据字段，Issue #5 仅聚焦 Skill 与只读汇总视图。

## 5. 参与人、责任人与截止日期（Required Participants, Owners & Due Dates）

- **需参与确认人：** `guanz42`（`protocol-config` & `knowledge-lifecycle` owner）
- **待决项排期：**
  - `Q-004`（是否扩展 `ADR-002` 新增对象脚手架命令）：owner `guanz42`，due `2026-12-17`（建议本次评审即拍板）。
  - 以上 3 项 `ai_draft` 边界确认：owner `guanz42`，due `2026-12-10`（确认后立即写入 `01-design.md` 并进入实施）。
