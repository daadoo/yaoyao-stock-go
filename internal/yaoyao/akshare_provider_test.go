package yaoyao

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// newTestAkshare 构造一个不启动真实 Python 的 provider，fn 负责模拟桥接脚本的 stdout。
func newTestAkshare(fn func(args []string) (stdout string, exitErr error)) *AkshareProvider {
	return &AkshareProvider{
		opts: AkshareOptions{
			Adjust:          "forward",
			IncludeRawClose: true,
			Timeout:         time.Second,
			TradeDatesTTL:   time.Hour,
		},
		python: "fake-python",
		info:   map[string]SecurityInfo{},
		execFn: func(_ context.Context, _ time.Duration, args ...string) ([]byte, []byte, error) {
			out, err := fn(args)
			if err != nil {
				return []byte(out), []byte(err.Error()), err
			}
			return []byte(out), nil, nil
		},
	}
}

func TestAkshareGetBarsParsesAndSorts(t *testing.T) {
	const payload = `{"ok":true,"bars":[
		{"date":"2026-11-10","open":10.5,"high":11.0,"low":10.4,"close":10.8,"volume":123400,"amount":1330000,"pre_close":10.2,"close_raw":9.95},
		{"date":"2026-11-09","open":10.1,"high":10.6,"low":10.0,"close":10.2,"volume":100000,"amount":1020000,"pre_close":9.9,"close_raw":9.40}
	]}`

	var gotArgs []string
	p := newTestAkshare(func(args []string) (string, error) {
		gotArgs = args
		return payload, nil
	})

	bars, err := p.GetBars("600000.SH", "2026-11-10", 2)
	if err != nil {
		t.Fatalf("GetBars 失败: %v", err)
	}
	if len(bars) != 2 {
		t.Fatalf("应返回 2 根，实际 %d", len(bars))
	}
	// 必须按日期升序，即便上游乱序
	if bars[0].Date != "2026-11-09" || bars[1].Date != "2026-11-10" {
		t.Fatalf("日期未升序: %s, %s", bars[0].Date, bars[1].Date)
	}
	last := bars[1]
	if last.Close != 10.8 || last.Open != 10.5 || last.High != 11.0 || last.Low != 10.4 {
		t.Fatalf("OHLC 解析错误: %+v", last)
	}
	// 脚本已把「手」换算成「股」，Go 侧不得再次放大
	if last.Volume != 123400 {
		t.Fatalf("成交量不应二次换算，期望 123400，实际 %v", last.Volume)
	}
	if last.PreClose == nil || *last.PreClose != 10.2 {
		t.Fatalf("PreClose 解析错误: %v", last.PreClose)
	}
	if last.CloseRaw == nil || *last.CloseRaw != 9.95 {
		t.Fatalf("CloseRaw 解析错误: %v", last.CloseRaw)
	}

	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"kdata", "--code 600000", "--adjust forward", "--with-raw"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("调用参数缺少 %q，实际: %s", want, joined)
		}
	}
}

