package yaoyao

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDumpBarsCSVCreatesDirAndWritesRows(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "output", "nested")
	bars := []Bar{
		{Date: "2026-11-28", Open: 10, High: 10.5, Low: 9.9, Close: 10.2, Volume: 102669612, Amount: 952382709.65, PreClose: fp(10), CloseRaw: fp(10.2)},
		{Date: "2026-11-30", Open: 10.2, High: 10.6, Low: 10.1, Close: 10.4, Volume: 135666433, Amount: 1392568652.5},
	}
	path, err := DumpBarsCSV(dir, "sh.600000", "2026-11-30", bars)
	if err != nil {
		t.Fatalf("DumpBarsCSV 失败: %v", err)
	}
	// 命名规则：<代码>_<交易日>_<yyyyMMdd-HHmmss-SSS>.csv
	name := filepath.Base(path)
	pattern := regexp.MustCompile(`^600000_2026-11-30_\d{8}-\d{6}\.\d{3}\.csv$`)
	if !pattern.MatchString(name) {
		t.Fatalf("文件名应为 代码_交易日_时间戳.csv，实际 %s", name)
	}
	if filepath.Dir(path) != dir {
		t.Fatalf("应写入指定目录: got %s want %s", filepath.Dir(path), dir)
	}

	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("打开输出文件失败: %v", err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("解析 CSV 失败: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("应有表头 + 2 行数据，实际 %d 行", len(rows))
	}
	if strings.Join(rows[0], ",") != strings.Join(BarsCSVHeader, ",") {
		t.Fatalf("表头不符: %v", rows[0])
	}
	if strings.Join(rows[1], ",") != "2026-11-28,10,10.5,9.9,10.2,102669612,952382709.65,10,10.2" {
		t.Fatalf("首行数值格式不符: %v", rows[1])
	}
	// 缺失的可空字段应为空列，而不是 0。
	if strings.Join(rows[2], ",") != "2026-11-30,10.2,10.6,10.1,10.4,135666433,1392568652.5,," {
		t.Fatalf("nil 字段未输出空列: %v", rows[2])
	}
}

func TestDumpBarsCSVFallsBackToLastBarDate(t *testing.T) {
	dir := t.TempDir()
	bars := []Bar{{Date: "2026-11-30", Open: 1, High: 1, Low: 1, Close: 1}}
	path, err := DumpBarsCSV(dir, "600000", "", bars)
	if err != nil {
		t.Fatalf("落盘失败: %v", err)
	}
	if !strings.HasPrefix(filepath.Base(path), "600000_2026-11-30_") {
		t.Fatalf("交易日为空时应回退到最后一根 K 线日期，实际 %s", filepath.Base(path))
	}
}

func TestDumpBarsCSVWritesSnapshotPerRun(t *testing.T) {
	dir := t.TempDir()
	first := []Bar{{Date: "2026-11-28", Open: 1, High: 1, Low: 1, Close: 1}}
	second := []Bar{
		{Date: "2026-11-28", Open: 1, High: 1, Low: 1, Close: 1},
		{Date: "2026-11-30", Open: 2, High: 2, Low: 2, Close: 2},
	}

	path1, err := DumpBarsCSV(dir, "600000", "2026-11-28", first)
	if err != nil {
		t.Fatalf("首次写入失败: %v", err)
	}
	path2, err := DumpBarsCSV(dir, "600000", "2026-11-30", second)
	if err != nil {
		t.Fatalf("二次写入失败: %v", err)
	}
	if path1 == path2 {
		t.Fatal("两次落盘应生成不同文件，不能覆盖")
	}

	rows1, err := readCSVFile(path1)
	if err != nil {
		t.Fatalf("读取首次文件失败: %v", err)
	}
	if len(rows1) != 1 {
		t.Fatalf("首次快照应保留原内容，实际 %d 行", len(rows1))
	}
	rows2, err := readCSVFile(path2)
	if err != nil {
		t.Fatalf("读取二次文件失败: %v", err)
	}
	if len(rows2) != 2 || rows2[1]["date"] != "2026-11-30" {
		t.Fatalf("二次快照内容不符: %v", rows2)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取目录失败: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("应留下 2 个快照，实际 %d", len(entries))
	}
}

func TestCsvProviderReadsSnapshotFile(t *testing.T) {
	dir := t.TempDir()
	bars := []Bar{
		{Date: "2026-11-28", Open: 10, High: 10.2, Low: 9.8, Close: 10, Volume: 100, Amount: 1000},
		{Date: "2026-11-30", Open: 10, High: 10.3, Low: 9.9, Close: 10.2, Volume: 120, Amount: 1200},
	}
	if _, err := DumpBarsCSV(dir, "600000", "2026-11-30", bars); err != nil {
		t.Fatalf("落盘失败: %v", err)
	}
	provider, err := NewCsvProvider(dir)
	if err != nil {
		t.Fatalf("创建 CSV 数据源失败: %v", err)
	}
	got, err := provider.GetBars("600000", "2026-11-30", 10)
	if err != nil {
		t.Fatalf("读取快照失败: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("应读到 2 根 K 线，实际 %d", len(got))
	}
	if got[1].Date != "2026-11-30" || got[1].Close != 10.2 {
		t.Fatalf("快照内容不符: %+v", got[1])
	}
}

func TestDumpBarsCSVDisabled(t *testing.T) {
	path, err := DumpBarsCSV("", "600000", "2026-11-30", []Bar{{Date: "2026-11-30"}})
	if err != nil || path != "" {
		t.Fatalf("空目录应跳过落盘: path=%q err=%v", path, err)
	}
}

func TestEvaluateWritesOutputCSV(t *testing.T) {
	bars := barsFromCloses(trendCloses(130, 10.0, 10.2, 0.1), nil, "2026-01-05", 0.2)
	engine := NewEngine(makeProvider(bars, "600000"), DefaultConfig(), nil, nil, "", nil)
	dir := t.TempDir()
	engine.BarDumpDir = dir
	tradeDate := bars[len(bars)-1].Date

	engine.Evaluate(EvaluateRequest{StockCode: "600000", TradeDate: tradeDate})

	matches, err := filepath.Glob(filepath.Join(dir, "600000_"+tradeDate+"_*.csv"))
	if err != nil {
		t.Fatalf("glob 失败: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("判定应落盘 1 个快照，实际 %d", len(matches))
	}
}
