# AGENTS.md — ket

## KET 知识工程工作流

本仓库使用 KET v2（`schema_version: 2`）自举管理项目能力规则、待决问题（`Q-ID`）、决策记录（`ADR`）与任务上下文，知识库统一收拢在 `.ket/` 目录，共享配置见 `.ket/ket.json`。

Codex 与 Claude Code 共享本文件作为项目级入口。Claude Code `2.1.277` 或更新版本在没有 `CLAUDE.md` / `CLAUDE.local.md` 时直接读取 `AGENTS.md`；Codex 还可从 `.agents/skills/ket/SKILL.md` 进入 KET 工作流。

### 项目能力划分

- `protocol-config`：Schema v2 协议、严格 JSON 校验、`setup`/`doctor`/`repo`/受控脚手架、CLI 写入与退出码边界（`cmd/ket/**`、`schemas/v2/**`、`internal/cli/{cli,project,setup,doctor,repo,scaffold*,terminal}.go`）
- `snapshot-storage`：Git 离线确定性快照读取、路径安全与跨平台原子文件系统操作（`internal/{snapshot,gitlocal,pathguard,atomicfs}/**`）
- `knowledge-lifecycle`：来源纪律、能力规则覆盖校验、待决问题回写、任务上下文隔离、受控脚手架与 Skill（`.agents/skills/ket/**`、`skills/**`、`internal/cli/{context*,rules*,questions*,decisions,task*,scaffold*,markdown,validate}.go`）
- `cross-repo-governance`：数据契约、跨仓表静态扫描、路径/表级影响分析、核对点过期检查与受保护 PR 门禁（`internal/cli/{contracts*,scan*,impact*,stale*,validate_pr*}.go`、`examples/github-actions/**`）

### 按场景加载 Skill

- **需求 / 设计 / 变更评审前**：读取 `.agents/skills/ket/references/review.md`。
- **任务研发、缺口登记、先行假设与答复核对**：读取 `.agents/skills/ket/references/development.md`。
- **建库、规则/契约/ADR 起草、答复回写与任务收尾**：读取 `.agents/skills/ket/references/knowledge.md`。
- 项目导航见 `.ket/README.md`。手工建档模板见 `.agents/skills/ket/assets/templates/`。

### 标准执行约束

1. 本仓功能、协议或研发工作流的变更获准实施后，先运行 `ket doctor`，再按 Development Skill 复用已有迭代或用 `ket task init <slug>` 创建编号迭代。关联能力、契约与问题后运行 `ket context --task <slug> --format markdown`，再开始修改。仅讨论方案或提供评审意见时，按 Review Skill 使用固定基线。
2. 评审前运行 `ket validate --task <slug> --as-of YYYY-MM-DD --json`；涉及代码改动时补充运行 `ket impact --base <SHA> --worktree --json` 与 `ket stale --json`（如涉及共享表则补充 `ket scan --runtime-only --json`）。
3. 严格区分权威规则（`recorded` + `written`/`oral_recorded`）与候选内容（`draft`/`code_derived`/`ai_draft`）。AI 新提出的场景或待确认问题必须标记 `ai_draft`，不得伪造正式产品答复。
4. 修改 CLI 的导航模板 `skills/README.md` 时，一并核对本仓的 `.ket/README.md`。修改 `.agents/skills/ket/` 下的工作流或 `skills/templates/` 下的 CLI 模板后，按常规流程测试。
5. 提交前运行 `go vet ./...`、`go test -count=1 ./...` 与 `ket validate`，再走项目原 Git 评审流程（KET CLI 永不自动 `git commit` / `git push`）。
