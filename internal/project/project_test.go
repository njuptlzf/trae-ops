package project

import (
	"os"
	"testing"
)

func TestDirPrefersEnv(t *testing.T) {
	t.Setenv("TRAE_PROJECT_DIR", "/tmp/from-env")
	if got := Dir("/tmp/from-cwd"); got != "/tmp/from-env" {
		t.Fatalf("应优先使用 TRAE_PROJECT_DIR，got %s", got)
	}
}

func TestDirFallsBackToCwd(t *testing.T) {
	t.Setenv("TRAE_PROJECT_DIR", "")
	if got := Dir("/tmp/from-cwd"); got != "/tmp/from-cwd" {
		t.Fatalf("应回退到 cwd 参数，got %s", got)
	}
}

func TestDirFallsBackToProcessCwd(t *testing.T) {
	t.Setenv("TRAE_PROJECT_DIR", "")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if got := Dir(""); got != wd {
		t.Fatalf("应回退到进程 cwd，got %s want %s", got, wd)
	}
}
