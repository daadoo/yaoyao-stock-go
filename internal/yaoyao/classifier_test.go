// 分类器硬门槛测试，对应 Python 版 tests/test_classifier.py。
package yaoyao

import "testing"

func classifierPack(lows, highs []SwingPoint, structure string) IndicatorPack {
	swings := make([]SwingPoint, 0, len(lows)+len(highs))
	swings = append(swings, lows...)
	swings = append(swings, highs...)
	return IndicatorPack{Swings: swings, Structure: structure}
}

func TestRPlusAllGates(t *testing.T) {
	sig := SignalBundle{
		Breakout: true, BullAlign: true, MA20Up: true, MACDGolden: true,
		RSI6: fp(60), VolExpand: true,
		Close: 11.0, MA20: fp(10.2), Resistance: fp(10.5), Support: fp(9.8),
	}
	lows := []SwingPoint{
		{Idx: 5, Kind: "low", Price: 10.0, Confirmed: true},
		{Idx: 10, Kind: "low", Price: 10.5, Confirmed: true},
	}
	result := Classify(classifierPack(lows, nil, StructureRange), sig, DefaultConfig())
	if result == nil {
		t.Fatal("期望 R+ 命中，实际 nil")
	}
	if result.Pattern != PatternRightUp {
		t.Fatalf("期望 %s，实际 %s", PatternRightUp, result.Pattern)
	}
	if !contains(result.Hits, "S5") {
		t.Fatalf("hits 缺少 S5: %v", result.Hits)
	}
	if !result.Pending {
		t.Fatal("突破型应标记 pending")
	}
}

func TestRPlusMissingMAAlignment(t *testing.T) {
	sig := SignalBundle{
		Breakout: true, BullAlign: false, MA5CrossMA20Up: false, MA20Up: true,
		MACDGolden: true, RSI6: fp(60), Close: 11.0, MA20: fp(10.2),
	}
	lows := []SwingPoint{
		{Idx: 5, Kind: "low", Price: 10.0, Confirmed: true},
		{Idx: 10, Kind: "low", Price: 10.5, Confirmed: true},
	}
	if result := Classify(classifierPack(lows, nil, StructureRange), sig, DefaultConfig()); result != nil {
		t.Fatalf("均线条件不满足应返回 nil，实际 %s", result.Pattern)
	}
}

func TestRMinusAllGates(t *testing.T) {
	sig := SignalBundle{
		Breakdown: true, BearAlign: true, MA20Down: true, MACDDead: true,
		RSI6: fp(40), VolExpand: true,
		Close: 9.0, MA20: fp(9.8), Resistance: fp(10.2), Support: fp(9.5),
	}
	highs := []SwingPoint{
		{Idx: 5, Kind: "high", Price: 12.0, Confirmed: true},
		{Idx: 10, Kind: "high", Price: 11.5, Confirmed: true},
	}
	result := Classify(classifierPack(nil, highs, StructureRange), sig, DefaultConfig())
	if result == nil {
		t.Fatal("期望 R- 命中，实际 nil")
	}
	if result.Pattern != PatternRightDown {
		t.Fatalf("期望 %s，实际 %s", PatternRightDown, result.Pattern)
	}
}

func TestLMinusTwoDecays(t *testing.T) {
	sig := SignalBundle{
		Structure: StructureDown, Close: 9.0, MA20: fp(9.8), MA20Down: true,
		ADXDecay: true, BottomDivergence: true, RSI6: fp(25),
		MACDHist: fp(-0.1), MACDHistNarrowing: true,
	}
	result := Classify(classifierPack(nil, nil, StructureDown), sig, DefaultConfig())
	if result == nil {
		t.Fatal("期望 L- 命中，实际 nil")
	}
	if result.Pattern != PatternLeftDown {
		t.Fatalf("期望 %s，实际 %s", PatternLeftDown, result.Pattern)
	}
	if result.DecayCount < 2 {
		t.Fatalf("衰减项应 >= 2，实际 %d", result.DecayCount)
	}
}

func TestLMinusSingleDecayRejected(t *testing.T) {
	sig := SignalBundle{
		Structure: StructureDown, Close: 9.0, MA20: fp(9.8), MA20Down: true,
		ADXDecay: true, RSI6: fp(50),
	}
	if result := Classify(classifierPack(nil, nil, StructureDown), sig, DefaultConfig()); result != nil {
		t.Fatalf("仅一项衰减应返回 nil，实际 %s", result.Pattern)
	}
}

func TestLPlusTwoDecays(t *testing.T) {
	sig := SignalBundle{
		Structure: StructureUp, Close: 11.0, MA20: fp(10.2), MA20Up: true,
		ADXDecay: true, TopDivergence: true, RSI6: fp(75),
		MACDHist: fp(0.1), MACDHistNarrowing: true,
	}
	result := Classify(classifierPack(nil, nil, StructureUp), sig, DefaultConfig())
	if result == nil {
		t.Fatal("期望 L+ 命中，实际 nil")
	}
	if result.Pattern != PatternLeftUp {
		t.Fatalf("期望 %s，实际 %s", PatternLeftUp, result.Pattern)
	}
}

func TestNoGateHitReturnsNil(t *testing.T) {
	sig := SignalBundle{Close: 10.0, MA20: fp(10.0), Structure: StructureRange}
	if result := Classify(classifierPack(nil, nil, StructureRange), sig, DefaultConfig()); result != nil {
		t.Fatalf("无门槛命中应返回 nil，实际 %s", result.Pattern)
	}
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
