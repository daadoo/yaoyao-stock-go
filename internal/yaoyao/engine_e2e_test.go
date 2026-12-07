// 引擎端到端测试，对应 Python 版 tests/test_engine_e2e.py（README 10 验收用例）。
package yaoyao

import (
	"reflect"
	"testing"
)

func newTestEngine(bars []Bar) *Engine {
	e := NewEngine(makeProvider(bars, "600000"), DefaultConfig(), nil, nil, "", nil)
	e.BarDumpDir = "" // 测试不落盘
	return e
}

func TestC6ManualEvent(t *testing.T) {
	bars := barsFromCloses(trendCloses(130, 10.0, 10.2, 0.1), nil, "2026-01-05", 0.2)
	engine := newTestEngine(bars)
	req := EvaluateRequest{
		StockCode: "600000", TradeDate: bars[len(bars)-1].Date,
		EventSide: sp("bear"), EventDegree: fp(0.8), EventNote: sp("立案调查"),
	}
	r := engine.Evaluate(req)
	if r.Pattern == nil || *r.Pattern != PatternEvent {
		t.Fatalf("期望 E，实际 %v", r.Pattern)
	}
	if r.Confidence != 0.8 {
		t.Fatalf("置信度应为 0.8，实际 %v", r.Confidence)
	}
	if !r.EventInfo.IsEvent {
		t.Fatal("event_info.is_event 应为 true")
	}
	if r.EventInfo.Source != "manual" {
		t.Fatalf("来源应为 manual，实际 %s", r.EventInfo.Source)
	}
}

func TestC8ListedTooShort(t *testing.T) {
	bars := barsFromCloses(trendCloses(40, 10.0, 11.0, 0), nil, "2026-01-05", 0.2)
	engine := newTestEngine(bars)
	r := engine.Evaluate(EvaluateRequest{StockCode: "600000", TradeDate: bars[len(bars)-1].Date})
	if r.Status != "error" {
		t.Fatalf("状态应为 error，实际 %s", r.Status)
	}
	if r.ErrorCode == nil || *r.ErrorCode != ErrListedTooShort {
		t.Fatalf("错误码应为 %s，实际 %v", ErrListedTooShort, r.ErrorCode)
	}
	if r.Pattern != nil {
		t.Fatalf("错误结果不应带 pattern，实际 %v", *r.Pattern)
	}
}

func TestC9Reproducible(t *testing.T) {
	bars := barsFromCloses(trendCloses(130, 10.0, 10.2, 0.1), nil, "2026-01-05", 0.2)
	engine := newTestEngine(bars)
	req := EvaluateRequest{StockCode: "600000", TradeDate: bars[len(bars)-1].Date}
	first := engine.Evaluate(req).ToMap()
	second := engine.Evaluate(req).ToMap()
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("同一请求两次判定结果应完全一致\nfirst=%v\nsecond=%v", first, second)
	}
}

func TestC5FlatMarketTransition(t *testing.T) {
	bars := barsFromCloses(trendCloses(130, 10.0, 10.0, 0.12), nil, "2026-01-05", 0.2)
	engine := newTestEngine(bars)
	r := engine.Evaluate(EvaluateRequest{StockCode: "600000", TradeDate: bars[len(bars)-1].Date})
	if r.Pattern == nil || *r.Pattern != PatternTransition {
		t.Fatalf("平坦市场应判 T，实际 %v", r.Pattern)
	}
}

func TestSeriesBreakoutRuns(t *testing.T) {
	platform := trendCloses(120, 10.0, 10.1, 0.1)
	closes := append(platform, 10.2, 10.3, 10.35, 10.4, 11.2)
	vols := make([]float64, 0, len(closes))
	for i := 0; i < 120; i++ {
		vols = append(vols, 800)
	}
	vols = append(vols, 900, 900, 900, 900, 3000)
	bars := barsFromCloses(closes, vols, "2026-01-05", 0.2)
	engine := newTestEngine(bars)
	series, err := engine.EvaluateSeries("600000", bars[len(bars)-2].Date, bars[len(bars)-1].Date, nil)
	if err != nil {
		t.Fatalf("序列判定出错: %v", err)
	}
	if len(series) != 2 {
		t.Fatalf("应返回 2 条结果，实际 %d", len(series))
	}
	for i, r := range series {
		if r.Status != "ok" {
			t.Fatalf("第 %d 条状态应为 ok，实际 %s (%v)", i, r.Status, r.ErrorCode)
		}
	}
	last := series[len(series)-1].ToMap()
	for _, field := range []string{"pattern", "confidence", "reason", "hits", "indicator", "meta"} {
		if _, ok := last[field]; !ok {
			t.Fatalf("输出缺少字段 %s", field)
		}
	}
}

