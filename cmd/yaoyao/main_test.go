package main

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveOutputPath(t *testing.T) {
	out := filepath.Join("output", "r.txt")
	cases := []struct{ in, want string }{
		{"", ""},
		{"   ", ""},
		{"report002246_1204.txt", filepath.Join("output", "report002246_1204.txt")},
		{"  r.txt  ", out},
		{"output/r.txt", "output/r.txt"},
		{filepath.Join("reports", "r.txt"), filepath.Join("reports", "r.txt")},
		{"../r.txt", "../r.txt"},
	}
	if runtime.GOOS == "windows" {
		cases = append(cases, struct{ in, want string }{`D:\tmp\r.txt`, `D:\tmp\r.txt`})
	} else {
		cases = append(cases, struct{ in, want string }{"/tmp/r.txt", "/tmp/r.txt"})
	}
	for _, c := range cases {
		if got := resolveOutputPath(c.in); got != c.want {
			t.Fatalf("resolveOutputPath(%q) = %q，期望 %q", c.in, got, c.want)
		}
	}
}

// TestSplitArgsOutputBeforePosition 覆盖 `--output=xx 600000 2026-11-10` 这种选项在前的写法。
func TestSplitArgsOutputBeforePosition(t *testing.T) {
	flags, positions := splitArgs([]string{"--output=r.txt", "600000", "2026-11-10", "--series", "--series-bars", "10"},
		map[string]bool{"output": true, "series-bars": true})
	if len(positions) != 2 || positions[0] != "600000" || positions[1] != "2026-11-10" {
		t.Fatalf("位置参数解析错误: %v", positions)
	}
	joined := ""
	for _, f := range flags {
		joined += f + " "
	}
	if joined != "--output=r.txt --series --series-bars 10 " {
		t.Fatalf("选项解析错误: %v", flags)
	}
}
