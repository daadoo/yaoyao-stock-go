// 数据源选择测试，对应 Python 版 tests/test_provider_select.py。
package yaoyao

import (
	"errors"
	"testing"
)

func TestBaostockSelection(t *testing.T) {
	for _, name := range []string{"Baostock", "baostock", "  Baostock  "} {
		provider, err := LoadProvider(name)
		if err != nil {
			t.Fatalf("%q 选择失败: %v", name, err)
		}
		remote, ok := provider.(*BaostockProvider)
		if !ok {
			t.Fatalf("%q 应选择 baostock 在线源，实际 %T", name, provider)
		}
		if remote.Name() != "baostock" {
			t.Fatalf("%q 在线源名应为 baostock，实际 %s", name, remote.Name())
		}
	}
}

func TestAkshareSelection(t *testing.T) {
	for _, name := range []string{"AKShare", "akshare"} {
		provider, err := LoadProvider(name)
		if err != nil {
			// 机器上没有 Python 3 时应给出明确错误，而不是静默回退到 CSV
			if !errors.Is(err, ErrAksharePythonMissing) {
				t.Fatalf("%q 选择失败: %v", name, err)
			}
			continue
		}
		p, ok := provider.(*AkshareProvider)
		if !ok {
			t.Fatalf("%q 应选择 akshare 数据源，实际 %T", name, provider)
		}
		if p.Name() != "akshare" {
			t.Fatalf("%q 数据源名应为 akshare，实际 %s", name, p.Name())
		}
		p.Close()
	}
}

func TestCSVFallback(t *testing.T) {
	provider, err := LoadProvider("./data")
	if err != nil {
		t.Fatalf("CSV 目录选择失败: %v", err)
	}
	if _, ok := provider.(*CsvProvider); !ok {
		t.Fatalf("应回退到 CSV 源，实际 %T", provider)
	}
}

func TestMissingDataDir(t *testing.T) {
	if _, err := LoadProvider(""); err == nil {
		t.Fatal("未提供 --data-dir 应返回错误")
	}
}
