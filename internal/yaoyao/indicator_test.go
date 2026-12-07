// 指标计算单元测试，对应 Python 版 tests/test_indicators.py。
package yaoyao

import (
	"math"
	"testing"
)

func TestSMAKnownValues(t *testing.T) {
	got := SMA([]float64{1, 2, 3, 4, 5}, 3)
	want := []float64{math.NaN(), math.NaN(), 2, 3, 4}
	if len(got) != len(want) {
		t.Fatalf("长度不符: %d vs %d", len(got), len(want))
	}
	for i := range want {
		if math.IsNaN(want[i]) {
			if !math.IsNaN(got[i]) {
				t.Fatalf("第 %d 项应为 NaN，实际 %v", i, got[i])
			}
			continue
		}
		if got[i] != want[i] {
			t.Fatalf("第 %d 项期望 %v，实际 %v", i, want[i], got[i])
		}
	}
}

func TestSMAShortHistory(t *testing.T) {
	for i, v := range SMA([]float64{1, 2}, 5) {
		if !math.IsNaN(v) {
			t.Fatalf("第 %d 项应为 NaN，实际 %v", i, v)
		}
	}
}

func series(n int, base, step float64) []float64 {
	out := make([]float64, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, base+step*float64(i))
	}
	return out
}

func TestUptrendHighRSI(t *testing.T) {
	up := series(30, 10, 0.5)
	rsi := RSIWilder(up, 6)
	last := rsi[len(rsi)-1]
	if !(last > 80) {
		t.Fatalf("上升行情 RSI 应 > 80，实际 %v", last)
	}
}

func TestDowntrendLowRSI(t *testing.T) {
	down := series(30, 20, -0.5)
	rsi := RSIWilder(down, 6)
	last := rsi[len(rsi)-1]
	if !(last < 20) {
		t.Fatalf("下跌行情 RSI 应 < 20，实际 %v", last)
	}
}

func TestUptrendDIFAboveDEA(t *testing.T) {
	up := series(40, 10, 0.3)
	dif, dea, _ := MACD(up, 12, 26, 9)
	last := len(dif) - 1
	if !Valid(dif[last]) || !Valid(dea[last]) {
		t.Fatal("DIF/DEA 末值不应为 NaN")
	}
	if !(dif[last] > dea[last]) {
		t.Fatalf("上升行情 DIF 应高于 DEA，实际 dif=%v dea=%v", dif[last], dea[last])
	}
}

func TestDowntrendDIFBelowDEA(t *testing.T) {
	down := series(40, 20, -0.3)
	dif, dea, _ := MACD(down, 12, 26, 9)
	last := len(dif) - 1
	if !(dif[last] < dea[last]) {
		t.Fatalf("下跌行情 DIF 应低于 DEA，实际 dif=%v dea=%v", dif[last], dea[last])
	}
}

func TestTrendADXAboveFlatADX(t *testing.T) {
	up := series(40, 10, 0.4)
	flat := make([]float64, 0, 40)
	for i := 0; i < 40; i++ {
		if i%2 == 1 {
			flat = append(flat, 10.05)
		} else {
			flat = append(flat, 9.95)
		}
	}
	shift := func(xs []float64, d float64) []float64 {
		out := make([]float64, 0, len(xs))
		for _, x := range xs {
			out = append(out, x+d)
		}
		return out
	}
	adxUp, _, _ := ADX(shift(up, 0.1), shift(up, -0.1), up, 14)
	adxFlat, _, _ := ADX(shift(flat, 0.1), shift(flat, -0.1), flat, 14)
	last := len(adxUp) - 1
	if !Valid(adxUp[last]) {
		t.Fatal("趋势行情 ADX 末值不应为 NaN")
	}
	if !(adxUp[last] > adxFlat[last]) {
		t.Fatalf("趋势 ADX 应高于横盘 ADX，实际 %v vs %v", adxUp[last], adxFlat[last])
	}
}

func TestUpStructureEnum(t *testing.T) {
	closes := []float64{8, 9, 12, 10, 9, 11, 14, 13, 11, 13, 16}
	bars := barsFromCloses(closes, nil, "2026-01-05", 0.3)
	points := SwingPoints(bars, 1)
	structure := DetectStructure(points)
	switch structure {
	case StructureUp, StructureDown, StructureRange:
	default:
		t.Fatalf("结构枚举非法: %s", structure)
	}
}
