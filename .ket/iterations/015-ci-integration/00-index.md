# 015-ci-integration

[知识变更记录](00-knowledge-changes.md)

> 结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源；运行 `ket task status 015-ci-integration` 可实时查看任务汇总。

## 背景与范围补充

- 补充背景：阶段 2.1 在提交 `d3bf1a4` 通过工程验收后，进入阶段 2.2，将双层 GitHub Actions 工作流接入 KET 自举仓（实施前仓库有 0 个工作流）。本地预跑已确认固定 SHA 的 `validate`、`impact` 与 `stale` 能够保留待复核诊断。
- 本次范围：
  - 新增 `.github/workflows/ci.yml`：在 Linux（`ubuntu-24.04`）与 macOS（`macos-latest`）上运行 `go build -mod=readonly`、`go vet ./...`、`go test -count=1 ./...`、Linux `go test -race -count=1 ./...` 及 `examples/github-actions` 现有 PR 脚本回归测试，任一工程失败即让检查失败。
  - 新增 `.github/workflows/ket-report.yml`：在 PR 事件上校验并锁定 `base.sha` 与 `head.sha`，以完整历史（`fetch-depth: 0`）运行 `ket validate --scope baseline --knowledge-rev <head> --as-of <UTC日期> --json`、`ket impact --repo main --base <base> --head <head> --knowledge-rev <base> --json` 与 `ket stale --knowledge-rev <head> --rev main=<head> --json`，保留三项命令的退出码与原始 JSON 产物（artifact），并在 Job Summary 中集中展示命令结果、错误项及待复核项（`REVIEW_REQUIRED`、`unmapped_files`、`STALE_CANDIDATE`/`UNKNOWN`）。
  - 在 `.ket/ket.json` 的 `impact_rules` 中补充 `github-workflows`（`.github/workflows/**` -> `cross-repo-governance`），使后续对仓内工作流的修改可稳定映射到治理能力。
- 本次不做：不修改 CLI 代码、协议 Schema 或既有能力规则/ADR；不在当前受套餐限制的私有仓库上强制配置分支保护或 ruleset 门禁；不提前刷新 `d3bf1a4` 产生的 3 条 `STALE_CANDIDATE` 核对点（留给维护人在 PR 报告中复核）。

## 实现取舍与上下文笔记

- 两个工作流均复用 `examples/github-actions/ket-protected-pr.yml` 的安全基线：最小权限 `contents: read`、`persist-credentials: false`、所有第三方 Action 按 40 位提交 SHA 固定版本（`actions/checkout`、`actions/setup-go`、`actions/upload-artifact`）。
- `ket-report.yml` 显式检出 `pull_request.head.sha`（`fetch-depth: 0`），并在 `base.sha` 非 `head.sha` 祖先时按需使用单次临时认证头补拉 `base.sha`，确保离线 `ket impact` 与 `ket stale` 在非浅克隆历史下稳定命中精确双端 SHA，避免误触发 `shallow_history`。
- `ket-report.yml` 定位为非阻塞报告层：不因单个命令非零退出而中断后续命令或跳过产物上传，而是将三项命令的精确 `exit_code`、CLI `status`、诊断计数与原始 JSON 写入 `report-meta.json` 和 artifact，并在 Job Summary 与 `::warning::` 提示中完整保留。
- 平台限制：GitHub 当前对该私有仓库的分支保护与 ruleset API 返回套餐限制；因此工程检查暂由维护人在合并前人工核对，平台强制门禁待仓库支持后启用。
