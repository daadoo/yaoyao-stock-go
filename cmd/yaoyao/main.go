// 命令行入口（README 11 P1：CLI 单标的可跑）。
//
// 示例：
//
//	yaoyao 002340 2026-11-24 --data-dir baostock --state-dir state
//	yaoyao 600000 2026-11-24 --data-dir ./data --output report.txt
//	yaoyao 600000 2026-11-24 --data-dir Baostock --series --series-bars 20
//	yaoyao 600000 2026-11-24 --event-side bear --event-degree 0.8 --event-note "立案调查"
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"yaoyao-stock-go/internal/yaoyao"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(argv []string) int {
	fs := flag.NewFlagSet("yaoyao-stock-pattern", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	prog := "yaoyao-stock-pattern"

	var (
		dataDir        string
		eventSide      string
		eventDegree    float64
		degreeSet      bool
		eventNote      string
		configOverride string
		strictMode     bool
		output         string
		outJSONL       string
		snapshotID     string
		logLevel       string
		logDir         string
		stateDir       string
		adjust         string
		seriesMode     bool
		seriesBars     int
	)

	fs.StringVar(&dataDir, "data-dir", "", "CSV 数据目录（每代码一个 <code>.csv）；传 Baostock 或 AKShare 则在线取数")
	fs.StringVar(&eventSide, "event-side", "", "人工事件方向：bull / bear / neutral")
	fs.Float64Var(&eventDegree, "event-degree", 0, "人工事件影响程度 0~1")
	fs.StringVar(&eventNote, "event-note", "", "事件摘要，写入 reason 与 event_info")
	fs.StringVar(&configOverride, "config-override", "", `JSON 字符串覆盖默认参数，如 {"adx":{"trend":22}}`)
	fs.BoolVar(&strictMode, "strict-mode", false, "数据缺失/非交易日直接报错，不做降级（对应请求字段 strict_mode）")
	fs.BoolVar(&strictMode, "strict", false, "同 --strict-mode（兼容别名）")
	fs.StringVar(&output, "output", "", "人读报告输出文件；只给文件名时落到 output/ 目录")
	fs.StringVar(&outJSONL, "out-jsonl", "", "结果追加写入 JSONL 文件")
	fs.StringVar(&snapshotID, "snapshot-id", "", "数据快照标识（写入 meta.data_snapshot_id）")
	fs.StringVar(&logLevel, "log-level", "INFO", "日志级别 DEBUG / INFO / WARNING / ERROR")
	fs.StringVar(&logDir, "log-dir", "", "日志目录，默认 ./logs")
	fs.StringVar(&stateDir, "state-dir", "", "状态机快照目录；设置后 Days/Streak 可跨进程续跑，定时任务必须设置")
	fs.StringVar(&adjust, "adjust", "", "在线源复权方式：forward（默认）/ backward / none；回测建议 backward")
	fs.BoolVar(&seriesMode, "series", false, "按交易日序列连续判定（状态机在本次运行内推进），输出每日结论表")
	fs.IntVar(&seriesBars, "series-bars", 20, "--series 的回看交易日数")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "用法: %s <code> <date> [选项]\n\n股票形态识别（L-/L+/T/R+/R-/E）\n\n参数:\n", prog)
		fs.PrintDefaults()
	}
	// Go 的 flag 包遇到第一个位置参数就停止解析，这里先把选项与位置参数拆开，
	// 支持 `yaoyao 600000 2026-11-10 --data-dir data` 这种位置参数在前的写法。
	flags, positions := splitArgs(argv, map[string]bool{
		"data-dir": true, "event-side": true, "event-degree": true, "event-note": true,
		"config-override": true, "output": true, "out-jsonl": true,
		"snapshot-id": true, "log-level": true, "log-dir": true,
		"state-dir": true, "adjust": true, "series-bars": true,
	})
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	if len(positions) != 2 {
		fs.Usage()
		return 2
	}
	code, tradeDate := positions[0], positions[1]
	// --output 只给文件名时统一落到 output 目录，与 K 线快照并列，不污染项目根目录
	output = resolveOutputPath(output)
	// --event-degree 显式给值才视为“提供了事件程度”
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "event-degree" {
			degreeSet = true
		}
	})

	logger := yaoyao.NewLogger(yaoyao.ParseLevel(logLevel), logDir)
	defer logger.Close()
	logger.Infof("日志文件目录: %s", yaoyao.ResolveLogDir(logDir))

	var override map[string]any
	if strings.TrimSpace(configOverride) != "" {
		if err := json.Unmarshal([]byte(configOverride), &override); err != nil {
			logger.Errorf("config-override 不是合法 JSON: %v", err)
			return 2
		}
	}

	provider, err := yaoyao.LoadProviderWithOptions(dataDir, yaoyao.ProviderOptions{Adjust: adjust})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if closer, ok := provider.(interface{ Close() error }); ok {
		defer closer.Close()
	}

	var repo yaoyao.ResultRepository
	if outJSONL != "" {
		repo = yaoyao.NewJSONLRepository(outJSONL)
	}
	engine := yaoyao.NewEngine(provider, yaoyao.DefaultConfig(), repo, nil, snapshotID, logger)
	// K 线落盘目录与数据源目录相同时跳过：否则会用「截至当次交易日」的窗口
	// 覆盖正在读取的 CSV，数据逐次向前收缩，回看历史节点会全部塌缩到最后一天。
	if sameDir(dataDir, engine.BarDumpDir) {
		engine.BarDumpDir = ""
		logger.Warnf("--data-dir 与 K 线输出目录相同（%s），本次跳过落盘以免覆盖数据源", dataDir)
	}
	if stateDir != "" {
		engine.StateStore = yaoyao.NewStateStore(stateDir)
	}

	if seriesMode {
		return runSeries(engine, provider, code, tradeDate, seriesBars, output, logger)
	}

	req := yaoyao.EvaluateRequest{
		StockCode:      code,
		TradeDate:      tradeDate,
		ParamsOverride: override,
		StrictMode:     strictMode,
	}
	if eventSide != "" {
		side := eventSide
		req.EventSide = &side
	}
	if degreeSet {
		degree := eventDegree
		req.EventDegree = &degree
	}
	if eventNote != "" {
		note := eventNote
		req.EventNote = &note
	}

	fmt.Println(yaoyao.FormatRequestText(req))
	result := engine.Evaluate(req)
	text := yaoyao.FormatResultText(result)
	fmt.Println(text)
	logger.Debugf("评估结果: %s", text)

	if output != "" {
		if err := yaoyao.WriteReport([]yaoyao.PatternResult{result}, output); err != nil {
			logger.Errorf("报告写入失败: %v", err)
			return 1
		}
		logger.Infof("报告已写入 %s", output)
	}
	if result.Status != "ok" {
		return 1
	}
	return 0
}

