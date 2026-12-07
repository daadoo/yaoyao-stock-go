// 通用工具：代码归一化、日期、数值与浮点格式化。
// 对应 Python 版 utils.py（日志部分独立在 logx.go）。
package yaoyao

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	reSuffix = regexp.MustCompile(`\.(sh|sz|bj|ss)$`)
	rePrefix = regexp.MustCompile(`^(sh|sz|bj)`)
	reDigit  = regexp.MustCompile(`\d`)
	reCode6  = regexp.MustCompile(`^\d{6}$`)
)

// NormalizeCode 归一化股票代码：600000.SH / sh600000 / 600000 → 6 位数字。
func NormalizeCode(code string) string {
	text := strings.ToLower(strings.TrimSpace(code))
	text = reSuffix.ReplaceAllString(text, "")
	text = rePrefix.ReplaceAllString(text, "")
	var b strings.Builder
	for _, r := range text {
		if reDigit.MatchString(string(r)) {
			b.WriteRune(r)
		}
	}
	text = b.String()
	if text == "" {
		return ""
	}
	for len(text) < 6 {
		text = "0" + text
	}
	return text
}

// IsValidCode 判断是否为 6 位数字代码。
func IsValidCode(code string) bool {
	return reCode6.MatchString(code)
}

// PctChange 计算涨跌幅；前值为 0 或缺失时返回 nil。
func PctChange(cur float64, prev *float64) *float64 {
	if prev == nil || *prev == 0 {
		return nil
	}
	v := (cur - *prev) / *prev
	return &v
}

// Clamp 把数值限制在 [lo, hi]。
func Clamp(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

// PreviousTradingDate 在已排序交易日中取 trade_date 之前最近一个交易日。
func PreviousTradingDate(tradeDate string, dates []string) *string {
	var prior []string
	for _, d := range dates {
		if d < tradeDate {
			prior = append(prior, d)
		}
	}
	if len(prior) == 0 {
		return nil
	}
	v := prior[len(prior)-1]
	return &v
}

// AddTradingDates 从 date 当日起向后数第 n 个交易日（含当日为第 0 个）。
func AddTradingDates(date string, dates []string, n int) *string {
	var future []string
	for _, d := range dates {
		if d >= date {
			future = append(future, d)
		}
	}
	if len(future) == 0 {
		return nil
	}
	if len(future) > n {
		v := future[n]
		return &v
	}
	v := future[len(future)-1]
	return &v
}

// PyFloatRepr 尽量贴近 Python repr(float) 的输出：
// 最短往返表示，整数值补 ".0"，指数写法保持 1e-05 风格。
func PyFloatRepr(v float64) string {
	s := strconv.FormatFloat(v, 'g', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

func pyFloatRepr(v float64) string { return PyFloatRepr(v) }

// toFloat 把 JSON 解出的数值转成 float64（兼容 int / float / 字符串）。
func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		return int(x), true
	case float32:
		return int(x), true
	}
	f, ok := toFloat(v)
	if !ok {
		return 0, false
	}
	return int(f), true
}

func toBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		return strings.EqualFold(x, "true"), true
	}
	if f, ok := toFloat(v); ok {
		return f != 0, true
	}
	return false, false
}

func toStr(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case nil:
		return "", true
	}
	return fmt.Sprint(v), true
}

// toIntSlice 把 []any / []int 转成 []int。
func toIntSlice(v any) ([]int, bool) {
	switch x := v.(type) {
	case []int:
		return x, true
	case []any:
		out := make([]int, 0, len(x))
		for _, item := range x {
			n, ok := toInt(item)
			if !ok {
				return nil, false
			}
			out = append(out, n)
		}
		return out, true
	}
	return nil, false
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
