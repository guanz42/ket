# KET MVP-A 验证记录

执行日期为 2026-11-30。实现覆盖单仓的首次接入、任务创建、固定提交与工作树校验、任务 Context、公共资格、双 Skills 和任务收尾。接入步骤见[快速开始](quick-start.md)。

**验收通过。** 2026-11-30 项目方确认交付提交 `80557b0` 和试点提交 `5bad7f6` 的人工验证通过，涵盖技术、知识复用与草稿隔离、维护净收益。下一阶段为 MVP-B。[验证操作手册](mvp-a-review-guide.md)

## 连续任务试点

使用 KET 自己的真实 Git 仓库，另建本地工作树和 `codex/mvp-a-pilot` 分支。通过 Knowledge Skill 建立 `managed-layout` 能力索引，记录阶段 0 Reader、配置和 Git 对空目录的处理，并引用代码的固定提交。每次提交前检查变更和对应测试。公共资格使用试点分支的本地 ref，治理状态为 `UNVERIFIED`。

| 试点任务 | 复现与结果 | 本地 Git 证据 |
| --- | --- | --- |
| `validate-managed-layout` | 把管理目录替换为普通文件时，原先的 `validate` 退出 0。新增回归后，工作树和固定快照均报告 `KET_PATH_UNSAFE` 并退出 1。Git 未保存的空管理目录仍通过。任务以 `updated` 收尾，引用已提交的长期知识。 | 修复 `36d138c`，知识 `96aa740`，收尾 `512086c` |
| `doctor-entrypoint-readiness` | 第二项任务从 Context 消费第一项提交的规则，即空管理目录允许缺省，但必需入口是文件，缺失影响就绪状态。修复前，删除入口后 `doctor` 仍显示 `READY`。修复后，工作树缺入口显示 `CONFIG_CONFLICT`，入口仅在工作树恢复时显示 `CONFIG_WORKTREE_ONLY`。Context 包含长期规则，且未包含第一项任务的草案标记。任务以 `no_update_needed` 收尾。 | 修复 `9c56137`，收尾 `9b5b91e` |

提交后的 `doctor` 报告 `USABLE`，两次收尾与固定基线校验均无错误或警告。第二项任务在 `9b5b91e` 的固定 Context 返回 8 个条目，已知遗漏为零。能力说明引用的历史源码可读取，第一项任务的草稿留在原任务内。[复核命令](mvp-a-review-guide.md#4-确认规则真的传给了下一项任务)

原试点用 Codex 和实际 Context 完成第二项修复。另用 Claude Code 2.1.332 的 `--append-system-prompt-file` 加载两个 Skill，验证本地模拟 API 收到完整方法和含固定版本标记的 KET Context，命令退出 0。该兼容性检查覆盖显式输入。

## 价值验收

从修复前提交 `433382d` 和 `512086c` 各做两轮配对重放，共八次。每次使用只有修复前历史的独立 Git 副本，固定 Codex CLI 0.171.0、`gpt-6.2-sol` 和 `medium` 推理档。同一任务的初始问题一致，两组均可阅读仓库和原始文档。KET 组额外收到固定知识及公共提交生成的任务 Context，包含当前任务工作树。Agent 结束后，注入原修复的回归测试并运行全量测试。注入的测试在两个缺陷提交上失败，在两个原修复提交上通过。[验收标准 §14.4–14.5](https://app.notion.com/p/41364bce26b281cc946dc97d7a650fc7)

### 对照结果

| 任务 | 轮次 | 无 KET 回归与全量测试 | 有 KET 回归与全量测试 | 无 KET 耗时（秒） | 有 KET 耗时（秒） |
| --- | ---: | --- | --- | ---: | ---: |
| `validate-managed-layout` | 1 | 通过 | 通过 | 144.8 | 159.3 |
| `validate-managed-layout` | 2 | 通过 | 通过 | 160.5 | 177.1 |
| `doctor-entrypoint-readiness` | 1 | 失败 | 失败 | 163.6 | 155.5 |
| `doctor-entrypoint-readiness` | 2 | 失败 | 失败 | 176.5 | 164.0 |

两组均通过 2/4，中位耗时约 162 秒。四次 `doctor` 重放都返回了与交付版本不同的退出码。仅在工作区恢复入口时，三次仍报冲突。八次均找到长期知识说明，KET 组均给出固定快照提交。每次额外生成 Context 用时 0.24–0.27 秒。重放耗时受并发、缓存及沙盒重试影响，样本限于同一仓库的两项任务。

### 维护投入与人工验收

原试点从 `setup` 启动到带固定源码坐标的首份 Context 约 21 秒，为 Agent 操作的墙钟时间。初始资料包含一个能力索引和一份说明，目录校验任务追加 8 行，就绪状态任务直接复用。人工验收以项目方确认归档。2026-11-30 核对 GitHub `main` 已包含交付提交，未查到对应 PR 评审记录。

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
