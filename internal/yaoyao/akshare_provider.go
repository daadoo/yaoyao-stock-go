package yaoyao

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	bs "yaoyao-stock-go/internal/baostock"
)

// akshareBridgeScript 是随二进制嵌入的 Python 桥接脚本。
// 嵌入而非依赖外部文件，保证 --data-dir akshare 只需要一个 exe + 一个 Python 环境。
//
//go:embed akshare_bridge.py
var akshareBridgeScript string

var (
	// ErrAkshareRateLimited 表示东财 push2 接口被临时限流。
	ErrAkshareRateLimited = errors.New("akshare 上游限流")
	// ErrAkshareNoModule 表示 Python 环境里没有安装 akshare。
	ErrAkshareNoModule = errors.New("akshare 未安装")
	// ErrAksharePythonMissing 表示找不到可用的 Python 解释器。
	ErrAksharePythonMissing = errors.New("找不到 Python 解释器")
)

// AkshareOptions 是 AKShare 数据源的可选参数。
type AkshareOptions struct {
	// Python 解释器路径；留空则依次尝试 YAOYAO_PYTHON、项目内 .venv、PATH。
	Python string
	// Adjust 是复权方式：forward（默认）/ backward / none。
	Adjust string
	// IncludeRawClose 为 true 时额外取不复权收盘价（多一次上游请求）。
	IncludeRawClose bool
	// Timeout 是单次子进程调用的超时；akshare 冷启动约 2.7 秒，取数另计。
	Timeout time.Duration
	// TradeDatesTTL 是交易日历的缓存时长。
	TradeDatesTTL time.Duration
}

// DefaultAkshareOptions 返回默认配置。
func DefaultAkshareOptions() AkshareOptions {
	return AkshareOptions{
		Adjust:          "forward",
		IncludeRawClose: true,
		Timeout:         120 * time.Second,
		TradeDatesTTL:   6 * time.Hour,
	}
}

// AkshareProvider 通过子进程调用 Python AKShare 取数。
//
// 每次调用都会启动一个 Python 进程（冷启动约 2.7 秒），换来的是零常驻进程、
// 零端口占用、以及直接复用官方库的反爬与字段兼容逻辑。
// 证券信息与交易日历在本进程内缓存，避免同一轮判定里重复付启动成本。
type AkshareProvider struct {
	opts   AkshareOptions
	python string

	mu      sync.Mutex
	info    map[string]SecurityInfo
	dates   []string
	datesAt time.Time

	// execFn 预留给测试注入。
	execFn func(ctx context.Context, timeout time.Duration, args ...string) ([]byte, []byte, error)
}

// NewAkshareProvider 创建 AKShare 数据源，并在构造时校验 Python 环境。
func NewAkshareProvider(opts AkshareOptions) (*AkshareProvider, error) {
	adjust, err := akshareAdjustName(opts.Adjust)
	if err != nil {
		return nil, err
	}
	python, err := resolvePython(opts.Python)
	if err != nil {
		return nil, err
	}
	p := &AkshareProvider{
		opts:   opts,
		python: python,
		info:   map[string]SecurityInfo{},
	}
	p.opts.Adjust = adjust
	return p, nil
}

// Name 返回数据源名称。
func (p *AkshareProvider) Name() string { return "akshare" }

// Close 无长连接可关，满足 io.Closer。
func (p *AkshareProvider) Close() error { return nil }

func akshareAdjustName(adjust string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(adjust)) {
	case "", "forward", "qfq":
		return "forward", nil
	case "backward", "hfq":
		return "backward", nil
	case "none", "raw":
		return "none", nil
	}
	return "", ErrUnknownAdjust
}

// resolvePython 依次尝试：显式参数、YAOYAO_PYTHON、项目内虚拟环境、PATH。
// 命中后做一次冒烟执行，排除 Windows 应用商店的 python.exe 占位程序。
func resolvePython(explicit string) (string, error) {
	candidates := make([]string, 0, 6)
	if explicit = strings.TrimSpace(explicit); explicit != "" {
		candidates = append(candidates, explicit)
	} else {
		if env := strings.TrimSpace(os.Getenv("YAOYAO_PYTHON")); env != "" {
			candidates = append(candidates, env)
		}
		candidates = append(candidates, localVenvPythons()...)
		if path, err := exec.LookPath("python3"); err == nil {
			candidates = append(candidates, path)
		}
		if path, err := exec.LookPath("python"); err == nil {
			candidates = append(candidates, path)
		}
	}

	var lastErr error
	for _, c := range candidates {
		abs := c
		if !filepath.IsAbs(abs) {
			resolved, err := exec.LookPath(abs)
			if err != nil {
				lastErr = err
				continue
			}
			abs = resolved
		}
		if err := probePython(abs); err != nil {
			lastErr = fmt.Errorf("%s: %w", abs, err)
			continue
		}
		return abs, nil
	}
	hint := "请安装 Python 3 并 pip install akshare，或设置环境变量 YAOYAO_PYTHON 指向解释器"
	if lastErr != nil {
		return "", fmt.Errorf("%w: %v（%s）", ErrAksharePythonMissing, lastErr, hint)
	}
	return "", fmt.Errorf("%w（%s）", ErrAksharePythonMissing, hint)
}

