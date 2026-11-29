package rewrite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSlimCommandMoreRules(t *testing.T) {
	dir := t.TempDir()
	bigGo := filepath.Join(dir, "mod.go")
	if err := os.WriteFile(bigGo, []byte(strings.Repeat("package demo // padding padding padding\n", 2000)), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		in       string
		wantRule string
		wantRe   string
		notHave  string
	}{
		{"ls 非递归不碰", "ls internal", "", "", ""},
		{"kubectl -o=json", "kubectl get pods -o=json", "kubectl-yaml", "awk -v max=", ""},
		{"kubectl --output=yaml", "kubectl get pods --output=yaml", "kubectl-yaml", "awk -v max=", ""},
		{"kubectl wide 不碰", "kubectl get pods -o wide", "", "", ""},
		{"kubectl describe 不碰", "kubectl describe pod x", "", "", ""},
		{"cat 大文件", "cat " + bigGo, "cat-big", "head -n 1500", ""},
		{"cat 目录不碰", "cat " + sub, "", "", ""},
		{"cat 带参数不碰", "cat -n " + bigGo, "", "", ""},
		{"go test", "go test ./...", "build-log", "失败输出未压缩", ""},
		{"go vet", "go vet ./...", "build-log", "失败输出未压缩", ""},
		{"make", "make build", "build-log", "失败输出未压缩", ""},
		{"docker build", "docker build .", "build-log", "失败输出未压缩", ""},
		{"docker logs 不追加 tail 到 follow", "docker logs -f web", "", "", ""},
		{"docker logs 已指定 tail", "docker logs --tail 100 web", "", "", ""},
		{"journalctl follow 不碰", "journalctl -f", "", "", ""},
		{"journalctl 已有行数", "journalctl -n 50", "journalctl", "--no-pager", "-n 200"},
		{"journalctl 长参数行数", "journalctl --lines=50", "journalctl", "--no-pager", "-n 200"},
		{"git diff 摘要不碰", "git diff --stat", "", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, rule, _ := SlimCommand(tc.in)
			if rule != tc.wantRule {
				t.Fatalf("rule = %q, want %q (out=%q)", rule, tc.wantRule, got)
			}
			if tc.wantRule == "" {
				if got != "" {
					t.Fatalf("不应改写，got %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.wantRe) {
				t.Fatalf("改写结果缺少 %q: %q", tc.wantRe, got)
			}
			if tc.notHave != "" && strings.Contains(got, tc.notHave) {
				t.Fatalf("改写结果不应包含 %q: %q", tc.notHave, got)
			}
		})
	}
}

// 空输出、未超阈值时不能留下截断标记。
func TestWrapNoMarkerWhenUnderLimit(t *testing.T) {
	out, code := runBash(t, wrapOut("true", "tail-lines", 120))
	if code != 0 || strings.Contains(out, "已截断") {
		t.Fatalf("空输出不应有标记: code=%d out=%q", code, out)
	}

	out, _ = runBash(t, wrapOut("i=0; while [ $i -lt 10 ]; do echo line-$i; i=$((i+1)); done", "head-lines", 200))
	if strings.Contains(out, "已截断") {
		t.Fatalf("未超阈值不应有标记: %q", out)
	}
	if countPrefix(out, "line-") != 10 {
		t.Fatalf("行数不对: %q", out)
	}
}

// head 类也必须原样透出失败退出码。
func TestHeadBytesPreservesExitCode(t *testing.T) {
	_, code := runBash(t, wrapOut("printf 'boom\\n'; exit 5", "head-bytes", 12000))
	if code != 5 {
		t.Fatalf("退出码应为 5，实际 %d", code)
	}
}

func FuzzSlimCommand(f *testing.F) {
	for _, s := range []string{
		"git log", "git diff", "ls -R", "find . -name x", "kubectl get pods -o yaml",
		"cat a.go", "go build ./...", "docker logs -f x", "journalctl -n 1", "a | b", "",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, cmd string) {
		out, rule, reason := SlimCommand(cmd)
		if strings.Contains(out, "\n") {
			t.Fatalf("改写结果不应含换行: %q", out)
		}
		if out != "" && rule == "" {
			t.Fatalf("有改写却没有规则名: %q", out)
		}
		if strings.ContainsAny(cmd, "|><;&`") && out != "" {
			t.Fatalf("含 shell 元字符的命令不应被改写: %q -> %q (reason=%s)", cmd, out, reason)
		}
		if out == "" && reason == "" {
			t.Fatalf("未改写时必须给出原因，cmd=%q", cmd)
		}
	})
}
