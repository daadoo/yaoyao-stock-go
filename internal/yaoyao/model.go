// Package yaoyao 实现股票形态识别（L-/L+/T/R+/R-/E）。
//
// 本文件：领域模型与枚举，对应 Python 版 models.py。
package yaoyao

import (
	"encoding/json"
	"fmt"
	"math"
)

// 形态枚举（README 2.1）。
const (
	PatternLeftDown   = "L-"
	PatternLeftUp     = "L+"
	PatternTransition = "T"
	PatternRightUp    = "R+"
	PatternRightDown  = "R-"
	PatternEvent      = "E"
)

// 形态状态。
const (
	StatePending   = "pending"
	StateConfirmed = "confirmed"
	StateWeakening = "weakening"
)

// 结构枚举。
const (
	StructureUp    = "UP_STRUCT"    //上升
	StructureDown  = "DOWN_STRUCT"  //下降
	StructureRange = "RANGE_STRUCT" //非趋势
)

// 事件方向。
const (
	SideBull    = "bull"
	SideBear    = "bear"
	SideNeutral = "neutral"
)

// 错误码（README 5.3）。
const (
	ErrInvalidCode    = "E_INVALID_CODE"
	ErrNotTradingDay  = "E_NOT_TRADING_DAY"
	ErrDataMissing    = "E_DATA_MISSING"
	ErrListedTooShort = "E_LISTED_TOO_SHORT"
	ErrSuspended      = "E_SUSPENDED"
	// ErrDataNotReady 表示目标交易日的日线尚未生成（盘中或数据源延迟），
	// 与「停牌」区分开，避免盘中任务把数据未就绪记成停牌。
	ErrDataNotReady    = "E_DATA_NOT_READY"
	ErrAdjustAnomaly   = "E_ADJUST_ANOMALY"
	ErrParamInvalid    = "E_PARAM_INVALID"
	ErrUpstreamTimeout = "E_UPSTREAM_TIMEOUT"
)

// Bar 是一条日 K 线。判定一律使用前复权价（README 4.2），不复权价仅展示。
type Bar struct {
	Date     string
	Open     float64
	High     float64
	Low      float64
	Close    float64
	Volume   float64  //成交量
	Amount   float64  //成交额
	PreClose *float64 // 前复权的昨收盘价
	CloseRaw *float64 // 不复权，展示/对账用
}

// SecurityInfo 是标的静态信息。
type SecurityInfo struct {
	Code     string
	Name     string
	Board    string // main / gem / star / bse / st
	IsST     bool
	ListDate *string
}

// EvaluateRequest 是一次判定请求（README 1.3）。
type EvaluateRequest struct {
	StockCode      string
	TradeDate      string
	EventSide      *string
	EventDegree    *float64
	EventNote      *string
	ParamsOverride map[string]any
	StrictMode     bool
}

func (r EvaluateRequest) String() string {
	side := "None"
	if r.EventSide != nil {
		side = fmt.Sprintf("%q", *r.EventSide)
	}
	degree := "None"
	if r.EventDegree != nil {
		degree = floatString(*r.EventDegree)
	}
	note := "None"
	if r.EventNote != nil {
		note = fmt.Sprintf("%q", *r.EventNote)
	}
	return fmt.Sprintf("EvaluateRequest(stock_code=%q, trade_date=%q, event_side=%s, event_degree=%s, event_note=%s, params_override=%v, strict_mode=%t)",
		r.StockCode, r.TradeDate, side, degree, note, r.ParamsOverride, r.StrictMode)
}

// EventInfo 描述事件驱动信息。
type EventInfo struct {
	IsEvent    bool
	EventType  string
	Side       string
	Degree     float64
	ExpireDate string
	Source     string // manual / auto
	Note       string
}

// NewEventInfo 返回默认（无事件）的 EventInfo。
func NewEventInfo() EventInfo {
	return EventInfo{Side: SideNeutral, Source: "auto"}
}

// IndicatorSnapshot 是输出用的指标快照。
type IndicatorSnapshot struct {
	MA5       *float64
	MA10      *float64
	MA20      *float64
	MA60      *float64
	RSI6      *float64
	ADX       *float64
	ADXDelta5 *float64
	MACDDif   *float64
	MACDDea   *float64
	MACDHist  *float64
	BIAS6     *float64
	BIAS12    *float64
	VolRatio  *float64
}

// KeyLevel 是关键价位。
type KeyLevel struct {
	BreakoutPrice *float64
	Support       *float64
	Resistance    *float64
}

// ResultMeta 是结果指纹（README 4.4）。
type ResultMeta struct {
	RuleVersion    string
	ParamsHash     string
	DataSnapshotID string
	Warnings       []string
}

// PatternResult 是判定主输出（README 5.1）。
type PatternResult struct {
	StockCode        string
	TradeDate        string
	Pattern          *string
	PatternState     *string
	PatternSince     *string
	PatternDays      int
	Confidence       float64
	Reason           string
	Hits             []string
	Structure        *string
	EventInfo        EventInfo
	Indicator        IndicatorSnapshot
	KeyLevel         KeyLevel
	Meta             ResultMeta
	Status           string // ok / error
	ErrorCode        *string
	TransitionReason []string
}

// NewPatternResult 返回带默认值的结果对象。
func NewPatternResult(code, tradeDate string) PatternResult {
	return PatternResult{
		StockCode: code,
		TradeDate: tradeDate,
		Hits:      []string{},
		EventInfo: NewEventInfo(),
		Status:    "ok",
		Structure: nil,
	}
}

