package bench

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunProducesReport(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("需要 bash")
	}

	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	if err := os.WriteFile("big.txt", []byte(strings.Repeat("row-0123456789-abcdefghijklmnopqrstuvwxyz\n", 2000)), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	Run(&buf)
	out := buf.String()

	for _, want := range []string{"任务", "合计：", "结论：", "read 大文件", "cat 大文件"} {
		if !strings.Contains(out, want) {
			t.Fatalf("报告缺少 %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "结论：净收益不为正") {
		t.Fatalf("基准不应为负收益:\n%s", out)
	}
}

func TestLargestFilesSkipsNoiseDirs(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	blob := strings.Repeat("x", 200<<10)
	for _, p := range []string{"a.txt", "bin/huge.bin", ".trae/huge.bin", "sub/b.txt"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(blob), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got := largestFiles(5, 64<<10)
	for _, p := range got {
		if strings.HasPrefix(p, "bin/") || strings.HasPrefix(p, ".trae/") {
			t.Fatalf("不应把噪音目录计入: %v", got)
		}
	}
	if len(got) != 2 {
		t.Fatalf("应只返回 2 个正常大文件，实际 %v", got)
	}
}

func TestSyntheticLargeFile(t *testing.T) {
	p, err := syntheticLargeFile()
	if err != nil {
		t.Skipf("临时目录不可写: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(p) })

	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() <= 64<<10 {
		t.Fatalf("合成文件应超过 64KB，实际 %d", fi.Size())
	}
}
