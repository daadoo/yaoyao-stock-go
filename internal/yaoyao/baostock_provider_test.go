package yaoyao

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	bs "yaoyao-stock-go/internal/baostock"
)

// ---- 极简 baostock 假服务器，仅用于验证 Provider 映射逻辑 ----

type bsHandler func(msgType, body string) (respType, respBody string, compress bool)

func startBSFake(t *testing.T, handler bsHandler) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("启动假服务器失败: %v", err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				serveBSFake(conn, handler)
			}()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		wg.Wait()
	})
	return ln.Addr().String()
}

func serveBSFake(conn net.Conn, handler bsHandler) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		raw := strings.TrimSuffix(line, "\n")
		if len(raw) < bs.MessageHeaderLength {
			return
		}
		msgType := raw[8:10]
		sep := strings.LastIndex(raw, "\x01")
		if sep <= bs.MessageHeaderLength {
			return
		}
		body := raw[bs.MessageHeaderLength:sep]
		respType, respBody, compress := handler(msgType, body)
		if respType == "" {
			return
		}
		if err := writeBSFakeResponse(conn, respType, respBody, compress); err != nil {
			return
		}
	}
}

func writeBSFakeResponse(conn net.Conn, msgType, body string, compress bool) error {
	payload := []byte(body)
	if compress {
		var buf bytes.Buffer
		zw := zlib.NewWriter(&buf)
		if _, err := zw.Write(payload); err != nil {
			return err
		}
		if err := zw.Close(); err != nil {
			return err
		}
		payload = buf.Bytes()
	}
	head := []byte(bs.ClientVersion + "\x01" + msgType + "\x01" + fmt.Sprintf("%010d", len(payload)))
	full := append(head, payload...)
	check := crc32.ChecksumIEEE(full)
	out := append(full, []byte("\x01"+strconv.FormatUint(uint64(check), 10)+"<![CDATA[]]>\n")...)
	_, err := conn.Write(out)
	return err
}

func joinParts(parts ...string) string { return strings.Join(parts, "\x01") }

// kdataBody 按请求的字段顺序返回固定 K 线，其中 2026-11-25 为停牌日。
func kdataBody(fields []string, code, start, end, freq, adjust string) string {
	type row struct {
		date                              string
		open, high, low, close, preclose  float64
		volume, amount                    float64
		adjustflag, tradestatus, isSTFlag string
	}
	rows := []row{
		{"2026-11-23", 10.0, 10.2, 9.9, 10.1, 10.0, 100000, 1000000, adjust, "1", "0"},
		{"2026-11-24", 10.1, 10.3, 10.0, 10.2, 10.1, 120000, 1200000, adjust, "1", "0"},
		{"2026-11-25", 10.2, 10.2, 10.2, 10.2, 10.2, 0, 0, adjust, "0", "0"}, // 停牌
		{"2026-11-26", 10.2, 10.4, 10.1, 10.3, 10.2, 130000, 1300000, adjust, "1", "0"},
		{"2026-11-27", 10.3, 10.5, 10.2, 10.4, 10.3, 140000, 1400000, adjust, "1", "0"},
		{"2026-11-30", 10.4, 10.6, 10.3, 10.5, 10.4, 150000, 1500000, adjust, "1", "0"},
	}
	records := make([][]string, 0, len(rows))
	for _, r := range rows {
		record := make([]string, 0, len(fields))
		for _, field := range fields {
			switch field {
			case "date":
				record = append(record, r.date)
			case "code":
				record = append(record, code)
			case "open":
				record = append(record, strconv.FormatFloat(r.open, 'f', 2, 64))
			case "high":
				record = append(record, strconv.FormatFloat(r.high, 'f', 2, 64))
			case "low":
				record = append(record, strconv.FormatFloat(r.low, 'f', 2, 64))
			case "close":
				record = append(record, strconv.FormatFloat(r.close, 'f', 2, 64))
			case "preclose":
				record = append(record, strconv.FormatFloat(r.preclose, 'f', 2, 64))
			case "volume":
				record = append(record, strconv.FormatFloat(r.volume, 'f', 0, 64))
			case "amount":
				record = append(record, strconv.FormatFloat(r.amount, 'f', 0, 64))
			case "adjustflag":
				record = append(record, r.adjustflag)
			case "tradestatus":
				record = append(record, r.tradestatus)
			case "isST":
				record = append(record, r.isSTFlag)
			default:
				record = append(record, "")
			}
		}
		records = append(records, record)
	}
	doc, _ := json.Marshal(map[string][][]string{"record": records})
	return joinParts(bs.ErrCodeSuccess, "success", "query_history_k_data_plus", "anonymous", "1", "2000",
		string(doc), code, strings.Join(fields, ","), start, end, freq, adjust)
}

