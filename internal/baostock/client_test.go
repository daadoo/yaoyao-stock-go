package baostock

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"hash/crc32"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeHandler 根据请求类型和消息体返回响应；返回空消息类型表示关闭连接。
type fakeHandler func(msgType, body string) (respType, respBody string, compress bool)

type fakeServer struct {
	ln  net.Listener
	wg  sync.WaitGroup
	got chan [2]string
}

func newFakeServer(t *testing.T, handler fakeHandler) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("启动假服务器失败: %v", err)
	}
	s := &fakeServer{ln: ln, got: make(chan [2]string, 32)}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				s.serve(conn, handler)
			}()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		s.wg.Wait()
	})
	return s
}

func (s *fakeServer) addr() string { return s.ln.Addr().String() }

func (s *fakeServer) serve(conn net.Conn, handler fakeHandler) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		msgType, body, _, err := parseRequest([]byte(line))
		if err != nil {
			return
		}
		select {
		case s.got <- [2]string{msgType, body}:
		default:
		}
		respType, respBody, compress := handler(msgType, body)
		if respType == "" {
			return
		}
		if err := writeFakeResponse(conn, respType, respBody, compress); err != nil {
			return
		}
	}
}

func writeFakeResponse(conn net.Conn, msgType, body string, compress bool) error {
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
	header := ClientVersion + messageSplit + msgType + messageSplit + fmt.Sprintf("%010d", len(payload))
	full := append([]byte(header), payload...)
	check := crc32.ChecksumIEEE(full)
	out := append(full, []byte(messageSplit+strconv.FormatUint(uint64(check), 10)+cdataSuffix)...)
	_, err := conn.Write(out)
	return err
}

func newTestClient(t *testing.T, addr string, timeout time.Duration) *Client {
	t.Helper()
	return NewClient(WithAddress(addr), WithTimeout(timeout))
}

func TestBuildRequestWithCustomVersion(t *testing.T) {
	raw := buildRequestWithVersion("00.9.41", MsgLoginRequest, "x")
	if string(raw[:7]) != "00.9.41" {
		t.Fatalf("自定义版本号未写入报文头: %q", string(raw[:7]))
	}
	client := NewClient(WithVersion("00.9.41"))
	if client.Config().Version != "00.9.41" {
		t.Fatalf("WithVersion 未生效: %q", client.Config().Version)
	}
}

func TestBuildRequestMatchesPythonFormat(t *testing.T) {
	body := "login" + messageSplit + "anonymous" + messageSplit + "123456" + messageSplit + "0"
	raw := buildRequest(MsgLoginRequest, body)
	msgType, gotBody, check, err := parseRequest(raw)
	if err != nil {
		t.Fatalf("解析自身构造的请求失败: %v", err)
	}
	if msgType != MsgLoginRequest || gotBody != body {
		t.Fatalf("消息类型或消息体不一致: %q %q", msgType, gotBody)
	}
	if want := uint32(crc32.ChecksumIEEE([]byte(ClientVersion + messageSplit + MsgLoginRequest + messageSplit + zeroPad(len(body), 10) + body))); check != want {
		t.Fatalf("CRC32 不一致: got %d want %d", check, want)
	}
	if len(raw)-MessageHeaderLength-len(body)-1-len(strconv.FormatUint(uint64(check), 10))-1 != 0 {
		t.Fatalf("消息头长度不符合 21 字节约定: %d", len(raw))
	}
}

