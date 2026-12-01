# Knowledge Engineering Toolkit (KET)

KET 是面向开发者、编码 Agent 和 CI 的知识工程工具包。它用 Git 管理项目知识，让研发任务能按固定版本读取上下文、校验知识记录并追溯来源。

KET v2 提供项目初始化、任务上下文、能力规则、待决问题回写和数据契约。Knowledge、Development 和 Review 三个 Skill 随 CLI 分发。多仓工作流支持表引用扫描、变更影响、知识过期检查和受保护 PR 校验。

配置、知识元数据、本机绑定、变更声明和 JSON 输出使用 `schema_version: 2`。参见 [v2 规格](docs/spec-v2.md)和 [GitHub 受保护 PR 示例](examples/github-actions/README.md)。

## 构建与验证

需要 macOS 或 Linux、Go 1.27.4 或更新版本，以及支持 `--no-lazy-fetch` 的 Git。

```sh
go build -o /path/on/PATH/ket ./cmd/ket
ket --help
go test -count=1 ./...
```

在已有 Git 项目中使用，参见[快速开始](docs/quick-start.md)。底层离线读取、文件安全和 Schema 验证见[阶段 0 报告](docs/stage-0.md)，双平台回归、5 万文件扫描基准与 Agent 接入实测见 [v2 工程验收记录](docs/v2-acceptance.md)。
