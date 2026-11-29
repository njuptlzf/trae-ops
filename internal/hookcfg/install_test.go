package hookcfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readConfig(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatalf("写出的不是合法 JSON: %v", err)
	}
	return cfg
}

func tropsCommands(t *testing.T, cfg map[string]any, event string) []string {
	t.Helper()
	var out []string
	hooks, _ := cfg["hooks"].(map[string]any)
	groups, _ := hooks[event].([]any)
	for _, g := range groups {
		group := g.(map[string]any)
		for _, e := range group["hooks"].([]any) {
			entry := e.(map[string]any)
			if cmd, _ := entry["command"].(string); strings.Contains(cmd, "trops hook") {
				out = append(out, cmd)
			}
		}
	}
	return out
}

func TestInstallIsIdempotent(t *testing.T) {
	dir := t.TempDir()

	path, err := Install(dir, "/usr/local/bin/trops", "observe", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir, "/usr/local/bin/trops", "enforce", false); err != nil {
		t.Fatal(err)
	}

	cfg := readConfig(t, path)
	pre := tropsCommands(t, cfg, EventPreToolUse)
	post := tropsCommands(t, cfg, EventPostToolUse)

	if len(pre) != 1 || len(post) != 1 {
		t.Fatalf("重复安装不应产生重复条目: pre=%v post=%v", pre, post)
	}
	if !strings.Contains(pre[0], "--mode enforce") {
		t.Fatalf("重复安装应更新模式: %s", pre[0])
	}
}

func TestInstallPreservesExistingHooks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".trae", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{
  "version": 1,
  "hooks": {
    "PreToolUse": [
      { "matcher": "Write", "hooks": [ { "type": "command", "command": "/bin/echo guard" } ] }
    ]
  }
}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Install(dir, "/usr/local/bin/trops", "observe", false); err != nil {
		t.Fatal(err)
	}

	cfg := readConfig(t, path)
	if !strings.Contains(mustJSON(t, cfg), "/bin/echo guard") {
		t.Fatal("用户已有 hook 被覆盖")
	}
	if got := tropsCommands(t, cfg, EventPreToolUse); len(got) != 1 {
		t.Fatalf("应追加一条 trops hook，实际 %v", got)
	}
}

func TestInstallRejectsBrokenJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".trae", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not-json"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Install(dir, "/usr/local/bin/trops", "observe", false); err == nil {
		t.Fatal("坏 JSON 应报错而不是覆盖")
	}
	if b, _ := os.ReadFile(path); string(b) != "{not-json" {
		t.Fatal("原文件不应被修改")
	}
}

func TestCommandQuotesSpaces(t *testing.T) {
	if got := Command("/opt/my tools/trops", "observe"); !strings.Contains(got, `"/opt/my tools/trops"`) {
		t.Fatalf("含空格的路径必须加引号: %s", got)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
