# Knowledge Engineering Toolkit (KET)

KET 为编码 Agent 和开发者按目标路径组装 Git 项目知识。规则、ADR 和待决问题各用一篇 Markdown，存放在工作树根的 `.ket/`。默认离线读取固定的 Git 提交，优先装入与改动最相关的知识。

## 构建与使用

需要 macOS 或 Linux、Go 1.26.0 或更高版本及可信 Git。CLI 的 v3 版本号为 `0.3.0`。

```sh
go build -o ./ket ./cmd/ket
./ket --help
```

将可执行文件放在 `PATH` 后，在目标 Git 项目里运行：

```sh
ket init
ket add rule source-conventions --paths 'src/**' --draft
ket ls --status draft
ket context --files 'src/main.go' --include-drafts
ket check --worktree
```

首个 Git 提交建立后即可读取固定快照。已提交的 `active` 规则和 ADR 才进入权威区。预览工作树知识时加 `--include-drafts`。路径和字节预算的用法见[快速开始](docs/quick-start.md)，Agent 与 Fuga 接入见[集成指南](docs/agent-integration.md)。

## 开发

```sh
go vet ./...
go test -race -count=1 ./...
./ket check --strict
```

v3 协议定义和实施范围见 [v3 规格](docs/spec-v3.md)与[重构交接](docs/handoff-v3-refactor.md)。旧版命令及双文件知识可从 Git 历史追溯。使用 v2 的项目需先转换知识和调用命令，迁移步骤见[快速开始](docs/quick-start.md#从-v2-迁移)。
