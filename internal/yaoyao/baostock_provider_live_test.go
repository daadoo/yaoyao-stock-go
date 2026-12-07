package yaoyao

import (
	"os"
	"strings"
	"testing"
)

// TestLiveBaostockProvider 用真实服务器验证 Provider 全链路，默认跳过。
//
//	$env:BAOSTOCK_LIVE="1"; go test ./internal/yaoyao -run TestLiveBaostockProvider -v
func TestLiveBaostockProvider(t *testing.T) {
	if os.Getenv("BAOSTOCK_LIVE") == "" {
		t.Skip("设置 BAOSTOCK_LIVE=1 才运行真实服务器测试")
	}

	provider := NewBaostockProvider(DefaultBaostockOptions())
	defer func() { _ = provider.Close() }()

	bars, err := provider.GetBars("600000", "2026-11-30", 250)
	if err != nil {
		t.Fatalf("GetBars 失败: %v", err)
	}
	if len(bars) != 250 {
		t.Fatalf("应有 250 根 K 线，实际 %d", len(bars))
	}
	if bars[len(bars)-1].Date != "2026-11-30" {
		t.Fatalf("末根日期应为 2026-11-30，实际 %s", bars[len(bars)-1].Date)
	}
	for i := 1; i < len(bars); i++ {
		if bars[i-1].Date >= bars[i].Date {
			t.Fatalf("K 线未按日期升序: %s >= %s", bars[i-1].Date, bars[i].Date)
		}
	}
	if bars[len(bars)-1].PreClose == nil {
		t.Fatal("真实数据应带 preclose")
	}

	info, err := provider.GetSecurityInfo("sh.600000")
	if err != nil {
		t.Fatalf("GetSecurityInfo 失败: %v", err)
	}
	if info.Name != "浦发银行" || info.Board != "main" || info.IsST {
		t.Fatalf("证券资料不正确: %+v", info)
	}
	if info.ListDate == nil || *info.ListDate != "1999-11-10" {
		t.Fatalf("上市日期不正确: %+v", info)
	}

	dates, err := provider.GetTradeDates()
	if err != nil {
		t.Fatalf("GetTradeDates 失败: %v", err)
	}
	found := false
	for _, date := range dates {
		if date == "2026-11-30" {
			found = true
		}
		if date == "2026-11-28" || date == "2026-11-29" {
			t.Fatalf("交易日历包含周末: %v", date)
		}
		if len(date) != 10 || !strings.Contains(date, "-") {
			t.Fatalf("日期格式异常: %q", date)
		}
	}
	if !found {
		t.Fatal("交易日历缺少 2026-11-30")
	}

	engine := NewEngine(provider, DefaultConfig(), nil, nil, "live-baostock", nil)
	engine.BarDumpDir = "" // live 测试不落盘
	result := engine.Evaluate(EvaluateRequest{StockCode: "600000", TradeDate: "2026-11-10"})
	if result.Status != "ok" {
		t.Fatalf("引擎判定失败: status=%s code=%v reason=%s", result.Status, result.ErrorCode, result.Reason)
	}
	if result.Meta.DataSnapshotID != "live-baostock" {
		t.Fatalf("结果元信息快照号不正确: %q", result.Meta.DataSnapshotID)
	}
	t.Logf("引擎输出：形态=%v 状态=%v 置信度=%.2f 命中=%v", result.Pattern, result.PatternState, result.Confidence, result.Hits)
}
