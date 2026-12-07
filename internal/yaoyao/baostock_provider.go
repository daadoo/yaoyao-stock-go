package yaoyao

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	bs "yaoyao-stock-go/internal/baostock"
)

// BaostockOptions 是在线数据源配置。
type BaostockOptions struct {
	// Config 是底层 baostock 客户端配置（服务器、账号、超时）。
	Config bs.Config
	// AdjustFlag 是复权方式，默认前复权（2），与判定口径一致。
	AdjustFlag string
	// IncludeRawClose 为 true 时额外查询一次不复权收盘价填充 CloseRaw，
	// 只用于展示，判定始终使用前复权 Close。
	IncludeRawClose bool
	// TradeDatesStart 是交易日历查询起点，默认 2015-01-01。
	TradeDatesStart string
}

// DefaultBaostockOptions 返回默认配置：匿名账号、前复权、15 秒超时，
// 并额外取一次不复权收盘价，保证落盘 CSV 与 data/<code>.csv 的列内容同构。
func DefaultBaostockOptions() BaostockOptions {
	return BaostockOptions{
		Config:          bs.DefaultConfig(),
		AdjustFlag:      bs.AdjustForward,
		IncludeRawClose: true,
		TradeDatesStart: bs.DefaultStartDate,
	}
}

// BaostockProvider 是 BaoStock 在线行情源，实现 DataProvider。
//
// 登录是惰性的：构造时不联网，首次取数才建立连接，避免 --data-dir Baostock
// 在没有实际查询时阻塞或失败。交易日历与证券资料带内存缓存。
type BaostockProvider struct {
	client *bs.Client
	opts   BaostockOptions

	loginMu sync.Mutex

	cacheMu      sync.Mutex
	infoCache    map[string]SecurityInfo
	tradeDates   []string
	tradeDatesAt time.Time
}

// NewBaostockProvider 创建在线数据源，不建立网络连接。
func NewBaostockProvider(opts BaostockOptions) *BaostockProvider {
	return newBaostockProvider(bs.NewClient(clientOptions(opts.Config)...), opts)
}

// newBaostockProvider 允许注入客户端，便于用假服务器测试映射逻辑。
func newBaostockProvider(client *bs.Client, opts BaostockOptions) *BaostockProvider {
	if opts.AdjustFlag == "" {
		opts.AdjustFlag = bs.AdjustForward
	}
	if opts.TradeDatesStart == "" {
		opts.TradeDatesStart = bs.DefaultStartDate
	}
	return &BaostockProvider{
		client:    client,
		opts:      opts,
		infoCache: map[string]SecurityInfo{},
	}
}

func clientOptions(cfg bs.Config) []bs.Option {
	opts := make([]bs.Option, 0, 7)
	if cfg.Server != "" {
		opts = append(opts, bs.WithServer(cfg.Server))
	}
	if cfg.Port > 0 {
		opts = append(opts, bs.WithPort(cfg.Port))
	}
	if cfg.Timeout > 0 {
		opts = append(opts, bs.WithTimeout(cfg.Timeout))
	}
	if cfg.UserID != "" {
		opts = append(opts, bs.WithUserID(cfg.UserID))
	}
	if cfg.Password != "" {
		opts = append(opts, bs.WithPassword(cfg.Password))
	}
	if cfg.APIKey != "" {
		opts = append(opts, bs.WithAPIKey(cfg.APIKey))
	}
	if cfg.Version != "" {
		opts = append(opts, bs.WithVersion(cfg.Version))
	}
	return opts
}

// Name 返回数据源名称。
func (p *BaostockProvider) Name() string { return "baostock" }

// Close 关闭在线会话。
func (p *BaostockProvider) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), p.timeout())
	defer cancel()
	return p.client.Logout(ctx)
}

func (p *BaostockProvider) timeout() time.Duration {
	if p.opts.Config.Timeout > 0 {
		return p.opts.Config.Timeout
	}
	return 15 * time.Second
}

func (p *BaostockProvider) ensure(ctx context.Context) error {
	p.loginMu.Lock()
	defer p.loginMu.Unlock()
	if p.client.IsLoggedIn() {
		return nil
	}
	if err := p.client.Login(ctx); err != nil {
		return fmt.Errorf("baostock 登录失败: %w", err)
	}
	return nil
}