func newFakeProvider(t *testing.T, addr string) *BaostockProvider {
	t.Helper()
	client := bs.NewClient(bs.WithAddress(addr), bs.WithTimeout(5*time.Second))
	return newBaostockProvider(client, DefaultBaostockOptions())
}

func TestBaostockProviderGetBars(t *testing.T) {
	addr := startBSFake(t, func(msgType, body string) (string, string, bool) {
		switch msgType {
		case bs.MsgLoginRequest:
			return bs.MsgLoginResponse, joinParts(bs.ErrCodeSuccess, "login success!", "login", "anonymous"), false
		case bs.MsgHistoryKDataPlusRequest:
			parts := strings.Split(body, "\x01")
			if len(parts) != 10 {
				t.Errorf("日线请求字段数错误: %d", len(parts))
				return "", "", false
			}
			if parts[3] != "2000" {
				t.Errorf("默认页容量应为 2000，实际 %s", parts[3])
			}
			fields := strings.Split(parts[5], ",")
			return bs.MsgHistoryKDataPlusResponse, kdataBody(fields, parts[4], parts[6], parts[7], parts[8], parts[9]), true
		}
		return "", "", false
	})

	provider := newFakeProvider(t, addr)
	defer provider.Close()

	bars, err := provider.GetBars("600000", "2026-11-30", 5)
	if err != nil {
		t.Fatalf("GetBars 失败: %v", err)
	}
	if len(bars) != 5 {
		t.Fatalf("应返回 5 根已截断的 K 线，实际 %d", len(bars))
	}
	if bars[0].Date != "2026-11-23" || bars[len(bars)-1].Date != "2026-11-30" {
		t.Fatalf("日期区间不正确: %s ~ %s", bars[0].Date, bars[len(bars)-1].Date)
	}
	for _, bar := range bars {
		if bar.Date == "2026-11-25" {
			t.Fatal("停牌日不应进入 K 线序列")
		}
	}
	last := bars[len(bars)-1]
	if last.Close != 10.5 || last.Volume != 150000 || last.Amount != 1500000 {
		t.Fatalf("价格或量额解析不正确: %+v", last)
	}
	if last.PreClose == nil || *last.PreClose != 10.4 {
		t.Fatalf("preclose 未填充: %+v", last)
	}
}

func TestBaostockProviderSecurityInfo(t *testing.T) {
	addr := startBSFake(t, func(msgType, body string) (string, string, bool) {
		switch msgType {
		case bs.MsgLoginRequest:
			return bs.MsgLoginResponse, joinParts(bs.ErrCodeSuccess, "login success!", "login", "anonymous"), false
		case bs.MsgStockBasicRequest:
			parts := strings.Split(body, "\x01")
			code := parts[4]
			name := "浦发银行"
			ipo := "1999-11-10"
			if code == "sh.600666" {
				name = "ST瑞德"
				ipo = "1996-05-28"
			}
			record := [][]string{{code, name, ipo, "", "1", "1"}}
			doc, _ := json.Marshal(map[string][][]string{"record": record})
			return bs.MsgStockBasicResponse, joinParts(bs.ErrCodeSuccess, "success", "query_stock_basic", "anonymous", "1", "2000",
				string(doc), code, name, "code,code_name,ipoDate,outDate,type,status"), false
		}
		return "", "", false
	})

	provider := newFakeProvider(t, addr)
	defer provider.Close()

	info, err := provider.GetSecurityInfo("sh.600000")
	if err != nil {
		t.Fatalf("GetSecurityInfo 失败: %v", err)
	}
	if info.Code != "600000" || info.Name != "浦发银行" || info.Board != "main" || info.IsST {
		t.Fatalf("证券资料映射不正确: %+v", info)
	}
	if info.ListDate == nil || *info.ListDate != "1999-11-10" {
		t.Fatalf("上市日期未填充: %+v", info)
	}

	st, err := provider.GetSecurityInfo("600666")
	if err != nil {
		t.Fatalf("GetSecurityInfo(ST) 失败: %v", err)
	}
	if !st.IsST {
		t.Fatalf("名称 ST瑞德 应判定为 ST: %+v", st)
	}
}

