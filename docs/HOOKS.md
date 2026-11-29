# 启用 Hook：从零到生效

本文是 trops 的接入说明书。`trops install` 能完成 90% 的工作，但**最后两步必须在 Trae 里手动操作**，否则 hook 不会生效。

## 0. 前置检查

```bash
trops version                  # 能打印版本即安装成功
trops --help                   # 能打印用法即可用
git log | trops explain        # 能输出决策说明即二进制正常
```

`explain` 只会判断、不写账本，可以随便跑。

## 1. 一键写入配置

```bash
cd <目标项目>
trops install --mode observe
```

输出示例：

```
已写入 /path/to/project/.trae/hooks.json（模式 observe）
```

两种作用域：

| 命令 | 写入位置 | 生效范围 |
|---|---|---|
| `trops install` | `<项目>/.trae/hooks.json` | 仅当前项目 |
| `trops install --global` | `~/.trae-cn/hooks.json` | 本机所有工作区 |

可选参数：

- `--dir <path>`：指定项目目录（默认当前目录）。
- `--mode enforce`：直接生效模式；建议先用默认的 `observe`。
- `--mode off`：保留配置但完全关闭。

幂等性：重复执行不会重复追加；文件里已有的其它 hook 会原样保留；如果现有文件不是合法 JSON，`install` 会报错并**中止写入**，不会覆盖你的配置。

## 2. 在 Trae 里启用

打开 **Settings > Hooks**：

1. 选择刚写入的类型：**Project**（项目）或 **Global**（全局）。
2. 在 "Configured Hooks" 里确认 trops 条目存在，打开右侧开关。
3. 如果弹出安全警告，确认风险后点 **Enable**。
4. **Execution Mode** 选 `Run in Sandbox` 即可（账本写在项目内 `.trae/trops/`）。
   若你的环境不允许沙箱内写项目目录，再切到 `Run Automatically Locally`。

> 手写或脚本生成的 `hooks.json` 默认处于**未启用**状态，第 2 步不能跳过。

## 3. 新开会话

hook 配置只在**会话创建时**读取：

- 当前已开的会话不会加载新配置；
- 改完配置后请 **New Chat / 重新打开窗口**；
- 之后每次改动 `hooks.json` 或模式，都需要再新开一次会话。

## 4. 验证是否生效

三条独立证据，建议都看一遍：

```bash
# ① 账本开始出现记录（需要先产生一次工具调用）
trops stats

# ② 单条决策可解释
echo '{"hook_event_name":"PreToolUse","tool_name":"RunCommand","tool_input":{"command":"git log"}}' | trops explain

# ③ Trae 侧执行日志
# Settings > Hooks > View Logs，Output 面板会显示 "Agent Hooks"
```

`observe` 模式下 `stats` 应该显示：

```
前压命中       生效  观察
git-log       0    3
```

`生效` 为 0、`观察` 在涨，说明 hook 已加载但还没真正改写——符合预期。

## 5. 切到 enforce

确认 `observe` 跑了几天、`suspected-gap = 0` 后：

```bash
trops install --mode enforce
```

然后新开会话。想更保守可以分批放开，只改 `hooks.json` 里的 matcher：

| 阶段 | PreToolUse matcher |
|---|---|
| 第一步 | `^RunCommand$` |
| 第二步 | `^(RunCommand\|Read)$` |
| 第三步 | `^(RunCommand\|Read\|Grep)$` |

每改一次都需要新开会话。

## 6. 手动配置（不用 install）

复制 `hooks/hooks.example.json` 到 `.trae/hooks.json`，把 `<ABSOLUTE_PATH_TO_TROPS>` 替换成绝对路径：

```json
{
  "version": 1,
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "^(RunCommand|Read|Grep)$",
        "hooks": [{ "type": "command", "command": "/ABS/PATH/trops hook --mode observe", "timeout": 10 }]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "*",
        "hooks": [{ "type": "command", "command": "/ABS/PATH/trops hook --mode observe", "timeout": 10 }]
      }
    ]
  }
}
```

注意：

- 路径必须是**绝对路径**（hook 的工作目录不一定是项目根）。
- `timeout` 不要小于 5 秒；trops 单次执行约 20ms。
- 与 Claude Code hook 同时启用时，Trae 会合并执行，trops 条目按 `trops hook` 关键字识别。

## 7. 回滚

三种粒度：

1. **临时停用**：`trops install --mode off`，或直接在 Settings > Hooks 里关掉开关。
2. **只移除 trops**：编辑 `hooks.json`，删掉 command 里含 `trops hook` 的条目；其它 hook 不受影响。
3. **彻底清除**：删除 `.trae/trops/`（账本与 spill）以及二进制。

## 8. 排障

| 现象 | 原因 | 处理 |
|---|---|---|
| `stats` 一直为空 | 没启用 / 没新开会话 / hook 起不来 | 按第 2、3 步检查；看 "Agent Hooks" 日志 |
| `explain` 正常但 hook 不改写 | 模式是 `observe` | `trops install --mode enforce` 后新开会话 |
| 账本写不进去 | 沙箱不允许写项目目录 | Execution Mode 改 `Run Automatically Locally` |
| 提示 `command not found` | 用了相对路径或 PATH 不一致 | 写绝对路径，重新 `install` |
| 所有工具都没被处理 | matcher 写错 | 用 `^(RunCommand\|Read\|Grep)$`，注意正则转义 |
| `suspected-gap` 不为 0 | 工具参数形态变了 | 保留 `observe`，把对应 stdin 喂给 `trops explain` 定位 |
