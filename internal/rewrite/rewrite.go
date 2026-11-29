// Package rewrite 实现 PreToolUse 阶段的参数/命令前压规则。
//
// Trae 的 PostToolUse 不能改写工具输出，所以省 token 只能发生在"执行前"：
// 用更小的读窗口、更短的命令输出，把进入上下文的上限锁死。
//
// 正确性契约：
//   - 只做可逆改写，截断必须留回查方式；
//   - 命令失败时全量透传，绝不压缩错误现场；
//   - 不确定就原样放行（含管道/重定向/子命令替换的命令一律不碰）。
package rewrite

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	// ReadTruncateBytes 超过该大小的 Read 才考虑截断。
	ReadTruncateBytes = 64 * 1024
	// ReadLinesGenerated 生成文件的读窗口（.pb.go / .gen.go / .min.js / .map）。
	ReadLinesGenerated = 200
	// ReadLinesSource 源码类文件的读窗口。
	ReadLinesSource = 1500
	// ReadLinesData 数据/文档类文件的读窗口。
	ReadLinesData = 200
	// OutHeadLines 目录树/find 类命令保留的行数。
	OutHeadLines = 200
	// OutTailLines 构建/测试类命令保留的行数（仅成功时，失败全量透传）。
	OutTailLines = 120
	// OutDiffLines 补丁类输出保留的行数。
	OutDiffLines = 300
	// OutHeadBytes YAML/JSON 类命令保留的字节数。
	OutHeadBytes = 12000
)

// ReadWindow 按文件类型给出读窗口。
func ReadWindow(path string) int {
	base := strings.ToLower(filepath.Base(path))
	ext := strings.ToLower(filepath.Ext(base))

	switch {
	case strings.HasSuffix(base, ".pb.go"),
		strings.HasSuffix(base, ".gen.go"),
		strings.HasSuffix(base, ".min.js"),
		ext == ".map":
		return ReadLinesGenerated
	}

	switch ext {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".java", ".kt", ".rs",
		".c", ".h", ".cc", ".cpp", ".hpp", ".cs", ".rb", ".php", ".scala",
		".swift", ".sh", ".sql", ".proto":
		return ReadLinesSource
	}
	return ReadLinesData
}

// SlimCommand 返回改写后的命令、规则名与未改写原因。
//
// 返回空串表示不改写；reason 仅用于归因（no-rule / shell-meta / git-log-format ...）。
func SlimCommand(cmd string) (out, kind, reason string) {
	c := strings.TrimSpace(cmd)
	if c == "" {
		return "", "", "empty"
	}
	if strings.Contains(c, "\n") {
		return "", "", "multiline"
	}
	if strings.ContainsAny(c, "|><;&`") || strings.Contains(c, "$(") {
		return "", "", "shell-meta"
	}

	f := strings.Fields(c)
	if len(f) == 0 {
		return "", "", "empty"
	}

	// git log：默认单行 + 20 条
	if f[0] == "git" && len(f) > 1 && f[1] == "log" {
		hasFormat, hasCount, hasOneline := false, false, false
		for _, a := range f[2:] {
			switch {
			case a == "--format" || strings.HasPrefix(a, "--format="),
				a == "--pretty" || strings.HasPrefix(a, "--pretty="):
				hasFormat = true
			case a == "-n" || strings.HasPrefix(a, "-n"), a == "--max-count", strings.HasPrefix(a, "--max-count="):
				hasCount = true
			case a == "--oneline":
				hasOneline = true
			}
		}
		if hasFormat {
			return "", "", "git-log-format"
		}
		out = c
		if !hasOneline {
			out += " --oneline"
		}
		if !hasCount {
			out += " -20"
		}
		return out, "git-log", ""
	}

	// git diff：补丁动辄上千行，保留前 300 行
	if f[0] == "git" && len(f) > 1 && f[1] == "diff" {
		if hasAnyArgPrefix(f, "--name-only", "--name-status", "--stat", "--dirstat", "--numstat") {
			return "", "", "no-rule"
		}
		return wrapOut(c, "head-lines", OutDiffLines), "git-diff", ""
	}

	// docker logs：只取最近 200 行（follow 模式不碰）
	if f[0] == "docker" && len(f) > 1 && f[1] == "logs" {
		if hasAnyArg(f, "-f", "--follow", "-n", "--tail", "--since") {
			return "", "", "no-rule"
		}
		return c + " --tail 200", "docker-logs", ""
	}

	// journalctl：默认只取最近 200 行
	if f[0] == "journalctl" {
		if hasAnyArg(f, "-f", "--follow") {
			return "", "", "no-rule"
		}
		out = c
		if !hasAnyArg(f, "-n") && !hasAnyArgPrefix(f, "--lines") {
			out += " -n 200"
		}
		if !hasAnyArg(f, "--no-pager") {
			out += " --no-pager"
		}
		return out, "journalctl", ""
	}

	// ls -R / tree：目录树砍到 200 行
	if f[0] == "ls" && hasArg(f, "-R") {
		return wrapOut(c, "head-lines", OutHeadLines), "ls-recursive", ""
	}
	if f[0] == "tree" {
		return wrapOut(c, "head-lines", OutHeadLines), "tree", ""
	}

	// find：结果砍到 200 行
	if f[0] == "find" {
		return wrapOut(c, "head-lines", OutHeadLines), "find", ""
	}

	// kubectl get -o yaml|json：YAML 动辄上百 KB
	if f[0] == "kubectl" && len(f) > 1 && f[1] == "get" && hasYAMLJSON(f) {
		return wrapOut(c, "head-bytes", OutHeadBytes), "kubectl-yaml", ""
	}

	// cat 大文件：换成 head -n N（保留可回查的原始路径）
	if f[0] == "cat" && len(f) == 2 && !strings.HasPrefix(f[1], "-") && !strings.ContainsAny(f[1], "'\"") {
		if fi, err := os.Stat(f[1]); err == nil && !fi.IsDir() && fi.Size() > ReadTruncateBytes {
			return fmt.Sprintf("head -n %d %s", ReadWindow(f[1]), f[1]), "cat-big", ""
		}
	}

	// 构建/测试类：成功保留尾部，失败全量透传
	if isNoisyBuild(f) {
		return wrapOut(c, "tail-lines", OutTailLines), "build-log", ""
	}

	return "", "", "no-rule"
}

