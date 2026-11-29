package hook

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type preResp struct {
	HS struct {
		UpdatedInput      map[string]any `json:"updatedInput"`
		AdditionalContext string         `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

func newProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TRAE_PROJECT_DIR", dir)
	t.Setenv("TROPS_MODE", "")
	t.Setenv("TROPS_SKIP_VERBOSE", "")
	return dir
}

func writeBigFile(t *testing.T, dir, name string, lines int) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(strings.Repeat("package demo // padding padding padding\n", lines)), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func hookJSON(t *testing.T, v map[string]any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func ledgerOf(t *testing.T, proj, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(proj, ".trae", "trops", "ledger", name))
	if err != nil {
		return ""
	}
	return string(b)
}

func TestRunFailOpen(t *testing.T) {
	newProject(t)
	if got := string(Run(strings.NewReader("not-json"))); got != "{}" {
		t.Fatalf("非法输入应返回 {}，got %q", got)
	}
	if got := string(Run(strings.NewReader(`{"hook_event_name":"Unknown"}`))); got != "{}" {
		t.Fatalf("未知事件应返回 {}，got %q", got)
	}
}

// Read 按文件类型分档，而不是一刀切 200 行。
func TestReadTieredWindow(t *testing.T) {
	dir := newProject(t)

	cases := []struct {
		name  string
		lines int
		want  float64
	}{
		{"big.go", 2000, 1500},
		{"application.pb.go", 2000, 200},
		{"audit.log", 2000, 200},
	}
	for _, tc := range cases {
		p := writeBigFile(t, dir, tc.name, tc.lines)
		in := hookJSON(t, map[string]any{
			"hook_event_name": "PreToolUse",
			"tool_name":       "Read",
			"tool_use_id":     "u-" + tc.name,
			"tool_input":      map[string]any{"file_path": p},
		})

		var resp preResp
		if err := json.Unmarshal(Run(strings.NewReader(in)), &resp); err != nil {
			t.Fatal(err)
		}
		if got := resp.HS.UpdatedInput["limit"]; got != tc.want {
			t.Fatalf("%s limit = %v, want %v", tc.name, got, tc.want)
		}
		if resp.HS.AdditionalContext == "" {
			t.Fatalf("%s 截断时必须给出回查提示", tc.name)
		}
	}
}

// 已显式给窗口时不改写，但要记一笔 by-design。
func TestReadExplicitWindowRecordsSkip(t *testing.T) {
	dir := newProject(t)
	p := writeBigFile(t, dir, "big.txt", 2000)

	in := hookJSON(t, map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "Read",
		"tool_use_id":     "u1",
		"tool_input":      map[string]any{"file_path": p, "offset": 10},
	})
	if got := string(Run(strings.NewReader(in))); got != "{}" {
		t.Fatalf("应原样放行，got %q", got)
	}
	log := ledgerOf(t, dir, "_skips.jsonl")
	if !strings.Contains(log, "explicit-window") || !strings.Contains(log, "by-design") {
		t.Fatalf("缺少 explicit-window 归因: %s", log)
	}
}

// 参数形态不认识 = 疑似缺口，必须留痕，否则就是静默漏压。
func TestShapeUnknownRecordsSuspectedGap(t *testing.T) {
	dir := newProject(t)

	in := hookJSON(t, map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "Read",
		"tool_use_id":     "u1",
		"tool_input":      map[string]any{"weird_key": "x"},
	})
	if got := string(Run(strings.NewReader(in))); got != "{}" {
		t.Fatalf("应原样放行，got %q", got)
	}
	log := ledgerOf(t, dir, "_skips.jsonl")
	if !strings.Contains(log, "shape-unknown") || !strings.Contains(log, "suspected-gap") {
		t.Fatalf("缺少疑似缺口记录: %s", log)
	}
}

// updatedInput 是整体覆盖，必须完整保留其它字段。
func TestRunCommandKeepsOtherFields(t *testing.T) {
	newProject(t)
	in := hookJSON(t, map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "RunCommand",
		"tool_use_id":     "u1",
		"tool_input": map[string]any{
			"command":           "git log",
			"cwd":               "/tmp",
			"timeout":           30,
			"dangerouslyBypass": true,
		},
	})

	var resp preResp
	if err := json.Unmarshal(Run(strings.NewReader(in)), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.HS.UpdatedInput["command"] != "git log --oneline -20" {
		t.Fatalf("command 未改写: %+v", resp.HS.UpdatedInput)
	}
	if resp.HS.UpdatedInput["cwd"] != "/tmp" || resp.HS.UpdatedInput["dangerouslyBypass"] != true {
		t.Fatalf("其它字段丢失: %+v", resp.HS.UpdatedInput)
	}
}

func TestObserveModeOnlyRecords(t *testing.T) {
	dir := newProject(t)
	t.Setenv("TROPS_MODE", "observe")

	in := hookJSON(t, map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "RunCommand",
		"tool_use_id":     "u1",
		"tool_input":      map[string]any{"command": "git log"},
	})
	if got := string(Run(strings.NewReader(in))); got != "{}" {
		t.Fatalf("observe 模式不应改写，got %q", got)
	}

	log := ledgerOf(t, dir, "_rewrites.jsonl")
	if !strings.Contains(log, `"mode":"observe"`) || !strings.Contains(log, `"applied":false`) {
		t.Fatalf("observe 记录不完整: %s", log)
	}
}

func TestOffModeDoesNothing(t *testing.T) {
	dir := newProject(t)
	t.Setenv("TROPS_MODE", "off")

	in := hookJSON(t, map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "RunCommand",
		"tool_use_id":     "u1",
		"tool_input":      map[string]any{"command": "git log"},
	})
	if got := string(Run(strings.NewReader(in))); got != "{}" {
		t.Fatalf("off 模式不应改写，got %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".trae", "trops", "ledger")); !os.IsNotExist(err) {
		t.Fatal("off 模式不应写账本")
	}
}

func TestPostToolUseSpillsLargeOutput(t *testing.T) {
	dir := newProject(t)
	big := strings.Repeat("row\n", 10000)

	in := hookJSON(t, map[string]any{
		"hook_event_name": "PostToolUse",
		"tool_name":       "RunCommand",
		"tool_use_id":     "u1",
		"tool_response":   map[string]any{"output": big},
	})

	var resp preResp
	if err := json.Unmarshal(Run(strings.NewReader(in)), &resp); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resp.HS.AdditionalContext, "全文已存") {
		t.Fatalf("大结果应落盘并给引用: %q", resp.HS.AdditionalContext)
	}

	spill := filepath.Join(dir, ".trae", "trops", "spill")
	found := false
	_ = filepath.WalkDir(spill, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			found = true
		}
		return nil
	})
	if !found {
		t.Fatal("spill 文件未生成")
	}
	if log := ledgerOf(t, dir, "unknown.jsonl"); !strings.Contains(log, `"spilled":true`) {
		t.Fatalf("账本未标记落盘: %s", log)
	}
}

func TestDecideExplainsSkipReason(t *testing.T) {
	in := &Input{
		Event:     "PreToolUse",
		ToolName:  "RunCommand",
		ToolInput: map[string]any{"command": "git log | head"},
		Cwd:       t.TempDir(),
	}
	d := Decide(in, ModeEnforce)

	if d.Action != ActionSkip {
		t.Fatalf("应判定为放弃，实际 %s", d.Action)
	}
	if d.Reason != "shell-meta" || d.Tier != "by-design" {
		t.Fatalf("归因错误: reason=%s tier=%s", d.Reason, d.Tier)
	}
	if !d.Quiet {
		t.Fatal("高频原因应标记 Quiet，默认不写账本")
	}
}

func TestDecideObserveCarriesPreview(t *testing.T) {
	in := &Input{
		Event:     "PreToolUse",
		ToolName:  "RunCommand",
		ToolInput: map[string]any{"command": "git log"},
		Cwd:       t.TempDir(),
	}
	d := Decide(in, ModeObserve)

	if d.Action != ActionObserve || d.Rule != "git-log" {
		t.Fatalf("observe 判定错误: %+v", d)
	}
	if got, _ := d.Updated["command"].(string); got != "git log --oneline -20" {
		t.Fatalf("observe 应携带改写预览，实际 %v", d.Updated)
	}
}

func TestBadInputNeverPanics(t *testing.T) {
	newProject(t)
	for _, in := range []string{`{}`, `[]`, `{"hook_event_name":"PreToolUse"}`, `{"hook_event_name":"PreToolUse","tool_input":{}}`} {
		if got := fmt.Sprint(string(Run(strings.NewReader(in)))); got == "" {
			t.Fatalf("输入 %s 时必须输出决策", in)
		}
	}
}
