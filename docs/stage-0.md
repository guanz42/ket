# KET 阶段 0 关键技术验证

> 历史记录。当前 CLI 与知识格式见 [v3 规格](spec-v3.md)，原文件可从 v2 Git 基线 `4719f58` 查阅。

执行日期 2026-11-30。验证入口为 Go 测试，全部使用临时目录和临时 Git 仓。

下文保留阶段 0 的验证记录。当前 Git 和文件系统兼容策略见[快照与存储规则](../.ket/rules/snapshot-storage.md)。

| 验证项 | 实测结果 | 代码 |
| --- | --- | --- |
| SnapshotReader | SHA-1 和 SHA-256 仓固定 HEAD 或显式完整提交；HEAD 在读取期间前移、索引与工作树分别修改同一路径时，旧 Reader 仍读出原提交字节。工作树返回实际字节的 SHA-256 和 best-effort 标识。遍历保持稳定顺序，并挡住链接、嵌套仓、Gitlink 和越界路径。 | [Reader](../internal/snapshot) |
| Git 离线与外部执行 | 真实 partial clone 缺 blob 时 Git 退出 128，HTTP 探针收到 0 个请求，pack 列表保持一致。继承的仓库路径和配置变量、replace refs 均未改写读取对象。配置 clean/process filter 的工作树状态检查被拒绝，fsmonitor 和外部 diff 探针未执行，索引字节保持一致。 | [Git 适配](../internal/gitlocal) |
| 原子文件操作 | APFS 和 Linux overlayfs 上，8 个独立进程竞争同一任务目录，恰有 1 个成功且发布物完整。同名配置文件保留原始字节。8 个独立进程的读改写全部保留；强制结束持锁进程后，旧值完整且后续进程可重新取得锁。 | [文件系统适配](../internal/atomicfs) |
| Schema 契约 | Draft 2020-12 校验共享配置、任务元数据、本机绑定和 JSON Envelope。Go 序列化样例与 fixture 一致。拒绝重复键、UTF-8 错误、尾随对象、未知版本和字段、无效关闭记录以及未打包的 Schema 引用。 | [Schema 和 fixture](../schemas/v2) |

组合用例将符合 Schema 的任务文件原子发布到临时仓。Git 提交前，旧快照读不到任务；提交后，固定 Reader 仍可验证已提交版本，工作树 Reader 则拒绝改为未来 Schema 版本的记录。

## 复跑

macOS 和 Linux 均需 Go 1.27.4 或更新版本以及 Git。下载工具链和开发依赖后，测试可离线重跑。

```sh
go mod download
GOPROXY=off GOSUMDB=off go test -count=1 -v ./...
GOPROXY=off GOSUMDB=off go test -race -count=1 ./...
go vet ./...
```

Linux 容器中的源码和 Go 模块缓存均只读挂载，fixture 和 Go 构建缓存位于容器内部。镜像构建阶段安装 Git。

```sh
docker build -t ket-stage0-test:local - <<'DOCKERFILE'
FROM golang:1.27.4-alpine
RUN apk add --no-cache git
DOCKERFILE

docker run --rm --network none \
  -e GOPROXY=off -e GOSUMDB=off \
  -v "$PWD:/src:ro" -v "$(go env GOMODCACHE):/go/pkg/mod:ro" -w /src \
  ket-stage0-test:local go test -count=3 ./...
```

| 环境 | 执行结果 |
| --- | --- |
| macOS 26.6.2、Apple M2 Pro、arm64、APFS、Go 1.27.1、Apple Git 2.50.1 | 全量测试、race detector 和 go vet 通过 |
| 同机 OrbStack Linux arm64、overlayfs、Go 1.24.13、Git 2.52.1，容器禁用外部网络 | 全量测试重复 3 次通过；Linux 锁能力检测拒绝 procfs |

## 失败证据和阶段边界