// GetBars 返回截至 endDate 的最近 limit 根前复权日线，只保留交易状态为 1 的记录。
//
// 先按 2*limit+60 个自然日的窗口取数；样本不足（新股、长期停牌）时放宽到
// TradeDatesStart 再取一次。返回按日期升序排列。
func (p *BaostockProvider) GetBars(code, endDate string, limit int) ([]Bar, error) {
	if limit <= 0 {
		limit = 250
	}
	bsCode, err := bs.NormalizeCode(code)
	if err != nil {
		return nil, err
	}
	end := strings.TrimSpace(endDate)
	if end == "" {
		end = time.Now().Format("2006-01-02")
	}

	ctx, cancel := context.WithTimeout(context.Background(), p.timeout())
	defer cancel()
	if err := p.ensure(ctx); err != nil {
		return nil, err
	}

	start := shiftDate(end, -(limit*2 + 60))
	bars, err := p.fetchBars(ctx, bsCode, start, end)
	if err != nil {
		return nil, err
	}
	if len(bars) < limit && start > p.opts.TradeDatesStart {
		bars, err = p.fetchBars(ctx, bsCode, p.opts.TradeDatesStart, end)
		if err != nil {
			return nil, err
		}
	}
	if len(bars) == 0 {
		return nil, nil
	}
	bars = tail(bars, limit)

	if p.opts.IncludeRawClose {
		raw, err := p.fetchRawClose(ctx, bsCode, bars[0].Date, end)
		if err != nil {
			return nil, err
		}
		for i := range bars {
			if v, ok := raw[bars[i].Date]; ok {
				value := v
				bars[i].CloseRaw = &value
			}
		}
	}
	return bars, nil
}

func (p *BaostockProvider) fetchBars(ctx context.Context, bsCode, start, end string) ([]Bar, error) {
	adjust := p.opts.AdjustFlag
	fields := barFieldsFor(bsCode)
	if bs.IsIndexCode(bsCode) {
		adjust = bs.AdjustNone
	}
	result, err := p.client.QueryHistoryKDataPlus(ctx, bs.KDataRequest{
		Code:       bsCode,
		Fields:     fields,
		StartDate:  start,
		EndDate:    end,
		Frequency:  bs.FrequencyDaily,
		AdjustFlag: adjust,
	})
	if err != nil {
		return nil, fmt.Errorf("baostock 查询 %s 日线失败: %w", bsCode, err)
	}
	if !result.OK() {
		return nil, fmt.Errorf("baostock 查询 %s 日线失败: %w", bsCode, result.AsError())
	}
	rows, err := result.GetAll()
	if err != nil {
		return nil, fmt.Errorf("baostock 读取 %s 日线失败: %w", bsCode, err)
	}
	bars, err := barsFromRows(result.Fields, rows)
	if err != nil {
		return nil, fmt.Errorf("baostock 解析 %s 日线失败: %w", bsCode, err)
	}
	sort.SliceStable(bars, func(i, j int) bool { return bars[i].Date < bars[j].Date })
	return bars, nil
}

func (p *BaostockProvider) fetchRawClose(ctx context.Context, bsCode, start, end string) (map[string]float64, error) {
	result, err := p.client.QueryHistoryKDataPlus(ctx, bs.KDataRequest{
		Code:       bsCode,
		Fields:     []string{"date", "close"},
		StartDate:  start,
		EndDate:    end,
		Frequency:  bs.FrequencyDaily,
		AdjustFlag: bs.AdjustNone,
	})
	if err != nil {
		return nil, fmt.Errorf("baostock 查询 %s 不复权收盘价失败: %w", bsCode, err)
	}
	if !result.OK() {
		return nil, fmt.Errorf("baostock 查询 %s 不复权收盘价失败: %w", bsCode, result.AsError())
	}
	rows, err := result.GetAll()
	if err != nil {
		return nil, fmt.Errorf("baostock 读取 %s 不复权收盘价失败: %w", bsCode, err)
	}
	dateIdx := result.FieldIndex("date")
	closeIdx := result.FieldIndex("close")
	if dateIdx < 0 || closeIdx < 0 {
		return nil, fmt.Errorf("baostock 不复权响应缺少 date/close 列: %v", result.Fields)
	}
	out := make(map[string]float64, len(rows))
	for _, row := range rows {
		if dateIdx >= len(row) || closeIdx >= len(row) {
			continue
		}
		v, perr := strconv.ParseFloat(strings.TrimSpace(row[closeIdx]), 64)
		if perr != nil {
			continue
		}
		out[row[dateIdx]] = v
	}
	return out, nil
}

