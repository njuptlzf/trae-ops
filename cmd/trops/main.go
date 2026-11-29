// trops 是 Trae hook 的省 token 工具：PreToolUse 前压参数、PostToolUse 记账。
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/njuptlzf/trae-ops/internal/bench"
	"github.com/njuptlzf/trae-ops/internal/hook"
	"github.com/njuptlzf/trae-ops/internal/hookcfg"
	"github.com/njuptlzf/trae-ops/internal/ledger"
	"github.com/njuptlzf/trae-ops/internal/project"
)

// Version 由构建时注入：make build 会带上 -X main.Version=...
var Version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run 把 CLI 逻辑从 os.Exit 中解耦，便于测试。
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		usage(stderr)
		return 2
	}

	switch args[0] {
	case "hook":
		stdout.Write(hook.RunMode(stdin, modeFlag(args[1:])))
	case "explain":
		if err := hook.Explain(args[1:], stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	case "stats":
		return runStats(args[1:], stdout, stderr)
	case "install":
		return runInstall(args[1:], stdout, stderr)
	case "bench":
		bench.Run(stdout)
	case "version":
		fmt.Fprintf(stdout, "trops %s\n", Version)
	default:
		usage(stderr)
		return 2
	}
	return 0
}

// modeFlag 只识别 --mode/-mode 一种参数，hook 子命令保持极简。
func modeFlag(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--mode" || a == "-mode":
			if i+1 < len(args) {
				return args[i+1]
			}
		case strings.HasPrefix(a, "--mode="):
			return strings.TrimPrefix(a, "--mode=")
		case strings.HasPrefix(a, "-mode="):
			return strings.TrimPrefix(a, "-mode=")
		}
	}
	return ""
}

func runStats(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(errOut)
	session := fs.String("session", "", "只看指定会话")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ledger.RunStats(project.Dir(""), *session, out)
	return 0
}

// runInstall 把 trops 写进 hooks.json，默认 observe（最安全）。
func runInstall(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(errOut)
	global := fs.Bool("global", false, "写入 ~/.trae-cn/hooks.json")
	dir := fs.String("dir", "", "项目目录（默认当前目录）")
	mode := fs.String("mode", "observe", "enforce / observe / off")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	switch *mode {
	case "enforce", "observe", "off":
	default:
		fmt.Fprintf(errOut, "未知模式 %q，可选 enforce / observe / off\n", *mode)
		return 2
	}

	bin, err := os.Executable()
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	if resolved, err := filepath.EvalSymlinks(bin); err == nil {
		bin = resolved
	}

	projectDir := *dir
	if projectDir == "" {
		projectDir, err = os.Getwd()
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
	}

	path, err := hookcfg.Install(projectDir, bin, *mode, *global)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}

	scope := "项目 Hook"
	if *global {
		scope = "全局 Hook"
	}
	fmt.Fprintf(out, "已写入 %s（模式 %s）\n\n", path, *mode)
	fmt.Fprintf(out, "下一步（缺一不可）：\n")
	fmt.Fprintf(out, "  1) Trae → Settings > Hooks，启用 %s\n", scope)
	fmt.Fprintf(out, "  2) 新开一个会话（hook 只在会话创建时加载）\n")
	fmt.Fprintf(out, "  3) 验证：trops stats / trops explain\n\n")
	fmt.Fprintf(out, "详细步骤见 docs/HOOKS.md\n")
	return 0
}

func usage(w io.Writer) {
	fmt.Fprint(w, `trops — Trae hook 省 token 工具

用法:
  trops install [--global] [--dir <path>] [--mode observe]   写入 hooks.json（一键对接）
  trops hook [--mode enforce|observe|off]                    从 stdin 读 hook JSON，输出决策
  trops explain [--mode ...] [hook.json]                     打印一次决策的依据
  trops stats [-session id]                                  汇总工具输出账本
  trops bench                                                RunCommand/Read 前后对比基准
  trops version                                              打印版本
`)
}
