# trae-ops

[Trae](https://www.trae.ai/) 的省 token 工具：在工具执行**之前**把输出规模压到下限，并给每次工具输出记账。

二进制名 `trops`，零依赖、单个 Go 文件产出、15ms 级启动开销。

> 为什么需要 trae-ops、为什么不用 context-mode MCP？见 **[为什么需要 trae-ops](docs/WHY.md)**。

```
trops install [--mode observe]             一键写入 hooks.json（--global 写全局）
trops hook [--mode enforce|observe|off]    从 stdin 读 hook JSON，返回决策（fail-open）
trops explain [--mode ...] [hook.json]     打印一次决策的依据（省略参数或 '-' 读 stdin）
trops stats [-session id]                  汇总工具输出账本
trops bench                                RunCommand/Read 前后对比基准
trops version                              打印版本
```

## 为什么不是「Trae 版 wb-ops」

[wb-ops](https://github.com/njuptlzf/wb-ops) 的核心是**进程内 Mod 中间件改写 `tool_response`**。Trae 的 hook 模型没有这个能力：

| 能力 | Trae 支持 | 本项目的对策 |
|---|---|---|
| 改写工具输出（PostToolUse 换内容） | ✗ 只能附加 `additionalContext` 或 `block` | 放弃"后压"，改成"前压" |
| 改写工具入参（PreToolUse `updatedInput`） | ✓ 整体覆盖 | **主力手段** |
| 隐藏官方工具 | ✗ | 不做 |
| 常驻工具提示词 | ✓ 但每个会话都付费 | 用 skill 渐进披露替代 |
| 注入会话上下文 | ✓ SessionStart | 暂不做，保持零常驻 |

所以 trae-ops 定位很明确：**把进入上下文的字节上限，在执行前锁死**。它不压缩已经产生的输出，也不试图替代 Trae 自带的大结果落盘。

## 生效点

Trae 有 6 个生命周期事件，本项目只挂 3 个：

```
SessionStart → UserPromptSubmit → PreToolUse → [工具执行] → PostToolUse → Stop
                                    ↑ 前压                    ↑ 记账/落盘
```

| 事件 | matcher | 动作 |
|---|---|---|
| `PreToolUse` | `^(RunCommand\|Read\|Grep)$` | 改写命令 / 缩小 Read 窗口 / Grep 加上限，返回 `updatedInput` |
| `PostToolUse` | `*` | 记账；内容型工具超过 24KB 的结果落盘，返回一行 `@ref` |

其余事件不挂，避免每个会话增加常驻 token。

## 前压规则

| 规则 | 触发 | 改写 |
|---|---|---|
| `git-log` | `git log` 且未用 `--format/--pretty` | 追加 `--oneline`；无计数时追加 `-20` |
| `ls-recursive` | `ls -R` | 保留前 200 行 |
| `tree` | `tree` | 保留前 200 行 |
| `find` | `find` | 保留前 200 行 |
| `kubectl-yaml` | `kubectl get -o yaml\|json` | 保留前 12000 字节 |
| `cat-big` | `cat <文件>` 且文件 > 64KB | 换成 `head -n 200` |
| `build-log` | `go build/vet/test`、`make`、`npm`、`cargo` 等 | **成功**时保留尾部 120 行；**失败时全量透传** |
| `git-diff` | `git diff` 且没用 `--stat/--name-only` 等摘要参数 | 保留前 300 行 |
| `docker-logs` | `docker logs` 且未指定 `--tail/-n/--follow` | 追加 `--tail 200` |
| `journalctl` | `journalctl` 且未指定 `-n/--lines`、非 follow | 追加 `-n 200 --no-pager` |
| `grep-limit` | `Grep` 且未指定 `head_limit` | 附加 `head_limit=50` |
| `read-truncate` | `Read` 且文件 > 64KB、未指定 offset/limit | `offset=0` + 按类型 limit（生成文件 200 / 源码 1500 / 数据 200）+ 回查提示 |

安全约束：

- 命令含 `|`、`>`、`<`、`&&`、`;`、反引号、`$(` 时**一律不改写**，避免破坏语义。
- **失败现场永不压缩**：`build-log` 类命令在子 shell 里执行，退出码非 0 时原样输出全部内容，只追加一行 `[trops] 失败输出未压缩`。
- **退出码必须原样透出**：head 类用 `{ cmd; } | awk` 配合 `set -o pipefail`，tail 类用 `exit $r`；不会把失败伪装成成功。
- **内存有界**：head 类单遍 `awk` 流式裁剪，内存恒定；tail 类先落 `mktemp` 临时文件再判定。
- **可逆**：每次截断都带 `[trops] 已截断：原始 N 行`，Read 带 `offset/limit` 指路。
- **不确定就不改**：参数形态不认识时原样放行，并记入 `skip.jsonl`（疑似缺口）。
- 任何解析异常输出 `{}` 并 exit 0 —— 插件坏掉的最坏情况等于它不存在。

## 安装

### 一键对接（推荐）

```bash
git clone <this repo> && cd trae-ops
make build
sudo install -m 0755 bin/trops /usr/local/bin/trops   # 放到任意 PATH 目录即可

cd <目标项目>
trops install --mode observe    # 写入 ./.trae/hooks.json，默认 observe 最安全
# 全局生效：trops install --global --mode observe   →  ~/.trae-cn/hooks.json
```

`install` 会保留 `hooks.json` 里已有的其它 hook，重复执行只更新 trops 自己的条目，不会重复追加。

然后在 Trae 里完成两件事（缺一不可）：

1. **Settings > Hooks** 启用对应 Hook（手写或 `install` 生成的文件默认都未启用）。
2. **新开一个会话** —— hook 配置只在会话创建时读取。

完整步骤、沙箱设置、验证、排障与回滚见 **[docs/HOOKS.md](docs/HOOKS.md)**。

### 手动配置

不想用 `install` 时，复制 [hooks/hooks.example.json](hooks/hooks.example.json) 到 `.trae/hooks.json`，把 `<ABSOLUTE_PATH_TO_TROPS>` 换成二进制的绝对路径即可。

自测：

```bash
echo '{"hook_event_name":"PreToolUse","tool_name":"RunCommand","tool_use_id":"u","tool_input":{"command":"git log"}}' \
  | /ABS/PATH/bin/trops hook
# {"hookSpecificOutput":{"hookEventName":"PreToolUse","updatedInput":{"command":"git log --oneline -20"}}}
```

### 灰度接入（推荐路径）

1. 先固定 `--mode observe`（`trops install` 默认就是）。
2. 新开会话跑几天，`trops stats` 看 `suspected-gap` 是否为零、`explicit-window` 占比是否合理。
3. 确认无误后改成 `--mode enforce`；必要时先只挂 `RunCommand`，再逐步加 `Read`、`Grep`。

## 运行模式与归因

`TROPS_MODE` 控制三档，建议先用 `observe` 跑几天再切 `enforce`：

| 模式 | 行为 |
|---|---|
| `enforce`（默认） | 改写生效 |
| `observe` | 只记录"本会怎么改"，工具参数不动；用于验证规则会不会误伤 |
| `off` | 完全关闭，不记账 |

| 环境变量 | 默认 | 说明 |
|---|---|---|
| `TROPS_MODE` | `enforce` | `enforce` / `observe` / `off` |
| `TROPS_SKIP_VERBOSE` | 关 | 开启后把 `no-rule`、`shell-meta` 这类高频放弃原因也写进 `skip.jsonl` |
| `TRAE_PROJECT_DIR` | hook 的 `cwd` | 账本与 spill 的项目根目录 |

也可以在 `hooks.json` 的命令里直接固定模式：`trops hook --mode observe`（优先级高于环境变量）。排查单次决策用：

```bash
trops explain payload.json     # 或 cat payload.json | trops explain
```

输出会给出：命中/放弃了哪条规则、原因归因、改写后的参数、会写进哪个账本文件。`explain` 只做判断，不产生副作用。

归因账本：

- `_rewrites.jsonl`：命中了什么规则、是 `enforce` 还是 `observe`、是否真的生效。
- `_skips.jsonl`：为什么没压。`by-design`（显式窗口、shell 元字符、无匹配规则）与 **`suspected-gap`**（参数形态不认识）两档；后者必须清零，出现就说明规则覆盖有缺口。

## 正确性保证

压缩会丢信息，所以每条规则都要能回答"丢了怎么找回来、失败会不会被掩盖"：

| 风险 | 控制手段 | 对应测试 |
|---|---|---|
| 失败现场被截断 | 失败全量透传 + 一行标记 | `TestTailFailurePassesEverythingThrough` |
| 退出码被篡改 | `pipefail` / `exit $r` | `TestHeadLinesTruncatesAndPreservesExitCode` |
| 截断标记说谎 | 标记里的行数来自实际计数 | `TestTailSuccessKeepsTailAndCount` |
| 输出被捏造 | 只做 head/tail，不生成新内容 | `TestHeadLinesNoFabrication` |
| 改坏工具参数 | `updatedInput` 完整回显，只改目标字段 | `TestRunCommandKeepsOtherFields` |
| 静默漏压 | `skip.jsonl` + `suspected-gap` 警告 | `TestShapeUnknownRecordsSuspectedGap` |
| 一刀切丢源码 | 按文件类型分档读窗口 | `TestReadTieredWindow` |

需要说明的残留风险：Read 截断只保留前 N 行，模型必须靠提示行自己回查；`build-log` 只对**有界**的构建命令生效，`tail -f` 这类无界命令不在规则内。

## 账本

`PostToolUse` 每次调用记一行到 `<项目>/.trae/trops/ledger/<session>.jsonl`，只记元数据（工具名、字节数、估算 token、是否落盘），不记正文。

```bash
trops stats            # 全部会话
trops stats -session <id>
```

```
工具          调用  输出字节   估算 token  落盘
RunCommand  37   381204    95301      12
Read        22   612000    153000     5
合计          59   993204    248301     17

前压命中       生效  观察
git-log       9    0
read-truncate 18   3

放弃原因           次数  归因
explicit-window  2    by-design
shape-unknown    1    suspected-gap

警告：存在 1 次疑似缺口（suspected-gap），说明工具参数形态未被识别，需要检查规则覆盖。
```

> token 为估算值，口径与 wb-ops 一致：`ceil(CJK/1.8) + ceil(其余/4)`。

## 基准

```bash
make bench
```

在一个真实业务仓库（Go，1500+ 文件）上跑 10 个任务的参考结果 —— 任务集刻意偏向噪音最大的场景，**这是上限，不是平均值**：

| 任务 | 规则 | 原始 token | 前压后 | 节省 |
|---|---|---|---|---|
| git log -n 100 --stat | git-log | 15954 | 8603 | 46% |
| git log -n 100 | git-log | 9582 | 2249 | 77% |
| ls -R internal | ls-recursive | 7271 | 737 | 90% |
| find . -name *.go | find | 17387 | 2058 | 88% |
| kubectl get -o yaml | kubectl-yaml | 24184 | 3026 | 87% |
| cat 383KB pb.go | cat-big | 95547 | 1466 | 98% |
| read 383KB pb.go | read-truncate | 95530 | 1471 | 98% |
| read 520KB pb.go | read-truncate | 130212 | 2616 | 98% |
| go env（对照） | 不触发 | 341 | 341 | 0% |
| git status（对照） | 不触发 | 330 | 330 | 0% |

合计 396338 → 22897 token。真实会话里大文件和 YAML 不会占多数，**保守预期是命令/检索密集场景 20%–40%，纯代码编辑场景接近 0**。

## 边界与风险

- **Trae 自身会先落盘**：超过约 8KB 的工具结果本来就不进上下文，所以收益集中在中小输出与参数前压，别指望 90%。
- **hook 每次工具调用都 fork 一次进程**：本项目约 15–20ms/次，因此必须是单二进制，不要用 Node/Python 实现。
- **落盘位置受沙箱限制**：`PostToolUse` 的 spill 写在项目内 `.trae/trops/`，避免沙箱外写权限问题。
- **Read 截断有信息损失**：只读前 200 行，靠提示行引导模型用 `offset/limit` 或 `Grep` 取后续片段。
- **规则保守**：含管道/重定向的命令不改写，宁可漏压也不破坏语义。

## 设计来源

设计原则参考了 [dsh-ops](https://github.com/T-Auto/dsh-ops)（有界输出、可回查的 spill、遏制报错循环）与 [wb-ops](https://github.com/njuptlzf/wb-ops)（确定性拦截、fail-open、省量账本）。代码为 Trae 专用实现，与本项目外的实现无共享代码。

## 开发

```bash
make test     # go test ./...（单元 + 执行链 e2e + golden）
make race     # go test -race ./...
make cover    # 覆盖率（当前约 90%）
make vet
make fmt
```

测试分四类：

- **规则与决策单测**：`rewrite_test.go`、`hook_test.go`、`hook_extra_test.go`、`explain_test.go`、`ledger_test.go`、`install*_test.go`、`bench_test.go`、`project_test.go`、`main_test.go`。
- **执行链 e2e**：`wrap_e2e_test.go` 真跑 bash —— 失败全量透传、退出码透出、截断标记真实、反捏造（无 bash 时自动跳过）。
- **契约快照**：`testdata/golden/` 共 19 组，真实 stdin → stdout。规则改动时先看快照 diff：

```bash
go test ./internal/hook -run TestGolden            # 校验
go test ./internal/hook -run TestGolden -update    # 确认变更后刷新快照
```

- **Fuzz**：`FuzzRun`（任意输入都必须输出合法 JSON）、`FuzzSlimCommand`（不产生换行、不含元字符的命令不改写）。

CI 见 `.github/workflows/ci.yml`：Ubuntu + macOS 跑 `gofmt / vet / test -race`，三平台跑构建。

兼容性：Linux 已实测；macOS/Windows 由 CI 构建验证，执行链测试在缺少 bash 时自动跳过。

## License

MIT