// localVenvPythons 返回当前工作目录下常见虚拟环境的解释器路径。
func localVenvPythons() []string {
	names := []string{".venv", "venv", "env"}
	out := make([]string, 0, len(names))
	for _, dir := range names {
		var rel string
		if runtime.GOOS == "windows" {
			rel = filepath.Join(dir, "Scripts", "python.exe")
		} else {
			rel = filepath.Join(dir, "bin", "python")
		}
		if abs, err := filepath.Abs(rel); err == nil {
			if _, err := os.Stat(abs); err == nil {
				out = append(out, abs)
			}
		}
	}
	return out
}

// probePython 执行一次最小脚本，确认解释器可用且是 Python 3。
func probePython(python string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-c", "import sys; print(sys.version_info[0])")
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	out, err := cmd.Output()
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(out)) != "3" {
		return fmt.Errorf("需要 Python 3，实际输出 %q", strings.TrimSpace(string(out)))
	}
	return nil
}

// akshareResponse 是桥接脚本的 JSON 输出结构。
type akshareResponse struct {
	OK    bool         `json:"ok"`
	Error string       `json:"error"`
	Kind  string       `json:"kind"`
	Bars  []akshareBar `json:"bars"`
	Info  *akshareInfo `json:"info"`
	Dates []string     `json:"dates"`
}

type akshareBar struct {
	Date     string   `json:"date"`
	Open     *float64 `json:"open"`
	High     *float64 `json:"high"`
	Low      *float64 `json:"low"`
	Close    *float64 `json:"close"`
	Volume   *float64 `json:"volume"`
	Amount   *float64 `json:"amount"`
	PreClose *float64 `json:"pre_close"`
	CloseRaw *float64 `json:"close_raw"`
}

type akshareInfo struct {
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Board    string  `json:"board"`
	IsST     bool    `json:"is_st"`
	ListDate *string `json:"list_date"`
}

// call 执行一次桥接调用。args 形如 {"kdata", "--code", "600000", ...}。
func (p *AkshareProvider) call(ctx context.Context, args ...string) (*akshareResponse, error) {
	var out, errOut []byte
	var err error
	if p.execFn != nil {
		out, errOut, err = p.execFn(ctx, p.timeout(), args...)
	} else {
		out, errOut, err = p.execPython(ctx, p.timeout(), args...)
	}

	resp, parseErr := decodeAkshareResponse(out)
	if parseErr == nil {
		if !resp.OK {
			return nil, akshareBridgeError(resp)
		}
		return resp, nil
	}
	if err != nil {
		msg := strings.TrimSpace(string(errOut))
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("调用 akshare 失败（python=%s）: %s", p.python, firstLines(msg, 3))
	}
	return nil, fmt.Errorf("akshare 返回内容无法解析: %s", firstLines(string(out), 3))
}

// execPython 以 `python -c <脚本> args...` 方式执行桥接脚本。
func (p *AkshareProvider) execPython(ctx context.Context, timeout time.Duration, args ...string) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	argv := make([]string, 0, len(args)+2)
	argv = append(argv, "-c", akshareBridgeScript)
	argv = append(argv, args...)

	cmd := exec.CommandContext(ctx, p.python, argv...)
	// 强制 UTF-8，避免 Windows 中文控制台编码导致脚本 stdout 报错
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	return out, stderr.Bytes(), err
}

func decodeAkshareResponse(raw []byte) (*akshareResponse, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("空输出")
	}
	// 脚本只写一行 JSON，但 Python 的 warning 可能污染 stdout，取最后一个 '{' 起的内容兜底
	idx := bytes.LastIndexByte(trimmed, '\n')
	candidate := trimmed
	if idx >= 0 && idx+1 < len(trimmed) {
		candidate = trimmed[idx+1:]
	}
	var resp akshareResponse
	if err := json.Unmarshal(candidate, &resp); err != nil {
		if err2 := json.Unmarshal(trimmed, &resp); err2 != nil {
			return nil, err
		}
	}
	return &resp, nil
}

func akshareBridgeError(resp *akshareResponse) error {
	msg := strings.TrimSpace(resp.Error)
	switch resp.Kind {
	case "rate_limit":
		return fmt.Errorf("%w: %s", ErrAkshareRateLimited, msg)
	case "no_module":
		return fmt.Errorf("%w: %s", ErrAkshareNoModule, msg)
	case "no_api":
		return fmt.Errorf("akshare 版本不兼容: %s", msg)
	case "timeout":
		// ErrUpstreamTimeout 是错误码常量，不是 error，这里只做标注不参与 errors.Is
		return fmt.Errorf("akshare 请求超时（%s）: %s", ErrUpstreamTimeout, msg)
	}
	return fmt.Errorf("akshare: %s", msg)
}

func (p *AkshareProvider) timeout() time.Duration {
	if p.opts.Timeout > 0 {
		return p.opts.Timeout
	}
	return 120 * time.Second
}

