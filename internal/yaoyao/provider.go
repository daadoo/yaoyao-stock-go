// 数据源抽象（README 4.1），对应 Python 版 provider.py。
//
// 与 Python 版的差异：接口方法返回 error，便于上层统一转成业务错误码；
// 在线源中 Baostock 已接入，AKShare 仍为显式报错占位，不静默降级。
package yaoyao

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	bs "yaoyao-stock-go/internal/baostock"
)

// DataProvider 是行情数据源协议。无论是csv、Bapstock等，对外只关心这三个接口即可
type DataProvider interface {
	GetBars(code, endDate string, limit int) ([]Bar, error) //获取指定endDate及之前的limit根日k线
	GetSecurityInfo(code string) (SecurityInfo, error)      //获取证券信息
	GetTradeDates() ([]string, error)                       //交易日列表
}

// InMemoryProvider 是测试/样例用内存数据源。
type InMemoryProvider struct {
	bars  map[string][]Bar
	info  map[string]SecurityInfo
	dates []string
}

// NewInMemoryProvider 创建内存数据源。
func NewInMemoryProvider(bars map[string][]Bar, info map[string]SecurityInfo, dates []string) *InMemoryProvider {
	normalized := make(map[string][]Bar, len(bars))
	for k, v := range bars {
		rows := append([]Bar{}, v...)
		sort.Slice(rows, func(i, j int) bool { return rows[i].Date < rows[j].Date })
		normalized[NormalizeCode(k)] = rows
	}
	if info == nil {
		info = map[string]SecurityInfo{}
	}
	sortedDates := append([]string{}, dates...)
	sort.Strings(sortedDates)
	return &InMemoryProvider{bars: normalized, info: info, dates: sortedDates}
}

// GetBars 返回 endDate 及之前最近 limit 根 K 线。
func (p *InMemoryProvider) GetBars(code, endDate string, limit int) ([]Bar, error) {
	rows := make([]Bar, 0)
	for _, b := range p.bars[NormalizeCode(code)] {
		if b.Date <= endDate {
			rows = append(rows, b)
		}
	}
	if limit > 0 && len(rows) > limit {
		rows = rows[len(rows)-limit:]
	}
	return rows, nil
}

// GetSecurityInfo 返回标的信息。
func (p *InMemoryProvider) GetSecurityInfo(code string) (SecurityInfo, error) {
	c := NormalizeCode(code)
	if info, ok := p.info[c]; ok {
		return info, nil
	}
	return SecurityInfo{Code: c, Board: "main"}, nil
}

// GetTradeDates 返回交易日历。
func (p *InMemoryProvider) GetTradeDates() ([]string, error) {
	return append([]string{}, p.dates...), nil
}

// CsvProvider 从目录读取 CSV：每个代码一个 `<code>.csv`。
type CsvProvider struct {
	dataDir string
	info    map[string]SecurityInfo
}

// NewCsvProvider 创建 CSV 数据源，并可选读取 info.csv。
func NewCsvProvider(dataDir string) (*CsvProvider, error) {
	p := &CsvProvider{dataDir: dataDir, info: map[string]SecurityInfo{}}
	infoPath := filepath.Join(dataDir, "info.csv")
	if _, err := os.Stat(infoPath); err == nil {
		rows, err := readCSVFile(infoPath)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			code := row["code"]
			if code == "" {
				continue
			}
			listDate := row["list_date"]
			var ld *string
			if listDate != "" {
				v := listDate
				ld = &v
			}
			board := row["board"]
			if board == "" {
				board = "main"
			}
			p.info[code] = SecurityInfo{
				Code:     code,
				Name:     row["name"],
				Board:    board,
				IsST:     strings.EqualFold(row["is_st"], "true"),
				ListDate: ld,
			}
		}
	}
	return p, nil
}

