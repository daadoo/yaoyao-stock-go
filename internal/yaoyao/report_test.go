package yaoyao

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWriteReportCreatesDirs 保证 --output 指向尚不存在的目录时能自动创建。
func TestWriteReportCreatesDirs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "output", "nested", "report.txt")
	if err := WriteReport(nil, path); err != nil {
		t.Fatalf("WriteReport 失败: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("报告未落盘: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("报告内容为空")
	}
}

// TestWriteReportContent 校验多结果时追加汇总段。
func TestWriteReportContent(t *testing.T) {
	bars := barsFromCloses(trendCloses(80, 10, 12, 0.05), nil, "2026-01-05", 0.1)
	e := NewEngine(makeProvider(bars, "600000"), DefaultConfig(), nil, nil, "", nil)
	e.BarDumpDir = ""

	results := make([]PatternResult, 0, 2)
	for _, bar := range bars[70:72] {
		results = append(results, e.Evaluate(EvaluateRequest{StockCode: "600000", TradeDate: bar.Date}))
	}

	path := filepath.Join(t.TempDir(), "r.txt")
	if err := WriteReport(results, path); err != nil {
		t.Fatalf("WriteReport 失败: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("报告未落盘: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, results[0].TradeDate) || !strings.Contains(text, results[1].TradeDate) {
		t.Fatalf("报告缺少交易日: %s", text)
	}
}
