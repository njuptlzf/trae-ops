// Package hook 处理 Trae 的 PreToolUse / PostToolUse 事件。
package hook

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/njuptlzf/trae-ops/internal/ledger"
	"github.com/njuptlzf/trae-ops/internal/project"
	"github.com/njuptlzf/trae-ops/internal/rewrite"
)

const spillBytes = 24 * 1024

// 运行模式，由 TROPS_MODE 或 --mode 控制。
const (
	ModeEnforce = "enforce" // 默认：改写生效
	ModeObserve = "observe" // 只记录"本会怎么改"，不动工具参数
	ModeOff     = "off"     // 完全关闭
)

// 决策动作。
const (
	ActionRewrite = "rewrite" // 改写生效
	ActionObserve = "observe" // observe 模式下"本会改写"
	ActionSkip    = "skip"    // 有意放弃，已归因
	ActionAccount = "account" // PostToolUse 记账
	ActionNone    = "none"
)

// Input 对应 Trae hook 的 stdin，字段名与官方文档保持一致。
type Input struct {
	SessionID string          `json:"session_id"`
	Event     string          `json:"hook_event_name"`
	ToolName  string          `json:"tool_name"`
	ToolUseID string          `json:"tool_use_id"`
	ToolInput map[string]any  `json:"tool_input"`
	ToolResp  json.RawMessage `json:"tool_response"`
	Cwd       string          `json:"cwd"`
}

// Decision 是一次 hook 的完整判断结果，既用于生成 stdout，也用于 explain。
type Decision struct {
	Event     string
	Tool      string
	Session   string
	ToolUseID string
	Project   string
	Action    string
	Mode      string

	Rule   string
	Reason string
	Tier   string
	// Quiet 表示高频、预期内的放弃，默认不写账本（TROPS_SKIP_VERBOSE=1 时才写）。
	Quiet bool

	Updated map[string]any
	Note    string

	Bytes     int
	Tokens    int
	Spilled   bool
	SpillRel  string
	SpillText string
	SpillLine int
}

// Run 是 hook 的入口：判断 → 落账 → 输出 JSON。
func Run(r io.Reader) []byte {
	return RunMode(r, "")
}

// RunMode 允许调用方覆盖模式（供 --mode 使用）。
func RunMode(r io.Reader, modeOverride string) (out []byte) {
	m := modeOf(modeOverride)
	if m == ModeOff {
		return []byte("{}")
	}
	defer func() {
		if recover() != nil {
			out = []byte("{}")
		}
	}()

	b, err := io.ReadAll(r)
	if err != nil {
		return []byte("{}")
	}
	var in Input
	if err := json.Unmarshal(b, &in); err != nil {
		return []byte("{}")
	}

	d := Decide(&in, m)
	persist(d)
	return d.Output()
}

// Decide 只做判断，不产生任何副作用，供 explain 复用。
func Decide(in *Input, m string) Decision {
	d := Decision{
		Event:     in.Event,
		Tool:      in.ToolName,
		Session:   in.SessionID,
		ToolUseID: in.ToolUseID,
		Project:   project.Dir(in.Cwd),
		Mode:      m,
		Action:    ActionNone,
	}

	switch in.Event {
	case "PreToolUse":
		decidePre(in, m, &d)
	case "PostToolUse":
		decidePost(in, &d)
	}
	return d
}

func decidePre(in *Input, m string, d *Decision) {
	switch in.ToolName {
	case "Read":
		decideRead(in, m, d)
	case "RunCommand":
		decideRunCommand(in, m, d)
	case "Grep":
		decideGrep(in, m, d)
	}
}

// decideRead：大文件按类型分档只读前 N 行，把输入侧的 token 上限锁死。
func decideRead(in *Input, m string, d *Decision) {
	path := getString(in.ToolInput, "file_path", "filePath", "path", "file")
	if path == "" {
		skip(d, "shape-unknown", ledger.TierSuspected)
		return
	}

	full := path
	if !filepath.IsAbs(full) {
		full = filepath.Join(d.Project, full)
	}
	fi, err := os.Stat(full)
	if err != nil || fi.IsDir() || fi.Size() <= rewrite.ReadTruncateBytes {
		return
	}

	// 模型已经明确指定了窗口时尊重原意，但要记一笔"这里本可以压"。
	if hasAnyKey(in.ToolInput, "offset", "limit") {
		skip(d, "explicit-window", ledger.TierByDesign)
		return
	}

	limit := rewrite.ReadWindow(path)
	if m == ModeObserve {
		updated := cloneMap(in.ToolInput)
		updated["offset"] = 0
		updated["limit"] = limit

		d.Action = ActionObserve
		d.Rule = "read-truncate"
		d.Updated = updated
		return
	}

	updated := cloneMap(in.ToolInput)
	updated["offset"] = 0
	updated["limit"] = limit

	d.Action = ActionRewrite
	d.Rule = "read-truncate"
	d.Updated = updated
	d.Note = rewrite.ReadTruncateNote(filepath.Base(path), fi.Size(), limit)
}

// decideRunCommand：按规则改写命令，决定输出规模上限；改写不了就原样放行。
func decideRunCommand(in *Input, m string, d *Decision) {
	field, cmd := getCommand(in.ToolInput)
	if cmd == "" {
		skip(d, "shape-unknown", ledger.TierSuspected)
		return
	}

	slim, kind, reason := rewrite.SlimCommand(cmd)
	if slim == "" || slim == cmd {
		// 原因始终记录在决策里，方便 explain 解释；是否落账由 persist 决定。
		if reason != "" {
			skip(d, reason, ledger.TierByDesign)
			d.Quiet = true
		}
		return
	}

	if m == ModeObserve {
		updated := cloneMap(in.ToolInput)
		updated[field] = slim

		d.Action = ActionObserve
		d.Rule = kind
		d.Updated = updated
		return
	}

	updated := cloneMap(in.ToolInput)
	updated[field] = slim

	d.Action = ActionRewrite
	d.Rule = kind
	d.Updated = updated
}

