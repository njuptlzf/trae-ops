package rewrite

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// 这一组是"执行链 e2e + 锚点保真"测试：真的跑 bash，验证
//  1) 退出码原样透出；
//  2) 失败现场全量保留（第一个错误不能丢）；
//  3) 成功时才截断，且锚点（尾部/计数/回查标记）都在；
//  4) 输出不含原文之外的捏造行。

func runBash(t *testing.T, script string) (string, int) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("需要 bash（Windows 上跳过执行链测试）")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c := exec.CommandContext(ctx, "bash", "-c", script)
	out, err := c.CombinedOutput()
	code := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("执行失败: %v", err)
		}
		code = ee.ExitCode()
	}
	return string(out), code
}

func countPrefix(out, prefix string) int {
	n := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, prefix) {
			n++
		}
	}
	return n
}

// 锚点 1：失败时第一个错误必须保留（这正是不压缩错误现场的意义）。
func TestTailFailurePassesEverythingThrough(t *testing.T) {
	cmd := `printf 'first-error\n'; i=0; while [ $i -lt 300 ]; do echo line-$i; i=$((i+1)); done; exit 3`
	out, code := runBash(t, wrapOut(cmd, "tail-lines", 120))

	if code != 3 {
		t.Fatalf("退出码被篡改: %d", code)
	}
	if !strings.Contains(out, "first-error") {
		t.Fatal("失败时第一个错误被丢弃")
	}
	if !strings.Contains(out, "[trops] 失败输出未压缩") {
		t.Fatal("缺少失败未压缩标记")
	}
	if got := countPrefix(out, "line-"); got != 300 {
		t.Fatalf("失败时不应截断，实际保留 %d 行", got)
	}
}

// 锚点 2：成功时只留尾部，但尾部真实、计数真实。
func TestTailSuccessKeepsTailAndCount(t *testing.T) {
	cmd := `i=0; while [ $i -lt 300 ]; do echo line-$i; i=$((i+1)); done`
	out, code := runBash(t, wrapOut(cmd, "tail-lines", 120))

	if code != 0 {
		t.Fatalf("退出码异常: %d", code)
	}
	if got := countPrefix(out, "line-"); got != 120 {
		t.Fatalf("应保留尾部 120 行，实际 %d", got)
	}
	if !strings.Contains(out, "line-299") {
		t.Fatal("最后一行必须保留")
	}
	if strings.Contains(out, "line-0\n") {
		t.Fatal("头部不应出现")
	}
	if !strings.Contains(out, "已截断：原始 300 行") {
		t.Fatal("截断标记缺失或计数错误")
	}
}

// 锚点 3：head 类截断必须保留退出码，且不因 SIGPIPE 误报失败。
func TestHeadLinesTruncatesAndPreservesExitCode(t *testing.T) {
	cmd := `i=0; while [ $i -lt 500 ]; do echo line-$i; i=$((i+1)); done; exit 7`
	out, code := runBash(t, wrapOut(cmd, "head-lines", 200))

	if code != 7 {
		t.Fatalf("退出码应为 7，实际 %d", code)
	}
	if got := countPrefix(out, "line-"); got != 200 {
		t.Fatalf("应保留前 200 行，实际 %d", got)
	}
	if !strings.Contains(out, "已截断：原始 500 行") {
		t.Fatal("截断标记缺失")
	}
}

func TestHeadBytesTruncates(t *testing.T) {
	cmd := `i=0; while [ $i -lt 2000 ]; do echo 0123456789012345678901234567890123456789; i=$((i+1)); done`
	out, code := runBash(t, wrapOut(cmd, "head-bytes", 12000))

	if code != 0 {
		t.Fatalf("退出码异常: %d", code)
	}
	if len(out) > 12000+200 {
		t.Fatalf("输出未受控: %d 字节", len(out))
	}
	if !strings.Contains(out, "已截断：超过 12000 字节") {
		t.Fatal("字节截断标记缺失")
	}
}

// 锚点 4：反捏造 —— 截断后的每一行都必须来自原文。
func TestHeadLinesNoFabrication(t *testing.T) {
	cmd := `i=0; while [ $i -lt 500 ]; do echo line-$i; i=$((i+1)); done`
	original, _ := runBash(t, cmd)
	out, _ := runBash(t, wrapOut(cmd, "head-lines", 200))

	originalLines := map[string]bool{}
	for _, l := range strings.Split(original, "\n") {
		originalLines[l] = true
	}
	for _, l := range strings.Split(out, "\n") {
		if l == "" || strings.HasPrefix(l, "[trops] ") {
			continue
		}
		if !originalLines[l] {
			t.Fatalf("出现原文中不存在的行: %q", l)
		}
	}
}
