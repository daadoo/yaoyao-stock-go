// 技术指标计算层（README 4.3），对应 Python 版 indicators.py。
// 全部基于 ≤ T 日的前复权收盘/成交量自行计算，不依赖第三方指标字段。
package yaoyao

import "math"

// NaN 用作“该位置指标不可用”的哨兵值（对应 Python 的 None）。
var nan = math.NaN()

// Valid 判断指标值可用。
func Valid(v float64) bool { return !math.IsNaN(v) }

// OptFloat 把 NaN 哨兵转成输出用的 nil。
func OptFloat(v float64) *float64 {
	if !Valid(v) {
		return nil
	}
	x := v
	return &x
}

// SMA 简单移动平均；不足周期处为 NaN。
func SMA(values []float64, period int) []float64 {
	out := make([]float64, 0, len(values))
	if period <= 0 {
		for range values {
			out = append(out, nan)
		}
		return out
	}
	sum := 0.0
	for i, v := range values {
		sum += v
		if i >= period {
			sum -= values[i-period]
		}
		if i >= period-1 {
			out = append(out, sum/float64(period))
		} else {
			out = append(out, nan)
		}
	}
	return out
}

// EMA 指数移动平均。种子与 Python 实现一致：前 period-1 个值求和后除以 period。
func EMA(values []float64, period int) []float64 {
	out := make([]float64, 0, len(values))
	if period <= 0 || len(values) == 0 {
		for range values {
			out = append(out, nan)
		}
		return out
	}
	alpha := 2.0 / (float64(period) + 1.0)
	prev := 0.0
	seedSum := 0.0
	for i, v := range values {
		if i < period-1 {
			seedSum += v
			out = append(out, nan)
			continue
		}
		if i == period-1 {
			prev = seedSum / float64(period)
		} else {
			prev = alpha*v + (1-alpha)*prev
		}
		out = append(out, prev)
	}
	return out
}

// RSIWilder Wilder RSI；不足 period 处为 NaN。
func RSIWilder(closes []float64, period int) []float64 {
	out := make([]float64, len(closes))
	for i := range out {
		out[i] = nan
	}
	if len(closes) <= period {
		return out
	}
	gains := make([]float64, 0, len(closes)-1)
	losses := make([]float64, 0, len(closes)-1)
	for i := 1; i < len(closes); i++ {
		diff := closes[i] - closes[i-1]
		gains = append(gains, math.Max(diff, 0))
		losses = append(losses, math.Max(-diff, 0))
	}
	sum := func(xs []float64) float64 {
		s := 0.0
		for _, v := range xs {
			s += v
		}
		return s
	}
	avgGain := sum(gains[:period]) / float64(period)
	avgLoss := sum(losses[:period]) / float64(period)
	rsi := func(g, l float64) float64 {
		if l == 0 {
			return 100.0
		}
		rs := g / l
		return 100.0 - 100.0/(1.0+rs)
	}
	out[period] = rsi(avgGain, avgLoss)
	for i := period; i < len(gains); i++ {
		avgGain = (avgGain*float64(period-1) + gains[i]) / float64(period)
		avgLoss = (avgLoss*float64(period-1) + losses[i]) / float64(period)
		out[i+1] = rsi(avgGain, avgLoss)
	}
	return out
}

// MACD 返回 (DIF, DEA, HIST)。
func MACD(closes []float64, fast, slow, signal int) (dif, dea, hist []float64) {
	emaFast := EMA(closes, fast)
	emaSlow := EMA(closes, slow)
	dif = make([]float64, len(closes))
	for i := range closes {
		if Valid(emaFast[i]) && Valid(emaSlow[i]) {
			dif[i] = emaFast[i] - emaSlow[i]
		} else {
			dif[i] = nan
		}
	}
	difValid := make([]float64, len(dif))
	for i, d := range dif {
		if Valid(d) {
			difValid[i] = d
		} else {
			difValid[i] = 0.0
		}
	}
	deaRaw := EMA(difValid, signal)
	dea = make([]float64, len(closes))
	for i, d := range deaRaw {
		if Valid(dif[i]) {
			dea[i] = d
		} else {
			dea[i] = nan
		}
	}
	hist = make([]float64, len(closes))
	for i := range closes {
		if Valid(dif[i]) && Valid(dea[i]) {
			hist[i] = 2.0 * (dif[i] - dea[i])
		} else {
			hist[i] = nan
		}
	}
	return dif, dea, hist
}