func TestBaostockProviderTradeDates(t *testing.T) {
	addr := startBSFake(t, func(msgType, body string) (string, string, bool) {
		switch msgType {
		case bs.MsgLoginRequest:
			return bs.MsgLoginResponse, joinParts(bs.ErrCodeSuccess, "login success!", "login", "anonymous"), false
		case bs.MsgTradeDatesRequest:
			record := [][]string{
				{"2026-11-23", "1"}, {"2026-11-24", "1"}, {"2026-11-25", "1"},
				{"2026-11-26", "1"}, {"2026-11-27", "1"}, {"2026-11-28", "0"},
				{"2026-11-29", "0"}, {"2026-11-30", "1"},
			}
			doc, _ := json.Marshal(map[string][][]string{"record": record})
			parts := strings.Split(body, "\x01")
			return bs.MsgTradeDatesResponse, joinParts(bs.ErrCodeSuccess, "success", "query_trade_dates", "anonymous", "1", "2000",
				string(doc), parts[4], parts[5], "calendar_date,is_trading_day"), false
		}
		return "", "", false
	})

	provider := newFakeProvider(t, addr)
	defer provider.Close()

	dates, err := provider.GetTradeDates()
	if err != nil {
		t.Fatalf("GetTradeDates 失败: %v", err)
	}
	if len(dates) != 6 {
		t.Fatalf("应过滤掉 2 个非交易日，实际 %d: %v", len(dates), dates)
	}
	if dates[len(dates)-1] != "2026-11-30" {
		t.Fatalf("交易日应按升序排列，最后一天为 %s", dates[len(dates)-1])
	}
	for _, date := range dates {
		if date == "2026-11-28" || date == "2026-11-29" {
			t.Fatalf("周末不应进入交易日历: %v", dates)
		}
	}

	// 第二次调用应命中缓存，不再发请求（假服务器已关闭也不应报错）。
	if cached, err := provider.GetTradeDates(); err != nil || len(cached) != len(dates) {
		t.Fatalf("交易日缓存未命中: err=%v len=%d", err, len(cached))
	}
}

func TestBarsFromRowsRejectsBadData(t *testing.T) {
	fields := []string{"date", "open", "high", "low", "close"}
	if _, err := barsFromRows([]string{"date", "open"}, [][]string{{"2026-11-30", "1"}}); err == nil {
		t.Fatal("缺少必需字段时应报错")
	}
	if _, err := barsFromRows(fields, [][]string{{"2026-11-30", "abc", "1", "1", "1"}}); err == nil {
		t.Fatal("非数字字段应报错")
	}
	bars, err := barsFromRows(fields, [][]string{{"2026-11-30", "", "", "", ""}})
	if err != nil || len(bars) != 1 || bars[0].Open != 0 {
		t.Fatalf("空价格应解析为 0: %v %+v", err, bars)
	}
}

func TestIsSTName(t *testing.T) {
	cases := map[string]bool{
		"ST瑞德":  true,
		"*ST海航": true,
		"st泰禾":  true,
		"浦发银行":  false,
		"STOCK": false,
		"中信证券":  false,
	}
	for name, want := range cases {
		if got := isSTName(name); got != want {
			t.Errorf("isSTName(%q) = %v, want %v", name, got, want)
		}
	}
}
