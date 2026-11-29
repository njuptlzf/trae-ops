package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModeFlag(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"无参数", nil, ""},
		{"空格分隔", []string{"--mode", "observe"}, "observe"},
		{"等号形式", []string{"--mode=enforce"}, "enforce"},
		{"单横线", []string{"-mode", "off"}, "off"},
		{"单横线等号", []string{"-mode=observe"}, "observe"},
		{"缺少值", []string{"--mode"}, ""},
		{"无关参数", []string{"--verbose"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := modeFlag(tc.args); got != tc.want {
				t.Fatalf("modeFlag(%v) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}

func TestRunVersion(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("exit = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "trops ") {
		t.Fatalf("version 输出异常: %s", out.String())
	}
}

func TestRunUsageAndUnknown(t *testing.T) {
	for _, args := range [][]string{nil, {"nope"}} {
		var out, errOut bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &errOut); code != 2 {
			t.Fatalf("args=%v 应返回 2，实际 %d", args, code)
		}
		if !strings.Contains(errOut.String(), "用法") {
			t.Fatalf("应打印用法: %s", errOut.String())
		}
	}
}

func TestRunHook(t *testing.T) {
	t.Setenv("TRAE_PROJECT_DIR", t.TempDir())
	in := `{"hook_event_name":"PreToolUse","tool_name":"RunCommand","tool_input":{"command":"git log"}}`

	var out, errOut bytes.Buffer
	if code := run([]string{"hook", "--mode", "observe"}, strings.NewReader(in), &out, &errOut); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("observe 应返回 {}，实际 %s", out.String())
	}
}

func TestRunStats(t *testing.T) {
	t.Setenv("TRAE_PROJECT_DIR", t.TempDir())
	var out, errOut bytes.Buffer
	if code := run([]string{"stats"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "账本为空") {
		t.Fatalf("空账本提示缺失: %s", out.String())
	}
}

func TestRunInstall(t *testing.T) {
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if code := run([]string{"install", "--dir", dir, "--mode", "observe"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("exit = %d, stderr=%s", code, errOut.String())
	}

	b, err := os.ReadFile(filepath.Join(dir, ".trae", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "hook --mode observe") {
		t.Fatalf("配置未写入: %s", b)
	}
}

func TestRunInstallRejectsBadMode(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"install", "--dir", t.TempDir(), "--mode", "turbo"}, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Fatalf("非法模式应返回 2，实际 %d", code)
	}
	if !strings.Contains(errOut.String(), "未知模式") {
		t.Fatalf("缺少错误提示: %s", errOut.String())
	}
}
