# AGENTS.md — ket

本仓库使用 KET v3 管理项目规则、ADR 和待决问题，协议基线见 [v3 规格](docs/spec-v3.md)。

- 开始开发前读与目标文件匹配的知识，使用 `ket context --files <paths>`、`ket context --worktree` 或 `ket context --base <REV> --head <REV>`。
- 规则、ADR 和问题均为单篇 Markdown。按需更新可复用结论并附来源，候选规则或 ADR 标为 `draft`，待确认的问题标为 `open`。Agent 操作流程见 [KET Skill](.agents/skills/ket/SKILL.md)。
- Git 和文件系统操作复用 `internal/gitlocal`、`internal/snapshot`、`internal/pathguard` 和 `internal/atomicfs`。路径匹配和文档解析在 `internal/doc`，命令入口在 `internal/cli`。
- 提交前运行 `go vet ./...`、`go test -race -count=1 ./...`、`go build -o ./ket ./cmd/ket` 和 `./ket check --worktree`。提交、推送和审批沿用仓库 Git 流程。