// runSeries 以 date 为终点、向前回看 N 个交易日连续推进状态机，输出每日结论表。
func runSeries(
	engine *yaoyao.Engine,
	provider yaoyao.DataProvider,
	code, endDate string,
	bars int,
	output string,
	logger *yaoyao.Logger,
) int {
	if bars <= 0 {
		bars = 20
	}
	history, err := provider.GetBars(yaoyao.NormalizeCode(code), endDate, bars)
	if err != nil || len(history) == 0 {
		fmt.Fprintf(os.Stderr, "读取序列窗口失败: %v\n", err)
		return 1
	}
	start := history[0].Date
	results, err := engine.EvaluateSeries(code, start, endDate, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "序列判定失败: %v\n", err)
		return 1
	}
	text := yaoyao.FormatSeriesText(results)
	fmt.Println(text)
	if output != "" {
		if err := yaoyao.WriteReport(results, output); err != nil {
			logger.Errorf("报告写入失败: %v", err)
			return 1
		}
		logger.Infof("报告已写入 %s", output)
	}
	return 0
}

// resolveOutputPath 决定 --output 的落地位置：
// 纯文件名（如 report002246.txt）→ output/report002246.txt，与 K 线快照并列；
// 绝对路径或已带目录的相对路径（如 D:\tmp\r.txt、reports\r.txt）→ 原样保留。
func resolveOutputPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) {
		return p
	}
	if dir := filepath.Dir(p); dir != "." && dir != "" {
		return p
	}
	return filepath.Join(yaoyao.DefaultBarDumpDir, p)
}

// splitArgs 把命令行拆成「选项组」和「位置参数组」，选项支持 --name value 与 --name=value。
func splitArgs(argv []string, valueFlags map[string]bool) (flags []string, positions []string) {
	for i := 0; i < len(argv); i++ {
		token := argv[i]
		if !strings.HasPrefix(token, "-") || token == "-" {
			positions = append(positions, token)
			continue
		}
		flags = append(flags, token)
		name := strings.TrimLeft(token, "-")
		if eq := strings.Index(name, "="); eq >= 0 {
			continue
		}
		if valueFlags[name] && i+1 < len(argv) {
			i++
			flags = append(flags, argv[i])
		}
	}
	return flags, positions
}

// sameDir 判断两个目录是否为同一路径；任一为空（如 Baostock/AKShare）时返回 false。
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
}