// GetSecurityInfo 查询证券资料，名称含 ST 前缀时视为 ST。
func (p *BaostockProvider) GetSecurityInfo(code string) (SecurityInfo, error) {
	six, err := bs.SixDigitCode(code)
	if err != nil {
		return SecurityInfo{}, err
	}
	bsCode, err := bs.NormalizeCode(code)
	if err != nil {
		return SecurityInfo{}, err
	}

	p.cacheMu.Lock()
	if info, ok := p.infoCache[six]; ok {
		p.cacheMu.Unlock()
		return info, nil
	}
	p.cacheMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), p.timeout())
	defer cancel()
	if err := p.ensure(ctx); err != nil {
		return SecurityInfo{}, err
	}

	result, err := p.client.QueryStockBasic(ctx, bsCode, "")
	if err != nil {
		return SecurityInfo{}, fmt.Errorf("baostock 查询证券资料失败: %w", err)
	}
	info := SecurityInfo{Code: six, Board: bs.BoardOf(bsCode)}
	if !result.OK() {
		// 代码不存在等情况按未知标的信息处理，交由行情查询给出无数据结论。
		return info, nil
	}
	rows, err := result.GetAll()
	if err != nil {
		return SecurityInfo{}, fmt.Errorf("baostock 读取证券资料失败: %w", err)
	}
	for _, row := range rows {
		rowMap := result.RowMap(row)
		candidate, cerr := bs.SixDigitCode(rowMap["code"])
		if cerr != nil || candidate != six {
			continue
		}
		info.Name = strings.TrimSpace(rowMap["code_name"])
		if ipo := strings.TrimSpace(rowMap["ipoDate"]); ipo != "" {
			value := ipo
			info.ListDate = &value
		}
		info.IsST = isSTName(info.Name)
		break
	}

	p.cacheMu.Lock()
	p.infoCache[six] = info
	p.cacheMu.Unlock()
	return info, nil
}

// GetTradeDates 返回交易日历（仅 is_trading_day=1 的日期），缓存 6 小时。
func (p *BaostockProvider) GetTradeDates() ([]string, error) {
	p.cacheMu.Lock()
	if len(p.tradeDates) > 0 && time.Since(p.tradeDatesAt) < 6*time.Hour {
		dates := append([]string(nil), p.tradeDates...)
		p.cacheMu.Unlock()
		return dates, nil
	}
	p.cacheMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), p.timeout())
	defer cancel()
	if err := p.ensure(ctx); err != nil {
		return nil, err
	}

	end := time.Now().Format("2006-01-02")
	result, err := p.client.QueryTradeDates(ctx, p.opts.TradeDatesStart, end)
	if err != nil {
		return nil, fmt.Errorf("baostock 查询交易日历失败: %w", err)
	}
	if !result.OK() {
		return nil, fmt.Errorf("baostock 查询交易日历失败: %w", result.AsError())
	}
	rows, err := result.GetAll()
	if err != nil {
		return nil, fmt.Errorf("baostock 读取交易日历失败: %w", err)
	}

	dateIdx := result.FieldIndex("calendar_date")
	if dateIdx < 0 {
		dateIdx = 0
	}
	tradingIdx := result.FieldIndex("is_trading_day")
	if tradingIdx < 0 {
		tradingIdx = 1
	}
	dates := make([]string, 0, len(rows))
	for _, row := range rows {
		if dateIdx >= len(row) || tradingIdx >= len(row) {
			continue
		}
		if strings.TrimSpace(row[tradingIdx]) != "1" {
			continue
		}
		if day := strings.TrimSpace(row[dateIdx]); day != "" {
			dates = append(dates, day)
		}
	}
	sort.Strings(dates)

	p.cacheMu.Lock()
	p.tradeDates = dates
	p.tradeDatesAt = time.Now()
	p.cacheMu.Unlock()
	return append([]string(nil), dates...), nil
}

