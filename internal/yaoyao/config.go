// 参数配置层，对应 Python 版 config.py（README 7.1 与附录 A）。
package yaoyao

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// MAConfig 均线周期。
type MAConfig struct{ Periods []int }

// RSIConfig RSI 参数。
type RSIConfig struct {
	Period      int
	Overbought  float64
	Oversold    float64
	NeutralLow  float64
	NeutralHigh float64
}

// MACDConfig MACD 参数。
type MACDConfig struct{ Fast, Slow, Signal, CrossWindow int }

// ADXConfig ADX 参数。
type ADXConfig struct {
	Period   int
	Trend    float64
	DecayPct float64
}

// BIASConfig 乖离率参数。
type BIASConfig struct {
	Periods []int
	Extreme float64
}

// VolumeConfig 量能参数。
type VolumeConfig struct {
	RatioWindow int
	Expand      float64
	Shrink      float64
}

// BreakoutConfig 突破参数。
type BreakoutConfig struct {
	Pct         float64
	ConfirmDays int
	Lookback    int
}

// SwingConfig 摆动点参数。
type SwingConfig struct{ K int }

// StateConfig 状态机参数。
type StateConfig struct {
	MinDuration  int
	LConfirmDays int
	Hysteresis   bool
}

// EventConfig 事件窗口参数。
type EventConfig struct {
	WindowLimit    int
	WindowNews     int
	WindowEarnings int
	WindowMajor    int
	AutoDetect     bool
}

// WeeklyFilterConfig 周线过滤参数。
type WeeklyFilterConfig struct {
	Enabled bool
	Penalty float64
}

// Config 是判定总配置。语义上不可变：所有改写都返回新对象。
type Config struct {
	RuleVersion  string
	MA           MAConfig
	RSI          RSIConfig
	MACD         MACDConfig
	ADX          ADXConfig
	BIAS         BIASConfig
	Volume       VolumeConfig
	Breakout     BreakoutConfig
	Swing        SwingConfig
	State        StateConfig
	Event        EventConfig
	WeeklyFilter WeeklyFilterConfig
}

// DefaultConfig 返回默认配置（对应 Python default_config()）。
func DefaultConfig() Config {
	return Config{
		RuleVersion:  "v1.0",
		MA:           MAConfig{Periods: []int{5, 10, 20, 60}},
		RSI:          RSIConfig{Period: 6, Overbought: 80.0, Oversold: 20.0, NeutralLow: 30.0, NeutralHigh: 70.0},
		MACD:         MACDConfig{Fast: 12, Slow: 26, Signal: 9, CrossWindow: 10},
		ADX:          ADXConfig{Period: 14, Trend: 25.0, DecayPct: 0.10},
		BIAS:         BIASConfig{Periods: []int{6, 12, 24}, Extreme: 6.0},
		Volume:       VolumeConfig{RatioWindow: 5, Expand: 1.5, Shrink: 0.8},
		Breakout:     BreakoutConfig{Pct: 0.005, ConfirmDays: 1, Lookback: 20},
		Swing:        SwingConfig{K: 3},
		State:        StateConfig{MinDuration: 2, LConfirmDays: 3, Hysteresis: true},
		Event:        EventConfig{WindowLimit: 2, WindowNews: 3, WindowEarnings: 5, WindowMajor: 5, AutoDetect: true},
		WeeklyFilter: WeeklyFilterConfig{Enabled: true, Penalty: 0.10},
	}
}

// ToMap 展开成嵌套 map（对应 to_dict）。
func (c Config) ToMap() map[string]any {
	return map[string]any{
		"rule_version": c.RuleVersion,
		"ma": map[string]any{
			"periods": append([]int{}, c.MA.Periods...),
		},
		"rsi": map[string]any{
			"period": c.RSI.Period, "overbought": c.RSI.Overbought, "oversold": c.RSI.Oversold,
			"neutral_low": c.RSI.NeutralLow, "neutral_high": c.RSI.NeutralHigh,
		},
		"macd": map[string]any{
			"fast": c.MACD.Fast, "slow": c.MACD.Slow, "signal": c.MACD.Signal,
			"cross_window": c.MACD.CrossWindow,
		},
		"adx": map[string]any{
			"period": c.ADX.Period, "trend": c.ADX.Trend, "decay_pct": c.ADX.DecayPct,
		},
		"bias": map[string]any{
			"periods": append([]int{}, c.BIAS.Periods...), "extreme": c.BIAS.Extreme,
		},
		"volume": map[string]any{
			"ratio_window": c.Volume.RatioWindow, "expand": c.Volume.Expand, "shrink": c.Volume.Shrink,
		},
		"breakout": map[string]any{
			"pct": c.Breakout.Pct, "confirm_days": c.Breakout.ConfirmDays, "lookback": c.Breakout.Lookback,
		},
		"swing": map[string]any{"k": c.Swing.K},
		"state": map[string]any{
			"min_duration": c.State.MinDuration, "l_confirm_days": c.State.LConfirmDays,
			"hysteresis": c.State.Hysteresis,
		},
		"event": map[string]any{
			"window_limit": c.Event.WindowLimit, "window_news": c.Event.WindowNews,
			"window_earnings": c.Event.WindowEarnings, "window_major": c.Event.WindowMajor,
			"auto_detect": c.Event.AutoDetect,
		},
		"weekly_filter": map[string]any{
			"enabled": c.WeeklyFilter.Enabled, "penalty": c.WeeklyFilter.Penalty,
		},
	}
}

