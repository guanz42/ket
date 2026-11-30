# Knowledge Engineering Toolkit (KET)

KET 是面向开发者、编码 Agent 和 CI 的知识工程工具包。它用 Git 管理项目知识，让研发任务能按固定版本读取上下文、校验知识记录并追溯来源。

MVP-A 提供 `setup`、`doctor`、`task init`、基础 `validate` 和任务 `context`。Knowledge Skill 与 Development Skill 随 CLI 分发，覆盖初始知识建设、能力索引、研发取证和任务收尾。

MVP-B 增加本机仓库绑定、多仓 `impact` 和代码 PR 治理校验。参见[多仓用法](docs/quick-start.md#多仓与影响分析)和 [GitHub 受保护 PR 示例](examples/github-actions/README.md)。

后续研发以 [KET v2 需求规格](docs/spec-v2.md) 为入口，覆盖评审前检查、待决问题回写、跨仓表影响和试点验收。

## 构建与验证

需要 macOS 或 Linux、Go 1.27.4 或更新版本，以及支持 `--no-lazy-fetch` 的 Git。

```sh
go build -o /path/on/PATH/ket ./cmd/ket
ket --help
go test -count=1 ./...
```

在已有 Git 项目中使用，参见[快速开始](docs/quick-start.md)。底层离线读取、文件安全和 Schema 验证见[阶段 0 报告](docs/stage-0.md)。

已执行的回归、性能数据和真实仓库试点见 [MVP-A 验证记录](docs/mvp-a.md)。