// barFieldsFor 返回日线字段列表；指数不支持复权与交易状态字段。
func barFieldsFor(bsCode string) []string {
	base := []string{"date", "open", "high", "low", "close", "preclose", "volume", "amount"}
	if bs.IsIndexCode(bsCode) {
		return base
	}
	return append(base, "adjustflag", "tradestatus", "isST")
}

// barsFromRows 把服务端行数据转换为 Bar，跳过非交易日（tradestatus != 1）。
func barsFromRows(fields []string, rows [][]string) ([]Bar, error) {
	index := make(map[string]int, len(fields))
	for i, field := range fields {
		if _, exists := index[field]; !exists {
			index[field] = i
		}
	}
	for _, required := range []string{"date", "open", "high", "low", "close"} {
		if _, ok := index[required]; !ok {
			return nil, fmt.Errorf("缺少必需字段 %q（实际列: %v）", required, fields)
		}
	}

	bars := make([]Bar, 0, len(rows))
	for _, row := range rows {
		if tsIdx, ok := index["tradestatus"]; ok {
			if value := cellAt(row, tsIdx); value != "" && value != "1" {
				continue
			}
		}
		date := cellAt(row, index["date"])
		if date == "" {
			continue
		}
		bar := Bar{Date: date}
		if err := fillFloat(row, index["open"], &bar.Open); err != nil {
			return nil, rowFieldError(date, "open", err)
		}
		if err := fillFloat(row, index["high"], &bar.High); err != nil {
			return nil, rowFieldError(date, "high", err)
		}
		if err := fillFloat(row, index["low"], &bar.Low); err != nil {
			return nil, rowFieldError(date, "low", err)
		}
		if err := fillFloat(row, index["close"], &bar.Close); err != nil {
			return nil, rowFieldError(date, "close", err)
		}
		if idx, ok := index["volume"]; ok {
			if err := fillFloat(row, idx, &bar.Volume); err != nil {
				return nil, rowFieldError(date, "volume", err)
			}
		}
		if idx, ok := index["amount"]; ok {
			if err := fillFloat(row, idx, &bar.Amount); err != nil {
				return nil, rowFieldError(date, "amount", err)
			}
		}
		if idx, ok := index["preclose"]; ok && cellAt(row, idx) != "" {
			var preClose float64
			if err := fillFloat(row, idx, &preClose); err != nil {
				return nil, rowFieldError(date, "preclose", err)
			}
			bar.PreClose = &preClose
		}
		bars = append(bars, bar)
	}
	return bars, nil
}

func cellAt(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func fillFloat(row []string, idx int, dst *float64) error {
	text := cellAt(row, idx)
	if text == "" {
		*dst = 0
		return nil
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return fmt.Errorf("值 %q 不是数字", text)
	}
	*dst = value
	return nil
}

func rowFieldError(date, field string, err error) error {
	return fmt.Errorf("日期 %s 的 %s 字段解析失败: %w", date, field, err)
}

// isSTName 判断证券名称是否为 ST/*ST 股。
//
// 名称形如 "ST泰禾"、"*ST海航"，因此要求 ST 前缀后面紧跟中文字符，
// 避免把 "STOCK" 这类纯字母名称误判为 ST。
func isSTName(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	for _, prefix := range []string{"*ST", "ST"} {
		if !strings.HasPrefix(upper, prefix) {
			continue
		}
		rest := upper[len(prefix):]
		if rest == "" {
			return true
		}
		r, _ := utf8.DecodeRuneInString(rest)
		if r < utf8.RuneSelf && r >= 'A' && r <= 'Z' {
			return false
		}
		return true
	}
	return false
}

func shiftDate(date string, days int) string {
	parsed, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return parsed.AddDate(0, 0, days).Format("2006-01-02")
}

func tail(bars []Bar, limit int) []Bar {
	if limit > 0 && len(bars) > limit {
		return bars[len(bars)-limit:]
	}
	return bars
}
