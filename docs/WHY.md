# 为什么需要 trae-ops

> 结论先行：**Trae 上省 token 的杠杆在「工具执行之前」，而 MCP 只能被模型手动调用，管不到那里。**
> trae-ops 用 hook 在参数侧确定性减量；context-mode 的强项在旁路执行，和 Trae 内置能力重叠。

## 一次会话的 token 花在哪

粗略拆成四块：

| 组成 | 典型占比 | Trae 能否在 hook 里干预 |
|---|---|---|
| 工具输出（命令结果、文件内容、搜索结果） | 最大 | ⚠️ PostToolUse 只能追加，**不能改写**输出 |
| 工具参数（命令串、文件路径、窗口大小） | 次之 | ✅ PreToolUse 可改写 `updatedInput` |
| 模型推理与回复 | 稳定 | ❌ |
| 系统提示与工具 schema | 稳定 | ❌（越少装工具越省） |

关键事实：Trae 的 PostToolUse **拿不到可回写的输出字段**，所以“先拿到全文再智能截断”这条路走不通。剩下的杠杆只有两个——**别让噪音产生**（改参数），**别让大结果占上下文**（落盘 + 引用）。

## 三个位置，三种手段

| 位置 | 手段 | Trae 支持 | 谁来做 |
|---|---|---|---|
| 工具执行前 | 缩小命令输出 / Read 窗口 / Grep 上限 | ✅ `PreToolUse.updatedInput` | **trae-ops** |
| 工具执行后 | 截断、摘要、锚点保留 | ❌ 无改写字段 | 只能落盘 + `@ref` |
| 旁路执行 | 沙箱跑代码，只回打印内容 | ✅ 内置 `Exec` | 内置即可 |

所以 trae-ops 的定位很窄：**只在执行前做确定性减量，并把每次输出记账**。它不试图做摘要、不做语义压缩——那在拿不到正文的前提下无法保证“没丢关键信息”。

## 为什么不用 context-mode MCP

[context-mode](https://github.com/mksglu/context-mode) 是个好工具，但它的价值建立在两点上，而这两点在 Trae 上都不成立：

1. **自动截断依赖官方 agent 集成**（hooks/plugins），支持列表里有 claude-code、codex、gemini、vscode 等，**没有 Trae**。它的 `doctor` 在非支持宿主上只能全红。
2. **MCP 形态只能手动调用**。9 个 `ctx_*` 工具需要模型“想起来用”，对 `git log`、`find .`、`kubectl get -o yaml`、读 300KB 文件这类最脏的调用，模型通常不会主动优化。

再叠加两个成本项：

- **常驻开销**：9 个工具的 schema 进入上下文，且需要 Node 运行时与常驻 MCP 进程。
- **许可**：Elastic-2.0，二次分发与商用有约束；trae-ops 是 MIT。

### 能力对照

| 能力 | context-mode | trae-ops |
|---|---|---|
| 改写 `git log` / `find` / Read 参数 | ❌ | ✅ |
| 自动生效（不依赖模型自觉） | ❌（hook 模式不支持 Trae） | ✅ |
| 沙箱执行只回结论 | ✅ | ❌（用内置 `Exec`） |
| 大输出索引 / 全文检索 | ✅ | ❌（用内置 Grep） |
| 单次调用开销 | MCP 进程 + schema | 单二进制，~20ms |
| 可解释性 | 无 | `trops explain` |
| 许可 | Elastic-2.0 | MIT |

## 两者可以共存，但没必要

把 context-mode 单独注册成 MCP server 不会和 trae-ops 冲突：

```json
{ "mcpServers": { "context-mode": { "command": "context-mode", "args": ["server"] } } }
```

分工是：trae-ops 负责“别把噪音交给模型”，context-mode 负责“让模型在沙箱里跑代码只拿结论”。但后者 Trae 已有等价物（`Exec`、`Grep`），是否值得用 9 个常驻 schema 去换，取决于你实际会话里 `Exec` 类输出占多大比例——**先看 `trops stats` 的字节分布再决定**。

## 诚实的边界

- **收益上限**：10 个高噪音任务的实测是 396KB → 23KB（-94%），但那是刻意挑的极端样本。命令/检索密集的会话保守估计 20%–40%，纯编辑会话接近 0。
- **能力边界**：拿不到 `tool_response` 就做不了锚点保留式压缩。若 Trae 未来开放输出改写，context-mode 那套「按类型分档、失败不压、关键行保留」的算法值得直接借鉴。
- **不做的事**：LLM 摘要、语义删减、隐藏官方工具。前者不可回归，后者没有 API 且会多烧一轮。

## 一句话总结

> context-mode 是“给模型一把更好用的铲子”，trae-ops 是“在模型动铲子之前把土搬走”。
> Trae 的瓶颈在后者。
