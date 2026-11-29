package hook

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecideGrepObservePreview(t *testing.T) {
	d := Decide(&Input{
		Event:     "PreToolUse",
		ToolName:  "Grep",
		ToolInput: map[string]any{"pattern": "TODO"},
		Cwd:       t.TempDir(),
	}, ModeObserve)

	if d.Action != ActionObserve || d.Rule != "grep-limit" {
		t.Fatalf("observe 判定错误: %+v", d)
	}
	if d.Updated["head_limit"] != 50 {
		t.Fatalf("observe 应携带 head_limit 预览: %v", d.Updated)
	}
}

func TestExplainReadAndGrepBranches(t *testing.T) {
	dir := t.TempDir()
	big := writeBigFile(t, dir, "svc.pb.go", 2000)

	// Read：应打印窗口与提示。
	in := `{"hook_event_name":"PreToolUse","tool_name":"Read","session_id":"s","tool_input":{"file_path":"` + big + `"}}`
	path := filepath.Join(t.TempDir(), "read.json")
	if err := os.WriteFile(path, []byte(in), 0o644); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Explain([]string{path}, &buf); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"窗口", "limit=200", "提示"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("Read explain 缺少 %q:\n%s", want, buf.String())
		}
	}

	// Grep：应打印上限。
	buf.Reset()
	in = `{"hook_event_name":"PreToolUse","tool_name":"Grep","session_id":"s","tool_input":{"pattern":"TODO"}}`
	if err := os.WriteFile(path, []byte(in), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Explain([]string{path}, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "head_limit=50") {
		t.Fatalf("Grep explain 缺少上限:\n%s", buf.String())
	}
}

// 空会话时用 '-' 占位，避免输出空洞。
func TestExplainEmptySession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "in.json")
	in := `{"hook_event_name":"PreToolUse","tool_name":"Write","tool_input":{}}`
	if err := os.WriteFile(path, []byte(in), 0o644); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Explain([]string{path}, &buf); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.HasPrefix(line, "会话") {
			found = true
			if !strings.HasSuffix(strings.TrimSpace(line), "-") {
				t.Fatalf("空会话应显示 '-': %q", line)
			}
		}
	}
	if !found {
		t.Fatalf("缺少会话行:\n%s", buf.String())
	}
}
