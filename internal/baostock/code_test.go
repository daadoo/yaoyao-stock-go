package baostock

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestNormalizeCode(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"sh.600000", "sh.600000"},
		{"SH.600000", "sh.600000"},
		{" sh.600000 ", "sh.600000"},
		{"sh600000", "sh.600000"},
		{"600000.sh", "sh.600000"},
		{"600000SH", "sh.600000"},
		{"600000", "sh.600000"},
		{"688001", "sh.688001"},
		{"000001", "sz.000001"},
		{"300750", "sz.300750"},
		{"430047", "bj.430047"},
		{"830799", "bj.830799"},
		{"sz.000001", "sz.000001"},
	}
	for _, c := range cases {
		got, err := NormalizeCode(c.in)
		if err != nil {
			t.Errorf("NormalizeCode(%q) 报错: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("NormalizeCode(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNormalizeCodeInvalid(t *testing.T) {
	for _, in := range []string{"", "  ", "60000", "6000000", "hk.00700", "xx.600000", "600000.ab"} {
		if _, err := NormalizeCode(in); err == nil {
			t.Errorf("NormalizeCode(%q) 应报错", in)
		}
	}
}

func TestBoardOf(t *testing.T) {
	cases := map[string]string{
		"sh.600000": BoardMain,
		"sh.601318": BoardMain,
		"sh.688981": BoardSTAR,
		"sz.000001": BoardMain,
		"sz.002594": BoardMain,
		"sz.300750": BoardGEM,
		"sz.301029": BoardGEM,
		"bj.430047": BoardBSE,
	}
	for code, want := range cases {
		if got := BoardOf(code); got != want {
			t.Errorf("BoardOf(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestIsIndexCode(t *testing.T) {
	index := []string{"sh.000001", "sh.000300", "sz.399001", "bj.899050"}
	for _, code := range index {
		if !IsIndexCode(code) {
			t.Errorf("%q 应识别为指数", code)
		}
	}
	stock := []string{"sh.600000", "sz.000001", "sz.300750"}
	for _, code := range stock {
		if IsIndexCode(code) {
			t.Errorf("%q 不应识别为指数", code)
		}
	}
}

func TestValidAPIKey(t *testing.T) {
	role := "01"
	payload := strings.Repeat("A", 27)
	key := "bs-" + role + payload + string(apiKeyChecksum(role, payload))
	if !validAPIKey(key) {
		t.Fatalf("自构造的 API Key 应通过校验: %q", key)
	}
	if validAPIKey(key[:32] + "Z") {
		t.Fatal("错误校验和应被拒绝")
	}
	if validAPIKey("bs-short") {
		t.Fatal("长度不足应被拒绝")
	}
}

func TestQueryValidationDefaults(t *testing.T) {
	client := NewClient()
	if client.Config().Server != DefaultServer || client.Config().Port != DefaultPort {
		t.Fatalf("默认配置不正确: %+v", client.Config())
	}
	if !IsErrorCode(func() error {
		_, err := client.QueryHistoryKDataPlus(context.Background(), KDataRequest{Code: "sh.600000", Fields: []string{"date"}})
		return err
	}(), ErrCodeNoLogin) {
		t.Fatal("未登录时应优先返回未登录错误")
	}
}

// 保证默认超时与 Python 客户端行为接近，避免零值导致立即超时。
func TestDefaultTimeout(t *testing.T) {
	if NewClient().Config().Timeout < 5*time.Second {
		t.Fatal("默认超时过短")
	}
}