- Git 缺对象、无 HEAD 或指定提交不可用时返回错误。模拟 Git 缺少 `--no-lazy-fetch` 时，初始化在读取仓库前终止。仓库级 config include 和对象 alternates 会被拒绝。
- 超过 4 MiB 的 blob 在首轮测试中触发回归，原因是嵌入的缓冲区将 `ReadFrom` 暴露给 `io.Copy`。修正后的限制覆盖整个输出路径，超限时无部分正文返回。遍历另设深度、条目数和 Git 输出字节上限。
- 原子发布由已打开目录的文件描述符和同目录暂存约束。macOS 使用 `renameatx_np(RENAME_EXCL)`，Linux 使用 `renameat2(RENAME_NOREPLACE)`。卷拒绝相应标志时，返回错误。更新依赖同一私有目录内的固定锁文件和本地 `flock`。原型验证了 APFS、overlayfs、进程退出恢复与安全拒绝；其他卷上的原语能力和断电持久性尚待实测。
- 原型接受调用方已选定的可信 Git 可执行文件、可信且稳定的 Git 元数据和已授权的发布父目录。linked worktree、分离的 Git 元数据目录以及任意第三方 Git 配置均需额外验证。工作树 Reader 的文件字节和索引边界属于 best effort，公共知识资格与业务校验由后续应用层实现。
- 使用临时仓完成阶段 0 验证。生产 CLI 命令、Windows、完整验收矩阵和真实项目的连续任务试点属于后续阶段。

## Reader 遍历基线

```sh
go test -run '^$' -bench '^BenchmarkSnapshotWalk$' -benchtime=1x -count=12 -benchmem ./internal/snapshot
```

固定 fixture 包含 10 个目录和 1,000 个 Markdown 文件。每组执行 12 次，p95 取最近秩。新 Reader 测量构建与首次遍历，复用 Reader 在预热一次遍历后计时。fixture 生成和仓库打开在计时外，操作系统磁盘缓存未清空。测试只枚举条目，CLI 启动、正文读取、校验和 Context 总耗时需按当前 CLI 单独测量。

| 平台 | Reader 与场景 | p50（ms） | p95（ms） | 最大分配（KiB/op） | Git 子进程/次 |
| --- | --- | ---: | ---: | ---: | ---: |
| macOS | Git 新建 | 189.02 | 276.61 | 1175 | 13 |
| macOS | Git 复用 | 152.51 | 166.97 | 1032 | 11 |
| macOS | 工作树新建 | 17.07 | 17.71 | 547 | 1 |
| macOS | 工作树复用 | 2.23 | 2.97 | 235 | 0 |
| Linux | Git 新建 | 7.46 | 9.03 | 1307 | 13 |
| Linux | Git 复用 | 6.59 | 11.27 | 1177 | 11 |
| Linux | 工作树新建 | 2.52 | 4.65 | 623 | 1 |
| Linux | 工作树复用 | 1.00 | 1.21 | 319 | 0 |

另以系统 time 单独运行一轮四组 benchmark。测试进程峰值 RSS 为 macOS 12.33 MiB、Linux 8.97 MiB，包含 fixture 初始化。Git 子进程数按原语调用路径列出，内存分配以 Go benchmark 计数。

## 设计依据

- [KET 需求规格，§5 非功能要求](https://app.notion.com/p/41364bce26b2814fb987dbf288032e88)
- [KET 概要设计，§8 和 §10](https://app.notion.com/p/41364bce26b281beb385da149e4e2c41)
- [KET 详细设计，§3.9、§10、§13 和 §14](https://app.notion.com/p/41364bce26b281cc946dc97d7a650fc7)
- [Git 的离线对象读取选项](https://git-scm.com/docs/git/2.45.0#Documentation/git.txt---no-lazy-fetch)
- [Go 的受限根目录访问](https://go.dev/blog/osroot)
- [Draft 2020-12 校验库](https://github.com/santhosh-tekuri/jsonschema)
