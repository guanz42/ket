# 017-test-suite-performance

[知识变更记录](00-knowledge-changes.md)

> 结构化状态、关联能力/契约/问题与 `knowledge_base_sha` 以 `iteration.json` 为唯一真相源；运行 `ket task status 017-test-suite-performance` 可实时查看任务汇总。

## 背景与范围补充

精简 CLI 的重复 fixture、纯文档字面量断言和重复 Schema 校验。以 macOS 同机的全量测试与竞态检测核对耗时和离线、安全与治理回归。

## 实现取舍与上下文笔记

v2 Schema 编译结果在进程内复用。Git 能力探测按可执行文件绝对路径、修改时间和大小缓存，只有成功才入缓存。继续逐仓检查元数据布局、配置和对象格式。

多仓只读用例共用固定提交，写入集中在 fixture 初始化阶段。目录自动发现和本机绑定测试修改进程状态，保持串行。

## 改动文件

| 路径 | 新增行 | 删除行 |
| --- | ---: | ---: |
| `internal/cli/cli_ergonomics_test.go` | 3 | 0 |
| `internal/cli/cli_test.go` | 20 | 39 |
| `internal/cli/config_v2_test.go` | 5 | 12 |
| `internal/cli/context_quick_test.go` | 6 | 2 |
| `internal/cli/context_v2_test.go` | 87 | 156 |
| `internal/cli/contracts_test.go` | 84 | 280 |
| `internal/cli/gap_discovery_regression_test.go` | 4 | 39 |
| `internal/cli/impact_snr_test.go` | 199 | 339 |
| `internal/cli/impact_table_test.go` | 202 | 511 |
| `internal/cli/layout_test.go` | 118 | 111 |
| `internal/cli/mvp_b_test.go` | 14 | 9 |
| `internal/cli/questions_test.go` | 203 | 500 |
| `internal/cli/rules_test.go` | 69 | 191 |
| `internal/cli/scaffold_test.go` | 5 | 1 |
| `internal/cli/scan_test.go` | 360 | 452 |
| `internal/cli/setup_v2_test.go` | 21 | 231 |
| `internal/cli/stale_closure_test.go` | 2 | 0 |
| `internal/cli/stale_test.go` | 231 | 257 |
| `internal/cli/validate_pr_test.go` | 3 | 1 |
| `internal/gitlocal/git.go` | 54 | 11 |
| `internal/gitlocal/git_test.go` | 36 | 0 |
| `schemas/v2/contract.go` | 7 | 0 |
