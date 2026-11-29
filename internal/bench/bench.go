// Package bench 用「同一任务，原始 vs 前压后」的真实输出做 A/B，验证净收益。
package bench

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/njuptlzf/trae-ops/internal/rewrite"
)

type task struct {
	name string
	kind string // shell | read
	cmd  string
	path string
}

// Run 在当前仓库内跑一组代表性任务，打印 token 前后对比。
//
// 任务集刻意偏向噪音最大的场景（超大文件、kubectl YAML、目录树），
// 因此这里的节省率是上限参考，不代表真实会话的平均值。
func Run(out io.Writer) {
	tasks := buildTasks()

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "任务\t规则\t原始 token\t前压后 token\t节省 token\t节省")

	var totalRaw, totalSlim int
	for _, t := range tasks {
		var rawTok, slimTok int
		var rule string

		switch t.kind {
		case "read":
			content, limit, err := readFile(t.path)
			if err != nil {
				fmt.Fprintf(w, "%s\t错误\t-\t-\t-\t%s\n", t.name, err)
				continue
			}
			note := rewrite.ReadTruncateNote(filepath.Base(t.path), int64(len(content)), limit)
			rawTok = rewrite.EstTokens(content)
			slimTok = rewrite.EstTokens(rewrite.LimitLines(content, limit)) +
				rewrite.EstTokens(note)
			rule = "read-truncate"
		default:
			raw, _ := runBash(t.cmd)
			rawTok = rewrite.EstTokens(raw)
			slim, kind, _ := rewrite.SlimCommand(t.cmd)
			if slim == "" {
				slimTok = rawTok
				rule = "不触发"
			} else {
				slimOut, _ := runBash(slim)
				slimTok = rewrite.EstTokens(slimOut)
				rule = kind
			}
		}

		saved := rawTok - slimTok
		totalRaw += rawTok
		totalSlim += slimTok

		pct := 0.0
		if rawTok > 0 {
			pct = float64(saved) / float64(rawTok) * 100
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%d\t%.0f%%\n", t.name, rule, rawTok, slimTok, saved, pct)
	}
	w.Flush()

	net := totalRaw - totalSlim
	pct := 0.0
	if totalRaw > 0 {
		pct = float64(net) / float64(totalRaw) * 100
	}
	fmt.Fprintf(out, "\n合计：原始 %d tok → 前压后 %d tok，净省 %d tok（%.1f%%）\n", totalRaw, totalSlim, net, pct)
	if net > 0 {
		fmt.Fprintln(out, "结论：净收益为正。")
	} else {
		fmt.Fprintln(out, "结论：净收益不为正，不要往上叠加。")
	}
}

func buildTasks() []task {
	big := largestFiles(2, rewrite.ReadTruncateBytes)
	if len(big) == 0 {
		// 仓库里没有大文件时，用临时合成文件保证 read/cat 任务可测。
		if p, err := syntheticLargeFile(); err == nil {
			big = []string{p}
		}
	}
	for len(big) < 2 && len(big) > 0 {
		big = append(big, big[0])
	}

	tasks := []task{
		{"git log -n 100 --stat", "shell", "git log -n 100 --stat", ""},
		{"git log -n 100", "shell", "git log -n 100", ""},
		{"ls -R .", "shell", "ls -R .", ""},
		{"find . -name *.go", "shell", "find . -name '*.go'", ""},
		{"kubectl get -o yaml", "shell", "kubectl get pods -A -o yaml", ""},
		{"go env (对照)", "shell", "go env", ""},
		{"git status (对照)", "shell", "git status", ""},
	}

	if len(big) >= 2 {
		tasks = append(tasks,
			task{"cat 大文件", "shell", "cat " + big[0], ""},
			task{"read 大文件 #1", "read", "", big[0]},
			task{"read 大文件 #2", "read", "", big[1]},
		)
	}
	return tasks
}

func largestFiles(n int, minBytes int64) []string {
	type fsize struct {
		path string
		size int64
	}
	var found []fsize

	_ = filepath.WalkDir(".", func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor", "bin", "dist", ".trae":
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil || fi.Size() < minBytes {
			return nil
		}
		found = append(found, fsize{p, fi.Size()})
		return nil
	})

	sort.Slice(found, func(i, j int) bool { return found[i].size > found[j].size })
	out := make([]string, 0, n)
	for i := 0; i < len(found) && i < n; i++ {
		out = append(out, found[i].path)
	}
	return out
}

func syntheticLargeFile() (string, error) {
	f, err := os.CreateTemp("", "trops-bench-*.txt")
	if err != nil {
		return "", err
	}
	defer f.Close()

	line := strings.Repeat("row-0123456789-abcdefghijklmnopqrstuvwxyz\n", 1)
	for i := 0; i < 4000; i++ {
		if _, err := f.WriteString(line); err != nil {
			return "", err
		}
	}
	return f.Name(), nil
}

func readFile(path string) (content string, limit int, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", 0, err
	}
	return string(b), rewrite.ReadWindow(path), nil
}

func runBash(cmd string) (string, int) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	c := exec.CommandContext(ctx, "bash", "-lc", cmd)
	out, err := c.CombinedOutput()
	if len(out) > 32<<20 {
		out = out[:32<<20]
	}

	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	return string(out), code
}
