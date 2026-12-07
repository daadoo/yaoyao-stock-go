package baostock

import "strings"

// 市场前缀。
const (
	MarketSH = "sh"
	MarketSZ = "sz"
	MarketBJ = "bj"
)

// 板块标识，与 yaoyao 引擎的 Board 取值一致。
const (
	BoardMain = "main"
	BoardGEM  = "gem"
	BoardSTAR = "star"
	BoardBSE  = "bse"
)

// NormalizeCode 把各种常见写法归一化为 baostock 的 9 位代码，如 sh.600000。
//
// 支持 "sh.600000"、"sh600000"、"600000.sh"、"600000sh"、"600000"（6 位时按首位推断市场）。
// Python 版只接受 9 位且以 sh/sz 结尾的两种写法，这里放宽为常用输入形式。
func NormalizeCode(code string) (string, error) {
	market, num, err := splitCode(code)
	if err != nil {
		return "", err
	}
	return market + "." + num, nil
}

// SixDigitCode 返回 6 位证券代码，如 600000。
func SixDigitCode(code string) (string, error) {
	_, num, err := splitCode(code)
	if err != nil {
		return "", err
	}
	return num, nil
}

// MarketOf 返回归一化代码的市场前缀。
func MarketOf(code string) (string, error) {
	market, _, err := splitCode(code)
	if err != nil {
		return "", err
	}
	return market, nil
}

// BoardOf 按代码前缀推断板块：主板 / 创业板 / 科创板 / 北交所。
func BoardOf(code string) string {
	market, num, err := splitCode(code)
	if err != nil {
		return BoardMain
	}
	switch market {
	case MarketBJ:
		return BoardBSE
	case MarketSH:
		if strings.HasPrefix(num, "688") || strings.HasPrefix(num, "689") {
			return BoardSTAR
		}
	case MarketSZ:
		if strings.HasPrefix(num, "300") || strings.HasPrefix(num, "301") {
			return BoardGEM
		}
	}
	return BoardMain
}

// IsIndexCode 判断是否为常见指数代码（sh.000xxx / sz.399xxx / bj.899xxx）。
func IsIndexCode(code string) bool {
	market, num, err := splitCode(code)
	if err != nil {
		return false
	}
	switch market {
	case MarketSH:
		return strings.HasPrefix(num, "000")
	case MarketSZ:
		return strings.HasPrefix(num, "399")
	case MarketBJ:
		return strings.HasPrefix(num, "899")
	}
	return false
}

func splitCode(code string) (market, num string, err error) {
	s := strings.ToLower(strings.TrimSpace(code))
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return "", "", NewError(ErrCodeParamEmpty, "股票代码不能为空，请检查。")
	}
	switch {
	case hasMarketPrefix(s):
		market, num = s[:2], s[3:]
	case strings.HasSuffix(s, "."+MarketSH) || strings.HasSuffix(s, "."+MarketSZ) || strings.HasSuffix(s, "."+MarketBJ):
		market, num = s[len(s)-2:], s[:len(s)-3]
	case len(s) == 8 && isLettersMarket(s[:2]) && isDigits(s[2:]):
		market, num = s[:2], s[2:]
	case len(s) == 8 && isDigits(s[:6]) && isLettersMarket(s[6:]):
		market, num = s[6:], s[:6]
	case len(s) == 6 && isDigits(s):
		market, num = marketFromDigits(s), s
	default:
		return "", "", NewError(ErrCodeParam, "股票代码格式不正确，请检查。格式示例：sh.600000。")
	}
	if !isDigits(num) || len(num) != 6 {
		return "", "", NewError(ErrCodeParam, "股票代码应为 6 位数字，请检查。格式示例：sh.600000。")
	}
	if market != MarketSH && market != MarketSZ && market != MarketBJ {
		return "", "", NewError(ErrCodeParam, "股票代码市场前缀仅支持 sh/sz/bj，请检查。")
	}
	return market, num, nil
}

func hasMarketPrefix(s string) bool {
	if len(s) < 4 {
		return false
	}
	return (s[:2] == MarketSH || s[:2] == MarketSZ || s[:2] == MarketBJ) && s[2] == '.'
}

func isLettersMarket(s string) bool { return s == MarketSH || s == MarketSZ || s == MarketBJ }

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func marketFromDigits(num string) string {
	switch num[0] {
	case '6':
		return MarketSH
	case '0', '2', '3':
		return MarketSZ
	case '4', '8', '9':
		return MarketBJ
	default:
		return MarketSZ
	}
}
