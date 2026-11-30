# KET MVP-A 验证操作手册

KET 把研发中确认过的项目规则整理成有来源的资料，供后续任务使用。评审需要验证规则有没有准确传递、软件有没有按规则运行，以及节省的时间能否抵消维护成本。

试点用 KET 自己的代码库完成了两项真实开发任务。

1. **修复目录校验**（`validate-managed-layout`）。把一个应该是目录的位置换成普通文件，`ket validate` 原先仍会通过。修复时把空目录允许缺省、必需文件必须存在这条规则写进了项目资料。
2. **修复就绪状态判断**（`doctor-entrypoint-readiness`）。删除项目必需的说明文件 `development/SKILL.md`，`ket doctor` 原先仍会显示「已就绪」。这项修复复用了目录校验任务留下的规则，让工具能区分文件缺失、文件仅在本地恢复和项目已就绪。

## 1. 准备材料和终端

**这一步在做什么**　确保每位评审人检查同一份代码、试点历史和实验记录。

向项目负责人拿两份文件，放在同一个目录。

- `ket-mvp-a.bundle` 包含交付代码和两项试点的 Git 历史。
- `ket-mvp-a-acceptance-evidence.zip` 包含验收记录和八次对照尝试的原始结果。

用 macOS 或 Linux 的终端，在同一窗口按顺序执行各步。每个命令块执行完成后，先对照「怎么看结果」，再执行下一块。以下假设两份文件放在下载目录。如果放在别处，只需把第一行改成实际目录。

```sh
inputs="$HOME/Downloads"
ls -lh "$inputs/ket-mvp-a.bundle" "$inputs/ket-mvp-a-acceptance-evidence.zip"
```

确认屏幕列出这两个文件。然后检查工具。

```sh
git --no-lazy-fetch --version
go version
```

**怎么看结果**　两条命令都显示版本。评审还用到解压工具 `unzip`。若 `ls` 找不到文件，先检查路径。若 Git 不认识 `--no-lazy-fetch` 或终端找不到 `go`，先让环境提供对应工具。Go 可能在进入项目目录后自动选择所需版本，首次构建可能需要下载工具链和依赖。

## 2. 取出交付版本并跑测试

**这一步在做什么**　在新目录取出项目交付时的代码，确认它能运行并通过已有测试。`80557b0…` 是待验收的完整版本编号。

```sh
review_dir=$(mktemp -d "${TMPDIR:-/tmp}/ket-mvp-a-review.XXXXXX")
git clone --branch main "$inputs/ket-mvp-a.bundle" "$review_dir/main"
```

```sh
cd "$review_dir/main"
git switch --detach 80557b0ddfcfc9ee0bfa50f8c33a918acbabe9f7
git rev-parse --short HEAD
go version
```

看到 `80557b0` 和 Go 1.27.4 或更新版本后，执行测试和构建。

```sh
go test -count=1 ./...
go build -o "$review_dir/ket" ./cmd/ket
```

**怎么看结果**　测试输出可以出现 `ok` 和 `[no test files]`。构建成功时通常没有输出。出现 `FAIL` 或构建错误时，先记录失败的命令和报错。

单独运行与两项试点直接相关的测试，可看到每项是否通过。

```sh
go test -count=1 -v ./internal/cli \
  -run '^(TestManagedDirectoriesInBothValidationScopes|TestDoctorNeedsEntrypointsInWorktreeAndBaseline)$'
```

两项测试都应显示 `PASS`。第一项确认普通文件占据目录位置时会报 `KET_PATH_UNSAFE`。第二项确认必需文件从工作区删除时会报 `CONFIG_CONFLICT`。文件只在工作区恢复、保存的版本里仍缺失时，会报 `CONFIG_WORKTREE_ONLY`，即当前文件已恢复，保存的版本还没就绪。

## 3. 检查两项真实任务的收尾

**这一步在做什么**　打开试点的独立副本，确认工具能识别项目资料，并能检查两项任务留下的记录。这里继续使用上一步构建的交付版工具。

```sh
pilot="$review_dir/pilot"
git worktree add -b codex/mvp-a-pilot "$pilot" origin/codex/mvp-a-pilot
git -C "$pilot" rev-parse --short HEAD
```

看到 `5bad7f6` 后，运行就绪检查。

```sh
"$review_dir/ket" --root "$pilot" doctor
```

`READY` 表示项目设置已就绪，`USABLE` 表示工具找到了可用项目资料。`UNVERIFIED` 表示远端审批要以项目评审记录为准。若看到 `KET_IMPACT_UNMAPPED`，这是留给复核的提示。

```sh
"$review_dir/ket" --root "$pilot" validate --task validate-managed-layout
"$review_dir/ket" --root "$pilot" validate --task doctor-entrypoint-readiness
```