// decideGrep：给 Grep 加结果上限，避免一次返回几百条。
func decideGrep(in *Input, m string, d *Decision) {
	if _, ok := in.ToolInput["head_limit"]; ok {
		return // 模型显式指定，尊重原意
	}
	if m == ModeObserve {
		updated := cloneMap(in.ToolInput)
		updated["head_limit"] = 50

		d.Action = ActionObserve
		d.Rule = "grep-limit"
		d.Updated = updated
		return
	}

	updated := cloneMap(in.ToolInput)
	updated["head_limit"] = 50

	d.Action = ActionRewrite
	d.Rule = "grep-limit"
	d.Updated = updated
}

// decidePost：只记账 + 大结果落盘给引用（Trae 不支持改写输出）。
func decidePost(in *Input, d *Decision) {
	text := extractText(in.ToolResp)

	d.Action = ActionAccount
	d.Bytes = len(text)
	d.Tokens = rewrite.EstTokens(text)

	if len(text) > spillBytes && in.ToolUseID != "" && spillable(in.ToolName) {
		d.Spilled = true
		d.SpillText = text
		d.SpillRel = spillRelPath(d.Session, in.ToolUseID)
		d.SpillLine = strings.Count(text, "\n") + 1
		d.Note = fmt.Sprintf("[trops] 全文已存 %s（%d 行），需要细节请按行读取。", d.SpillRel, d.SpillLine)
	}
}

// Output 把决策转成 Trae 期望的 stdout。
func (d Decision) Output() []byte {
	switch d.Action {
	case ActionRewrite:
		return jsonOutput("PreToolUse", d.Updated, d.Note)
	case ActionAccount:
		if d.Note == "" {
			return []byte("{}")
		}
		return jsonOutput("PostToolUse", nil, d.Note)
	}
	return []byte("{}")
}

// LedgerPath 返回这次决策会写入的账本文件（相对项目根）。
func (d Decision) LedgerPath() string {
	switch d.Action {
	case ActionRewrite, ActionObserve:
		return ".trae/trops/ledger/_rewrites.jsonl"
	case ActionSkip:
		return ".trae/trops/ledger/_skips.jsonl"
	case ActionAccount:
		return ".trae/trops/ledger/" + sessionOr(d.Session) + ".jsonl"
	}
	return ""
}

func persist(d Decision) {
	if d.Project == "" {
		return
	}
	switch d.Action {
	case ActionRewrite:
		ledger.RecordRewrite(d.Project, d.Session, d.ToolUseID, d.Rule, ModeEnforce, true)
	case ActionObserve:
		ledger.RecordRewrite(d.Project, d.Session, d.ToolUseID, d.Rule, ModeObserve, false)
	case ActionSkip:
		if d.Quiet && !skipVerbose() {
			return
		}
		ledger.RecordSkip(d.Project, d.Session, d.Tool, d.ToolUseID, d.Reason, d.Tier)
	case ActionAccount:
		if d.Spilled {
			writeSpill(d.Project, d.SpillRel, d.SpillText)
		}
		ledger.Append(d.Project, ledger.Record{
			TS:        ledger.NowStamp(),
			Session:   sessionOr(d.Session),
			Tool:      d.Tool,
			ToolUseID: d.ToolUseID,
			Bytes:     d.Bytes,
			Tokens:    d.Tokens,
			Spilled:   d.Spilled,
		})
	}
}

func writeSpill(proj, rel, text string) {
	full := filepath.Join(proj, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(full, []byte(text), 0o644)
}

func spillRelPath(session, toolUseID string) string {
	name := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(toolUseID) + ".txt"
	return filepath.ToSlash(filepath.Join(".trae", "trops", "spill", session, name))
}

func skip(d *Decision, reason, tier string) {
	d.Action = ActionSkip
	d.Reason = reason
	d.Tier = tier
}

func modeOf(override string) string {
	m := strings.ToLower(strings.TrimSpace(override))
	if m == "" {
		m = strings.ToLower(strings.TrimSpace(os.Getenv("TROPS_MODE")))
	}
	switch m {
	case ModeObserve:
		return ModeObserve
	case ModeOff:
		return ModeOff
	}
	return ModeEnforce
}

func skipVerbose() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TROPS_SKIP_VERBOSE"))) {
	case "1", "true", "yes":
		return true
	}
	return false
}

func jsonOutput(event string, updated map[string]any, note string) []byte {
	hs := map[string]any{"hookEventName": event}
	if updated != nil {
		hs["updatedInput"] = updated
	}
	if note != "" {
		hs["additionalContext"] = note
	}
	b, err := json.Marshal(map[string]any{"hookSpecificOutput": hs})
	if err != nil {
		return []byte("{}")
	}
	return b
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}

func hasAnyKey(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

// getString 依次尝试多个键名，兼容不同宿主/版本的参数命名。
func getString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func getCommand(m map[string]any) (string, string) {
	for _, k := range []string{"command", "cmd", "script", "command_line"} {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return k, s
			}
		}
	}
	return "", ""
}

// spillable 只对"内容型"工具的响应落盘；Edit/Write 的响应是元数据，落盘没有意义。
func spillable(tool string) bool {
	switch tool {
	case "RunCommand", "Shell", "Read", "Grep", "Glob", "WebFetch":
		return true
	}
	return false
}

// extractText 尽量把 tool_response 还原成文本，失败则用原始 JSON。
func extractText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return string(raw)
}

func sessionOr(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}
