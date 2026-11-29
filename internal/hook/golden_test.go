package hook

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "重新生成 golden 快照")

// TestGolden 是协议契约测试：真实 stdin → 真实 stdout 快照。
// 规则一改，快照 diff 会立刻暴露非预期的行为变化。
func TestGolden(t *testing.T) {
	fixtures := t.TempDir()
	writeBigFile(t, fixtures, "big.go", 2000)
	writeBigFile(t, fixtures, "app.pb.go", 2000)

	inputs, err := filepath.Glob("testdata/golden/*.in.json")
	if err != nil || len(inputs) == 0 {
		t.Fatalf("找不到 golden 输入: %v", err)
	}

	for _, in := range inputs {
		in := in
		name := strings.TrimSuffix(filepath.Base(in), ".in.json")

		t.Run(name, func(t *testing.T) {
			t.Setenv("TRAE_PROJECT_DIR", t.TempDir())
			t.Setenv("TROPS_MODE", "")
			t.Setenv("TROPS_SKIP_VERBOSE", "")

			raw, err := os.ReadFile(in)
			if err != nil {
				t.Fatal(err)
			}
			payload := strings.ReplaceAll(string(raw), "{{DIR}}", fixtures)
			payload = strings.ReplaceAll(payload, "{{BIG}}", strings.Repeat("x", 30000))

			mode := ""
			if strings.Contains(name, "observe") {
				mode = ModeObserve
			}
			got := RunMode(strings.NewReader(payload), mode)
			// 临时目录名每次不同，回填占位符保证快照稳定。
			got = []byte(strings.ReplaceAll(string(got), fixtures, "{{DIR}}"))

			golden := strings.TrimSuffix(in, ".in.json") + ".out.json"
			if *updateGolden {
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}

			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("缺少快照，先跑 go test ./internal/hook -run TestGolden -update: %v", err)
			}

			var g, w any
			if err := json.Unmarshal(got, &g); err != nil {
				t.Fatalf("输出不是合法 JSON: %v (%s)", err, got)
			}
			if err := json.Unmarshal(want, &w); err != nil {
				t.Fatalf("快照不是合法 JSON: %v", err)
			}
			if !reflect.DeepEqual(g, w) {
				t.Fatalf("决策与快照不一致\n实际: %s\n期望: %s", got, strings.TrimSpace(string(want)))
			}
		})
	}
}
