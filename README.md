# Knowledge Engineering Toolkit (KET)

KET 帮助编码 Agent 按项目规则评审需求、推进研发和回写决策。项目知识由 Git 管理，开发者与 CI 可用同一个 CLI 按固定版本读取上下文、校验知识记录并追溯来源。

KET v2 提供项目初始化、任务上下文、能力规则、待决问题回写和数据契约。评审、研发和知识维护工作流与规则/契约手工模板随可安装的 `ket` Agent Skill（`.agents/skills/ket/`）分发，任务/问题/ADR 脚手架默认模板随 CLI 内置分发。多仓工作流支持表引用扫描、变更影响、知识过期检查和受保护 PR 校验。

配置、知识元数据、本机绑定、变更声明和 JSON 输出使用 `schema_version: 2`。参见 [v2 规格](docs/spec-v2.md)和 [GitHub 受保护 PR 示例](examples/github-actions/README.md)。

## 从 Agent 开始

Codex 可从本仓库的 `ket` Skill 进入 KET 工作流。Claude Code `2.1.277` 或更新版本可直接读取共享的 `AGENTS.md`。把 Skill 安装到个人目录后，Codex 也能在其他 KET 项目中直接说“帮我评审这个需求”或“把刚确认的结论写回项目”。见 [首次使用](docs/quick-start.md)。

## 构建与验证

需要 macOS 或 Linux、Go 1.27.4 或更新版本，以及可信的 Git 可执行文件。KET 会探测 `--no-lazy-fetch`，并始终禁用 Git 传输协议。

```sh
go build -o /path/on/PATH/ket ./cmd/ket
ket --help
go test -count=1 ./...
```

在已有 Git 项目中使用，参见[快速开始](docs/quick-start.md)。底层离线读取、文件安全和 Schema 验证见[阶段 0 报告](docs/stage-0.md)，双平台回归、5 万文件扫描基准与 Agent 接入实测见 [v2 工程验收记录](docs/v2-acceptance.md)。
