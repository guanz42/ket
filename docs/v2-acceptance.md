# KET v2 工程验收记录

> 历史记录。当前 CLI 与知识格式见 [v3 规格](spec-v3.md)，原文件可从 v2 Git 基线 `4719f58` 查阅。

执行日期 2026-12-01。覆盖 [KET v2 需求规格](spec-v2.md) 中全部工程验收项：双平台全量回归、5 万文件固定仓扫描基准、GitHub 受保护 PR 脚本回归，以及 Codex 与 Claude Code 项目级接入实测。

## 跨平台全量回归

| 环境 | 命令 | 结果 |
| --- | --- | --- |
| macOS 26.6.2、arm64（10 CPUs）、APFS、Go 1.27.4、Apple Git 2.50.1 | `go vet ./... && go test -count=1 ./...` | 全部通过（`atomicfs`、`cli`、`gitlocal`、`snapshot`、`schemas/v2`） |
| OrbStack Linux 7.2.12、aarch64、Go 1.27.4、Git 2.54.1（`GOPROXY=off`，只读源码与模块缓存挂载） | `go vet ./... && go test -count=1 ./...` | 全部通过（总计约 25s：`atomicfs` 0.77s、`cli` 23.41s、`gitlocal` 0.20s、`snapshot` 0.26s、`schemas/v2` 0.16s） |
| macOS 26.6.2、Python 3 | `KET_TEST_BIN=... python3 -m unittest discover -s examples/github-actions -v` | 全部通过（`test_gate_requires_current_authorized_review`） |

## 5 万文件固定仓扫描基准

使用 [benchmark-scan.py](../scripts/benchmark-scan.py) 生成 50,000 个文件的固定提交代码仓，并以默认预算运行 `ket scan --json`（3 次计时采样，目标初值 10 秒）：

| 维度 | 实测记录 |
| --- | --- |
| 硬件与系统 | macOS 26.6.2、`arm64`、10 CPUs |
| 工具链 | Go 1.27.4、`git version 2.50.1 (Apple Git-155)` |
| 固定提交（fixture） | 知识仓 `3d10f6c228d41a96ddd8e2ecb7292b964c984c94`、代码仓 `b3aab9a3c39381e569dc74660c7d463ee87d3c24` |
| 实际预算 | `max_files=100000`、`max_file_bytes=1048576`、`max_total_bytes=268435456` |
| 扫描规模 | `files=50000`、`bytes=7022567`、`complete=True`、`coverage=PARTIAL` |
| 耗时与资源 | `first 585.7 ms`、`p50 611.5 ms`、`p95 612.1 ms`、峰值 `RSS 39.31 MiB`、20 次 Git 进程 |
| 省略范围 | `omitted=[]`（无预算省略） |

复跑方式：

```sh
go build -o /tmp/ket-bench ./cmd/ket
python3 scripts/benchmark-scan.py /tmp/ket-bench --files 50000 --samples 3
```

## Codex 与 Claude Code 接入实测

本节记录执行时的历史验证结果。当前接入建议已统一为共享 `AGENTS.md`：Claude Code `2.1.277` 或更新版本在工作目录及上级目录不存在 `CLAUDE.md` / `CLAUDE.local.md` 时直接读取 `AGENTS.md`。

在临时 Git 仓库运行 `ket setup --yes --project-id agent-pilot`，实例化能力规则（`billing`，含 2/4 维度覆盖缺口）、待决问题（`Q-001`，`due=2026-06-01`）、数据契约（`points_ledger`）与任务（`renewal-check`），并写入 [接入指南](agent-integration.md) 提供的 `AGENTS.md` 与 `CLAUDE.md`：

| Agent | 接入方式 | 实测结果 |
| --- | --- | --- |
| Codex（`codex-cli 0.171.0`） | 仓库根目录 `AGENTS.md` + `review/SKILL.md`（只读沙箱 `codex exec --sandbox read-only`） | 成功读取 `review/SKILL.md`，执行 `ket context --task renewal-check --format markdown`、`ket validate --task renewal-check --as-of 2026-06-10 --json` 并主动运行 `ket scan --contract points-ledger`，输出五分区评审前报告，准确识别 `Q-001` 逾期 9 天、`web × normal/short` 覆盖缺口与应到场人，并将 AI 建议场景标为 `ai_draft`。 |
| Claude Code（`2.1.332`） | 仓库根目录 `CLAUDE.md` + `--append-system-prompt-file` 注入 `SKILL.md` 与 `review/SKILL.md` | 成功加载 `CLAUDE.md` 与注入的 Skill 规则，执行 `ket doctor --json`（`READY` / `USABLE`）与 `ket validate --task renewal-check --as-of 2026-06-10 --json`，准确汇总 `Q-001` 逾期、2/4 覆盖缺口与 `ai_draft` 标注约束。 |

## 剩余试点边界

本文覆盖全部工程交付与验证项。规格中的**阶段 0 历史回放试点**、**知识闭环连续双需求试点**和**跨仓复核真实共享表试点**属于业务团队真实项目实操验收，不在离线工程测试范围内。
