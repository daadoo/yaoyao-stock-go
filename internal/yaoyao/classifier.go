// 形态分类器（README 2.3 硬门槛），对应 Python 版 classifier.py。
// 门槛决定标签；加分项只进入 confidence，不翻转标签。
package yaoyao

import "fmt"

// Classification 是分类结果。
type Classification struct {
	Pattern    string
	Hits       []string
	Reasons    []string
	Pending    bool
	DecayCount int
	Bonuses    []string
}

func recentSwings(pack IndicatorPack, kind string) []SwingPoint {
	out := make([]SwingPoint, 0)
	for _, p := range pack.Swings {
		if p.Kind == kind && p.Confirmed {
			out = append(out, p)
		}
	}
	return out
}

func classifyRPlus(pack IndicatorPack, sig SignalBundle) *Classification {
	lows := recentSwings(pack, "low")
	hl := len(lows) >= 2 && lows[len(lows)-1].Price > lows[len(lows)-2].Price
	noNewLow := len(lows) == 0 || sig.Close > lows[len(lows)-1].Price

	condStruct := hl && noNewLow
	condBreak := sig.Breakout
	condMA := sig.MA20 != nil && sig.Close > *sig.MA20 && sig.MA20Up &&
		(sig.BullAlign || sig.MA5CrossMA20Up)
	rsi := 0.0
	if sig.RSI6 != nil {
		rsi = *sig.RSI6
	}
	condMom := (sig.MACDGolden || sig.MACDHistExpanding) && rsi >= 50

	if !(condStruct && condBreak && condMA && condMom) {
		return nil
	}
	hits := []string{"S5"}
	if sig.BullAlign {
		hits = append(hits, "S1")
	}
	if sig.MACDGolden {
		hits = append(hits, "S9")
	}
	if sig.ADXTrend {
		hits = append(hits, "S7")
	}
	first := "放量突破"
	if sig.Resistance != nil {
		first = fmt.Sprintf("放量突破前高/平台 %.2f", *sig.Resistance)
	}
	reasons := []string{first, "收盘站上 MA20 且均线向上", "MACD 金叉或红柱放大"}
	return &Classification{Pattern: PatternRightUp, Hits: hits, Reasons: reasons, Pending: sig.Breakout}
}

func classifyRMinus(pack IndicatorPack, sig SignalBundle) *Classification {
	highs := recentSwings(pack, "high")
	ll := len(highs) >= 2 && highs[len(highs)-1].Price < highs[len(highs)-2].Price
	noNewHigh := len(highs) == 0 || sig.Close < highs[len(highs)-1].Price

	condStruct := ll && noNewHigh
	condBreak := sig.Breakdown
	condMA := sig.MA20 != nil && sig.Close < *sig.MA20 && sig.MA20Down &&
		(sig.BearAlign || sig.MACDDead)
	rsi := 100.0
	if sig.RSI6 != nil {
		rsi = *sig.RSI6
	}
	condMom := (sig.MACDDead || sig.MACDHistExpanding) && rsi <= 50

	if !(condStruct && condBreak && condMA && condMom) {
		return nil
	}
	hits := []string{"S6"}
	if sig.BearAlign {
		hits = append(hits, "S2")
	}
	if sig.MACDDead {
		hits = append(hits, "S9")
	}
	first := "放量跌破"
	if sig.Support != nil {
		first = fmt.Sprintf("放量跌破颈线/平台 %.2f", *sig.Support)
	}
	reasons := []string{first, "收盘跌破 MA20 且均线向下", "MACD 死叉或绿柱放大"}
	return &Classification{Pattern: PatternRightDown, Hits: hits, Reasons: reasons, Pending: sig.Breakdown}
}

func classifyLMinus(pack IndicatorPack, sig SignalBundle) *Classification {
	trendDown := sig.Structure == StructureDown ||
		(sig.MA20 != nil && sig.Close < *sig.MA20 && sig.MA20Down)
	if !trendDown || sig.Breakout {
		return nil
	}
	decays := make([]string, 0)
	if sig.ADXDecay {
		decays = append(decays, "S8")
	}
	if sig.RSI6 != nil && *sig.RSI6 <= 30 && (sig.BottomDivergence || sig.RSIRising3d) {
		decays = append(decays, "S13")
	}
	if sig.MACDHist != nil && *sig.MACDHist < 0 && sig.MACDHistNarrowing {
		decays = append(decays, "MACD 绿柱收窄")
	}
	if sig.BIASExtremeDown {
		decays = append(decays, "S12")
	}
	if len(decays) < 2 {
		return nil
	}
	bonuses := make([]string, 0)
	if sig.VolShrink {
		bonuses = append(bonuses, "缩量")
	}
	reasons := append([]string{"下跌趋势延续，动能衰减"}, decays...)
	return &Classification{Pattern: PatternLeftDown, Hits: decays, Reasons: reasons, DecayCount: len(decays), Bonuses: bonuses}
}

func classifyLPlus(pack IndicatorPack, sig SignalBundle) *Classification {
	trendUp := sig.Structure == StructureUp ||
		(sig.MA20 != nil && sig.Close > *sig.MA20 && sig.MA20Up)
	if !trendUp || sig.Breakdown {
		return nil
	}
	decays := make([]string, 0)
	if sig.ADXDecay {
		decays = append(decays, "S8")
	}
	if sig.TopDivergence || sig.RSIFalling3d {
		decays = append(decays, "S13")
	}
	if sig.MACDHist != nil && *sig.MACDHist > 0 && sig.MACDHistNarrowing {
		decays = append(decays, "MACD 红柱收窄")
	}
	if sig.BIASExtremeUp {
		decays = append(decays, "S12")
	}
	if len(decays) < 2 {
		return nil
	}
	bonuses := make([]string, 0)
	if sig.VolShrink {
		bonuses = append(bonuses, "缩量")
	}
	reasons := append([]string{"上涨趋势延续，动能衰减"}, decays...)
	return &Classification{Pattern: PatternLeftUp, Hits: decays, Reasons: reasons, DecayCount: len(decays), Bonuses: bonuses}
}

// Classify 按确认优先顺序返回分类；nil 表示未命中 R/L，由引擎兜底为 T。
func Classify(pack IndicatorPack, sig SignalBundle, cfg Config) *Classification {
	if c := classifyRPlus(pack, sig); c != nil {
		return c
	}
	if c := classifyRMinus(pack, sig); c != nil {
		return c
	}
	if c := classifyLMinus(pack, sig); c != nil {
		return c
	}
	if c := classifyLPlus(pack, sig); c != nil {
		return c
	}
	return nil
}