// ParamsHash 返回配置指纹：规范化 JSON 的 sha1 前 8 位（README 4.4）。
// 规范化方式对齐 Python json.dumps(sort_keys=True)：键升序、分隔符 ", " / ": "、浮点用 repr。
func (c Config) ParamsHash() string {
	payload := canonicalJSON(c.ToMap())
	sum := sha1.Sum([]byte(payload))
	return hex.EncodeToString(sum[:])[:8]
}

// Validate 返回参数越界/非法说明；空切片表示通过。
func (c Config) Validate() []string {
	var errs []string
	flat := c.ToMap()
	for _, item := range paramRanges {
		var node any = flat
		for _, part := range strings.Split(item.Path, ".") {
			m, ok := node.(map[string]any)
			if !ok {
				errs = append(errs, fmt.Sprintf("参数 %s 路径不存在", item.Path))
				node = nil
				break
			}
			node, ok = m[part]
			if !ok {
				errs = append(errs, fmt.Sprintf("参数 %s 路径不存在", item.Path))
				node = nil
				break
			}
		}
		if node == nil {
			continue
		}
		f, ok := toFloat(node)
		if !ok || f < item.Lo || f > item.Hi {
			errs = append(errs, fmt.Sprintf("参数 %s=%v 超出范围 [%v, %v]", item.Path, node, item.Lo, item.Hi))
		}
	}
	if c.MACD.Fast >= c.MACD.Slow {
		errs = append(errs, "MACD fast 必须小于 slow")
	}
	if c.RSI.Oversold >= c.RSI.Overbought {
		errs = append(errs, "RSI oversold 必须小于 overbought")
	}
	return errs
}

// WithOverride 浅嵌套覆盖：patch 形如 {"adx": {"trend": 22}}。
// 未知配置项（含二级键）返回 error，不修改调用方配置。
func (c Config) WithOverride(patch map[string]any) (Config, error) {
	if len(patch) == 0 {
		return c, nil
	}
	raw := c.ToMap()
	for key, value := range patch {
		existing, ok := raw[key]
		if !ok {
			return c, fmt.Errorf("%s: 未知配置项 %s", ErrParamInvalid, key)
		}
		subMap, isMap := value.(map[string]any)
		rawMap, existingIsMap := existing.(map[string]any)
		if isMap && existingIsMap {
			for subKey, subVal := range subMap {
				if _, ok := rawMap[subKey]; !ok {
					return c, fmt.Errorf("%s: 未知配置项 %s.%s", ErrParamInvalid, key, subKey)
				}
				rawMap[subKey] = subVal
			}
			continue
		}
		raw[key] = value
	}
	return fromMap(raw)
}

type rangeSpec struct {
	Path   string
	Lo, Hi float64
}

// 各参数可调范围（附录 A），顺序与 Python 保持一致。
var paramRanges = []rangeSpec{
	{"swing.k", 2, 5},
	{"breakout.pct", 0.003, 0.015},
	{"breakout.confirm_days", 1, 3},
	{"volume.expand", 1.2, 2.5},
	{"volume.shrink", 0.6, 1.0},
	{"adx.trend", 20, 30},
	{"adx.decay_pct", 0.05, 0.20},
	{"rsi.overbought", 70, 85},
	{"rsi.oversold", 15, 30},
	{"bias.extreme", 4.0, 10.0},
	{"state.min_duration", 1, 5},
	{"weekly_filter.penalty", 0.0, 0.20},
}

