# KET MVP-A 验证记录

执行日期为 2026-11-30。实现覆盖单仓的首次接入、任务创建、固定提交与工作树校验、任务 Context、公共资格、双 Skills 和任务收尾。接入步骤见[快速开始](quick-start.md)。

## 连续任务试点

使用 KET 自己的真实 Git 仓库，另建本地工作树和 `codex/mvp-a-pilot` 分支。通过 Knowledge Skill 建立 `managed-layout` 能力索引，记录阶段 0 Reader、配置和 Git 对空目录的处理，并引用代码的固定提交。每次提交前检查变更和对应测试。公共资格使用试点分支的本地 ref，治理状态为 `UNVERIFIED`。

| 试点任务 | 复现与结果 | 本地 Git 证据 |
| --- | --- | --- |
| `validate-managed-layout` | 把管理目录替换为普通文件时，原先的 `validate` 退出 0。新增回归后，工作树和固定快照均报告 `KET_PATH_UNSAFE` 并退出 1。Git 未保存的空管理目录仍通过。任务以 `updated` 收尾，引用已提交的长期知识。 | 修复 `36d138c`，知识 `96aa740`，收尾 `512086c` |
| `doctor-entrypoint-readiness` | 第二项任务从 Context 消费第一项提交的规则，即空管理目录允许缺省，但必需入口是文件，缺失影响就绪状态。修复前，删除入口后 `doctor` 仍显示 `READY`。修复后，工作树缺入口显示 `CONFIG_CONFLICT`，入口仅在工作树恢复时显示 `CONFIG_WORKTREE_ONLY`。Context 包含长期规则，且未包含第一项任务的草案标记。任务以 `no_update_needed` 收尾。 | 修复 `9c56137`，收尾 `9b5b91e` |

提交后的 `doctor` 报告 `USABLE`。两次任务收尾校验与最终固定基线校验均为 0 个错误、0 个警告。切换到试点工作树后，可以复核第二项任务所读的历史知识。

```sh
git show 96aa740:knowledge/references/managed-layout/filesystem-boundaries.md
ket context --task doctor-entrypoint-readiness \
  --knowledge-rev 9b5b91ed0aeaa127108843cc7591d08168c0ac75 \
  --public-rev 9b5b91ed0aeaa127108843cc7591d08168c0ac75 --format markdown
```

本次 Codex 会话用实际 Context 驱动第二项修复。另用 Claude Code 2.1.332 的 `--append-system-prompt-file` 加载两个 Skill，验证本地模拟 API 收到完整方法和含固定版本标记的 KET Context，命令退出 0。该兼容性检查覆盖显式输入。试点只有一对实际任务，Git 评审和产品净收益仍待独立评审人确认。尚无同模型、重复样本的无 KET 对照结果。

## 自动验证

- macOS 26.6.2、arm64、APFS、Go 1.27.4、Apple Git 2.50.1。运行 `go test -count=1 ./...`、`go test -race -count=1 ./...`、`go vet ./...` 和 `git diff --check`。
- Linux arm64、overlayfs、Go 1.27.4、Git 2.54.1。在阶段 0 本地镜像中以只读源码和只读模块缓存运行 `go test -count=1 ./...` 和 `go vet ./...`，容器网络关闭。
- CLI 用例覆盖无 HEAD、根发现、linked worktree、子模块、并发初始化、链接越界、SHA-256、显式历史回放、公共锚点、ADR 替代关系、候选和草案隔离、Markdown 预算及收尾证据。阶段 0 的 Git 离线和原子发布用例随全量回归执行。

## 性能

Apple M2 Pro、16 GiB，使用上述 macOS 工具链。构造单 Git 仓，包含 1,000 份 Markdown 知识文件、1 个能力索引和 1 个任务草案。每次启动一个新 CLI 进程，保留首轮数据并对之后 12 次取 p50 和最近秩 p95。操作系统缓存自然预热。RSS 为 12 次中最大报告值，Git 次数用独立运行计数。

| 命令 | 首轮（ms） | p50（ms） | p95（ms） | RSS（MiB） | Git 子进程 |
| --- | ---: | ---: | ---: | ---: | ---: |
| `--help` | 12.2 | 6.5 | 7.1 | 9.30 | 0 |
| `doctor --json` | 374.7 | 360.6 | 374.1 | 14.08 | 24 |
| `context --task benchmark --format markdown` | 330.0 | 322.2 | 398.6 | 14.14 | 22 |
| `validate --json`（工作树） | 201.2 | 146.1 | 153.0 | 14.77 | 5 |
| `task init timed-task --json` | 181.4 | 155.3 | 171.5 | 13.50 | 10 |

在该 fixture 上，五个命令的 p95 均达到 MVP-A 初始目标。用同一脚本可在本机复跑。

```sh
go build -o /tmp/ket-mvp-a-bench ./cmd/ket
python3 scripts/benchmark-mvp-a.py /tmp/ket-mvp-a-bench
```

## 设计来源

- [Notion 需求规格](https://app.notion.com/p/41364bce26b2814fb987dbf288032e88)
- [Notion 详细设计](https://app.notion.com/p/41364bce26b281cc946dc97d7a650fc7)