func TestLoginAndCompressedQuery(t *testing.T) {
	const fields = "date,code,open,high,low,close,preclose,volume,amount,adjustflag,tradestatus,isST"
	record := `{"record":[["2026-11-09","sh.600000","7.50","7.60","7.40","7.55","7.50","123456","90000000","2","1","0"]]}`

	server := newFakeServer(t, func(msgType, body string) (string, string, bool) {
		switch msgType {
		case MsgLoginRequest:
			return MsgLoginResponse, "0" + messageSplit + "login success!" + messageSplit + "login" + messageSplit + "anonymous", false
		case MsgHistoryKDataPlusRequest:
			parts := strings.Split(body, messageSplit)
			if len(parts) != 10 {
				t.Errorf("K 线请求字段数应为 10，实际 %d: %q", len(parts), body)
			}
			if parts[4] != "sh.600000" {
				t.Errorf("代码未归一化: %q", parts[4])
			}
			resp := strings.Join([]string{
				ErrCodeSuccess, "success", "query_history_k_data_plus", "anonymous", "1", "2000",
				record, "sh.600000", fields, parts[6], parts[7], parts[8], parts[9],
			}, messageSplit)
			return MsgHistoryKDataPlusResponse, resp, true
		}
		return "", "", false
	})

	client := newTestClient(t, server.addr(), 5*time.Second)
	ctx := context.Background()
	if err := client.Login(ctx); err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	defer client.Logout(ctx)

	result, err := client.QueryHistoryKDataPlus(ctx, KDataRequest{
		Code: "600000", Fields: SplitFields(fields),
		StartDate: "2026-11-01", EndDate: "2026-11-09", AdjustFlag: AdjustForward,
	})
	if err != nil {
		t.Fatalf("查询 K 线失败: %v", err)
	}
	if !result.OK() {
		t.Fatalf("业务错误: %v", result.AsError())
	}
	if len(result.Fields) != 12 || result.Fields[0] != "date" || result.Fields[11] != "isST" {
		t.Fatalf("列名解析不正确: %v", result.Fields)
	}
	if !result.Next() {
		t.Fatal("应至少有一行数据")
	}
	row := result.GetRowData()
	if len(row) != 12 {
		t.Fatalf("行字段数应为 12，实际 %d：%v", len(row), row)
	}
	rowMap := result.RowMap(row)
	if rowMap["date"] != "2026-11-09" || rowMap["close"] != "7.55" || rowMap["tradestatus"] != "1" {
		t.Fatalf("行内容解析不正确: %v", rowMap)
	}
	if result.Next() {
		t.Fatal("单页数据不应再有下一行")
	}
}

