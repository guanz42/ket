# 设计方案 — 004-task-init-scaffolding（Issue #3）

## 1. 已拍板决策摘要（`2026-12-03`）

- **`Q-004` → 方案 B：** 在增强 `ket task init` 的基础上，新增只增不改（create-only）的受控对象脚手架命令 `ket question init` 与 `ket adr init`，通过新增 `ADR-006` 显式修订 `ADR-002` 的最小写入边界；CLI 仍绝不覆盖既有文件、不原地修改已有 `iteration.json`、不执行 Git 提交。
- **`ai_draft` 1 → 方案 A：** `ket task init`（及 `question init` / `adr init`）优先从受 `os.OpenRoot` 保护的工作树 `knowledge/templates/` 读取自定义模板，缺失时回退嵌入式 `skills.Files`，兑现 `Q-002` 的模板自定义承诺。
- **`ai_draft` 2 → 方案 A：** `ket task init` 单仓默认填充 `repositories`；支持可重复传入 `--repo`、`--capability`、`--contract`、`--question`（自动去重保序），其中 `--repo`/`--capability` 校验已声明于 `ket.json`，`--contract`/`--question` 校验在工作树或 `HEAD` 中真实存在。
- **`ai_draft` 3 → 方案 A：** 本迭代保持 `skills/templates/task/` 现有模板结构，聚焦复用机制与占位符规范化，将 SSOT 瘦身留给 Issue #5（`006-task-doc-slimming`）。

## 2. 架构与接口变更

### 2.1 `internal/atomicfs/publish.go`

- 新增 `Directory.PublishFilePair(firstName string, firstData []byte, secondName string, secondData []byte) error`：
  - 校验两个文件名均合法且不相同；
  - 先以独占原子语义调用 `PublishFile(firstName, firstData)` 抢占编号（存在则返回 `fs.ErrExist`）；
  - 再调用 `PublishFile(secondName, secondData)`；若失败则立即 `unix.Unlinkat(int(d.dir.Fd()), firstName, 0)` 回滚第一个文件并返回原错误，保证并发调用下零半成品、零覆盖。

### 2.2 `ket task init` 增强（`internal/cli/cli.go`, `internal/cli/task.go`）

- 新增可重复 flag（兼容重复传参或逗号分隔，自动去重保序）：
  - `--repo ID`：校验 `validRepoID`（非法退 `2`）；校验在 `cfg.Repositories` 中存在（缺失退 `1` `KET_REPOSITORY_UNKNOWN`）。未传且 `len(cfg.Repositories) == 1` 时自动填充 `[{"id": cfg.Repositories[0].ID}]`。
  - `--capability ID`：校验 `idPattern`（非法退 `2`）；校验在 `cfg.Capabilities` 中存在（缺失退 `1` `KET_TASK_METADATA_INVALID`）。
  - `--contract ID`：校验 `idPattern`（非法退 `2`）；校验 `<contracts_directory>/<id>.meta.json` 在工作树或 `HEAD` 存在（缺失退 `1` `KET_TASK_METADATA_INVALID`）。
  - `--question Q-NNN`：校验 `questionIDPattern`（非法退 `2`）；校验 `<questions_directory>/<Q-NNN>.meta.json` 在工作树或 `HEAD` 存在（缺失退 `1` `KET_QUESTION_NOT_FOUND`）。
- 写入的 `iteration.json` 序列化自 `taskRecord`（当传入对应参数时直接写入 `related_capabilities`、`related_contracts`、`related_questions`，并经 `v2.Iteration` Schema 校验）。
- 模板加载与占位符替换：
  - `loadManagedTemplate(w, worktreePath, embeddedPath)`：先通过工作树 `SnapshotReader`（`os.OpenRoot`）读取 `knowledge/templates/task/{00-index.md,00-knowledge-changes.md}`，仅当 `fs.ErrNotExist` 时回退 `skills.Files.ReadFile(...)`；路径不安全等错误直接失败。
  - 替换 `00-index.md` 中的 `<task-slug>`、`example-task`、`example-capability` 等占位符为当前任务真实值，保留 `00-knowledge-changes.md` 中文脚手架结构。

### 2.3 受控对象脚手架命令（`internal/cli/scaffold.go`, `internal/cli/cli.go`）

- **`ket question init`：**
  - Flags：`--capability ID`（单能力项目可省略自动推断）、`--title TEXT`、`--owner ID`（省略时默认取目标能力 `owners[0]`）、`--raised-by ID`（默认同 `owner`）、`--raised-on YYYY-MM-DD`（默认当天）、`--asked-to ID`、`--due YYYY-MM-DD`、`--repo ID`（可重复；单仓默认填充）、`--task SLUG`（校验任务目录存在，仅写入新建 `Q-NNN.meta.json` 的 `source_task`）、`--interim-assumption TEXT`。
  - 编号分配：同时扫描工作树与 `HEAD`（若存在）的 `questions_directory` 下所有 `Q-<N>.*`，取 `max + 1`（至少 `1`，格式 `Q-%03d`）；调用 `PublishFilePair("Q-NNN.meta.json", meta, "Q-NNN.md", md)`，遇 `fs.ErrExist` 递增重试（最多 64 次）。
  - 元数据严格经 `v2.Question` Schema 校验；Markdown 优先读取工作树 `knowledge/templates/question/Q-000.md`（回退嵌入式 `skills.Files`）并替换占位符。
- **`ket adr init`：**
  - Flags：`--title TEXT`、`--kind technical|product`（默认 `technical`）、`--provenance written|oral_recorded|code_derived|ai_draft`（默认 `written`）、`--status proposed|accepted|superseded`（默认 `proposed`）、`--capability ID`（可重复）、`--contract ID`（可重复）、`--question Q-NNN`（可重复，写入 `source_questions`）、`--supersedes ADR-NNN`（可重复）。
  - 编号分配：同时扫描工作树与 `HEAD` 的 `decisions_directory` 下所有 `ADR-<N>.*`，取 `max + 1`（格式 `ADR-%03d`）；同样经 `v2.ADR` Schema 校验并通过 `PublishFilePair` 独占发布与并发重试。
  - Markdown 优先读取工作树 `knowledge/templates/decision/ADR-001.md`（回退嵌入式 `skills.Files`）并替换占位符。

## 3. 测试与知识回写计划

- **单元测试与回归测试：**
  - `internal/atomicfs/publish_test.go`：`PublishFilePair` 正常发布、目标已存在（首个或第二个冲突）回滚无残余、并发发布唯一胜出测试。
  - `internal/cli/scaffold_test.go`：
    - `ket task init` 单仓默认 `repositories`、多仓 `--repo`、工作树自定义模板优先与嵌入式回退、快捷参数去重与强校验（非法格式退 `2`、不存在对象退 `1`）、生成结果通过 `ket validate` 与 `ket context`。
    - `ket question init` / `ket adr init` 自动递增编号（含 `HEAD` 与工作树混合）、自定义模板优先、参数校验、并发调用分配不冲突编号且无半成品、产出通过 `ket validate`。
- **知识回写：**
  - 新增 `knowledge/decisions/ADR-006.{md,meta.json}`（修订 `ADR-002` 写入边界，说明 `question init` / `adr init` 只增不改契约）。
  - 更新 `knowledge/references/protocol-config/rules.md` 与 `knowledge/references/knowledge-lifecycle/rules.md`（及对应 `.meta.json`）。
  - 回填 `Q-004.meta.json` 的 `written_back_to`。
  - 同步更新 `docs/user-manual.md` / `ket --help` 说明。