```sh
"$review_dir/ket" --root "$pilot" validate --scope baseline \
  --knowledge-rev 5bad7f6c3d518ae4ff14f5db1015e7e9be2c4b8f
```

**怎么看结果**　前两条分别检查目录校验任务和就绪状态任务的收尾，最后一条检查试点保存下来的最终版本。三条都应显示 `0 error(s), 0 warning(s), 0 for review`。

## 4. 确认规则真的传给了下一项任务

**这一步在做什么**　先看目录校验任务留下的规则，再按原来的版本生成就绪状态任务拿到的资料。最后用一个已知的临时草稿验证任务之间的隔离。

```sh
git --no-pager -C "$pilot" show 96aa740:knowledge/references/managed-layout/filesystem-boundaries.md
```

在这份原始说明中，`Required entrypoints are files` 表示必需的入口是文件。说明还记录了它依据哪些源码版本。就绪状态任务应用了这条区别，修正了必需文件缺失时的判断。

```sh
context_rev=9b5b91ed0aeaa127108843cc7591d08168c0ac75
"$review_dir/ket" --root "$pilot" context --task doctor-entrypoint-readiness \
  --knowledge-rev "$context_rev" --public-rev "$context_rev" --format markdown \
  > "$review_dir/context.md"
```

上面把生成的资料写入 `context.md`，所以终端通常没有输出。下面只显示评审需要看的几行。

```sh
grep -E 'Content commit|Public commit|Known omissions|Required entrypoints are files' \
  "$review_dir/context.md"
```

应看到两个版本编号都等于 `9b5b91e…`、`Known omissions: 0`，以及说明必需文件不能缺失的原文。

```sh
git --no-pager -C "$pilot" show "$context_rev:knowledge/iterations/doctor-entrypoint-readiness/iteration.json"
```

就绪状态任务的收尾记录应包含 `no_update_needed` 和复用既有规则的说明，意思是这次修复沿用了原有资料，无需再写一份。

```sh
git --no-pager -C "$pilot" show "$context_rev:knowledge/iterations/validate-managed-layout/draft-canary.md"
grep -nF 'FIRST TASK LOCAL SCOPE CANARY' "$review_dir/context.md"
```

**怎么看结果**　第一条命令应显示 `FIRST TASK LOCAL SCOPE CANARY`，它是目录校验任务的临时草稿标记。第二条命令在就绪状态任务收到的资料中查找该标记，预期没有输出。若第二条也打印了标记，说明草稿混入后续任务，记录为隔离失败。

## 5. 分清软件通过和推广收益

**这一步在做什么**　核对两组 AI 尝试是否可比，以及这次对照最多能说明什么。对照组可以自行翻阅源码和项目文档。KET 组在相同任务描述上额外收到工具整理好的资料。

```sh
unzip -q "$inputs/ket-mvp-a-acceptance-evidence.zip" -d "$review_dir/evidence"
```

下面比较同一任务的一对输入。`+` 开头的新增内容应是 KET 提供的资料，开头的任务描述应一致。

```sh
diff -u "$review_dir/evidence/runs/doctor-1-plain/prompt.txt" \
  "$review_dir/evidence/runs/doctor-1-ket/prompt.txt" | sed -n '1,24p'
```

再看八次尝试的结果。`plain` 是自行查阅资料的组，`ket` 是收到 KET 资料的组。`regression` 和 `full` 是两种测试的退出码，两者都是 `0` 才算通过。

```sh
grep -hE '^  "(name|elapsed_seconds|regression|full)":' \
  "$review_dir"/evidence/runs/*/result.json
```

**怎么看结果**　两组各通过 2/4，中位用时都约 162 秒。这里核对的是 AI 在历史任务上重新尝试的结果。第二步验证的是已交付软件。[对照结果和失败细节](mvp-a.md#对照结果)

评估维护净收益时，记录实际省下的查找或返工，以及整理、更新、复核资料的人工时间。由评审人核实这些工时和继续使用意愿，证据不足时在结论中注明。

## 6. 留下可追溯的评审结论

**这一步在做什么**　把可复现的技术结果和人的价值判断都留在项目的验收 PR，或团队已有的 Git 评审记录中。由未参与实现和原试点的人填写。

```text
评审人及日期：
交付版本和试点版本：
技术检查：通过 / 未通过 / 未完成
规则复用与草稿隔离：通过 / 未通过 / 未完成
维护净收益：足够 / 不足 / 证据不足
依据：相关步骤、命令结果、节省或新增的人工时间
阶段决定：进入 MVP-B / 补试点 / 修订 MVP-A
```

技术检查和规则复用通过，且评审人确认维护净收益足够后，进入 MVP-B。若收益证据不足，继续试点并补录人工时间。若技术或隔离不通过，先修订 MVP-A 再复跑。[详细设计 §14.4–14.5](https://app.notion.com/p/41364bce26b281cc946dc97d7a650fc7)
