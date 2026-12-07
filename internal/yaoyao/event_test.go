// E 模块（事件）测试，对应 Python 版 tests/test_events.py（验收 C6）。
package yaoyao

import "testing"

func eventDates(bars []Bar) []string {
	out := make([]string, 0, len(bars))
	for _, b := range bars {
		out = append(out, b.Date)
	}
	return out
}

func TestManualTakesPriority(t *testing.T) {
	bars := barsFromCloses([]float64{10.0, 10.1, 10.2}, nil, "2026-01-05", 0.2)
	ev := DetectEvent(sp("bear"), fp(0.8), sp("立案调查"), bars, ComputePack(bars, DefaultConfig()),
		SecurityInfo{Code: "600000", Board: "main"}, DefaultConfig(), eventDates(bars), nil)
	if !ev.IsEvent {
		t.Fatal("人工事件应生效")
	}
	if ev.Source != "manual" {
		t.Fatalf("来源应为 manual，实际 %s", ev.Source)
	}
	if ev.Side != SideBear {
		t.Fatalf("方向应为 bear，实际 %s", ev.Side)
	}
	if ev.Degree != 0.8 {
		t.Fatalf("影响度应为 0.8，实际 %v", ev.Degree)
	}
	if ev.ExpireDate == "" {
		t.Fatal("应有生效窗口 expire_date")
	}
}

func TestNeutralManualNotEvent(t *testing.T) {
	bars := barsFromCloses([]float64{10.0, 10.1, 10.2}, nil, "2026-01-05", 0.2)
	ev := DetectEvent(sp("neutral"), fp(0), nil, bars, ComputePack(bars, DefaultConfig()),
		SecurityInfo{Code: "600000", Board: "main"}, DefaultConfig(), eventDates(bars), nil)
	if ev.IsEvent {
		t.Fatal("neutral / degree=0 不应判定为事件")
	}
}

func TestLimitDownDetected(t *testing.T) {
	bars := barsFromCloses([]float64{10.0, 10.0, 9.0}, []float64{1000, 1000, 3000}, "2026-01-05", 0.2)
	ev := DetectEvent(nil, nil, nil, bars, ComputePack(bars, DefaultConfig()),
		SecurityInfo{Code: "600000", Board: "main"}, DefaultConfig(), eventDates(bars), nil)
	if !ev.IsEvent {
		t.Fatal("主板 -10% 跌停应识别为事件")
	}
	if ev.Side != SideBear {
		t.Fatalf("方向应为 bear，实际 %s", ev.Side)
	}
	if ev.Degree < 0.7 {
		t.Fatalf("影响度应 >= 0.7，实际 %v", ev.Degree)
	}
}

func TestCalmMarketNoEvent(t *testing.T) {
	bars := barsFromCloses([]float64{10.0, 10.1, 10.05, 10.12}, []float64{1000, 1000, 1000, 1000}, "2026-01-05", 0.2)
	ev := DetectEvent(nil, nil, nil, bars, ComputePack(bars, DefaultConfig()),
		SecurityInfo{Code: "600000", Board: "main"}, DefaultConfig(), eventDates(bars), nil)
	if ev.IsEvent {
		t.Fatal("平静市场不应识别为事件")
	}
}

func TestActiveWithinWindow(t *testing.T) {
	ev := EventInfo{IsEvent: true, ExpireDate: "2026-01-10"}
	if !EventActive(ev, "2026-01-08") {
		t.Fatal("窗口内应有效")
	}
	if EventActive(ev, "2026-01-11") {
		t.Fatal("窗口外应失效")
	}
}