// GetBars 返回截至 endDate 的最近 limit 根日线（复权方式由 opts.Adjust 决定）。
//
// 与 BaoStock 实现同策略：先按 2*limit+60 自然日取数，样本不足时放宽到全部历史。
func (p *AkshareProvider) GetBars(code, endDate string, limit int) ([]Bar, error) {
	if limit <= 0 {
		limit = 250
	}
	six, err := bs.SixDigitCode(code)
	if err != nil {
		return nil, err
	}
	end := strings.TrimSpace(endDate)
	if end == "" {
		end = time.Now().Format("2006-01-02")
	}

	bars, err := p.fetchBars(six, shiftDate(end, -(limit*2+60)), end)
	if err != nil {
		return nil, err
	}
	if len(bars) < limit {
		if bars, err = p.fetchBars(six, "1990-01-01", end); err != nil {
			return nil, err
		}
	}
	if len(bars) == 0 {
		return nil, nil
	}
	return tail(bars, limit), nil
}

func (p *AkshareProvider) fetchBars(six, start, end string) ([]Bar, error) {
	args := []string{
		"kdata",
		"--code", six,
		"--start", start,
		"--end", end,
		"--adjust", p.opts.Adjust,
	}
	if p.opts.IncludeRawClose {
		args = append(args, "--with-raw")
	}
	resp, err := p.call(context.Background(), args...)
	if err != nil {
		return nil, fmt.Errorf("akshare 查询 %s 日线失败: %w", six, err)
	}

	bars := make([]Bar, 0, len(resp.Bars))
	for _, r := range resp.Bars {
		if r.Date == "" || r.Close == nil {
			continue
		}
		b := Bar{
			Date:     r.Date,
			Open:     derefOr(r.Open, 0),
			High:     derefOr(r.High, 0),
			Low:      derefOr(r.Low, 0),
			Close:    *r.Close,
			Volume:   derefOr(r.Volume, 0),
			Amount:   derefOr(r.Amount, 0),
			PreClose: r.PreClose,
			CloseRaw: r.CloseRaw,
		}
		bars = append(bars, b)
	}
	sort.SliceStable(bars, func(i, j int) bool { return bars[i].Date < bars[j].Date })
	return bars, nil
}

// GetSecurityInfo 查询证券资料，结果按代码缓存。
func (p *AkshareProvider) GetSecurityInfo(code string) (SecurityInfo, error) {
	six, err := bs.SixDigitCode(code)
	if err != nil {
		return SecurityInfo{}, err
	}

	p.mu.Lock()
	if info, ok := p.info[six]; ok {
		p.mu.Unlock()
		return info, nil
	}
	p.mu.Unlock()

	resp, err := p.call(context.Background(), "info", "--code", six)
	if err != nil {
		// 名称拿不到不该阻塞判定，给出代码与板块即可
		return SecurityInfo{Code: six, Board: akshareBoardOf(six)}, nil
	}
	info := SecurityInfo{Code: six, Board: akshareBoardOf(six)}
	if resp.Info != nil {
		info.Name = strings.TrimSpace(resp.Info.Name)
		if resp.Info.Board != "" {
			info.Board = resp.Info.Board
		}
		info.IsST = resp.Info.IsST || isSTName(info.Name)
		if resp.Info.ListDate != nil && *resp.Info.ListDate != "" {
			v := *resp.Info.ListDate
			info.ListDate = &v
		}
	}

	p.mu.Lock()
	p.info[six] = info
	p.mu.Unlock()
	return info, nil
}

// GetTradeDates 返回交易日历，缓存 6 小时。
func (p *AkshareProvider) GetTradeDates() ([]string, error) {
	ttl := p.opts.TradeDatesTTL
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	p.mu.Lock()
	if len(p.dates) > 0 && time.Since(p.datesAt) < ttl {
		dates := p.dates
		p.mu.Unlock()
		return dates, nil
	}
	p.mu.Unlock()

	resp, err := p.call(context.Background(), "trade-dates")
	if err != nil {
		return nil, fmt.Errorf("akshare 查询交易日历失败: %w", err)
	}
	dates := make([]string, 0, len(resp.Dates))
	for _, d := range resp.Dates {
		if d != "" {
			dates = append(dates, d)
		}
	}
	sort.Strings(dates)

	p.mu.Lock()
	p.dates = dates
	p.datesAt = time.Now()
	p.mu.Unlock()
	return dates, nil
}

func akshareBoardOf(six string) string {
	switch {
	case strings.HasPrefix(six, "688"), strings.HasPrefix(six, "689"):
		return "star"
	case strings.HasPrefix(six, "300"), strings.HasPrefix(six, "301"):
		return "gem"
	case strings.HasPrefix(six, "8"), strings.HasPrefix(six, "4"), strings.HasPrefix(six, "92"):
		return "bse"
	}
	return "main"
}

func derefOr(v *float64, def float64) float64 {
	if v == nil {
		return def
	}
	return *v
}

// firstLines 截取前 n 行并限制总长度，用于错误信息。
func firstLines(s string, n int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	out := strings.Join(lines, "; ")
	const max = 300
	if len(out) > max {
		out = out[:max] + "..."
	}
	return out
}
