package hookcfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathGlobal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	got, err := Path("", true)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".trae-cn", "hooks.json"); got != want {
		t.Fatalf("全局路径 = %s, want %s", got, want)
	}
}

func TestInstallGlobal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	path, err := Install("", "/usr/local/bin/trops", "observe", true)
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(home, ".trae-cn", "hooks.json") {
		t.Fatalf("写入位置不对: %s", path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

// 已有的 trops 条目缺少 type/timeout 时应补齐。
func TestInstallFillsDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".trae", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"hooks":{"PreToolUse":[{"matcher":"x","hooks":[{"command":"/old/trops hook"}]}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Install(dir, "/new/trops", "observe", false); err != nil {
		t.Fatal(err)
	}

	cfg := readConfig(t, path)
	groups := cfg["hooks"].(map[string]any)["PreToolUse"].([]any)
	entry := groups[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	if entry["type"] != "command" || entry["timeout"] != float64(10) {
		t.Fatalf("默认字段未补齐: %+v", entry)
	}
	if !strings.Contains(entry["command"].(string), "/new/trops") {
		t.Fatalf("命令未更新: %v", entry["command"])
	}
}

// 顶层未知字段与组内未知字段都要保留。
func TestInstallPreservesUnknownFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".trae", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{
  "version": 2,
  "custom": {"owner": "me"},
  "hooks": {
    "PreToolUse": [
      {"matcher": "Write", "extra": true, "hooks": [{"type": "command", "command": "/bin/echo hi"}]}
    ]
  }
}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Install(dir, "/usr/local/bin/trops", "observe", false); err != nil {
		t.Fatal(err)
	}

	b, _ := os.ReadFile(path)
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["custom"] == nil || cfg["version"] != float64(2) {
		t.Fatalf("顶层字段被覆盖: %s", b)
	}

	groups := cfg["hooks"].(map[string]any)["PreToolUse"].([]any)
	var foundExtra bool
	for _, g := range groups {
		if g.(map[string]any)["extra"] == true {
			foundExtra = true
		}
	}
	if !foundExtra {
		t.Fatalf("已有 hook 组被破坏: %s", b)
	}
}
