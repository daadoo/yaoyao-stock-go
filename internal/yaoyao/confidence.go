// 置信度算法（README 2.6），对应 Python 版 confidence.py。
// score = 0.35（硬门槛基础分）+ 权重 × 命中项 + 加分项
// confidence = clamp(score) × quality_factor × confirm_factor，并按历史长度设上限。
package yaoyao

var (
	weightBreakout  = 0.15
	weightVolume    = 0.12
	weightMAAalign  = 0.10
	weightMACD      = 0.10
	weightADX       = 0.08
	weightRSI       = 0.05
	weightBIAS      = 0.05
	weightWeekly    = 0.05
	weightStructure = 0.10
)

const baseScore = 0.35

// ConfidenceResult 是置信度计算明细。
type ConfidenceResult struct {
	Confidence    float64
	Score         float64
	QualityFactor float64
	ConfirmFactor float64
	Breakdown     map[string]float64
}

func qualityFactor(historyLen, missingCount int) (float64, float64) {
	factor := Clamp(1.0-0.1*float64(missingCount), 0.0, 1.0)
	cap := 1.0
	if historyLen >= 60 && historyLen < 120 {
		cap = 0.5
	}
	return factor, cap
}

// ComputeConfidence 计算置信度。
func ComputeConfidence(
	cls *Classification,
	sig SignalBundle,
	historyLen int,
	confirmState string,
	missingCount int,
	weeklyResonance *bool,
) ConfidenceResult {
	breakdown := map[string]float64{}
	score := baseScore

	if sig.Breakout || sig.Breakdown {
		breakdown["breakout"] = weightBreakout
		score += weightBreakout
	}
	if sig.VolExpand {
		breakdown["volume"] = weightVolume
		score += weightVolume
	}
	if sig.BullAlign || sig.BearAlign {
		breakdown["ma_align"] = weightMAAalign
		score += weightMAAalign
	}
	if sig.MACDGolden || sig.MACDDead || sig.MACDHistExpanding {
		breakdown["macd"] = weightMACD
		score += weightMACD
	}
	if sig.ADXTrend {
		breakdown["adx"] = weightADX
		score += weightADX
	}
	if sig.RSI6 != nil && *sig.RSI6 >= 30 && *sig.RSI6 <= 70 {
		breakdown["rsi"] = weightRSI
		score += weightRSI
	}
	if sig.BIASExtremeUp || sig.BIASExtremeDown {
		breakdown["bias"] = weightBIAS
		score += weightBIAS
	}
	if weeklyResonance != nil && *weeklyResonance {
		breakdown["weekly"] = weightWeekly
		score += weightWeekly
	}

	bullish := cls.Pattern == PatternRightUp || cls.Pattern == PatternLeftUp
	bearish := cls.Pattern == PatternRightDown || cls.Pattern == PatternLeftDown
	if (bullish && sig.Structure == StructureUp) || (bearish && sig.Structure == StructureDown) {
		breakdown["structure"] = weightStructure
		score += weightStructure
	}

	score += 0.03 * float64(len(cls.Bonuses))

	qf, historyCap := qualityFactor(historyLen, missingCount)
	confirmFactor := 1.0
	switch confirmState {
	case StateConfirmed:
		confirmFactor = 1.0
	case StatePending:
		confirmFactor = 0.7
	}

	confidence := Clamp(score, 0.0, 1.0) * qf * confirmFactor
	if confidence > historyCap {
		confidence = historyCap
	}
	return ConfidenceResult{
		Confidence:    round4(confidence),
		Score:         round4(score),
		QualityFactor: round4(qf),
		ConfirmFactor: confirmFactor,
		Breakdown:     breakdown,
	}
}
