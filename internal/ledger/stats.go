package ledger

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"text/tabwriter"
)

type toolAgg struct {
	calls, bytes, tokens, spilled int
}

type sessionAgg struct {
	calls, bytes, tokens int
}

type rewriteAgg struct {
	enforced, observed int
}

type skipAgg struct {
	count int
	tier  string
}

// RunStats 汇总账本：工具输出体量、前压命中、放弃原因。
func RunStats(proj, session string, out io.Writer) {
	byTool := map[string]*toolAgg{}
	bySession := map[string]*sessionAgg{}
	rewrites := map[string]*rewriteAgg{}
	skips := map[string]*skipAgg{}

	entries, _ := os.ReadDir(Dir(proj))
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".jsonl" {
			continue
		}
		path := filepath.Join(Dir(proj), e.Name())

		switch e.Name() {
		case "_rewrites.jsonl":
			forEachJSONL(path, func(b []byte) {
				var r RewriteRecord
				if json.Unmarshal(b, &r) != nil || (session != "" && r.Session != session) {
					return
				}
				a := rewrites[r.Kind]
				if a == nil {
					a = &rewriteAgg{}
					rewrites[r.Kind] = a
				}
				if r.Applied {
					a.enforced++
				} else {
					a.observed++
				}
			})
			continue
		case "_skips.jsonl":
			forEachJSONL(path, func(b []byte) {
				var r SkipRecord
				if json.Unmarshal(b, &r) != nil || (session != "" && r.Session != session) {
					return
				}
				a := skips[r.Reason]
				if a == nil {
					a = &skipAgg{tier: r.Tier}
					skips[r.Reason] = a
				}
				a.count++
			})
			continue
		}

		forEachJSONL(path, func(b []byte) {
			var r Record
			if json.Unmarshal(b, &r) != nil || (session != "" && r.Session != session) {
				return
			}
			t := byTool[r.Tool]
			if t == nil {
				t = &toolAgg{}
				byTool[r.Tool] = t
			}
			t.calls++
			t.bytes += r.Bytes
			t.tokens += r.Tokens
			if r.Spilled {
				t.spilled++
			}

			s := bySession[r.Session]
			if s == nil {
				s = &sessionAgg{}
				bySession[r.Session] = s
			}
			s.calls++
			s.bytes += r.Bytes
			s.tokens += r.Tokens
		})
	}

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "工具\t调用\t输出字节\t估算 token\t落盘")

	keys := sortedKeys(byTool)
	var totalCalls, totalBytes, totalTokens int
	for _, k := range keys {
		t := byTool[k]
		fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%d\n", k, t.calls, t.bytes, t.tokens, t.spilled)
		totalCalls += t.calls
		totalBytes += t.bytes
		totalTokens += t.tokens
	}
	fmt.Fprintf(w, "合计\t%d\t%d\t%d\t\n", totalCalls, totalBytes, totalTokens)

	if len(bySession) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "会话\t调用\t输出字节\t估算 token")
		for _, id := range sortedKeys(bySession) {
			s := bySession[id]
			fmt.Fprintf(w, "%s\t%d\t%d\t%d\n", id, s.calls, s.bytes, s.tokens)
		}
	}

	if len(rewrites) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "前压命中\t生效\t观察")
		for _, k := range sortedKeys(rewrites) {
			a := rewrites[k]
			fmt.Fprintf(w, "%s\t%d\t%d\n", k, a.enforced, a.observed)
		}
	}

	suspected := 0
	if len(skips) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "放弃原因\t次数\t归因")
		for _, k := range sortedKeys(skips) {
			a := skips[k]
			fmt.Fprintf(w, "%s\t%d\t%s\n", k, a.count, a.tier)
			if a.tier == TierSuspected {
				suspected += a.count
			}
		}
	}
	w.Flush()

	if suspected > 0 {
		fmt.Fprintf(out, "\n警告：存在 %d 次疑似缺口（suspected-gap），说明工具参数形态未被识别，需要检查规则覆盖。\n", suspected)
	}
	if totalCalls == 0 && len(rewrites) == 0 && len(skips) == 0 {
		fmt.Fprintln(out, "账本为空：需要 Trae 新开会话并启用 hooks 后才会产生记录。")
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