// ADX 返回 (ADX, +DI, -DI)，Wilder 平滑。
func ADX(highs, lows, closes []float64, period int) (adxOut, plusDI, minusDI []float64) {
	n := len(closes)
	adxOut = make([]float64, n)
	plusDI = make([]float64, n)
	minusDI = make([]float64, n)
	for i := 0; i < n; i++ {
		adxOut[i], plusDI[i], minusDI[i] = nan, nan, nan
	}
	if n <= period+1 {
		return adxOut, plusDI, minusDI
	}
	tr := make([]float64, 0, n-1)
	plusDM := make([]float64, 0, n-1)
	minusDM := make([]float64, 0, n-1)
	for i := 1; i < n; i++ {
		h, l, pc := highs[i], lows[i], closes[i-1]
		tr = append(tr, math.Max(h-l, math.Max(math.Abs(h-pc), math.Abs(l-pc))))
		up := h - highs[i-1]
		down := lows[i-1] - l
		if up > down && up > 0 {
			plusDM = append(plusDM, up)
		} else {
			plusDM = append(plusDM, 0.0)
		}
		if down > up && down > 0 {
			minusDM = append(minusDM, down)
		} else {
			minusDM = append(minusDM, 0.0)
		}
	}
	seed := func(seq []float64, p int) float64 {
		s := 0.0
		for i := 0; i < p; i++ {
			s += seq[i]
		}
		return s / float64(p)
	}
	atr := seed(tr, period)
	pdm := seed(plusDM, period)
	mdm := seed(minusDM, period)
	dx := make([]float64, 0, len(tr))
	for i := period - 1; i < len(tr); i++ {
		if i > period-1 {
			atr = (atr*float64(period-1) + tr[i]) / float64(period)
			pdm = (pdm*float64(period-1) + plusDM[i]) / float64(period)
			mdm = (mdm*float64(period-1) + minusDM[i]) / float64(period)
		}
		diP, diM := 0.0, 0.0
		if atr != 0 {
			diP = 100.0 * pdm / atr
		}
		if atr != 0 {
			diM = 100.0 * mdm / atr
		}
		plusDI[i+1] = diP
		minusDI[i+1] = diM
		denom := diP + diM
		v := 0.0
		if denom != 0 {
			v = 100.0 * math.Abs(diP-diM) / denom
		}
		dx = append(dx, v)
	}
	if len(dx) >= period {
		adxVal := 0.0
		for i := 0; i < period; i++ {
			adxVal += dx[i]
		}
		adxVal /= float64(period)
		adxOut[period+period-1] = adxVal
		for i := period; i < len(dx); i++ {
			adxVal = (adxVal*float64(period-1) + dx[i]) / float64(period)
			adxOut[i+period] = adxVal
		}
	}
	return adxOut, plusDI, minusDI
}

// Bias 乖离率。
func Bias(closes, ma []float64) []float64 {
	out := make([]float64, 0, len(closes))
	for i, c := range closes {
		m := ma[i]
		if Valid(m) && m != 0 {
			out = append(out, (c-m)/m*100.0)
		} else {
			out = append(out, nan)
		}
	}
	return out
}

// VolumeRatio 量比。
func VolumeRatio(volumes []float64, window int) []float64 {
	maVol := SMA(volumes, window)
	out := make([]float64, 0, len(volumes))
	for i, v := range volumes {
		base := maVol[i]
		if Valid(base) && base != 0 {
			out = append(out, v/base)
		} else {
			out = append(out, nan)
		}
	}
	return out
}

// SwingPoint 是摆动点。
type SwingPoint struct {
	Idx       int
	Kind      string // high / low
	Price     float64
	Confirmed bool
}

