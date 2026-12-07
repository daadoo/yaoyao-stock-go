package yaoyao

import "testing"

// countingProvider 统计各接口被调用的次数，用于锁定「序列判定只取一次数」的契约。
type countingProvider struct {
	DataProvider
	bars, info, dates int
}

func (c *countingProvider) GetBars(code, endDate string, limit int) ([]Bar, error) {
	c.bars++
	return c.DataProvider.GetBars(code, endDate, limit)
}

func (c *countingProvider) GetSecurityInfo(code string) (SecurityInfo, error) {
	c.info++
	return c.DataProvider.GetSecurityInfo(code)
}

func (c *countingProvider) GetTradeDates() ([]string, error) {
	c.dates++
	return c.DataProvider.GetTradeDates()
}

// TestEvaluateSeriesFetchesOnce 保证序列判定全程只向数据源请求一次日线。
// 逐日重查会把在线源打崩（BaoStock 连发十余次即开始不回包），历史数据也不会因此改变。
func TestEvaluateSeriesFetchesOnce(t *testing.T) {
	bars := barsFromCloses(trendCloses(80, 10, 12, 0.05), nil, "2026-01-05", 0.1)
	cp := &countingProvider{DataProvider: makeProvider(bars, "600000")}

	e := NewEngine(cp, DefaultConfig(), nil, nil, "", nil)
	start, end := bars[60].Date, bars[79].Date

	results, err := e.EvaluateSeries("600000", start, end, nil)
	if err != nil {
		t.Fatalf("序列判定失败: %v", err)
	}
	if len(results) != 20 {
		t.Fatalf("应产出 20 条结果，实际 %d", len(results))
	}
	if cp.bars != 1 {
		t.Fatalf("日线应只请求 1 次，实际 %d 次", cp.bars)
	}
	if cp.info != 1 {
		t.Fatalf("证券信息应只请求 1 次，实际 %d 次", cp.info)
	}
	if cp.dates != 1 {
		t.Fatalf("交易日历应只请求 1 次，实际 %d 次", cp.dates)
	}

	// 序列结果必须按日期升序且逐日推进
	for i := 1; i < len(results); i++ {
		if results[i-1].TradeDate >= results[i].TradeDate {
			t.Fatalf("结果未按日期升序: %s >= %s", results[i-1].TradeDate, results[i].TradeDate)
		}
	}
	if results[0].TradeDate != start || results[len(results)-1].TradeDate != end {
		t.Fatalf("首尾日期不符: %s ~ %s", results[0].TradeDate, results[len(results)-1].TradeDate)
	}
}

// TestTradingSpan 校验取数长度的估算：优先用日历，日历缺失时按自然日兜底。
func TestTradingSpan(t *testing.T) {
	dates := []string{"2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06"}
	if got := tradingSpan(dates, "2026-11-02", "2026-11-06"); got != 5 {
		t.Fatalf("应数出 5 个交易日，实际 %d", got)
	}
	if got := tradingSpan(nil, "2026-11-02", "2026-11-13"); got < 5 || got > 15 {
		t.Fatalf("自然日兜底结果异常: %d", got)
	}
	if got := tradingSpan(nil, "2026-11-13", "2026-11-02"); got != 0 {
		t.Fatalf("倒序区间应返回 0，实际 %d", got)
	}
}
