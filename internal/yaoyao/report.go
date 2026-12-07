// 人读报告：屏幕打印与文本文件输出（README 1.6.3-1.6.4、5.4、5.5）。
// 对应 Python 版 report.py。
package yaoyao

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// Placeholder 空值占位符。
	Placeholder = "—"
	// LabelWidth 显示宽度（全角按 2 计）。
	LabelWidth = 10
)

var indent = strings.Repeat(" ", LabelWidth+1)

// FormatSeriesText 把序列判定结果排成每日一行的表格，用于观察状态机迁移。
func FormatSeriesText(results []PatternResult) string {
	if len(results) == 0 {
		return "（无序列结果）"
	}
	var b strings.Builder
	b.WriteString("  日期        形态 状态        天数  置信度  说明\n")
	for i, r := range results {
		pattern := "—"
		if r.Pattern != nil {
			pattern = *r.Pattern
		}
		state := "—"
		if r.PatternState != nil {
			state = *r.PatternState
		}
		if r.Status != "ok" {
			code := Placeholder
			if r.ErrorCode != nil {
				code = *r.ErrorCode
			}
			fmt.Fprintf(&b, "%2d  %s 错误 %s: %s\n", i+1, r.TradeDate, code, r.Reason)
			continue
		}
		note := ""
		for _, w := range r.Meta.Warnings {
			switch w {
			case "HYSTERESIS_HOLD", "MIN_DURATION_HOLD", "HOLD_EXPIRED",
				"FALSE_BREAKOUT", "ILLEGAL_TRANSITION", "RESUMED_AFTER_EVENT":
				if note != "" {
					note += ","
				}
				note += w
			}
		}
		fmt.Fprintf(&b, "%2d  %s %-5s %-10s %3d  %.2f   %s\n",
			i+1, r.TradeDate, pattern, state, r.PatternDays, r.Confidence, note)
	}
	return strings.TrimRight(b.String(), "\n")
}