// 目标日在交易日历里、但 K 线还没跟上：盘中是 E_DATA_NOT_READY，历史日期才是 E_SUSPENDED。
func TestSuspendedVsDataNotReady(t *testing.T) {
	bars := barsFromCloses(trendCloses(130, 10.0, 10.2, 0.1), nil, "2026-01-05", 0.2)
	last := bars[len(bars)-1].Date
	next := "2026-07-16" // 交易日历里有、但 K 线里没有

	dates := make([]string, 0, len(bars)+1)
	for _, b := range bars {
		dates = append(dates, b.Date)
	}
	dates = append(dates, next)
	provider := NewInMemoryProvider(
		map[string][]Bar{"600000": bars},
		map[string]SecurityInfo{"600000": {Code: "600000", Name: "测试标的", Board: "main"}},
		dates,
	)

	newEngine := func(today string) *Engine {
		e := NewEngine(provider, DefaultConfig(), nil, nil, "", nil)
		e.BarDumpDir = ""
		e.Today = func() string { return today }
		return e
	}

	t.Run("盘中当日数据未生成", func(t *testing.T) {
		r := newEngine(next).Evaluate(EvaluateRequest{StockCode: "600000", TradeDate: next})
		if r.ErrorCode == nil || *r.ErrorCode != ErrDataNotReady {
			t.Fatalf("应返回 %s，实际 %v (%s)", ErrDataNotReady, r.ErrorCode, r.Reason)
		}
		if *r.ErrorCode == ErrSuspended {
			t.Fatal("盘中数据未就绪不应记成停牌")
		}
	})

	t.Run("历史日期缺失即停牌", func(t *testing.T) {
		r := newEngine("2026-07-20").Evaluate(EvaluateRequest{StockCode: "600000", TradeDate: next})
		if r.ErrorCode == nil || *r.ErrorCode != ErrSuspended {
			t.Fatalf("应返回 %s，实际 %v (%s)", ErrSuspended, r.ErrorCode, r.Reason)
		}
		if last == next {
			t.Fatal("测试数据构造有误：最后一根 K 线不应等于目标日")
		}
	})
}

// 单日 CLI 每次新进程，只有 StateStore 能让 Days/Streak 续上。
func TestStateStoreContinuesAcrossEvaluates(t *testing.T) {
	bars := barsFromCloses(trendCloses(130, 10.0, 10.2, 0.1), nil, "2026-01-05", 0.2)
	engine := newTestEngine(bars)
	engine.StateStore = NewStateStore(t.TempDir())

	first := engine.Evaluate(EvaluateRequest{StockCode: "600000", TradeDate: bars[len(bars)-3].Date})
	if first.Status != "ok" {
		t.Fatalf("首日判定失败: %v %s", first.ErrorCode, first.Reason)
	}
	second := engine.Evaluate(EvaluateRequest{StockCode: "600000", TradeDate: bars[len(bars)-2].Date})
	if second.Status != "ok" {
		t.Fatalf("次日判定失败: %v %s", second.ErrorCode, second.Reason)
	}

	if first.Pattern != nil && second.Pattern != nil && *first.Pattern == *second.Pattern {
		if second.PatternDays != first.PatternDays+1 {
			t.Fatalf("同形态应累加天数：首日 %d，次日 %d", first.PatternDays, second.PatternDays)
		}
	} else if second.PatternDays != 1 {
		t.Fatalf("形态变化应重新起算，实际 %d", second.PatternDays)
	}
}

func TestStateStoreRejectsReplayOfHistory(t *testing.T) {
	bars := barsFromCloses(trendCloses(130, 10.0, 10.2, 0.1), nil, "2026-01-05", 0.2)
	engine := newTestEngine(bars)
	engine.StateStore = NewStateStore(t.TempDir())

	if r := engine.Evaluate(EvaluateRequest{StockCode: "600000", TradeDate: bars[len(bars)-2].Date}); r.Status != "ok" {
		t.Fatalf("准备状态失败: %v %s", r.ErrorCode, r.Reason)
	}
	// 回看更早的日期：不能用更晚的快照续跑，否则历史节点会被写成最新状态
	r := engine.Evaluate(EvaluateRequest{StockCode: "600000", TradeDate: bars[len(bars)-3].Date})
	if !contains(r.Meta.Warnings, "STATE_OUT_OF_ORDER") {
		t.Fatalf("缺少 STATE_OUT_OF_ORDER: %v", r.Meta.Warnings)
	}
}
