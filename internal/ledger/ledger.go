// Package ledger 记录每次工具输出的体量、前压命中与放弃原因。
package ledger

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// 放弃原因的三档归因，与 wb-ops 的 skip ledger 口径一致。
const (
	TierByDesign  = "by-design"
	TierSuspected = "suspected-gap"
)

// Record 是一次 PostToolUse 的记账。
type Record struct {
	TS        string `json:"ts"`
	Session   string `json:"session"`
	Tool      string `json:"tool"`
	ToolUseID string `json:"tool_use_id,omitempty"`
	Bytes     int    `json:"bytes"`
	Tokens    int    `json:"tokens"`
	Spilled   bool   `json:"spilled,omitempty"`
}

// RewriteRecord 记录一次前压命中（PreToolUse）。observe 模式下 Applied=false。
type RewriteRecord struct {
	TS        string `json:"ts"`
	Session   string `json:"session"`
	ToolUseID string `json:"tool_use_id,omitempty"`
	Kind      string `json:"kind"`
	Mode      string `json:"mode"` // enforce | observe
	Applied   bool   `json:"applied"`
}

// SkipRecord 记录一次"本该压却没压"，避免静默漏信息。
type SkipRecord struct {
	TS        string `json:"ts"`
	Session   string `json:"session"`
	Tool      string `json:"tool"`
	ToolUseID string `json:"tool_use_id,omitempty"`
	Reason    string `json:"reason"`
	Tier      string `json:"tier"`
}

// NowStamp 返回 RFC3339 时间戳。
func NowStamp() string {
	return time.Now().Format(time.RFC3339)
}

// Dir 返回项目内的账本目录。
func Dir(proj string) string {
	return filepath.Join(proj, ".trae", "trops", "ledger")
}

// Append 追加一条工具输出记账。
func Append(proj string, rec Record) {
	appendJSONL(proj, rec.Session+".jsonl", rec)
}

// RecordRewrite 追加一条前压命中记录。
func RecordRewrite(proj, session, toolUseID, kind, mode string, applied bool) {
	appendJSONL(proj, "_rewrites.jsonl", RewriteRecord{
		TS:        NowStamp(),
		Session:   sessionOr(session),
		ToolUseID: toolUseID,
		Kind:      kind,
		Mode:      mode,
		Applied:   applied,
	})
}

// RecordSkip 追加一条放弃记录。
func RecordSkip(proj, session, tool, toolUseID, reason, tier string) {
	appendJSONL(proj, "_skips.jsonl", SkipRecord{
		TS:        NowStamp(),
		Session:   sessionOr(session),
		Tool:      tool,
		ToolUseID: toolUseID,
		Reason:    reason,
		Tier:      tier,
	})
}

func appendJSONL(proj, name string, v any) {
	dir := Dir(proj)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()

	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	f.Write(append(b, '\n'))
}

func sessionOr(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// forEachJSONL 逐行读取；单行上限 8MB。
func forEachJSONL(path string, fn func([]byte)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		if line := sc.Bytes(); len(line) > 0 {
			fn(line)
		}
	}
}
