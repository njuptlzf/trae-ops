package hook

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecideReadRelativePath(t *testing.T) {
	dir := newProject(t)
	writeBigFile(t, dir, "rel.pb.go", 2000)

	d := Decide(&Input{
		Event:     "PreToolUse",
		ToolName:  "Read",
		ToolInput: map[string]any{"file_path": "rel.pb.go"},
		Cwd:       dir,
	}, ModeEnforce)

	if d.Action != ActionRewrite || d.Rule != "read-truncate" {
		t.Fatalf("相对路径应能解析并改写: %+v", d)
	}
	if d.Updated["limit"] != 200 {
		t.Fatalf("生成文件窗口应为 200，实际 %v", d.Updated["limit"])
	}
}

func TestDecideReadUnreadableOrDir(t *testing.T) {
	dir := newProject(t)
	if err := os.MkdirAll(filepath.Join(dir, "somedir"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{"missing.go", "somedir"} {
		d := Decide(&Input{
			Event:     "PreToolUse",
			ToolName:  "Read",
			ToolInput: map[string]any{"file_path": p},
			Cwd:       dir,
		}, ModeEnforce)
		if d.Action != ActionNone {
			t.Fatalf("%s 不应产生决策，实际 %+v", p, d)
		}
	}
}

func TestDecideGrepRespectsExplicitLimit(t *testing.T) {
	d := Decide(&Input{
		Event:     "PreToolUse",
		ToolName:  "Grep",
		ToolInput: map[string]any{"pattern": "TODO", "head_limit": 500},
		Cwd:       t.TempDir(),
	}, ModeEnforce)

	if d.Action != ActionNone {
		t.Fatalf("已指定 head_limit 时不应改写: %+v", d)
	}
}

// 高频放弃原因默认不写账本，开 verbose 后才写。
func TestQuietSkipNotPersistedByDefault(t *testing.T) {
	dir := newProject(t)
	in := hookJSON(t, map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "RunCommand",
		"tool_use_id":     "q1",
		"tool_input":      map[string]any{"command": "git log | head"},
	})

	Run(strings.NewReader(in))
	if _, err := os.Stat(filepath.Join(dir, ".trae", "trops", "ledger", "_skips.jsonl")); !os.IsNotExist(err) {
		t.Fatal("默认不应写 shell-meta 到账本")
	}

	t.Setenv("TROPS_SKIP_VERBOSE", "1")
	Run(strings.NewReader(in))
	log := ledgerOf(t, dir, "_skips.jsonl")
	if !strings.Contains(log, "shell-meta") {
		t.Fatalf("verbose 模式应记录 shell-meta: %s", log)
	}
}

// Edit 的响应再大也不落盘（避免无意义提示）。
func TestPostToolUseSkipsNonContentTools(t *testing.T) {
	dir := newProject(t)
	in := hookJSON(t, map[string]any{
		"hook_event_name": "PostToolUse",
		"tool_name":       "Edit",
		"tool_use_id":     "e1",
		"tool_response":   strings.Repeat("x", 40000),
	})

	Run(strings.NewReader(in))
	if _, err := os.Stat(filepath.Join(dir, ".trae", "trops", "spill")); !os.IsNotExist(err) {
		t.Fatal("Edit 不应落盘")
	}
	if log := ledgerOf(t, dir, "unknown.jsonl"); !strings.Contains(log, `"tool":"Edit"`) {
		t.Fatalf("仍应记账: %s", log)
	}
}

func TestExplainBranches(t *testing.T) {
	cases := []struct {
		name string
		json string
		want []string
	}{
		{
			"改写",
			`{"hook_event_name":"PreToolUse","tool_name":"RunCommand","session_id":"s","tool_input":{"command":"git log"}}`,
			[]string{"改写（规则 git-log）", "git log --oneline -20", "_rewrites.jsonl"},
		},
		{
			"放弃",
			`{"hook_event_name":"PreToolUse","tool_name":"RunCommand","session_id":"s","tool_input":{"command":"git log | head"}}`,
			[]string{"放弃（shell-meta / by-design）", "说明", "_skips.jsonl"},
		},
		{
			"记账",
			`{"hook_event_name":"PostToolUse","tool_name":"RunCommand","session_id":"s","tool_response":"ok"}`,
			[]string{"记账", "输出", "s.jsonl"},
		},
		{
			"不处理",
			`{"hook_event_name":"PreToolUse","tool_name":"Write","session_id":"s","tool_input":{}}`,
			[]string{"不处理"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TRAE_PROJECT_DIR", t.TempDir())
			path := filepath.Join(t.TempDir(), "in.json")
			if err := os.WriteFile(path, []byte(tc.json), 0o644); err != nil {
				t.Fatal(err)
			}

			var buf bytes.Buffer
			if err := Explain([]string{path}, &buf); err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.want {
				if !strings.Contains(buf.String(), want) {
					t.Fatalf("explain 缺少 %q:\n%s", want, buf.String())
				}
			}
		})
	}
}

func TestExplainRejectsBadJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Explain([]string{path}, &bytes.Buffer{}); err == nil {
		t.Fatal("非法 JSON 应返回错误")
	}
}

// 模糊测试：任何输入都必须产出合法 JSON，且不 panic。
func FuzzRun(f *testing.F) {
	f.Add([]byte(`{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":"x"}}`))
	f.Add([]byte(`{"hook_event_name":"PostToolUse","tool_name":"RunCommand","tool_response":"x"}`))
	f.Add([]byte(`not json`))
	f.Add([]byte(`{}`))

	f.Fuzz(func(t *testing.T, b []byte) {
		old, had := os.LookupEnv("TRAE_PROJECT_DIR")
		if err := os.Setenv("TRAE_PROJECT_DIR", t.TempDir()); err != nil {
			t.Skip()
		}
		defer func() {
			if had {
				os.Setenv("TRAE_PROJECT_DIR", old)
			} else {
				os.Unsetenv("TRAE_PROJECT_DIR")
			}
		}()

		out := Run(bytes.NewReader(b))
		if !json.Valid(out) {
			t.Fatalf("输出不是合法 JSON: %q", out)
		}
	})
}
