// 测试数据构造工具，对应 Python 版 tests/fixtures.py。
package yaoyao

import (
	"math"
	"time"
)

// tradingDates 从 start 起生成 n 个工作日（跳过周末）。
func tradingDates(n int, start string) []string {
	d, err := time.Parse("2006-01-02", start)
	if err != nil {
		panic(err)
	}
	out := make([]string, 0, n)
	for len(out) < n {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			out = append(out, d.Format("2006-01-02"))
		}
		d = d.AddDate(0, 0, 1)
	}
	return out
}

// barsFromCloses 由收盘序列构造 K 线：open=前一日收盘，high=close+spread，low=close-spread。
func barsFromCloses(closes []float64, volumes []float64, start string, spread float64) []Bar {
	dates := tradingDates(len(closes), start)
	bars := make([]Bar, 0, len(closes))
	var prev *float64
	for i, c := range closes {
		v := 1000.0
		if volumes != nil {
			v = volumes[i]
		}
		open := c
		if prev != nil {
			open = *prev
		}
		b := Bar{
			Date: dates[i], Open: open,
			High: c + spread, Low: c - spread, Close: c,
			Volume: v, Amount: v * c, PreClose: prev,
		}
		bars = append(bars, b)
		cur := c
		prev = &cur
	}
	return bars
}

// makeProvider 构造内存数据源。
func makeProvider(bars []Bar, code string) *InMemoryProvider {
	info := SecurityInfo{Code: code, Name: "测试标的", Board: "main"}
	dates := make([]string, 0, len(bars))
	for _, b := range bars {
		dates = append(dates, b.Date)
	}
	return NewInMemoryProvider(map[string][]Bar{code: bars}, map[string]SecurityInfo{code: info}, dates)
}

// trendCloses 线性趋势收盘序列，wobble 按奇偶交替加减。
func trendCloses(n int, start, end, wobble float64) []float64 {
	denom := n - 1
	if denom < 1 {
		denom = 1
	}
	step := (end - start) / float64(denom)
	out := make([]float64, 0, n)
	for i := 0; i < n; i++ {
		c := start + step*float64(i)
		if wobble != 0 {
			if i%2 == 1 {
				c += wobble
			} else {
				c -= wobble
			}
		}
		out = append(out, math.Round(c*1000)/1000)
	}
	return out
}

// fp 把 float64 转成指针（对应“提供了该字段”）。
func fp(v float64) *float64 {
	x := v
	return &x
}

// sp 把 string 转成指针。
func sp(v string) *string {
	x := v
	return &x
}