// dispWidth 按终端显示宽度计算：全角/宽字符计 2，其余计 1。
func dispWidth(text string) int {
	width := 0
	for _, r := range text {
		if isWideRune(r) {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func isWideRune(r rune) bool {
	switch {
	case r >= 0x1100 && r <= 0x115F,
		r >= 0x2E80 && r <= 0xA4CF,
		r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF,
		r >= 0xFE10 && r <= 0xFE19,
		r >= 0xFE30 && r <= 0xFE6F,
		r >= 0xFF00 && r <= 0xFF60,
		r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x1F300 && r <= 0x1F64F:
		return true
	}
	return false
}

func padRight(text string, width int) string {
	gap := width - dispWidth(text)
	if gap < 0 {
		gap = 0
	}
	return text + strings.Repeat(" ", gap)
}

// fmtValue 把字段值转成可打印文本；nil/空串统一占位，bool 保留是/否。
func fmtValue(value any) string {
	switch v := value.(type) {
	case nil:
		return Placeholder
	case bool:
		if v {
			return "是"
		}
		return "否"
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return Placeholder
		}
		return text
	case float64:
		if v == float64(int64(v)) {
			return fmt.Sprintf("%d", int64(v))
		}
		return PyFloatRepr(v)
	case float32:
		return PyFloatRepr(float64(v))
	case int:
		return fmt.Sprintf("%d", v)
	case map[string]any:
		payload, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(payload)
	case []string:
		payload, _ := json.Marshal(v)
		return string(payload)
	case []any:
		payload, _ := json.Marshal(v)
		return string(payload)
	}
	return fmt.Sprint(value)
}

func formatLine(label string, value any) string {
	text := fmtValue(value)
	parts := strings.Split(text, "\n")
	head := ""
	if len(parts) > 0 {
		head = parts[0]
	}
	lines := []string{padRight(label+":", LabelWidth) + " " + head}
	for _, line := range parts[1:] {
		lines = append(lines, indent+line)
	}
	return strings.Join(lines, "\n")
}

// FormatRequestText 渲染请求参数块。
func FormatRequestText(r EvaluateRequest) string {
	rows := [][2]any{
		{"证券代码", r.StockCode},
		{"交易日", r.TradeDate},
		{"事件方向", derefStr(r.EventSide)},
		{"事件程度", derefFloat(r.EventDegree)},
		{"事件备注", derefStr(r.EventNote)},
		{"参数重载", r.ParamsOverride},
		{"强制模式", r.StrictMode},
	}
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		lines = append(lines, formatLine(row[0].(string), row[1]))
	}
	return "=== 业务请求参数 ===\n" + strings.Join(lines, "\n")
}

func derefStr(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func derefFloat(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func fmtOpt(v *float64) string {
	if v == nil {
		return Placeholder
	}
	return fmt.Sprintf("%.2f", *v)
}

// FormatResultText 渲染单条结果。
func FormatResultText(r PatternResult) string {
	ind := r.Indicator
	ev := r.EventInfo
	pattern := "null"
	if r.Pattern != nil {
		pattern = *r.Pattern
	}
	state := Placeholder
	if r.PatternState != nil {
		state = *r.PatternState
	}
	structure := Placeholder
	if r.Structure != nil {
		structure = *r.Structure
	}
	since := ""
	if r.PatternSince != nil && *r.PatternSince != "" {
		since = fmt.Sprintf(" (since %s)", *r.PatternSince)
	}
	hits := Placeholder
	if len(r.Hits) > 0 {
		hits = strings.Join(r.Hits, " ")
	}
	reason := Placeholder
	if r.Reason != "" {
		reason = r.Reason
	}

	lines := []string{
		fmt.Sprintf("=== 评估时间： %s ===", time.Now().Format("2006-01-02 15:04:05")),
		fmt.Sprintf("目标股票： %s @交易日： %s ===", r.StockCode, r.TradeDate),
		fmt.Sprintf("形态: %s (%s)  置信度: %.2f", pattern, state, r.Confidence),
		fmt.Sprintf("结构: %s  持续: %d 日%s", structure, r.PatternDays, since),
		fmt.Sprintf("命中信号: %s", hits),
		fmt.Sprintf("理由: %s", reason),
		fmt.Sprintf("关键位: 突破 %s / 支撑 %s / 压力 %s",
			fmtOpt(r.KeyLevel.BreakoutPrice), fmtOpt(r.KeyLevel.Support), fmtOpt(r.KeyLevel.Resistance)),
		fmt.Sprintf("指标: MA5=%s MA10=%s MA20=%s MA60=%s | RSI6=%s ADX=%s | DIF=%s DEA=%s HIST=%s | BIAS6=%s 量比=%s",
			fmtOpt(ind.MA5), fmtOpt(ind.MA10), fmtOpt(ind.MA20), fmtOpt(ind.MA60),
			fmtOpt(ind.RSI6), fmtOpt(ind.ADX),
			fmtOpt(ind.MACDDif), fmtOpt(ind.MACDDea), fmtOpt(ind.MACDHist),
			fmtOpt(ind.BIAS6), fmtOpt(ind.VolRatio)),
	}
	if ev.IsEvent {
		line := fmt.Sprintf("事件: [%s] %s 影响度 %.2f 窗口至 %s 来源 %s",
			ev.EventType, ev.Side, ev.Degree, orDash(ev.ExpireDate), ev.Source)
		if ev.Note != "" {
			line += " 摘要: " + ev.Note
		}
		lines = append(lines, line)
	}
	if len(r.Meta.Warnings) > 0 {
		lines = append(lines, fmt.Sprintf("告警: %s", strings.Join(r.Meta.Warnings, ", ")))
	}
	if r.Status == "error" && r.ErrorCode != nil {
		lines = append(lines, fmt.Sprintf("错误: %s", *r.ErrorCode))
	}
	return strings.Join(lines, "\n")
}

// FormatSummary 渲染批量汇总。
func FormatSummary(results []PatternResult) string {
	counts := map[string]int{}
	errors := 0
	for _, r := range results {
		key := "null"
		if r.Pattern != nil {
			key = *r.Pattern
		}
		counts[key]++
		if r.Status == "error" {
			errors++
		}
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	dist := make([]string, 0, len(keys))
	for _, k := range keys {
		dist = append(dist, fmt.Sprintf("%s=%d", k, counts[k]))
	}
	lines := []string{
		"=== 批量汇总 ===",
		fmt.Sprintf("总数: %d", len(results)),
		"分布: " + strings.Join(dist, ", "),
		fmt.Sprintf("失败: %d", errors),
	}
	return strings.Join(lines, "\n")
}

// WriteReport 将结果与人读摘要写入文本文件。
func WriteReport(results []PatternResult, path string) error {
	blocks := make([]string, 0, len(results)+1)
	for _, r := range results {
		blocks = append(blocks, FormatResultText(r))
	}
	if len(results) > 1 {
		blocks = append(blocks, FormatSummary(results))
	}
	content := strings.Join(blocks, "\n\n") + "\n"
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("创建报告目录 %s 失败: %w", dir, err)
		}
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
