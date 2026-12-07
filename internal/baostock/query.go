package baostock

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// KDataRequest 是 query_history_k_data_plus 的参数，字段含义对齐 Python 版。
type KDataRequest struct {
	// Code 支持 sh.600000、600000.sh、sh600000、600000 等写法。
	Code string
	// Fields 为数据列，如 date,code,open,high,low,close,preclose,volume,amount。
	Fields []string
	// StartDate 与 EndDate 为闭区间，默认 2015-01-01 至今天。
	StartDate string
	EndDate   string
	// Frequency 支持 d/w/m/5/15/30/60，默认 d。
	Frequency string
	// AdjustFlag 1 后复权、2 前复权、3 不复权，默认 3（与服务端默认一致）。
	AdjustFlag string
	// PageSize 为每页条数，默认 2000。
	PageSize int
}

// SplitFields 把 "date,open,close" 形式的字段串拆成切片。
func SplitFields(fields string) []string {
	if strings.TrimSpace(fields) == "" {
		return nil
	}
	raw := strings.Split(fields, AttributeSplit)
	out := make([]string, 0, len(raw))
	for _, field := range raw {
		if trimmed := strings.TrimSpace(field); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

var validFrequencies = map[string]bool{
	FrequencyDaily: true, FrequencyWeek: true, FrequencyMonth: true,
	FrequencyMin5: true, FrequencyMin15: true, FrequencyMin30: true, FrequencyMin60: true,
}

// QueryHistoryKDataPlus 获取历史 K 线，对应 Python 的 query_history_k_data_plus。
//
// 请求的消息类型为 95，响应体（96）由服务端 zlib 压缩，本方法已自动解压。
func (c *Client) QueryHistoryKDataPlus(ctx context.Context, req KDataRequest) (*Result, error) {
	code, err := NormalizeCode(req.Code)
	if err != nil {
		return nil, err
	}
	fields := normalizeFieldList(req.Fields)
	if len(fields) == 0 {
		return nil, NewError(ErrCodeParam, "指示简称不能为空，请检查。")
	}
	start := strings.TrimSpace(req.StartDate)
	if start == "" {
		start = DefaultStartDate
	}
	end := strings.TrimSpace(req.EndDate)
	if end == "" {
		end = time.Now().Format("2006-01-02")
	}
	startTime, err := parseDate(start, ErrCodeStartDate)
	if err != nil {
		return nil, err
	}
	endTime, err := parseDate(end, ErrCodeEndDate)
	if err != nil {
		return nil, err
	}
	if endTime.Before(startTime) {
		return nil, NewError(ErrCodeStartOverEnd, "起始日期大于终止日期，请修改。")
	}

	frequency := strings.ToLower(strings.TrimSpace(req.Frequency))
	if frequency == "" {
		frequency = FrequencyDaily
	}
	if !validFrequencies[frequency] {
		return nil, NewError(ErrCodeParam, "数据类型（frequency）不支持："+frequency)
	}
	adjust := strings.TrimSpace(req.AdjustFlag)
	if adjust == "" {
		adjust = AdjustNone
	}
	if adjust != AdjustBackward && adjust != AdjustForward && adjust != AdjustNone {
		return nil, NewError(ErrCodeParam, "复权类型（adjustflag）仅支持 1/2/3。")
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = DefaultPerPageCount
	}

	user := c.UserID()
	fieldText := strings.Join(fields, AttributeSplit)
	build := func(page int) string {
		return strings.Join([]string{
			"query_history_k_data_plus", user, strconv.Itoa(page), strconv.Itoa(pageSize),
			code, fieldText, start, end, frequency, adjust,
		}, messageSplit)
	}

	result, err := c.do(ctx, MsgHistoryKDataPlusRequest, build(1))
	if err != nil {
		return nil, err
	}
	result.Fields = extraFields(result, 1, fields)
	result.nextPage = func(page int) (*Result, error) {
		next, err := c.do(ctx, MsgHistoryKDataPlusRequest, build(page))
		if err != nil {
			return nil, err
		}
		next.Fields = extraFields(next, 1, fields)
		return next, nil
	}
	return result, nil
}

// QueryTradeDates 查询交易日历，对应 Python 的 query_trade_dates。
// 返回列一般为 calendar_date、is_trading_day（1 交易日 / 0 非交易日）。
func (c *Client) QueryTradeDates(ctx context.Context, startDate, endDate string) (*Result, error) {
	start := strings.TrimSpace(startDate)
	if start == "" {
		start = DefaultStartDate
	}
	end := strings.TrimSpace(endDate)
	if end == "" {
		end = time.Now().Format("2006-01-02")
	}
	if _, err := parseDate(start, ErrCodeStartDate); err != nil {
		return nil, err
	}
	if _, err := parseDate(end, ErrCodeEndDate); err != nil {
		return nil, err
	}

	user := c.UserID()
	build := func(page int) string {
		return strings.Join([]string{
			"query_trade_dates", user, strconv.Itoa(page), strconv.Itoa(DefaultPerPageCount),
			start, end,
		}, messageSplit)
	}
	result, err := c.do(ctx, MsgTradeDatesRequest, build(1))
	if err != nil {
		return nil, err
	}
	result.Fields = extraFields(result, 2, []string{"calendar_date", "is_trading_day"})
	result.nextPage = func(page int) (*Result, error) {
		next, err := c.do(ctx, MsgTradeDatesRequest, build(page))
		if err != nil {
			return nil, err
		}
		next.Fields = extraFields(next, 2, []string{"calendar_date", "is_trading_day"})
		return next, nil
	}
	return result, nil
}

// QueryAllStock 查询指定日期的全部证券，对应 Python 的 query_all_stock。
// 返回列一般为 code、tradeStatus、code_name。
func (c *Client) QueryAllStock(ctx context.Context, day string) (*Result, error) {
	if strings.TrimSpace(day) == "" {
		day = time.Now().Format("2006-01-02")
	}
	if _, err := parseDate(day, ErrCodeDate); err != nil {
		return nil, err
	}

	user := c.UserID()
	build := func(page int) string {
		return strings.Join([]string{
			"query_all_stock", user, strconv.Itoa(page), strconv.Itoa(DefaultPerPageCount), day,
		}, messageSplit)
	}
	result, err := c.do(ctx, MsgAllStockRequest, build(1))
	if err != nil {
		return nil, err
	}
	result.Fields = extraFields(result, 1, []string{"code", "tradeStatus", "code_name"})
	result.nextPage = func(page int) (*Result, error) {
		next, err := c.do(ctx, MsgAllStockRequest, build(page))
		if err != nil {
			return nil, err
		}
		next.Fields = extraFields(next, 1, []string{"code", "tradeStatus", "code_name"})
		return next, nil
	}
	return result, nil
}

// QueryStockBasic 查询证券基本资料，对应 Python 的 query_stock_basic。
// code 可空，code_name 支持模糊查询；返回列一般为
// code、code_name、ipoDate、outDate、type、status。
func (c *Client) QueryStockBasic(ctx context.Context, code, codeName string) (*Result, error) {
	normalized := ""
	if strings.TrimSpace(code) != "" {
		var err error
		normalized, err = NormalizeCode(code)
		if err != nil {
			return nil, err
		}
	}

	user := c.UserID()
	build := func(page int) string {
		return strings.Join([]string{
			"query_stock_basic", user, strconv.Itoa(page), strconv.Itoa(DefaultPerPageCount),
			normalized, strings.TrimSpace(codeName),
		}, messageSplit)
	}
	result, err := c.do(ctx, MsgStockBasicRequest, build(1))
	if err != nil {
		return nil, err
	}
	result.Fields = extraFields(result, 2, []string{"code", "code_name", "ipoDate", "outDate", "type", "status"})
	result.nextPage = func(page int) (*Result, error) {
		next, err := c.do(ctx, MsgStockBasicRequest, build(page))
		if err != nil {
			return nil, err
		}
		next.Fields = extraFields(next, 2, []string{"code", "code_name", "ipoDate", "outDate", "type", "status"})
		return next, nil
	}
	return result, nil
}

// extraFields 从附加回显字段里取列名；缺失时回退到调用方给的默认列。
func extraFields(result *Result, index int, fallback []string) []string {
	if result != nil && len(result.Extra) > index {
		if fields := SplitFields(result.Extra[index]); len(fields) > 0 {
			return fields
		}
	}
	return append([]string(nil), fallback...)
}

func normalizeFieldList(fields []string) []string {
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		for _, part := range strings.Split(field, AttributeSplit) {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	return out
}

func parseDate(value, errorCode string) (time.Time, error) {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, NewError(errorCode, "日期格式不正确，请修改："+value)
	}
	return parsed, nil
}
