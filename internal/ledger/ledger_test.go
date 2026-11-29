package ledger

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func countLines(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	return len(strings.Split(strings.TrimRight(string(b), "\n"), "\n"))
}

func TestAppendWritesSessionFile(t *testing.T) {
	proj := t.TempDir()
	Append(proj, Record{TS: NowStamp(), Session: "s1", Tool: "RunCommand", Bytes: 10, Tokens: 3})

	path := filepath.Join(Dir(proj), "s1.jsonl")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"tool":"RunCommand"`) || !strings.Contains(string(b), `"tokens":3`) {
		t.Fatalf("记录内容不完整: %s", b)
	}
}

func TestRecordRewriteAndSkip(t *testing.T) {
	proj := t.TempDir()
	RecordRewrite(proj, "s1", "u1", "git-log", "enforce", true)
	RecordRewrite(proj, "s1", "u2", "git-log", "observe", false)
	RecordSkip(proj, "s1", "Read", "u3", "shape-unknown", TierSuspected)

	rw, _ := os.ReadFile(filepath.Join(Dir(proj), "_rewrites.jsonl"))
	if got := strings.Count(string(rw), "\n"); got != 2 {
		t.Fatalf("应有 2 条改写记录，实际 %d", got)
	}
	sk, _ := os.ReadFile(filepath.Join(Dir(proj), "_skips.jsonl"))
	if !strings.Contains(string(sk), `"tier":"suspected-gap"`) {
		t.Fatalf("缺少归因档位: %s", sk)
	}
}

func TestRunStatsAggregates(t *testing.T) {
	proj := t.TempDir()
	Append(proj, Record{TS: NowStamp(), Session: "s1", Tool: "RunCommand", Bytes: 100, Tokens: 25, Spilled: true})
	Append(proj, Record{TS: NowStamp(), Session: "s1", Tool: "Read", Bytes: 40, Tokens: 10})
	RecordRewrite(proj, "s1", "u1", "git-log", "enforce", true)
	RecordRewrite(proj, "s1", "u2", "git-log", "observe", false)
	RecordSkip(proj, "s1", "Read", "u3", "shape-unknown", TierSuspected)

	var buf bytes.Buffer
	RunStats(proj, "", &buf)
	out := buf.String()

	for _, want := range []string{"RunCommand", "Read", "合计", "git-log", "shape-unknown", "suspected-gap", "警告"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stats 缺少 %q:\n%s", want, out)
		}
	}
}

func TestRunStatsSessionFilter(t *testing.T) {
	proj := t.TempDir()
	Append(proj, Record{TS: NowStamp(), Session: "s1", Tool: "RunCommand", Bytes: 10, Tokens: 2})
	Append(proj, Record{TS: NowStamp(), Session: "s2", Tool: "Read", Bytes: 20, Tokens: 5})

	var buf bytes.Buffer
	RunStats(proj, "s2", &buf)
	out := buf.String()
	if strings.Contains(out, "RunCommand") {
		t.Fatalf("会话过滤失效:\n%s", out)
	}
	if !strings.Contains(out, "Read") {
		t.Fatalf("目标会话缺失:\n%s", out)
	}
}

func TestRunStatsEmpty(t *testing.T) {
	var buf bytes.Buffer
	RunStats(t.TempDir(), "", &buf)
	if !strings.Contains(buf.String(), "账本为空") {
		t.Fatalf("空账本应给出提示，got %s", buf.String())
	}
}

func TestRunStatsIgnoresBrokenLines(t *testing.T) {
	proj := t.TempDir()
	Append(proj, Record{TS: NowStamp(), Session: "s1", Tool: "RunCommand", Bytes: 10, Tokens: 2})

	path := filepath.Join(Dir(proj), "s1.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("{not-json\n")
	f.Close()

	var buf bytes.Buffer
	RunStats(proj, "", &buf)
	if !strings.Contains(buf.String(), "RunCommand") {
		t.Fatal("坏行不应影响正常记录统计")
	}
}

func TestConcurrentAppend(t *testing.T) {
	proj := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			RecordSkip(proj, "s1", "Read", "u", "no-rule", TierByDesign)
		}()
	}
	wg.Wait()

	if got := countLines(t, filepath.Join(Dir(proj), "_skips.jsonl")); got != 20 {
		t.Fatalf("并发追加丢记录，实际 %d 行", got)
	}
}

func TestNowStampIsRFC3339(t *testing.T) {
	if _, err := time.Parse(time.RFC3339, NowStamp()); err != nil {
		t.Fatalf("时间戳格式错误: %v", err)
	}
}
