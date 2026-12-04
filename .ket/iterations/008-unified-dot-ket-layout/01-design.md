# 技术设计 — 008-unified-dot-ket-layout

关联 Issue：`https://github.com/guanz42/ket/issues/7`

## 目标布局（方案 B：单一 `.ket/` 目录）

新建项目执行 `ket setup` 后，所有 KET 受管配置、Skill、模板与知识目录统一聚合在 `<repo-root>/.ket/` 下，原项目根目录零平铺污染：

```text
.ket/
  ket.json
  SKILL.md
  skills/
    knowledge/SKILL.md
    development/SKILL.md
    review/SKILL.md
  templates/
    rules/{rules.md,rules.meta.json}
    question/{Q-000.md,Q-000.meta.json}
    decision/{ADR-001.md,ADR-001.meta.json}
    contract/{contract-id.md,contract-id.meta.json}
    task/{00-index.md,00-knowledge-changes.md,iteration.json}
  iterations/
  references/
  decisions/
  questions/
  contracts/data/
  archive/
```

## 关键设计点

1. **知识根自动发现与冲突边界（`internal/cli/project.go`）**
   - 定义 `defaultKnowledgeDir = ".ket"` 与辅助函数 `detectConfigRoot(dir)`：
     - 若 `<dir>/ket.json` 与 `<dir>/.ket/ket.json` 同时存在，返回显式冲突错误（提示通过 `--root` 显式二选一，绝不静默选择）。
     - 若仅 `<dir>/.ket/ket.json` 存在（且 `.ket` 为真实目录、非符号链接），解析知识根为 `<dir>/.ket`。
     - 若仅 `<dir>/ket.json` 存在（如当前目录位于 `.ket/` 内或显式自定义子目录），解析知识根为 `<dir>`。
   - 自动发现（未传 `--root` / `KET_ROOT`）：从 `cwd` 向上遍历至 `repo.Root()` 逐层调用 `detectConfigRoot`；未发现配置时，`setup` 默认落点为 `<repo.Root()>/.ket`，其余命令（如 `doctor`）保持 `repo.Root()` 以返回 `NOT_INITIALIZED`。
   - 显式 `--root` / `KET_ROOT`：先对指定目录执行 `detectConfigRoot`（使 `--root <repo>` 与 CI `protected_pr.py` 自动识别 `<repo>/.ket/ket.json`）；若均不存在且为 `setup` 且 `--root` 指向 `repo.Root()`，默认落点 `<repo.Root()>/.ket`；若 `--root` 指向仓库内其他自定义子目录（如 `--root <repo>/design`），则直接使用该目录而不额外嵌套 `.ket/`。同时允许 `ket --root <repo>/.ket setup` 在 `.ket` 尚未创建时直接初始化。
2. **`ket.json` 默认布局与统一模板路径（`project.go`、`setup.go`、`task.go`、`scaffold.go`、`impact.go`、`context.go`）**
   - `defaultConfig(id)` 生成 `.ket/` 内相对路径：`iterations`、`references`、`decisions`、`questions`、`contracts/data`、`archive`，`entrypoints` 为 `SKILL.md` 与 `skills/{knowledge,development,review}/SKILL.md`，`policy.legacy_paths` 为 `["archive/**"]`。
   - 除本仓外尚无其他存量项目，直接移除旧 `knowledge/*` 默认布局兼容分支；`layout.defaults()` 与 `templatesDir = "templates"` 统一服务于 `setup`、`task init`、`question init`、`adr init` 与 `impact`，不改动 Schema v2（`schemas/v2/config.schema.json` 保持零破坏）。
   - `setup()` 支持目标目录 `.ket` 尚未存在时的无副作用 `--dry-run` 规划、冲突检测（如 `.ket` 为普通文件或符号链接时报 `KET_PATH_UNSAFE`）、`atomicfs` 原子创建与并发幂等收敛。
3. **本仓自举迁移与知识收尾**
   - 同步 `skills/**` 嵌入式 Skill 内容、更新 `docs/{quick-start,agent-integration,spec-v2}.md`、`examples/github-actions/test_protected_pr.py` 与 `scripts/benchmark-scan.py`。
   - 将本仓根目录 `ket.json`、`SKILL.md`、`knowledge/`、`development/`、`review/` 迁移至 `.ket/`，同步更新历史 `Q-001..Q-005.meta.json` 与 `iterations/*/iteration.json` 的相对路径、`AGENTS.md` 与 `CLAUDE.md`，沉淀 `ADR-008` 并回写 `protocol-config`、`knowledge-lifecycle`、`cross-repo-governance` 能力规则。
