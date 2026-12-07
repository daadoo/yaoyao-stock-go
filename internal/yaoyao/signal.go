// 基础信号层（README 2.2 S1–S14），对应 Python 版 signals.py。
package yaoyao

import "math"

// SignalBundle 是信号集合。
type SignalBundle struct {
	// S1 多头排列 / S2 空头排列 / S3 均线缠绕
	BullAlign bool
	BearAlign bool
	Tangled   bool
	// S4 MA20 方向
	MA20Up   bool
	MA20Down bool
	// S5 有效突破 / S6 有效破位
	Breakout  bool
	Breakdown bool
	// S7 ADX 趋势有效 / S8 趋势衰减
	ADXTrend bool
	ADXDecay bool
	// S9 MACD 金叉 / 死叉
	MACDGolden bool
	MACDDead   bool
	// S10 量能放大 / 缩量
	VolExpand bool
	VolShrink bool
	// S11 RSI6 超买 / 超卖
	RSIOverbought bool
	RSIOversold   bool
	// S12 乖离极端
	BIASExtremeUp   bool
	BIASExtremeDown bool
	// S13 背离
	BottomDivergence bool
	TopDivergence    bool
	// S14 结构
	Structure string

	Close    float64
	MA20     *float64
	RSI6     *float64
	ADX      *float64
	VolRatio *float64
	MACDHist *float64

	MACDHistExpanding bool
	MACDHistNarrowing bool
	RSIRising3d       bool
	RSIFalling3d      bool
	MA5CrossMA20Up    bool

	Resistance *float64
	Support    *float64

	AmplitudeUpperHalf bool
}

func maAt(pack IndicatorPack, period, idx int) float64 {
	series, ok := pack.MA[period]
	if !ok || idx < 0 || idx >= len(series) {
		return nan
	}
	return series[idx]
}

// seriesAt 取某周期的均线序列；缺失时返回 nil（crossedNear 会安全跳过）。
func seriesAt(pack IndicatorPack, period int) []float64 {
	if series, ok := pack.MA[period]; ok {
		return series
	}
	return nil
}

// crossedNear 近 window 日（含当日）fast 上穿(up=true)/下穿 slow。
func crossedNear(fast, slow []float64, window int, up bool) bool {
	n := len(fast)
	if n < 2 {
		return false
	}
	start := n - window
	if start < 1 {
		start = 1
	}
	for i := start; i < n; i++ {
		a0, b0, a1, b1 := fast[i-1], slow[i-1], fast[i], slow[i]
		if !Valid(a0) || !Valid(b0) || !Valid(a1) || !Valid(b1) {
			continue
		}
		if up {
			if a0 <= b0 && a1 > b1 {
				return true
			}
		} else {
			if a0 >= b0 && a1 < b1 {
				return true
			}
		}
	}
	return false
}

// histStreak expand: 柱连续 3 日同向放大；narrow: 绝对值连续 2 日收窄。
func histStreak(hist []float64, direction string) bool {
	vals := make([]float64, 0, len(hist))
	for _, h := range hist {
		if Valid(h) {
			vals = append(vals, h)
		}
	}
	if len(vals) < 3 {
		return false
	}
	last3 := vals[len(vals)-3:]
	if direction == "expand" {
		return last3[0] < last3[1] && last3[1] < last3[2] && last3[2] > 0
	}
	last2 := vals[len(vals)-2:]
	return math.Abs(last2[0]) > math.Abs(last2[1])
}