// SwingPoints 前后各 k 日极值确认的摆动点；末 k 日未确认。
func SwingPoints(bars []Bar, k int) []SwingPoint {
	points := make([]SwingPoint, 0)
	n := len(bars)
	if n < 2*k+1 {
		return points
	}
	for i := k; i < n-k; i++ {
		maxH, minL := bars[i-k].High, bars[i-k].Low
		for j := i - k; j <= i+k; j++ {
			if bars[j].High > maxH {
				maxH = bars[j].High
			}
			if bars[j].Low < minL {
				minL = bars[j].Low
			}
		}
		if bars[i].High == maxH {
			points = append(points, SwingPoint{Idx: i, Kind: "high", Price: bars[i].High, Confirmed: i+k <= n-1})
		} else if bars[i].Low == minL {
			points = append(points, SwingPoint{Idx: i, Kind: "low", Price: bars[i].Low, Confirmed: i+k <= n-1})
		}
	}
	return points
}

// DetectStructure 由最近两个已确认摆动高/低判定结构。
func DetectStructure(points []SwingPoint) string {
	var highs, lows []SwingPoint
	for _, p := range points {
		if !p.Confirmed {
			continue
		}
		switch p.Kind {
		case "high":
			highs = append(highs, p)
		case "low":
			lows = append(lows, p)
		}
	}
	if len(highs) >= 2 && len(lows) >= 2 {
		hh := highs[len(highs)-1].Price > highs[len(highs)-2].Price
		hl := lows[len(lows)-1].Price > lows[len(lows)-2].Price
		lh := highs[len(highs)-1].Price < highs[len(highs)-2].Price
		ll := lows[len(lows)-1].Price < lows[len(lows)-2].Price
		if hh && hl {
			return StructureUp
		}
		if lh && ll {
			return StructureDown
		}
	}
	return StructureRange
}

// Latest 返回序列中最后一个可用值；全不可用返回 NaN。
func Latest(values []float64) float64 {
	for i := len(values) - 1; i >= 0; i-- {
		if Valid(values[i]) {
			return values[i]
		}
	}
	return nan
}

// IndicatorPack 是单日判定所需的全部中间量。
type IndicatorPack struct {
	Bars      []Bar
	Closes    []float64
	Highs     []float64
	Lows      []float64
	Volumes   []float64
	MA        map[int][]float64
	RSI6      []float64
	DIF       []float64
	DEA       []float64
	HIST      []float64
	ADX       []float64
	PlusDI    []float64
	MinusDI   []float64
	Bias      map[int][]float64
	VolRatio  []float64
	Swings    []SwingPoint
	Structure string
}

// ComputePack 计算指标包（对应 compute_pack）。
func ComputePack(bars []Bar, cfg Config) IndicatorPack {
	//将每天的开高低收分别放到各自数组中
	closes := make([]float64, len(bars))
	highs := make([]float64, len(bars))
	lows := make([]float64, len(bars))
	volumes := make([]float64, len(bars))
	for i, b := range bars {
		closes[i], highs[i], lows[i], volumes[i] = b.Close, b.High, b.Low, b.Volume
	}

	//根据不同周期均线需求，分配对应的存储空间。ma中均线是按输入交易日从后向前存储的
	ma := make(map[int][]float64, len(cfg.MA.Periods))
	for _, p := range cfg.MA.Periods { // 这里计算5、10、20、60日均线、
		ma[p] = SMA(closes, p) //简单移动平均
	}

	rsi6 := RSIWilder(closes, cfg.RSI.Period)                                     //目前此处计算的是RSI6 ，cfg.RSI.Period = 6。如需RSI12、RSI24则需将参数替换为12、24
	dif, dea, hist := MACD(closes, cfg.MACD.Fast, cfg.MACD.Slow, cfg.MACD.Signal) //此处计算MACD
	adxV, plusDI, minusDI := ADX(highs, lows, closes, cfg.ADX.Period)             //此处计算ADX
	biasMap := make(map[int][]float64, len(cfg.BIAS.Periods))
	for _, p := range cfg.BIAS.Periods {
		biasMap[p] = Bias(closes, SMA(closes, p))
	}
	volRatio := VolumeRatio(volumes, cfg.Volume.RatioWindow)
	swings := SwingPoints(bars, cfg.Swing.K)
	structure := DetectStructure(swings)

	return IndicatorPack{
		Bars: bars, Closes: closes, Highs: highs, Lows: lows, Volumes: volumes,
		MA: ma, RSI6: rsi6, DIF: dif, DEA: dea, HIST: hist, ADX: adxV,
		PlusDI: plusDI, MinusDI: minusDI, Bias: biasMap,
		VolRatio: volRatio, Swings: swings, Structure: structure,
	}
}
