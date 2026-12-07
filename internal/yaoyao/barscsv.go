package yaoyao

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// BarsCSVHeader 与 data/<code>.csv 的列顺序保持一致，两者可以互换使用。
var BarsCSVHeader = []string{
	"date", "open", "high", "low", "close", "volume", "amount", "pre_close", "close_raw",
}

// DumpBarsCSV 把 K 线写成 <dir>/<code>_<交易日>_<时间戳>.csv，目录不存在时自动创建。
//
// 文件名带交易日和写入时刻，每次判定都留一份快照，不会覆盖历史结果：
//
//	output/002246_2026-12-02_20261204-093012.841.csv
//
// 先写同目录临时文件再改名，避免写入中途失败留下半截 CSV。
// dir 为空表示不落盘，直接返回空路径。
func DumpBarsCSV(dir, code, tradeDate string, bars []Bar) (path string, err error) {
	if dir == "" {
		return "", nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建目录 %s: %w", dir, err)
	}
	if tradeDate == "" && len(bars) > 0 {
		tradeDate = bars[len(bars)-1].Date
	}
	if tradeDate == "" {
		tradeDate = "nodate"
	}
	name := fmt.Sprintf("%s_%s_%s.csv",
		NormalizeCode(code), tradeDate, time.Now().Format("20060102-150405.000"))
	path = filepath.Join(dir, name)

	f, err := os.CreateTemp(dir, ".bars-*.csv")
	if err != nil {
		return "", fmt.Errorf("创建临时文件: %w", err)
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()

	w := csv.NewWriter(f)
	if err = w.Write(BarsCSVHeader); err != nil {
		_ = f.Close()
		return "", err
	}
	for _, b := range bars {
		row := []string{
			b.Date,
			csvNumber(b.Open), csvNumber(b.High), csvNumber(b.Low), csvNumber(b.Close),
			csvNumber(b.Volume), csvNumber(b.Amount),
			csvOptNumber(b.PreClose), csvOptNumber(b.CloseRaw),
		}
		if err = w.Write(row); err != nil {
			_ = f.Close()
			return "", err
		}
	}
	w.Flush()
	if err = w.Error(); err != nil {
		_ = f.Close()
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	if err = os.Rename(tmp, path); err != nil {
		return "", fmt.Errorf("重命名 %s: %w", path, err)
	}
	return path, nil
}

// csvNumber 输出最短可逆数值，与 data/600000.csv 的写法一致（10 而不是 10.000000）。
func csvNumber(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// csvOptNumber 处理可空字段：nil 输出空列，不写 0，避免缺失值与真实 0 混淆。
func csvOptNumber(p *float64) string {
	if p == nil {
		return ""
	}
	return csvNumber(*p)
}