// ---------------------------------------------------------------------------
// JSON 输出（字段顺序与 Python to_dict 保持一致）
// ---------------------------------------------------------------------------

type eventInfoJSON struct {
	IsEvent    bool    `json:"is_event"`
	EventType  string  `json:"event_type"`
	Side       string  `json:"side"`
	Degree     float64 `json:"degree"`
	ExpireDate string  `json:"expire_date"`
	Source     string  `json:"source"`
}

type indicatorJSON struct {
	MA5       *float64 `json:"ma5"`
	MA10      *float64 `json:"ma10"`
	MA20      *float64 `json:"ma20"`
	MA60      *float64 `json:"ma60"`
	RSI6      *float64 `json:"rsi6"`
	ADX       *float64 `json:"adx"`
	ADXDelta5 *float64 `json:"adx_delta5"`
	MACDDif   *float64 `json:"macd_dif"`
	MACDDea   *float64 `json:"macd_dea"`
	MACDHist  *float64 `json:"macd_hist"`
	BIAS6     *float64 `json:"bias6"`
	BIAS12    *float64 `json:"bias12"`
	VolRatio  *float64 `json:"vol_ratio"`
}

type keyLevelJSON struct {
	BreakoutPrice *float64 `json:"breakout_price"`
	Support       *float64 `json:"support"`
	Resistance    *float64 `json:"resistance"`
}

type metaJSON struct {
	RuleVersion    string   `json:"rule_version"`
	ParamsHash     string   `json:"params_hash"`
	DataSnapshotID string   `json:"data_snapshot_id"`
	Warnings       []string `json:"warnings"`
}

type resultJSON struct {
	StockCode        string        `json:"stock_code"`
	TradeDate        string        `json:"trade_date"`
	Pattern          *string       `json:"pattern"`
	PatternState     *string       `json:"pattern_state"`
	PatternSince     *string       `json:"pattern_since"`
	PatternDays      int           `json:"pattern_days"`
	Confidence       float64       `json:"confidence"`
	Reason           string        `json:"reason"`
	Hits             []string      `json:"hits"`
	Structure        *string       `json:"structure"`
	EventInfo        eventInfoJSON `json:"event_info"`
	Indicator        indicatorJSON `json:"indicator"`
	KeyLevel         keyLevelJSON  `json:"key_level"`
	Meta             metaJSON      `json:"meta"`
	Status           string        `json:"status"`
	ErrorCode        *string       `json:"error_code"`
	TransitionReason []string      `json:"transition_reason"`
}

// ToMap 转成可序列化结构（字段顺序同 Python）。
func (r PatternResult) ToMap() map[string]any {
	raw, _ := json.Marshal(r.toJSON())
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

// ToJSONBytes 按固定字段序序列化，供 JSONL 落盘使用。
// 直接 Marshal map 会被 encoding/json 按键名排序，与 README 宣称的字段序不符。
func (r PatternResult) ToJSONBytes() ([]byte, error) {
	return json.Marshal(r.toJSON())
}

func (r PatternResult) toJSON() resultJSON {
	ev := eventInfoJSON{
		IsEvent:    r.EventInfo.IsEvent,
		EventType:  r.EventInfo.EventType,
		Side:       r.EventInfo.Side,
		Degree:     round4(r.EventInfo.Degree),
		ExpireDate: r.EventInfo.ExpireDate,
		Source:     r.EventInfo.Source,
	}
	ind := indicatorJSON{
		MA5: r.Indicator.MA5, MA10: r.Indicator.MA10, MA20: r.Indicator.MA20, MA60: r.Indicator.MA60,
		RSI6: r.Indicator.RSI6, ADX: r.Indicator.ADX, ADXDelta5: r.Indicator.ADXDelta5,
		MACDDif: r.Indicator.MACDDif, MACDDea: r.Indicator.MACDDea, MACDHist: r.Indicator.MACDHist,
		BIAS6: r.Indicator.BIAS6, BIAS12: r.Indicator.BIAS12, VolRatio: r.Indicator.VolRatio,
	}
	hits := r.Hits
	if hits == nil {
		hits = []string{}
	}
	transition := r.TransitionReason
	if transition == nil {
		transition = []string{}
	}
	warnings := r.Meta.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	payload := resultJSON{
		StockCode:        r.StockCode,
		TradeDate:        r.TradeDate,
		Pattern:          r.Pattern,
		PatternState:     r.PatternState,
		PatternSince:     r.PatternSince,
		PatternDays:      r.PatternDays,
		Confidence:       round4(r.Confidence),
		Reason:           r.Reason,
		Hits:             hits,
		Structure:        r.Structure,
		EventInfo:        ev,
		Indicator:        ind,
		KeyLevel:         keyLevelJSON{BreakoutPrice: r.KeyLevel.BreakoutPrice, Support: r.KeyLevel.Support, Resistance: r.KeyLevel.Resistance},
		Meta:             metaJSON{RuleVersion: r.Meta.RuleVersion, ParamsHash: r.Meta.ParamsHash, DataSnapshotID: r.Meta.DataSnapshotID, Warnings: warnings},
		Status:           r.Status,
		ErrorCode:        r.ErrorCode,
		TransitionReason: transition,
	}
	return payload
}

// ---------------------------------------------------------------------------
// 数值辅助
// ---------------------------------------------------------------------------

func round4(v float64) float64 {
	return math.Round(v*1e4) / 1e4
}

// floatString 尽量贴近 Python repr：整数浮点保留一位小数。
func floatString(v float64) string {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return "None"
	}
	return pyFloatRepr(v)
}
