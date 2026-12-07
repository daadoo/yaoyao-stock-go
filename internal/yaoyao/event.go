// 事件驱动 E 模块（README 第 3 章），对应 Python 版 events.py。
// 优先级：人工 event_side/degree > 自动量价识别 > 无事件。
package yaoyao

import (
	"fmt"
	"math"
)

// 板块涨跌停幅度（README 3.2）。
var limitPct = map[string]float64{"main": 0.10, "gem": 0.20, "star": 0.20, "bse": 0.30, "st": 0.05}

// 事件类型 → 默认 degree 基线（README 3.1）。
var baseDegree = map[string]float64{
	"earnings_beat":   0.6,
	"earnings_miss":   0.7,
	"merger_contract": 0.6,
	"investigation":   0.8,
	"delist_risk":     0.9,
	"pledge_reduce":   0.7,
	"policy":          0.5,
	"limit_move":      0.8,
}

// EventProvider 是公告/新闻事件源预留接口。
type EventProvider interface {
	// Lookup 返回 {"type","side","title"}；无事件返回 ok=false。
	Lookup(code, tradeDate string) (map[string]string, bool)
}

func limitPctOf(info SecurityInfo) float64 {
	if info.IsST {
		return limitPct["st"]
	}
	if p, ok := limitPct[info.Board]; ok {
		return p
	}
	return limitPct["main"]
}

func windowFor(eventType string, cfg Config) int {
	switch eventType {
	case "investigation", "delist_risk", "merger_contract":
		return cfg.Event.WindowMajor
	case "earnings_beat", "earnings_miss":
		return cfg.Event.WindowEarnings
	case "limit_move":
		return cfg.Event.WindowLimit
	}
	return cfg.Event.WindowNews
}

func detectAuto(bars []Bar, pack IndicatorPack, info SecurityInfo, cfg Config) *EventInfo {
	t := len(bars) - 1
	if t < 1 {
		return nil
	}
	b := bars[t]
	prev := bars[t-1]

	change := PctChange(b.Close, &prev.Close)
	var volRatio float64
	if t < len(pack.VolRatio) && Valid(pack.VolRatio[t]) {
		volRatio = pack.VolRatio[t]
	}
	anomalies := 0
	side := SideNeutral
	eventType := ""

	limit := limitPctOf(info)
	hitLimit := change != nil && math.Abs(*change) >= limit-1e-4
	bigMove := change != nil && math.Abs(*change) >= 0.07 && volRatio >= 3
	gap := (b.Open > prev.Close*1.05 && b.Low > prev.Close) ||
		(b.Open < prev.Close*0.95 && b.High < prev.Close)
	var amountMA float64
	hasAmountMA := false
	if len(bars) >= 21 {
		sum := 0.0
		for _, x := range bars[len(bars)-21 : len(bars)-1] {
			sum += x.Amount
		}
		amountMA = sum / 20
		hasAmountMA = true
	}
	amountSpike := hasAmountMA && amountMA > 0 && b.Amount >= amountMA*3

	if hitLimit {
		anomalies++
		eventType = "limit_move"
		if change != nil && *change > 0 {
			side = SideBull
		} else {
			side = SideBear
		}
	}
	if bigMove {
		anomalies++
		if eventType == "" {
			eventType = "limit_move"
			if change != nil && *change > 0 {
				side = SideBull
			} else {
				side = SideBear
			}
		}
	}
	if gap {
		anomalies++
	}
	if amountSpike {
		anomalies++
	}

	if anomalies == 0 {
		return nil
	}

	base, ok := baseDegree[eventType]
	if !ok {
		base = baseDegree["policy"]
	}
	degree := math.Min(1.0, base+0.1*float64(anomalies-1))
	if side == SideNeutral {
		degree *= 0.7
	}
	if eventType == "" {
		eventType = "price_anomaly"
	}
	ev := NewEventInfo()
	ev.IsEvent = true
	ev.EventType = eventType
	ev.Side = side
	ev.Degree = degree
	ev.Note = fmt.Sprintf("量价异动 %d 项", anomalies)
	return &ev
}

// DetectEvent 检测事件（人工优先，其次自动识别）。
func DetectEvent(
	requestSide *string,
	requestDegree *float64,
	requestNote *string,
	bars []Bar,
	pack IndicatorPack,
	info SecurityInfo,
	cfg Config,
	tradeDates []string,
	provider EventProvider,
) EventInfo {
	tDate := ""
	if len(bars) > 0 {
		tDate = bars[len(bars)-1].Date
	}

	// 1) 人工输入优先
	if requestSide != nil && (*requestSide == SideBull || *requestSide == SideBear) &&
		requestDegree != nil && *requestDegree != 0 {
		degree := math.Min(1.0, math.Max(0.0, *requestDegree))
		expire := ""
		if d := AddTradingDates(tDate, tradeDates, cfg.Event.WindowNews); d != nil {
			expire = *d
		}
		note := ""
		if requestNote != nil {
			note = *requestNote
		}
		ev := NewEventInfo()
		ev.IsEvent = true
		ev.EventType = "manual_event"
		ev.Side = *requestSide
		ev.Degree = degree
		ev.ExpireDate = expire
		ev.Source = "manual"
		ev.Note = note
		return ev
	}

	// 2) 公告/新闻事件源（预留）
	var fromProvider *EventInfo
	if provider != nil {
		if hit, ok := provider.Lookup(info.Code, tDate); ok {
			base, found := baseDegree[hit["type"]]
			if !found {
				base = baseDegree["policy"]
			}
			s := hit["side"]
			if s == "" {
				s = SideNeutral
			}
			typ := hit["type"]
			if typ == "" {
				typ = "news"
			}
			ev := NewEventInfo()
			ev.IsEvent = true
			ev.EventType = typ
			ev.Side = s
			ev.Degree = base
			ev.Note = hit["title"]
			fromProvider = &ev
		}
	}

	// 3) 自动量价识别
	var auto *EventInfo
	if cfg.Event.AutoDetect {
		auto = detectAuto(bars, pack, info, cfg)
	}

	candidates := make([]EventInfo, 0, 2)
	if fromProvider != nil {
		candidates = append(candidates, *fromProvider)
	}
	if auto != nil {
		candidates = append(candidates, *auto)
	}
	if len(candidates) == 0 {
		return NewEventInfo()
	}

	winner := candidates[0]
	for _, c := range candidates[1:] {
		if c.Degree > winner.Degree {
			winner = c
		}
	}
	sides := map[string]bool{}
	for _, c := range candidates {
		sides[c.Side] = true
	}
	if len(sides) > 1 {
		winner.Side = SideNeutral
		winner.Degree *= 0.7
	}

	if d := AddTradingDates(tDate, tradeDates, windowFor(winner.EventType, cfg)); d != nil {
		winner.ExpireDate = *d
	}
	return winner
}

// EventActive 判断事件是否在生效窗口内（expire_date 为空视为当日有效）。
func EventActive(event EventInfo, tradeDate string) bool {
	if !event.IsEvent {
		return false
	}
	if event.ExpireDate == "" {
		return true
	}
	return event.ExpireDate >= tradeDate
}