// wrapOut 生成带边界的执行包装。
//
//   - head 类：单遍 awk 流式裁剪，内存恒定；awk 读满整个输入，不会触发 SIGPIPE，
//     配合 pipefail 原样透出生产者的退出码。
//   - tail 类（构建日志）：先落临时文件再判定，失败时全量透传——错误现场绝不压缩。
func wrapOut(cmd, mode string, n int) string {
	switch mode {
	case "head-lines":
		// 用复合命令包住，避免命令里的 `;` / `exit` 破坏管道结构。
		return fmt.Sprintf(
			`set -o pipefail; { %s; } 2>&1 | awk -v n=%d 'NR<=n{print} END{if(NR>n) printf "[trops] 已截断：原始 %%d 行\n", NR}'`,
			cmd, n)
	case "head-bytes":
		return fmt.Sprintf(
			`set -o pipefail; { %s; } 2>&1 | awk -v max=%d '{ if (b < max) { print; b += length($0) + 1 } } END{ if (b >= max) printf "[trops] 已截断：超过 %%d 字节\n", max }'`,
			cmd, n)
	default: // tail-lines
		// 子 shell 隔离，保证命令里的 exit 不会跳过失败判定。
		return fmt.Sprintf(
			`t=$(mktemp); ( %s ) >"$t" 2>&1; r=$?; if [ "$r" -ne 0 ]; then cat "$t"; printf '[trops] 失败输出未压缩\n'; else tail -n %d "$t"; c=$(wc -l <"$t" | tr -d '[:space:]'); if [ "$c" -gt %d ]; then printf '[trops] 已截断：原始 %%s 行\n' "$c"; fi; fi; rm -f "$t"; exit $r`,
			cmd, n, n)
	}
}

func hasArg(f []string, want string) bool {
	for _, a := range f[1:] {
		if a == want {
			return true
		}
	}
	return false
}

func hasAnyArg(f []string, wants ...string) bool {
	for _, w := range wants {
		if hasArg(f, w) {
			return true
		}
	}
	return false
}

func hasAnyArgPrefix(f []string, prefixes ...string) bool {
	for _, a := range f[1:] {
		for _, p := range prefixes {
			if strings.HasPrefix(a, p) {
				return true
			}
		}
	}
	return false
}

func hasYAMLJSON(f []string) bool {
	for i, a := range f {
		if a == "-o" || a == "--output" {
			if i+1 < len(f) {
				v := f[i+1]
				return strings.HasPrefix(v, "yaml") || strings.HasPrefix(v, "json")
			}
		}
		if strings.HasPrefix(a, "-o=") || strings.HasPrefix(a, "--output=") {
			v := strings.TrimPrefix(strings.TrimPrefix(a, "-o="), "--output=")
			return strings.HasPrefix(v, "yaml") || strings.HasPrefix(v, "json")
		}
	}
	return false
}

func isNoisyBuild(f []string) bool {
	switch f[0] {
	case "make", "npm", "yarn", "pnpm", "cargo", "mvn", "gradle", "gradlew":
		return true
	case "go":
		if len(f) > 1 {
			switch f[1] {
			case "build", "vet", "test":
				return true
			}
		}
	case "docker":
		if len(f) > 1 && (f[1] == "build" || f[1] == "logs") {
			return true
		}
	}
	return false
}

// ReadTruncateNote 是 Read 截断时附加给模型的一行提示，同时承担"回查指路"。
func ReadTruncateNote(base string, size int64, limit int) string {
	return fmt.Sprintf("[trops] %s 约 %d KB，已只读前 %d 行；要其它片段请用 offset/limit 或 Grep。",
		base, size/1024, limit)
}

// LimitLines 只保留前 n 行。
func LimitLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[:n], "\n")
}

// EstTokens 与 wb-ops 口径一致：CJK 约 1.8 字/token，其余约 4 字符/token。
func EstTokens(s string) int {
	if s == "" {
		return 0
	}
	cjk, other := 0, 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			cjk++
		} else {
			other++
		}
	}
	return int(math.Ceil(float64(cjk)/1.8)) + int(math.Ceil(float64(other)/4))
}
