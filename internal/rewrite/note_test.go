package rewrite

import (
	"strings"
	"testing"
)

func TestReadTruncateNote(t *testing.T) {
	note := ReadTruncateNote("auditlog.pb.go", 85*1024, 200)
	for _, want := range []string{"auditlog.pb.go", "85 KB", "200 行", "offset/limit"} {
		if !strings.Contains(note, want) {
			t.Fatalf("提示缺少 %q: %s", want, note)
		}
	}
}