func readCSVFile(path string) ([]map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	header, err := r.Read()
	if err == io.EOF {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]string, 0)
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		row := make(map[string]string, len(header))
		for i, name := range header {
			if i < len(rec) {
				row[strings.TrimSpace(name)] = strings.TrimSpace(rec[i])
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// barsPath 选择 K 线文件：优先固定名 <code>.csv，其次回落到最早命名规则
// <code>_<交易日>_<时间戳>.csv 的最新一份（DumpBarsCSV 每次生成快照，不再覆盖）。
func (p *CsvProvider) barsPath(code string) string {
	exact := filepath.Join(p.dataDir, code+".csv")
	if _, err := os.Stat(exact); err == nil {
		return exact
	}
	matches, err := filepath.Glob(filepath.Join(p.dataDir, code+"_*.csv"))
	if err != nil || len(matches) == 0 {
		return ""
	}
	// 文件名里交易日和时间戳都是 ISO 风格，字典序最大即最新一份。
	sort.Strings(matches)
	return matches[len(matches)-1]
}

func (p *CsvProvider) readBars(code string) ([]Bar, error) {
	path := p.barsPath(code)
	if path == "" {
		return nil, nil
	}
	rows, err := readCSVFile(path)
	if err != nil {
		return nil, err
	}
	bars := make([]Bar, 0, len(rows))
	for _, row := range rows {
		b := Bar{Date: row["date"]}
		if b.Open, err = parseFloatField(row["open"]); err != nil {
			return nil, fmt.Errorf("%s open: %w", path, err)
		}
		if b.High, err = parseFloatField(row["high"]); err != nil {
			return nil, fmt.Errorf("%s high: %w", path, err)
		}
		if b.Low, err = parseFloatField(row["low"]); err != nil {
			return nil, fmt.Errorf("%s low: %w", path, err)
		}
		if b.Close, err = parseFloatField(row["close"]); err != nil {
			return nil, fmt.Errorf("%s close: %w", path, err)
		}
		if b.Volume, err = parseFloatField(row["volume"]); err != nil {
			return nil, fmt.Errorf("%s volume: %w", path, err)
		}
		if row["amount"] != "" {
			if b.Amount, err = strconv.ParseFloat(row["amount"], 64); err != nil {
				return nil, fmt.Errorf("%s amount: %w", path, err)
			}
		}
		if row["pre_close"] != "" {
			v, err := strconv.ParseFloat(row["pre_close"], 64)
			if err != nil {
				return nil, fmt.Errorf("%s pre_close: %w", path, err)
			}
			b.PreClose = &v
		}
		if row["close_raw"] != "" {
			v, err := strconv.ParseFloat(row["close_raw"], 64)
			if err != nil {
				return nil, fmt.Errorf("%s close_raw: %w", path, err)
			}
			b.CloseRaw = &v
		}
		bars = append(bars, b)
	}
	sort.Slice(bars, func(i, j int) bool { return bars[i].Date < bars[j].Date })
	return bars, nil
}

func parseFloatField(s string) (float64, error) {
	if s == "" {
		return 0, nil
	}
	return strconv.ParseFloat(s, 64)
}

// GetBars 读取并截取 endDate 之前最近 limit 根。
func (p *CsvProvider) GetBars(code, endDate string, limit int) ([]Bar, error) {
	all, err := p.readBars(NormalizeCode(code))
	if err != nil {
		return nil, err
	}
	rows := make([]Bar, 0, len(all))
	for _, b := range all {
		if b.Date <= endDate {
			rows = append(rows, b)
		}
	}
	if limit > 0 && len(rows) > limit {
		rows = rows[len(rows)-limit:]
	}
	return rows, nil
}

// GetSecurityInfo 返回标的信息。
func (p *CsvProvider) GetSecurityInfo(code string) (SecurityInfo, error) {
	c := NormalizeCode(code)
	if info, ok := p.info[c]; ok {
		return info, nil
	}
	return SecurityInfo{Code: c, Board: "main"}, nil
}

// GetTradeDates 汇总目录内所有 CSV 的交易日。
func (p *CsvProvider) GetTradeDates() ([]string, error) {
	entries, err := os.ReadDir(p.dataDir)
	if err != nil {
		return nil, nil
	}
	dates := map[string]bool{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".csv") || name == "info.csv" {
			continue
		}
		bars, err := p.readBars(strings.TrimSuffix(name, ".csv"))
		if err != nil {
			return nil, err
		}
		for _, b := range bars {
			dates[b.Date] = true
		}
	}
	out := make([]string, 0, len(dates))
	for d := range dates {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

// ProviderOptions 是数据源可选参数，目前只影响在线源。
type ProviderOptions struct {
	// Adjust 是复权方式：forward（默认，前复权）/ backward（后复权）/ none（不复权）。
	// 回测建议用 backward：前复权因子随未来分红变化，历史价位会漂移。
	Adjust string
}

// ErrUnknownAdjust 表示 --adjust 传入无法识别的方式。
var ErrUnknownAdjust = fmt.Errorf("--adjust 只接受 forward / backward / none")

func adjustFlagOf(adjust string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(adjust)) {
	case "", "forward", "qfq":
		return bs.AdjustForward, nil
	case "backward", "hfq":
		return bs.AdjustBackward, nil
	case "none", "raw":
		return bs.AdjustNone, nil
	}
	return "", ErrUnknownAdjust
}

// LoadProvider 按 --data-dir 选择数据源：Baostock / AKShare 走在线取数，
// 其余一律当 CSV 目录读取。
func LoadProvider(dataDir string) (DataProvider, error) {
	return LoadProviderWithOptions(dataDir, ProviderOptions{})
}

// LoadProviderWithOptions 是 LoadProvider 的可配置版本。
func LoadProviderWithOptions(dataDir string, opts ProviderOptions) (DataProvider, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, fmt.Errorf("错误：本期需通过 --data-dir 指定 CSV 数据目录，或传 Baostock / AKShare 使用在线行情源")
	}
	key := strings.ToLower(strings.TrimSpace(dataDir))
	switch key {
	case "baostock": // 使用证券宝行情
		flag, err := adjustFlagOf(opts.Adjust)
		if err != nil {
			return nil, err
		}
		bo := DefaultBaostockOptions()
		bo.AdjustFlag = flag
		return NewBaostockProvider(bo), nil
	case "akshare": // 通过子进程调用 Python AKShare
		ao := DefaultAkshareOptions()
		ao.Adjust = opts.Adjust
		return NewAkshareProvider(ao)
	}
	if opts.Adjust != "" {
		// CSV 里的复权口径是落盘时决定的，读的时候无法切换，直接拒绝以免误用。
		return nil, fmt.Errorf("--adjust 只对在线源（--data-dir Baostock / AKShare）生效，CSV 目录的复权口径由文件内容决定")
	}
	return NewCsvProvider(dataDir)
}