func TestPagination(t *testing.T) {
	fields := "calendar_date,is_trading_day"
	pages := map[string][]string{
		"1": {`["2026-11-02","1"]`, `["2026-11-03","1"]`},
		"2": {`["2026-11-04","1"]`},
	}

	server := newFakeServer(t, func(msgType, body string) (string, string, bool) {
		switch msgType {
		case MsgLoginRequest:
			return MsgLoginResponse, "0" + messageSplit + "login success!" + messageSplit + "login" + messageSplit + "anonymous", false
		case MsgTradeDatesRequest:
			parts := strings.Split(body, messageSplit)
			page := parts[2]
			rows := pages[page]
			record := `{"record":[` + strings.Join(rows, ",") + `]}`
			resp := strings.Join([]string{
				ErrCodeSuccess, "success", "query_trade_dates", "anonymous", page, "2",
				record, "2026-11-01", "2026-11-30", fields,
			}, messageSplit)
			return MsgTradeDatesResponse, resp, false
		}
		return "", "", false
	})

	client := newTestClient(t, server.addr(), 5*time.Second)
	ctx := context.Background()
	if err := client.Login(ctx); err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	defer client.Logout(ctx)

	result, err := client.QueryTradeDates(ctx, "2026-11-01", "2026-11-30")
	if err != nil {
		t.Fatalf("查询交易日失败: %v", err)
	}
	// 通过私有字段把页容量压到 2，模拟服务端返回 2 条一页。
	result.PageSize = 2

	all, err := result.GetAll()
	if err != nil {
		t.Fatalf("翻页失败: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("应翻页取到 3 条，实际 %d：%v", len(all), all)
	}
	if all[2][0] != "2026-11-04" {
		t.Fatalf("第二页数据不正确: %v", all[2])
	}
	if result.PageNum != 1 || result.Rows()[0][0] != "2026-11-02" {
		t.Fatalf("GetAll 不应改变原结果游标与页码: page=%d rows=%v", result.PageNum, result.Rows())
	}
}

func TestBusinessErrorCode(t *testing.T) {
	server := newFakeServer(t, func(msgType, body string) (string, string, bool) {
		switch msgType {
		case MsgLoginRequest:
			return MsgLoginResponse, "0" + messageSplit + "login success!" + messageSplit + "login" + messageSplit + "anonymous", false
		case MsgHistoryKDataPlusRequest:
			resp := strings.Join([]string{ErrCodeInvalidCode, "无效的证券代码", "query_history_k_data_plus", "anonymous"}, messageSplit)
			// 服务端对 96 响应一律 zlib 压缩，错误报文也一样。
			return MsgHistoryKDataPlusResponse, resp, true
		}
		return "", "", false
	})

	client := newTestClient(t, server.addr(), 5*time.Second)
	ctx := context.Background()
	if err := client.Login(ctx); err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	defer client.Logout(ctx)

	result, err := client.QueryHistoryKDataPlus(ctx, KDataRequest{Code: "sh.999999", Fields: []string{"date"}})
	if err != nil {
		t.Fatalf("业务错误不应返回传输层 error: %v", err)
	}
	if result.OK() {
		t.Fatal("应返回业务错误")
	}
	if !IsErrorCode(result.AsError(), ErrCodeInvalidCode) {
		t.Fatalf("错误码不正确: %v", result.AsError())
	}
	if _, err := result.GetAll(); !IsErrorCode(err, ErrCodeInvalidCode) {
		t.Fatalf("GetAll 应透出业务错误码: %v", err)
	}
}

func TestQueryWithoutLogin(t *testing.T) {
	client := NewClient(WithAddress("127.0.0.1:1"), WithTimeout(200*time.Millisecond))
	_, err := client.QueryTradeDates(context.Background(), "2026-01-01", "2026-01-02")
	if !IsErrorCode(err, ErrCodeNoLogin) {
		t.Fatalf("未登录应返回 10001001，实际 %v", err)
	}
}

func TestReadTimeout(t *testing.T) {
	server := newFakeServer(t, func(msgType, body string) (string, string, bool) {
		if msgType == MsgLoginRequest {
			return MsgLoginResponse, "0" + messageSplit + "login success!" + messageSplit + "login" + messageSplit + "anonymous", false
		}
		time.Sleep(600 * time.Millisecond)
		return MsgTradeDatesResponse, "0" + messageSplit + "success" + messageSplit + "query_trade_dates" + messageSplit + "anonymous" + messageSplit + "1" + messageSplit + "2000" + messageSplit + `{"record":[]}` + messageSplit + "2026-01-01" + messageSplit + "2026-01-02" + messageSplit + "calendar_date,is_trading_day", false
	})

	client := newTestClient(t, server.addr(), 250*time.Millisecond)
	ctx := context.Background()
	if err := client.Login(ctx); err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	defer client.Logout(ctx)

	_, err := client.QueryTradeDates(ctx, "2026-01-01", "2026-01-02")
	if !IsErrorCode(err, ErrCodeRecvTimeout) {
		t.Fatalf("应返回接收超时 10002008，实际 %v", err)
	}
	if client.IsLoggedIn() {
		t.Fatal("网络错误后应清除登录态，避免复用坏连接")
	}
}

func TestParseResponseTrimsCDATASuffix(t *testing.T) {
	body := "0" + messageSplit + "ok" + messageSplit + "login" + messageSplit + "anonymous" + messageSplit + "123"
	raw := []byte(ClientVersion + messageSplit + MsgLoginResponse + messageSplit + zeroPad(len(body), 10) + body + cdataSuffix)
	resp, err := parseResponse(raw)
	if err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(resp.parts) != 5 || resp.parts[3] != "anonymous" {
		t.Fatalf("CDATA 后缀未被正确剥离: %v", resp.parts)
	}
}

func TestRequestHasNoTrailingNewlineInBody(t *testing.T) {
	server := newFakeServer(t, func(msgType, body string) (string, string, bool) {
		if msgType == MsgLoginRequest && strings.HasSuffix(body, "\n") {
			t.Errorf("消息体不应包含换行: %q", body)
		}
		return MsgLoginResponse, "0" + messageSplit + "login success!" + messageSplit + "login" + messageSplit + "anonymous", false
	})
	client := newTestClient(t, server.addr(), 3*time.Second)
	if err := client.Login(context.Background()); err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	_ = client.Logout(context.Background())
}
