# Knowledge Engineering Toolkit (KET)

KET 是面向开发者、编码 Agent 和 CI 的知识工程工具包。它用 Git 管理项目知识，让研发任务能按固定版本读取上下文、校验知识记录并追溯来源。

当前处于阶段 0，已有 Go 原型和可重复测试，覆盖以下能力。

- 固定 Git 提交与工作树的独立读取
- Git 离线读取和外部程序执行控制
- 文件与目录的原子发布，以及并发配置更新
- 基于 JSON Schema Draft 2020-12 的数据校验

首批 CLI 命令和 Agent Skills 计划在 MVP-A 交付。

## 运行测试

需要 macOS 或 Linux、Go 1.27.4 或更新版本，以及支持 `--no-lazy-fetch` 的 Git。

```sh
go test -count=1 ./...
```

测试覆盖范围、Linux 容器复跑步骤和性能基线见[阶段 0 验证报告](docs/stage-0.md)。
