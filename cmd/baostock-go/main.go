// Command baostock-go 是 BaoStock 数据下载工具，可以独立编译部署，
// 也可以作为 yaoyao 项目的 CSV 数据生产工具。
//
// 用法：
//
//	baostock-go kdata -code sh.600000 -start 2026-01-01 -end 2026-11-30 -out 600000.csv -format yaoyao
//	baostock-go trade-dates -start 2026-01-01 -end 2026-11-30
//	baostock-go stock-basic -code sh.600000
//	baostock-go all-stock -day 2026-11-30
//	baostock-go login
package main

import (
	"context"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"yaoyao-stock-go/internal/baostock"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

const usageText = `baostock-go - BaoStock 行情下载工具

命令:
  login         登录并打印账号
  kdata         下载历史 K 线
  trade-dates   下载交易日历
  stock-basic   查询证券基本资料
  all-stock     查询某日全部证券

通用参数（写在命令之后）:
  -server string    服务器，默认 public-api.baostock.com
  -port int         端口，默认 10030
  -user-id string   账号，默认 anonymous
  -password string  密码，默认 123456
  -api-key string   VIP API Key（bs- 前缀）
  -timeout duration 超时，默认 15s

示例:
  baostock-go kdata -code sh.600000 -start 2026-01-01 -end 2026-11-30 -out 600000.csv -format yaoyao
`

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usageText)
		return 0
	case "login":
		return runLogin(args[1:], stdout, stderr)
	case "kdata":
		return runKData(args[1:], stdout, stderr)
	case "trade-dates":
		return runTradeDates(args[1:], stdout, stderr)
	case "stock-basic":
		return runStockBasic(args[1:], stdout, stderr)
	case "all-stock":
		return runAllStock(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "未知命令 %q\n\n%s", args[0], usageText)
		return 2
	}
}

type commonFlags struct {
	server   string
	port     int
	userID   string
	password string
	apiKey   string
	timeout  time.Duration
}

func addCommon(fs *flag.FlagSet) *commonFlags {
	c := &commonFlags{}
	fs.StringVar(&c.server, "server", baostock.DefaultServer, "服务器域名")
	fs.IntVar(&c.port, "port", baostock.DefaultPort, "服务端口")
	fs.StringVar(&c.userID, "user-id", baostock.DefaultUserID, "登录账号")
	fs.StringVar(&c.password, "password", baostock.DefaultPassword, "登录密码")
	fs.StringVar(&c.apiKey, "api-key", "", "VIP API Key（bs- 前缀）")
	fs.DurationVar(&c.timeout, "timeout", 15*time.Second, "单次请求超时")
	return c
}

func (c *commonFlags) client() *baostock.Client {
	opts := []baostock.Option{
		baostock.WithServer(c.server),
		baostock.WithPort(c.port),
		baostock.WithUserID(c.userID),
		baostock.WithPassword(c.password),
		baostock.WithTimeout(c.timeout),
	}
	if c.apiKey != "" {
		opts = append(opts, baostock.WithAPIKey(c.apiKey))
	}
	return baostock.NewClient(opts...)
}

func (c *commonFlags) context() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), c.timeout)
}