// BuildSignals 计算 T 日信号包。
func BuildSignals(pack IndicatorPack, cfg Config) SignalBundle {
	bars := pack.Bars
	n := len(bars)
	t := n - 1
	b := bars[t]
	sig := SignalBundle{}

	ma5 := maAt(pack, 5, t)
	ma10 := maAt(pack, 10, t)
	ma20 := maAt(pack, 20, t)
	ma20p := OptFloat(ma20)
	sig.MA20 = ma20p
	sig.Close = b.Close
	sig.RSI6 = OptFloat(Latest(pack.RSI6))
	sig.ADX = OptFloat(Latest(pack.ADX))
	sig.VolRatio = OptFloat(Latest(pack.VolRatio))
	sig.MACDHist = OptFloat(Latest(pack.HIST))
	sig.Structure = pack.Structure

	// S1 / S2 / S3
	if Valid(ma5) && Valid(ma10) && Valid(ma20) {
		sig.BullAlign = ma5 > ma10 && ma10 > ma20
		sig.BearAlign = ma5 < ma10 && ma10 < ma20
		spread := math.Max(ma5, math.Max(ma10, ma20)) - math.Min(ma5, math.Min(ma10, ma20))
		sig.Tangled = ma20 != 0 && spread/ma20 < 0.01
	}

	// S4 MA20 方向（T 与 T-5 比较）
	if t >= 5 && Valid(ma20) {
		prev := maAt(pack, 20, t-5)
		if Valid(prev) {
			sig.MA20Up = ma20 > prev
			sig.MA20Down = ma20 < prev
		}
	}

	// 关键位：lookback 窗口内极值；剔除当日自身对前高/前低的污染
	lb := cfg.Breakout.Lookback
	start := t - lb
	if start < 0 {
		start = 0
	}
	window := bars[start : t+1]
	maxH, minL := window[0].High, window[0].Low
	for _, x := range window {
		if x.High > maxH {
			maxH = x.High
		}
		if x.Low < minL {
			minL = x.Low
		}
	}
	prior := bars[start:t]
	if len(prior) > 0 {
		maxH, minL = prior[0].High, prior[0].Low
		for _, x := range prior {
			if x.High > maxH {
				maxH = x.High
			}
			if x.Low < minL {
				minL = x.Low
			}
		}
	}
	resistance, support := maxH, minL
	sig.Resistance = &resistance
	sig.Support = &support

	amplitude := b.High - b.Low
	sig.AmplitudeUpperHalf = amplitude > 0 && b.Close >= (b.High+b.Low)/2

	// S5 / S6
	if sig.Resistance != nil && sig.VolRatio != nil {
		sig.Breakout = b.Close > *sig.Resistance*(1+cfg.Breakout.Pct) &&
			*sig.VolRatio >= cfg.Volume.Expand &&
			sig.AmplitudeUpperHalf
	}
	if sig.Support != nil && sig.VolRatio != nil {
		sig.Breakdown = b.Close < *sig.Support*(1-cfg.Breakout.Pct) &&
			*sig.VolRatio >= cfg.Volume.Expand &&
			!sig.AmplitudeUpperHalf
	}

	// S7 / S8
	if sig.ADX != nil {
		sig.ADXTrend = *sig.ADX >= cfg.ADX.Trend
		var adx5 float64 = nan
		if t >= 5 {
			adx5 = pack.ADX[t-5]
		}
		if Valid(adx5) && adx5 > 0 {
			sig.ADXDecay = (adx5-*sig.ADX)/adx5 >= cfg.ADX.DecayPct
		}
		if *sig.ADX < 20 && t >= 5 {
			plus, minus := pack.PlusDI[t], pack.MinusDI[t]
			prevPlus, prevMinus := pack.PlusDI[t-5], pack.MinusDI[t-5]
			if Valid(plus) && Valid(minus) && Valid(prevPlus) && Valid(prevMinus) && prevPlus != 0 && prevMinus != 0 {
				if math.Abs(plus-minus) < math.Abs(prevPlus-prevMinus) {
					sig.ADXDecay = true
				}
			}
		}
	}

	// S9
	sig.MACDGolden = crossedNear(pack.DIF, pack.DEA, cfg.MACD.CrossWindow, true)
	sig.MACDDead = crossedNear(pack.DIF, pack.DEA, cfg.MACD.CrossWindow, false)
	sig.MA5CrossMA20Up = crossedNear(seriesAt(pack, 5), seriesAt(pack, 20), cfg.MACD.CrossWindow, true)

	// S10
	if sig.VolRatio != nil {
		sig.VolExpand = *sig.VolRatio >= cfg.Volume.Expand
		sig.VolShrink = *sig.VolRatio <= cfg.Volume.Shrink
	}

	// S11
	if sig.RSI6 != nil {
		sig.RSIOverbought = *sig.RSI6 >= cfg.RSI.Overbought
		sig.RSIOversold = *sig.RSI6 <= cfg.RSI.Oversold
	}

	// S12
	if biasSeries, ok := pack.Bias[6]; ok && t < len(biasSeries) {
		if bias6 := biasSeries[t]; Valid(bias6) {
			sig.BIASExtremeUp = bias6 >= cfg.BIAS.Extreme
			sig.BIASExtremeDown = bias6 <= -cfg.BIAS.Extreme
		}
	}

	// S13 背离（简化：窗口内价格新低/新高，RSI 反向）
	if t >= 3 && sig.RSI6 != nil {
		rsiPrev := nan
		if t-3 < len(pack.RSI6) {
			rsiPrev = pack.RSI6[t-3]
		}
		if Valid(rsiPrev) {
			sig.RSIRising3d = *sig.RSI6 > rsiPrev+5
			sig.RSIFalling3d = *sig.RSI6 < rsiPrev-5
			recentLow, recentHigh := window[0].Low, window[0].High
			for _, x := range window {
				if x.Low < recentLow {
					recentLow = x.Low
				}
				if x.High > recentHigh {
					recentHigh = x.High
				}
			}
			if b.Low <= recentLow && *sig.RSI6 > rsiPrev {
				sig.BottomDivergence = true
			}
			if b.High >= recentHigh && *sig.RSI6 < rsiPrev {
				sig.TopDivergence = true
			}
		}
	}

	// MACD 柱形态
	sig.MACDHistExpanding = histStreak(pack.HIST, "expand")
	sig.MACDHistNarrowing = histStreak(pack.HIST, "narrow")

	return sig
}
