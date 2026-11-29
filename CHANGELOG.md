# Changelog

## v0.1.0 — 未发布

首个可发布版本。

### 功能

- PreToolUse 前压：`git log`、`git diff`、`ls -R`、`tree`、`find`、`kubectl -o yaml|json`、`cat` 大文件、构建/测试日志、`docker logs`、`journalctl`、`Grep` 结果上限、大文件 `Read` 分档窗口。
- PostToolUse 记账：工具输出字节数 / 估算 token / 大结果落盘引用。
- `trops install`：一键写入项目或全局 `hooks.json`，幂等、保留他人配置、坏 JSON 不覆盖。
- `trops explain`：打印单次决策的规则、归因、改写结果与账本去向，零副作用。
- `trops stats`：工具输出体量、前压命中（生效/观察）、放弃原因归因。
- `trops bench`：RunCommand / Read 的前后对比基准。

### 正确性保障

- 失败现场永不压缩：构建类命令退出码非 0 时全量透传。
- 退出码原样透出（`pipefail` / `exit $r`）。
- 只做可逆截断，标记里带原始行数与回查方式。
- 含 shell 元字符的命令一律不改写。
- `skip.jsonl` 归因，`suspected-gap` 出现即警告。
- `observe` / `enforce` / `off` 三档，默认 observe 灰度。

### 修复

- 兼容 macOS BSD `wc -l` 的前导空格：截断标记不再输出 `原始      300 行`。

### 测试

- 单元测试覆盖规则匹配、hook 决策、安装合并、账本统计。
- 12 组 golden 契约快照（stdin → stdout）。
- 执行链 e2e：真跑 bash 验证失败透传、退出码、截断标记、反捏造。
- fuzz：`trops hook` 输出恒为合法 JSON；改写结果不含换行、不越界。