func fromMap(raw map[string]any) (Config, error) {
	out := DefaultConfig()
	if v, ok := raw["rule_version"]; ok {
		if s, ok := toStr(v); ok {
			out.RuleVersion = s
		}
	}
	sub := func(key string) (map[string]any, error) {
		v, ok := raw[key]
		if !ok {
			return nil, nil
		}
		m, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: 配置项 %s 必须是对象", ErrParamInvalid, key)
		}
		return m, nil
	}

	if m, err := sub("ma"); err != nil {
		return out, err
	} else if m != nil {
		if v, ok := m["periods"]; ok {
			if periods, ok := toIntSlice(v); ok {
				out.MA.Periods = periods
			}
		}
	}

	if m, err := sub("rsi"); err != nil {
		return out, err
	} else if m != nil {
		if v, ok := m["period"]; ok {
			out.RSI.Period, _ = toInt(v)
		}
		if v, ok := m["overbought"]; ok {
			out.RSI.Overbought, _ = toFloat(v)
		}
		if v, ok := m["oversold"]; ok {
			out.RSI.Oversold, _ = toFloat(v)
		}
		if v, ok := m["neutral_low"]; ok {
			out.RSI.NeutralLow, _ = toFloat(v)
		}
		if v, ok := m["neutral_high"]; ok {
			out.RSI.NeutralHigh, _ = toFloat(v)
		}
	}

	if m, err := sub("macd"); err != nil {
		return out, err
	} else if m != nil {
		if v, ok := m["fast"]; ok {
			out.MACD.Fast, _ = toInt(v)
		}
		if v, ok := m["slow"]; ok {
			out.MACD.Slow, _ = toInt(v)
		}
		if v, ok := m["signal"]; ok {
			out.MACD.Signal, _ = toInt(v)
		}
		if v, ok := m["cross_window"]; ok {
			out.MACD.CrossWindow, _ = toInt(v)
		}
	}

	if m, err := sub("adx"); err != nil {
		return out, err
	} else if m != nil {
		if v, ok := m["period"]; ok {
			out.ADX.Period, _ = toInt(v)
		}
		if v, ok := m["trend"]; ok {
			out.ADX.Trend, _ = toFloat(v)
		}
		if v, ok := m["decay_pct"]; ok {
			out.ADX.DecayPct, _ = toFloat(v)
		}
	}

	if m, err := sub("bias"); err != nil {
		return out, err
	} else if m != nil {
		if v, ok := m["periods"]; ok {
			if periods, ok := toIntSlice(v); ok {
				out.BIAS.Periods = periods
			}
		}
		if v, ok := m["extreme"]; ok {
			out.BIAS.Extreme, _ = toFloat(v)
		}
	}

	if m, err := sub("volume"); err != nil {
		return out, err
	} else if m != nil {
		if v, ok := m["ratio_window"]; ok {
			out.Volume.RatioWindow, _ = toInt(v)
		}
		if v, ok := m["expand"]; ok {
			out.Volume.Expand, _ = toFloat(v)
		}
		if v, ok := m["shrink"]; ok {
			out.Volume.Shrink, _ = toFloat(v)
		}
	}

	if m, err := sub("breakout"); err != nil {
		return out, err
	} else if m != nil {
		if v, ok := m["pct"]; ok {
			out.Breakout.Pct, _ = toFloat(v)
		}
		if v, ok := m["confirm_days"]; ok {
			out.Breakout.ConfirmDays, _ = toInt(v)
		}
		if v, ok := m["lookback"]; ok {
			out.Breakout.Lookback, _ = toInt(v)
		}
	}

	if m, err := sub("swing"); err != nil {
		return out, err
	} else if m != nil {
		if v, ok := m["k"]; ok {
			out.Swing.K, _ = toInt(v)
		}
	}

	if m, err := sub("state"); err != nil {
		return out, err
	} else if m != nil {
		if v, ok := m["min_duration"]; ok {
			out.State.MinDuration, _ = toInt(v)
		}
		if v, ok := m["l_confirm_days"]; ok {
			out.State.LConfirmDays, _ = toInt(v)
		}
		if v, ok := m["hysteresis"]; ok {
			out.State.Hysteresis, _ = toBool(v)
		}
	}

	if m, err := sub("event"); err != nil {
		return out, err
	} else if m != nil {
		if v, ok := m["window_limit"]; ok {
			out.Event.WindowLimit, _ = toInt(v)
		}
		if v, ok := m["window_news"]; ok {
			out.Event.WindowNews, _ = toInt(v)
		}
		if v, ok := m["window_earnings"]; ok {
			out.Event.WindowEarnings, _ = toInt(v)
		}
		if v, ok := m["window_major"]; ok {
			out.Event.WindowMajor, _ = toInt(v)
		}
		if v, ok := m["auto_detect"]; ok {
			out.Event.AutoDetect, _ = toBool(v)
		}
	}

	if m, err := sub("weekly_filter"); err != nil {
		return out, err
	} else if m != nil {
		if v, ok := m["enabled"]; ok {
			out.WeeklyFilter.Enabled, _ = toBool(v)
		}
		if v, ok := m["penalty"]; ok {
			out.WeeklyFilter.Penalty, _ = toFloat(v)
		}
	}

	return out, nil
}

// canonicalJSON 生成与 Python json.dumps(sort_keys=True) 对齐的规范化字符串。
func canonicalJSON(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		return jsonQuote(x)
	case int:
		return fmt.Sprint(x)
	case int64:
		return fmt.Sprint(x)
	case float64:
		return pyFloatRepr(x)
	case []int:
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = canonicalJSON(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []string:
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = canonicalJSON(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = canonicalJSON(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := sortedKeys(x)
		if len(keys) == 0 {
			return "{}"
		}
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, jsonQuote(k)+": "+canonicalJSON(x[k]))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return "null"
}

func jsonQuote(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimRight(buf.String(), "\n")
}

// sortStrings 便于测试与展示。
func sortStrings(in []string) []string {
	out := append([]string{}, in...)
	sort.Strings(out)
	return out
}
