# GitHub 受保护 PR 示例

此示例用于知识和源码同仓的 GitHub 组织项目。目标分支的 PR base SHA 同时用作代码比较起点和知识治理基线。工作流只签出受保护基线和固定版本的 KET 源码，通过 Git 对象检查 PR head 的知识树并复算代码差异。

## 安装

1. 在试点项目的受保护分支提交使用 `schema_version: 2` 的 `.ket/ket.json` 和知识元数据。将 [工作流](ket-protected-pr.yml) 放到试点仓库的 `.github/workflows/ket-protected-pr.yml`。
2. 设置仓库变量 `KET_SOURCE_SHA` 为包含本示例的 KET 完整提交 ID。默认从 `guanz42/ket` 取得源码。使用另一仓库时设置 `KET_SOURCE_REPOSITORY`。跨仓读取私有 KET 源码时提供仅有该源码读取权的 `KET_SOURCE_TOKEN`。代码仓逻辑 ID 默认是 `main`，可设置 `KET_REPOSITORY_ID`。
3. 在组织 ruleset 中启用 **Require workflows to pass before merging**，选中受保护来源上的这个工作流并作用于试点目标分支。启用团队已有的 PR 审核、代码所有者及过期审批清除规则。通过已有必需检查要求分支合并前更新到最新基线。此示例的事件范围是普通 PR。 [GitHub ruleset 规则](https://docs.github.com/en/enterprise-cloud@latest/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets)
4. 试点可先以 ruleset **Evaluate** 模式收集结果。准备启用声明门禁时，在受保护配置的 `policy.ci.declaration_required_paths` 增加试点仓库的关键路径，再将 ruleset 切换为 **Active**。

公开仓库还需要适用的 Actions 事件策略允许 `pull_request_target`。 [GitHub 事件策略](https://docs.github.com/en/actions/reference/security/securely-using-pull_request_target#default-policy-for-pull_request_target)

## 声明和审核

命中关键路径时，用当前 PR 编号命名声明文件。例如 PR 42 在候选提交中新增 `.github/ket/changes/42.json`。该文件保存供审核的人工声明。工作流从 GitHub 取得仓库、PR 及比较所需的三个 SHA，通过 stdin 把最终声明交给 KET。只有该文件在当前 PR 的比较范围内变化时，才作为本次声明读取。

```json
{
  "change_kind": "ordinary",
  "impact_assessment": "confirmed",
  "knowledge_action": "no_update_needed"
}
```

工作流在 PR 对应的 Actions Job Summary 展示警告和带稳定 ID 的待复核条目。CLI 退出 1 或 2 时门禁失败。提供了声明或存在待复核条目时，具有仓库写权限的审核者须核对本次变更、声明和复核条目，在 GitHub 提交 **Approve**，并在审核正文独立一行写入摘要提供的 `KET-REVIEW …`。由有权限的用户重新运行失败的工作流。工作流用 GitHub 的当前审核和权限记录检查该批准。PR head 或基线发生变化后，旧证据对应的批准无法满足新检查。后续撤销审核应按团队审核规则处理并重新运行检查。

## 在本机复跑

以下测试通过真实 Git 仓库和 KET CLI 运行工作流脚本，GitHub API 响应由测试提供。

```sh
go build -o /tmp/ket-pr-example ./cmd/ket
KET_TEST_BIN=/tmp/ket-pr-example PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s examples/github-actions -v
```
