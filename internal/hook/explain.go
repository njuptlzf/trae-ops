package hook

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

var reasonText = map[string]string{
	"shape-unknown":   "工具参数形态未被识别（疑似缺口，需要补规则）",
	"explicit-window": "模型已显式指定 offset/limit，尊重原意",
	"shell-meta":      "命令含管道/重定向/子命令替换，按契约不改写",
	"no-rule":         "没有匹配的前压规则",
	"empty":           "空命令",
	"multiline":       "多行命令，不自动改写",
	"git-log-format":  "git log 使用自定义格式，改写会破坏语义",
}

// Explain 打印一次决策的完整依据，用于排查"为什么这次没压"。
// 只做判断，不写账本、不改工具参数。
func Explain(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	mode := fs.String("mode", "", "覆盖运行模式：enforce / observe / off")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var (
		b   []byte
		err error
	)
	if fs.NArg() == 0 || fs.Arg(0) == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(fs.Arg(0))
	}
	if err != nil {
		return err
	}

	var in Input
	if err := json.Unmarshal(b, &in); err != nil {
		return fmt.Errorf("不是合法的 hook JSON: %w", err)
	}

	d := Decide(&in, modeOf(*mode))

	fmt.Fprintf(out, "%-6s %s\n", "事件", orDash(d.Event))
	fmt.Fprintf(out, "%-6s %s\n", "工具", orDash(d.Tool))
	fmt.Fprintf(out, "%-6s %s\n", "会话", orDash(d.Session))
	fmt.Fprintf(out, "%-6s %s\n", "模式", orDash(d.Mode))

	switch d.Action {
	case ActionRewrite:
		fmt.Fprintf(out, "%-6s 改写（规则 %s）\n", "决策", d.Rule)
		describeRewrite(out, d)
	case ActionObserve:
		fmt.Fprintf(out, "%-6s observe：本会按规则 %s 改写，实际未生效\n", "决策", d.Rule)
		describeRewrite(out, d)
	case ActionSkip:
		fmt.Fprintf(out, "%-6s 放弃（%s / %s）\n", "决策", d.Reason, d.Tier)
		if txt, ok := reasonText[d.Reason]; ok {
			fmt.Fprintf(out, "%-6s %s\n", "说明", txt)
		}
	case ActionAccount:
		fmt.Fprintf(out, "%-6s 记账\n", "决策")
		fmt.Fprintf(out, "%-6s %d 字节 ≈ %d token\n", "输出", d.Bytes, d.Tokens)
		if d.Spilled {
			fmt.Fprintf(out, "%-6s %s（%d 行）\n", "落盘", d.SpillRel, d.SpillLine)
		}
	default:
		fmt.Fprintf(out, "%-6s 不处理\n", "决策")
	}

	if lp := d.LedgerPath(); lp != "" {
		fmt.Fprintf(out, "%-6s %s\n", "账本", filepath.ToSlash(lp))
	}
	fmt.Fprintln(out, "（explain 只做判断，不写账本、不改工具参数）")
	return nil
}

func describeRewrite(out io.Writer, d Decision) {
	if d.Updated == nil {
		return
	}
	switch d.Rule {
	case "read-truncate":
		fmt.Fprintf(out, "%-6s offset=0 limit=%v\n", "窗口", d.Updated["limit"])
	case "grep-limit":
		fmt.Fprintf(out, "%-6s head_limit=%v\n", "上限", d.Updated["head_limit"])
	default:
		for _, k := range []string{"command", "cmd", "script", "command_line"} {
			if v, ok := d.Updated[k]; ok {
				fmt.Fprintf(out, "%-6s %v\n", "改写", v)
				break
			}
		}
	}
	if d.Note != "" {
		fmt.Fprintf(out, "%-6s %s\n", "提示", d.Note)
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
