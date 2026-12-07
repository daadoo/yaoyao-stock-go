package baostock

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveServer 连接真实服务器做端到端冒烟，默认跳过。
//
// 运行方式：
//
//	$env:BAOSTOCK_LIVE="1"; go test ./internal/baostock -run TestLiveServer -v
func TestLiveServer(t *testing.T) {
	if os.Getenv("BAOSTOCK_LIVE") == "" {
		t.Skip("设置 BAOSTOCK_LIVE=1 才运行真实服务器测试")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	client := NewClient(WithTimeout(20 * time.Second))
	if err := client.Login(ctx); err != nil {
		t.Fatalf("登录真实服务器失败: %v", err)
	}
	t.Logf("登录成功，user_id=%s", client.UserID())
	defer func() {
		if err := client.Logout(context.Background()); err != nil {
			t.Logf("登出失败（不影响结论）: %v", err)
		}
	}()

	result, err := client.QueryHistoryKDataPlus(ctx, KDataRequest{
		Code:       "sh.600000",
		Fields:     SplitFields("date,code,open,high,low,close,preclose,volume,amount,adjustflag,tradestatus,isST"),
		StartDate:  "2026-09-01",
		EndDate:    "2026-11-30",
		AdjustFlag: AdjustForward,
	})
	if err != nil {
		t.Fatalf("查询 K 线失败: %v", err)
	}
	if !result.OK() {
		t.Fatalf("查询 K 线业务错误: %v", result.AsError())
	}
	if len(result.Fields) != 12 {
		t.Fatalf("列数应为 12，实际 %d: %v", len(result.Fields), result.Fields)
	}
	rows, err := result.GetAll()
	if err != nil {
		t.Fatalf("读取 K 线数据失败: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("真实服务器未返回 K 线数据")
	}
	t.Logf("K 线 %d 行，首行 %v，末行 %v", len(rows), rows[0], rows[len(rows)-1])

	dates, err := client.QueryTradeDates(ctx, "2015-01-01", time.Now().Format("2006-01-02"))
	if err != nil {
		t.Fatalf("查询交易日失败: %v", err)
	}
	dateRows, err := dates.GetAll()
	if err != nil {
		t.Fatalf("读取交易日失败: %v", err)
	}
	if len(dateRows) < 200 {
		t.Fatalf("交易日数据过少：%d 行，可能分页失效", len(dateRows))
	}
	t.Logf("交易日共 %d 行，末行 %v", len(dateRows), dateRows[len(dateRows)-1])

	basic, err := client.QueryStockBasic(ctx, "sh.600000", "")
	if err != nil {
		t.Fatalf("查询证券资料失败: %v", err)
	}
	basicRows, err := basic.GetAll()
	if err != nil {
		t.Fatalf("读取证券资料失败: %v", err)
	}
	if len(basicRows) == 0 {
		t.Fatal("证券资料为空")
	}
	t.Logf("证券资料: %v（列 %v）", basicRows[0], basic.Fields)
}
