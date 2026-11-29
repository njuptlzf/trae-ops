package rewrite

import (
	"strings"
	"testing"
)

func TestSlimCommand(t *testing.T) {
	cases := []struct {
		name       string
		in         string
		wantRule   string
		wantReason string
		contains   []string
	}{
		{name: "git log 无计数", in: "git log", wantRule: "git-log", contains: []string{"--oneline", "-20"}},
		{name: "git log 有计数", in: "git log -n 100", wantRule: "git-log", contains: []string{"--oneline"}},
		{name: "git log 自定义格式不碰", in: "git log --format=%H", wantReason: "git-log-format"},
		{name: "带管道不碰", in: "git log | head", wantReason: "shell-meta"},
		{name: "带重定向不碰", in: "ls -R > out.txt", wantReason: "shell-meta"},
		{name: "带子命令替换不碰", in: "echo $(git log)", wantReason: "shell-meta"},
		{name: "空命令", in: "   ", wantReason: "empty"},
		{name: "ls 递归", in: "ls -R internal", wantRule: "ls-recursive", contains: []string{"awk -v n=200"}},
		{name: "tree", in: "tree .", wantRule: "tree", contains: []string{"awk -v n=200"}},
		{name: "find", in: "find . -name '*.go'", wantRule: "find", contains: []string{"awk -v n=200"}},
		{name: "kubectl yaml", in: "kubectl get pods -o yaml", wantRule: "kubectl-yaml", contains: []string{"awk -v max=12000"}},
		{name: "kubectl wide 不碰", in: "kubectl get pods -o wide", wantReason: "no-rule"},
		{name: "go build", in: "go build ./...", wantRule: "build-log", contains: []string{"失败输出未压缩", "exit $r"}},
		{name: "go env 不碰", in: "go env", wantReason: "no-rule"},
		{name: "cat 不存在文件不碰", in: "cat no-such-file", wantReason: "no-rule"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, rule, reason := SlimCommand(tc.in)
			if rule != tc.wantRule {
				t.Fatalf("rule = %q, want %q (reason=%q)", rule, tc.wantRule, reason)
			}
			if tc.wantReason != "" && reason != tc.wantReason {
				t.Fatalf("reason = %q, want %q", reason, tc.wantReason)
			}
			if tc.wantRule == "" {
				if got != "" {
					t.Fatalf("不应改写，got %q", got)
				}
				return
			}
			if tc.wantRule == "git-log" {
				if got == tc.in {
					t.Fatal("git-log 规则应改写命令")
				}
			}
			for _, sub := range tc.contains {
				if !strings.Contains(got, sub) {
					t.Fatalf("改写结果缺少 %q: %q", sub, got)
				}
			}
		})
	}
}

func TestReadWindow(t *testing.T) {
	cases := map[string]int{
		"api/gen/adm/v1/application.pb.go": ReadLinesGenerated,
		"internal/svc/deploy.gen.go":       ReadLinesGenerated,
		"web/app.min.js":                   ReadLinesGenerated,
		"internal/apps/main.go":            ReadLinesSource,
		"internal/apps/main_test.go":       ReadLinesSource,
		"web/src/index.ts":                 ReadLinesSource,
		"deploy/config.yaml":               ReadLinesData,
		"docs/README.md":                   ReadLinesData,
		"data/audit.log":                   ReadLinesData,
		"noext":                            ReadLinesData,
	}
	for path, want := range cases {
		if got := ReadWindow(path); got != want {
			t.Errorf("ReadWindow(%q) = %d, want %d", path, got, want)
		}
	}
}

func TestEstTokens(t *testing.T) {
	if got := EstTokens(""); got != 0 {
		t.Fatalf("空串应为 0，got %d", got)
	}
	if a, b := EstTokens("abcdefgh"), EstTokens("中文中文"); a >= b {
		t.Fatalf("同样长度下中文 token 应更多: %d vs %d", a, b)
	}
}

func TestLimitLines(t *testing.T) {
	in := "1\n2\n3\n4\n5"
	if got := LimitLines(in, 3); got != "1\n2\n3" {
		t.Fatalf("LimitLines = %q", got)
	}
	if got := LimitLines(in, 10); got != in {
		t.Fatal("小于阈值应原样返回")
	}
}