func runLogin(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	common := addCommon(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	client := common.client()
	ctx, cancel := common.context()
	defer cancel()
	if err := client.Login(ctx); err != nil {
		fmt.Fprintf(stderr, "登录失败: %v\n", err)
		return 1
	}
	defer client.Logout(context.Background())
	fmt.Fprintf(stdout, "login success, user_id=%s, server=%s:%d\n", client.UserID(), common.server, common.port)
	return 0
}

func runKData(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("kdata", flag.ContinueOnError)
	fs.SetOutput(stderr)
	common := addCommon(fs)
	code := fs.String("code", "", "证券代码，如 sh.600000")
	start := fs.String("start", "", "起始日期 YYYY-MM-DD，默认 2015-01-01")
	end := fs.String("end", "", "截止日期 YYYY-MM-DD，默认今天")
	adjust := fs.String("adjust", baostock.AdjustForward, "复权：1 后复权 / 2 前复权 / 3 不复权")
	frequency := fs.String("frequency", "d", "频率：d/w/m/5/15/30/60") // 日线、周线、月线、5分钟、15分、30分、60分
	fields := fs.String("fields", "date,code,open,high,low,close,preclose,volume,amount,adjustflag,tradestatus,isST", "字段列表，逗号分隔")
	pageSize := fs.Int("page-size", baostock.DefaultPerPageCount, "每页条数")
	format := fs.String("format", "table", "输出格式：table/csv/yaoyao")
	out := fs.String("out", "", "输出文件；为空时写到标准输出")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *code == "" {
		fmt.Fprintln(stderr, "缺少 -code")
		return 2
	}

	client := common.client()
	ctx, cancel := context.WithTimeout(context.Background(), 3*common.timeout)
	defer cancel()
	if err := client.Login(ctx); err != nil {
		fmt.Fprintf(stderr, "登录失败: %v\n", err)
		return 1
	}
	defer client.Logout(context.Background())

	formatValue := strings.ToLower(strings.TrimSpace(*format))
	if formatValue == "yaoyao" {
		*fields = "date,open,high,low,close,preclose,volume,amount,adjustflag,tradestatus,isST"
	}
	result, err := client.QueryHistoryKDataPlus(ctx, baostock.KDataRequest{
		Code:       *code,
		Fields:     baostock.SplitFields(*fields),
		StartDate:  *start,
		EndDate:    *end,
		Frequency:  *frequency,
		AdjustFlag: *adjust,
		PageSize:   *pageSize,
	})
	if err != nil {
		fmt.Fprintf(stderr, "查询失败: %v\n", err)
		return 1
	}
	if !result.OK() {
		fmt.Fprintf(stderr, "查询失败: %v\n", result.AsError())
		return 1
	}
	rows, err := result.GetAll()
	if err != nil {
		fmt.Fprintf(stderr, "读取数据失败: %v\n", err)
		return 1
	}

	switch formatValue {
	case "table":
		fmt.Fprintln(stdout, strings.Join(result.Fields, "\t"))
		for _, row := range rows {
			fmt.Fprintln(stdout, strings.Join(row, "\t"))
		}
	case "csv":
		return writeCSV(stdout, stderr, *out, result.Fields, rows)
	case "yaoyao":
		return writeYaoyaoCSV(stdout, stderr, *out, result.Fields, rows)
	default:
		fmt.Fprintf(stderr, "不支持的输出格式 %q\n", *format)
		return 2
	}
	return 0
}

func runTradeDates(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trade-dates", flag.ContinueOnError)
	fs.SetOutput(stderr)
	common := addCommon(fs)
	start := fs.String("start", "2015-01-01", "起始日期")
	end := fs.String("end", "", "截止日期，默认今天")
	all := fs.Bool("all", false, "包含非交易日")
	out := fs.String("out", "", "输出文件；为空时写到标准输出")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	client := common.client()
	ctx, cancel := context.WithTimeout(context.Background(), 3*common.timeout)
	defer cancel()
	if err := client.Login(ctx); err != nil {
		fmt.Fprintf(stderr, "登录失败: %v\n", err)
		return 1
	}
	defer client.Logout(context.Background())

	result, err := client.QueryTradeDates(ctx, *start, *end)
	if err != nil {
		fmt.Fprintf(stderr, "查询失败: %v\n", err)
		return 1
	}
	if !result.OK() {
		fmt.Fprintf(stderr, "查询失败: %v\n", result.AsError())
		return 1
	}
	rows, err := result.GetAll()
	if err != nil {
		fmt.Fprintf(stderr, "读取数据失败: %v\n", err)
		return 1
	}
	dateIdx := result.FieldIndex("calendar_date")
	if dateIdx < 0 {
		dateIdx = 0
	}
	tradingIdx := result.FieldIndex("is_trading_day")
	if tradingIdx < 0 {
		tradingIdx = 1
	}
	kept := rows[:0]
	for _, row := range rows {
		if !*all && tradingIdx < len(row) && strings.TrimSpace(row[tradingIdx]) != "1" {
			continue
		}
		kept = append(kept, row)
	}
	if *out == "" {
		for _, row := range kept {
			if dateIdx < len(row) {
				fmt.Fprintln(stdout, row[dateIdx])
			}
		}
		return 0
	}
	return writeCSV(stdout, stderr, *out, []string{"calendar_date", "is_trading_day"}, kept)
}

func runStockBasic(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("stock-basic", flag.ContinueOnError)
	fs.SetOutput(stderr)
	common := addCommon(fs)
	code := fs.String("code", "", "证券代码，可空")
	name := fs.String("name", "", "证券名称，支持模糊查询")
	out := fs.String("out", "", "输出文件；为空时写到标准输出")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	client := common.client()
	ctx, cancel := common.context()
	defer cancel()
	if err := client.Login(ctx); err != nil {
		fmt.Fprintf(stderr, "登录失败: %v\n", err)
		return 1
	}
	defer client.Logout(context.Background())

	result, err := client.QueryStockBasic(ctx, *code, *name)
	if err != nil {
		fmt.Fprintf(stderr, "查询失败: %v\n", err)
		return 1
	}
	if !result.OK() {
		fmt.Fprintf(stderr, "查询失败: %v\n", result.AsError())
		return 1
	}
	rows, err := result.GetAll()
	if err != nil {
		fmt.Fprintf(stderr, "读取数据失败: %v\n", err)
		return 1
	}
	return writeCSV(stdout, stderr, *out, result.Fields, rows)
}

func runAllStock(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("all-stock", flag.ContinueOnError)
	fs.SetOutput(stderr)
	common := addCommon(fs)
	day := fs.String("day", "", "日期 YYYY-MM-DD，默认今天")
	out := fs.String("out", "", "输出文件；为空时写到标准输出")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	client := common.client()
	ctx, cancel := context.WithTimeout(context.Background(), 3*common.timeout)
	defer cancel()
	if err := client.Login(ctx); err != nil {
		fmt.Fprintf(stderr, "登录失败: %v\n", err)
		return 1
	}
	defer client.Logout(context.Background())

	result, err := client.QueryAllStock(ctx, *day)
	if err != nil {
		fmt.Fprintf(stderr, "查询失败: %v\n", err)
		return 1
	}
	if !result.OK() {
		fmt.Fprintf(stderr, "查询失败: %v\n", result.AsError())
		return 1
	}
	rows, err := result.GetAll()
	if err != nil {
		fmt.Fprintf(stderr, "读取数据失败: %v\n", err)
		return 1
	}
	return writeCSV(stdout, stderr, *out, result.Fields, rows)
}

func writeCSV(stdout, stderr io.Writer, path string, header []string, rows [][]string) int {
	var target io.Writer = stdout
	if path != "" {
		file, err := os.Create(path)
		if err != nil {
			fmt.Fprintf(stderr, "创建输出文件失败: %v\n", err)
			return 1
		}
		defer file.Close()
		target = file
	}
	writer := csv.NewWriter(target)
	// 与 Python csv.writer 默认行为一致，使用 CRLF。
	writer.UseCRLF = true
	if err := writer.Write(header); err != nil {
		fmt.Fprintf(stderr, "写入表头失败: %v\n", err)
		return 1
	}
	for _, row := range rows {
		if err := writer.Write(row); err != nil {
			fmt.Fprintf(stderr, "写入数据失败: %v\n", err)
			return 1
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		fmt.Fprintf(stderr, "写出 CSV 失败: %v\n", err)
		return 1
	}
	if path != "" {
		fmt.Fprintf(stderr, "已写入 %d 行到 %s\n", len(rows), path)
	}
	return 0
}

// writeYaoyaoCSV 输出 CsvProvider 可直接读取的列：date,open,high,low,close,volume,amount,pre_close,close_raw。
// 停牌行（tradestatus != 1）会被跳过，close_raw 留空（判定只用前复权 Close）。
func writeYaoyaoCSV(stdout, stderr io.Writer, path string, fields []string, rows [][]string) int {
	index := make(map[string]int, len(fields))
	for i, field := range fields {
		index[field] = i
	}
	cell := func(row []string, name string) string {
		if i, ok := index[name]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	out := make([][]string, 0, len(rows))
	for _, row := range rows {
		if status := cell(row, "tradestatus"); status != "" && status != "1" {
			continue
		}
		out = append(out, []string{
			cell(row, "date"), cell(row, "open"), cell(row, "high"), cell(row, "low"),
			cell(row, "close"), cell(row, "volume"), cell(row, "amount"), cell(row, "preclose"), "",
		})
	}
	return writeCSV(stdout, stderr, path, []string{
		"date", "open", "high", "low", "close", "volume", "amount", "pre_close", "close_raw",
	}, out)
}

var _ = strconv.Itoa // 保留 strconv 供后续扩展