func TestAkshareGetBarsTail(t *testing.T) {
	rows := make([]string, 0, 5)
	for i := 5; i >= 1; i-- {
		day := time.Date(2026, 11, i, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		rows = append(rows, `{"date":"`+day+`","open":1,"high":2,"low":1,"close":1.5,"volume":1,"amount":1}`)
	}
	payload := `{"ok":true,"bars":[` + strings.Join(rows, ",") + `]}`

	p := newTestAkshare(func([]string) (string, error) { return payload, nil })
	bars, err := p.GetBars("600000", "2026-11-30", 2)
	if err != nil {
		t.Fatalf("GetBars 失败: %v", err)
	}
	if len(bars) != 2 {
		t.Fatalf("limit=2 应只返回 2 根，实际 %d", len(bars))
	}
	if bars[0].Date != "2026-11-04" || bars[1].Date != "2026-11-05" {
		t.Fatalf("应保留最近两根，实际 %s ~ %s", bars[0].Date, bars[1].Date)
	}
}

func TestAkshareRateLimitError(t *testing.T) {
	p := newTestAkshare(func([]string) (string, error) {
		return `{"ok":false,"error":"东方财富 push2 行情服务器断开了连接","kind":"rate_limit"}`, errors.New("exit status 1")
	})
	_, err := p.GetBars("600000", "2026-11-10", 10)
	if !errors.Is(err, ErrAkshareRateLimited) {
		t.Fatalf("应识别为限流错误，实际: %v", err)
	}
}

func TestAkshareMissingModuleError(t *testing.T) {
	p := newTestAkshare(func([]string) (string, error) {
		return `{"ok":false,"error":"未安装 akshare","kind":"no_module"}`, errors.New("exit status 1")
	})
	_, err := p.GetBars("600000", "2026-11-10", 10)
	if !errors.Is(err, ErrAkshareNoModule) {
		t.Fatalf("应识别为未安装 akshare，实际: %v", err)
	}
}

func TestAkshareInfoCached(t *testing.T) {
	calls := 0
	p := newTestAkshare(func(args []string) (string, error) {
		calls++
		return `{"ok":true,"info":{"code":"600000","name":"浦发银行","board":"main","is_st":false,"list_date":"1999-11-10"}}`, nil
	})

	for i := 0; i < 3; i++ {
		info, err := p.GetSecurityInfo("600000")
		if err != nil {
			t.Fatalf("GetSecurityInfo 失败: %v", err)
		}
		if info.Name != "浦发银行" || info.Board != "main" || info.IsST {
			t.Fatalf("证券信息解析错误: %+v", info)
		}
		if info.ListDate == nil || *info.ListDate != "1999-11-10" {
			t.Fatalf("上市日期解析错误: %v", info.ListDate)
		}
	}
	if calls != 1 {
		t.Fatalf("同一代码应只调用一次，实际 %d 次", calls)
	}
}

func TestAkshareInfoFallsBackOnError(t *testing.T) {
	p := newTestAkshare(func([]string) (string, error) {
		return `{"ok":false,"error":"boom","kind":"error"}`, errors.New("exit status 1")
	})
	info, err := p.GetSecurityInfo("300001")
	if err != nil {
		t.Fatalf("信息查询失败不应阻塞判定，实际返回错误: %v", err)
	}
	if info.Code != "300001" || info.Board != "gem" {
		t.Fatalf("应回退到代码+板块，实际: %+v", info)
	}
}

func TestAkshareSTNameDetected(t *testing.T) {
	p := newTestAkshare(func([]string) (string, error) {
		return `{"ok":true,"info":{"code":"000004","name":"*ST国华","board":"main","is_st":false}}`, nil
	})
	info, err := p.GetSecurityInfo("000004")
	if err != nil {
		t.Fatalf("GetSecurityInfo 失败: %v", err)
	}
	if !info.IsST {
		t.Fatalf("名称带 *ST 应标记为 ST: %+v", info)
	}
}

func TestAkshareTradeDatesCached(t *testing.T) {
	calls := 0
	p := newTestAkshare(func([]string) (string, error) {
		calls++
		return `{"ok":true,"dates":["2026-11-09","2026-11-10","2026-11-11"]}`, nil
	})
	for i := 0; i < 2; i++ {
		dates, err := p.GetTradeDates()
		if err != nil {
			t.Fatalf("GetTradeDates 失败: %v", err)
		}
		if len(dates) != 3 || dates[0] != "2026-11-09" {
			t.Fatalf("交易日解析错误: %v", dates)
		}
	}
	if calls != 1 {
		t.Fatalf("交易日历应缓存，实际调用 %d 次", calls)
	}
}

func TestAkshareAdjustNormalization(t *testing.T) {
	cases := map[string]string{
		"":         "forward",
		"forward":  "forward",
		"qfq":      "forward",
		"backward": "backward",
		"hfq":      "backward",
		"none":     "none",
		"raw":      "none",
	}
	for in, want := range cases {
		got, err := akshareAdjustName(in)
		if err != nil {
			t.Fatalf("%q 归一化失败: %v", in, err)
		}
		if got != want {
			t.Fatalf("%q 应归一化为 %q，实际 %q", in, want, got)
		}
	}
	if _, err := akshareAdjustName("split"); err == nil {
		t.Fatal("非法复权方式应报错")
	}
}

func TestAkshareBoardOf(t *testing.T) {
	cases := map[string]string{
		"600000": "main",
		"000001": "main",
		"300750": "gem",
		"301001": "gem",
		"688981": "star",
		"830799": "bse",
		"430047": "bse",
	}
	for code, want := range cases {
		if got := akshareBoardOf(code); got != want {
			t.Fatalf("%s 板块应为 %s，实际 %s", code, want, got)
		}
	}
}

func TestDecodeAkshareResponseSkipsNoise(t *testing.T) {
	raw := []byte("some python warning\n{\"ok\":true,\"dates\":[\"2026-11-10\"]}\n")
	resp, err := decodeAkshareResponse(raw)
	if err != nil {
		t.Fatalf("应跳过前置噪声: %v", err)
	}
	if !resp.OK || len(resp.Dates) != 1 {
		t.Fatalf("解析结果错误: %+v", resp)
	}
	if _, err := decodeAkshareResponse([]byte("   ")); err == nil {
		t.Fatal("空输出应报错")
	}
}
