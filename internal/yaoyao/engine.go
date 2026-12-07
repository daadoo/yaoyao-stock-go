// 判定引擎（README 2.1 分层流程、2.4 伪代码），对应 Python 版 engine.py。
// 判定顺序固定：E > R+/R- > L-/L+ > T。
package yaoyao

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	// LookbackBars 判定回看根数。
	LookbackBars = 250
	// MinHistory 最少上市交易日。
	MinHistory = 60
	// ShortHistoryCap 短历史置信度上限阈值。
	ShortHistoryCap = 120
	// MissingRatioLimit 字段缺失率上限。
	MissingRatioLimit = 0.05
)

// Engine 是判定引擎。
type Engine struct {
	provider      DataProvider
	cfg           Config
	repository    ResultRepository
	eventProvider EventProvider
	snapshotID    string
	log           *Logger
	// BarDumpDir 是回看 K 线的落盘目录，默认 output；置空则不落盘。
	BarDumpDir string
	// StateStore 非 nil 时，单日判定前后读写 <dir>/<code>.state.json。
	// 不设置则每次判定都从零开始（Days=1），只适合一次性回看历史节点。
	StateStore *StateStore
	// Today 返回 yyyy-mm-dd，用于区分「当日数据尚未生成」与「当日停牌」；nil 取系统时间。
	// 单测可注入固定日期。
	Today func() string
}

// DefaultBarDumpDir 是 K 线 CSV 的默认输出目录。
const DefaultBarDumpDir = "output"

// NewEngine 创建引擎。
func NewEngine(
	provider DataProvider,
	cfg Config,
	repository ResultRepository,
	eventProvider EventProvider,
	snapshotID string,
	log *Logger,
) *Engine {
	return &Engine{
		provider: provider, cfg: cfg, repository: repository,
		eventProvider: eventProvider, snapshotID: snapshotID, log: log,
		BarDumpDir: DefaultBarDumpDir,
	}
}

// 泛型输入，按字符串输出指针所指向的值
func show[T any](p *T, format string) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf(format, *p)
}

// Evaluate 单日判定。
func (e *Engine) Evaluate(request EvaluateRequest) PatternResult {
	if e.log != nil {
		e.log.Infof("单日判定 evaluate(): %s", request.String())
	}
	code := NormalizeCode(request.StockCode) //格式化股票代码，统一输出为六位数字
	warnings := make([]string, 0)

	cfg, err := e.cfg.WithOverride(request.ParamsOverride) //配置项,如果 ParamsOverride=nil 则使用缺省配置
	if err != nil {
		return e.errorResult(code, request.TradeDate, ErrParamInvalid, err.Error())
	}
	if errs := cfg.Validate(); len(errs) > 0 {
		return e.errorResult(code, request.TradeDate, ErrParamInvalid, strings.Join(errs, "; "))
	}
	if !IsValidCode(code) { // 正则表达式校验股票代码，六位数字
		return e.errorResult(code, request.TradeDate, ErrInvalidCode, "股票代码非法")
	}

	info, err := e.provider.GetSecurityInfo(code) // 查询股票基本信息
	if err != nil {
		return e.errorResult(code, request.TradeDate, ErrDataMissing, err.Error())
	}
	dates, err := e.provider.GetTradeDates() // 查询所以交易日列表
	if err != nil {
		return e.errorResult(code, request.TradeDate, ErrDataMissing, err.Error())
	}

	// 交易日处理（README 4.5）
	tradeDate := request.TradeDate
	hasDate := false
	for _, d := range dates { //遍历查询到的交易日列表，如果包含目标交易日，则返回hasDate=true，日期格式都是yyyy-mm-dd
		if d == tradeDate {
			hasDate = true
			break
		}
	}
	if len(dates) > 0 && !hasDate {
		// 如果没有找到交易日，下面分析错原因并返回。
		if request.StrictMode {
			return e.errorResult(code, tradeDate, ErrNotTradingDay, "非交易日")
		}
		shifted := PreviousTradingDate(tradeDate, dates)
		if shifted == nil {
			return e.errorResult(code, tradeDate, ErrNotTradingDay, "无可用历史交易日")
		}
		warnings = append(warnings, "NON_TRADING_DAY_SHIFT")
		tradeDate = *shifted
	}

	bars, err := e.provider.GetBars(code, tradeDate, LookbackBars)
	if err != nil {
		return e.errorResult(code, tradeDate, ErrDataMissing, err.Error())
	}
	if len(bars) == 0 {
		return e.errorResult(code, tradeDate, ErrDataMissing, "无行情数据")
	}
	if last := bars[len(bars)-1].Date; last < tradeDate {
		// 盘中或数据源延迟时，当日日线还没生成，最后一根必然早于目标日。
		// 这种情况不是停牌，直接判 E_SUSPENDED 会让盘中定时任务把「数据未就绪」记成停牌。
		if tradeDate >= e.today() {
			return e.errorResult(code, tradeDate, ErrDataNotReady,
				fmt.Sprintf("目标日 %s 的日线尚未生成（最新 %s），可能处于盘中或数据源延迟", tradeDate, last))
		}
		return e.errorResult(code, tradeDate, ErrSuspended,
			fmt.Sprintf("当日停牌（最新日线 %s，目标 %s）", last, tradeDate))
	}

	// 上市天数校验，需要算60均线，至少上市60天
	if len(bars) < MinHistory {
		return e.errorResult(code, tradeDate, ErrListedTooShort,
			fmt.Sprintf("上市仅 %d 个交易日，不足 %d", len(bars), MinHistory))
	}
	if len(bars) < ShortHistoryCap {
		warnings = append(warnings, "SHORT_HISTORY")
	}

	// 回看的 K 线落盘到 output/<code>_<交易日>_<时间戳>.csv，字段与 data/600000.csv 一致，
	// 便于复现判定、与原 CSV 数据源交叉核对；目录不存在会自动创建。每次判定留一份快照，不覆盖历史。
	if dumpPath, dumpErr := DumpBarsCSV(e.BarDumpDir, code, tradeDate, bars); dumpErr != nil {
		if e.log != nil {
			e.log.Warnf("K 线 CSV 写入失败: %v", dumpErr)
		}
	} else if dumpPath != "" {
		fmt.Printf("GetBars 共 %d 根，已写入 %s\n", len(bars), dumpPath)
		if e.log != nil {
			e.log.Infof("GetBars 共 %d 根，已写入 %s", len(bars), dumpPath)
		}
	}

	// 缺失字段统计
	if float64(countMissing(bars))/float64(len(bars)) > MissingRatioLimit {
		return e.errorResult(code, tradeDate, ErrDataMissing, "字段缺失率超过 5%")
	}

	return e.judgeWithState(bars, info, cfg, tradeDate, warnings, request, dates, code)
}

// today 返回本地日期字符串，单测可通过 Engine.Today 注入。
func (e *Engine) today() string {
	if e.Today != nil {
		return e.Today()
	}
	return time.Now().Format("2006-01-02")
}

// judgeWithState 先恢复持久化状态，再判定，最后把状态写回。
// 没有持久化时 machine 每次都是新的，Days/Streak 从 1 开始——这是单次回看历史的预期行为。
func (e *Engine) judgeWithState(
	bars []Bar,
	info SecurityInfo,
	cfg Config,
	tradeDate string,
	warnings []string,
	request EvaluateRequest,
	dates []string,
	code string,
) PatternResult {
	machine := NewStateMachine(cfg)

	if e.StateStore != nil {
		st, err := e.StateStore.Load(code)
		switch {
		case err != nil:
			if e.log != nil {
				e.log.Warnf("状态快照读取失败，本次从零开始: %v", err)
			}
			warnings = append(warnings, "STATE_LOAD_FAILED")
		case st.Pattern != "" && st.LastDate > tradeDate:
			// 快照比本次交易日新：说明在回看历史，续跑会污染当前状态，拒绝恢复。
			if e.log != nil {
				e.log.Warnf("状态快照日期 %s 晚于本次交易日 %s，本次不恢复状态", st.LastDate, tradeDate)
			}
			warnings = append(warnings, "STATE_OUT_OF_ORDER")
		case st.Pattern != "":
			machine.Restore(st)
		}
	}

	result := e.judge(bars, info, cfg, tradeDate, warnings, request, dates, machine)

	if e.StateStore != nil && result.Status == "ok" {
		if err := e.StateStore.Save(code, machine.Snapshot(), cfg.ParamsHash()); err != nil {
			if e.log != nil {
				e.log.Errorf("%s @ %s 状态落盘失败: %v", code, tradeDate, err)
			}
			result.Meta.Warnings = append(result.Meta.Warnings, "STATE_SAVE_FAILED")
		}
	}
	return result
}

// EvaluateSeries 序列判定（状态机跨日推进）。
//
// 全程只向数据源取一次数：外层按 endDate 一次性拉够「序列长度 + 回看窗口」根，
// 循环里用前缀切片喂给 judge，避免每交易日各发一次请求（在线源连发 20 次会被服务端节流）。
func (e *Engine) EvaluateSeries(code, startDate, endDate string, eventInputs map[string]EvaluateRequest) ([]PatternResult, error) {
	norm := NormalizeCode(code)
	dates, _ := e.provider.GetTradeDates()

	limit := LookbackBars + tradingSpan(dates, startDate, endDate) + 10
	bars, err := e.provider.GetBars(norm, endDate, limit)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(bars, func(i, j int) bool { return bars[i].Date < bars[j].Date })

	filtered := make([]Bar, 0, len(bars))
	for _, b := range bars {
		if b.Date >= startDate && b.Date <= endDate {
			filtered = append(filtered, b)
		}
	}
	machine := NewStateMachine(e.cfg)
	results := make([]PatternResult, 0, len(filtered))
	info, _ := e.provider.GetSecurityInfo(norm)
	pos := 0
	for _, bar := range filtered {
		req, ok := eventInputs[bar.Date]
		if !ok {
			req = EvaluateRequest{StockCode: norm, TradeDate: bar.Date}
		}
		req.TradeDate = bar.Date

		// 顺序推进指针，切出「截至当日」的前缀，天然不会用到未来数据
		for pos < len(bars) && bars[pos].Date < bar.Date {
			pos++
		}
		if pos >= len(bars) || bars[pos].Date != bar.Date {
			return nil, fmt.Errorf("序列数据缺失: %s 无对应 K 线", bar.Date)
		}
		dailyBars := tail(bars[:pos+1], LookbackBars)

		results = append(results, e.judge(dailyBars, info, e.cfg, bar.Date, []string{}, req, dates, machine))
	}

	// 序列结束后把最终状态写回，让下一次单日任务从正确的 Days/Streak 续上。
	if e.StateStore != nil {
		if err := e.StateStore.Save(norm, machine.Snapshot(), e.cfg.ParamsHash()); err != nil {
			if e.log != nil {
				e.log.Warnf("%s 状态落盘失败: %v", norm, err)
			}
		}
	}
	return results, nil
}

// tradingSpan 估算 [start, end] 之间的交易日数，用于决定一次性取数长度。
// 日历不可用时按自然日的 5/7 兜底。
func tradingSpan(dates []string, start, end string) int {
	n := 0
	for _, d := range dates {
		if d >= start && d <= end {
			n++
		}
	}
	if n > 0 {
		return n
	}
	from, err1 := time.Parse("2006-01-02", start)
	to, err2 := time.Parse("2006-01-02", end)
	if err1 != nil || err2 != nil {
		return 30
	}
	days := int(to.Sub(from).Hours() / 24)
	if days < 0 {
		return 0
	}
	return days*5/7 + 5
}

// 股票状态判定函数：
func (e *Engine) judge(
	bars []Bar,
	info SecurityInfo,
	cfg Config,
	tradeDate string,
	warnings []string,
	request EvaluateRequest,
	dates []string,
	machine *StateMachine,
) PatternResult {
	pack := ComputePack(bars, cfg)
	sig := BuildSignals(pack, cfg)
	missingTotal := countMissing(bars)

	snapshotID := e.snapshotID
	if snapshotID == "" {
		snapshotID = tradeDate + "_close"
	}
	warningCopy := append([]string{}, warnings...)
	meta := ResultMeta{
		RuleVersion:    cfg.RuleVersion,
		ParamsHash:     cfg.ParamsHash(),
		DataSnapshotID: snapshotID,
		Warnings:       warningCopy,
	}

	// 状态机先就位：E 分支也要用它推进日历
	sm := machine
	if sm == nil {
		sm = NewStateMachine(cfg)
	}

	// E 判定（短路，README 3.4）
	event := DetectEvent(request.EventSide, request.EventDegree, request.EventNote,
		bars, pack, info, cfg, dates, e.eventProvider)
	if EventActive(event, tradeDate) {
		// 事件期间推进日历并标记中断：事件结束后首个形态判定重新起算，
		// 否则 Days 会跨事件累加，把事件日当成形态延续日。
		sm.Interrupt(tradeDate)
		result := e.buildEvent(pack, sig, event, meta, tradeDate, info.Code)
		if err := e.save(result); err != nil {
			result.Meta.Warnings = append(result.Meta.Warnings, "REPO_SAVE_FAILED")
		}
		return result
	}

	// R / L / T
	cls := Classify(pack, sig, cfg)
	if cls == nil {
		cls = &Classification{Pattern: PatternTransition, Reasons: tReasons(sig), Hits: []string{}}
	}

	decision := sm.Update(cls.Pattern, cls.Pending, sig, tradeDate, cls.Hits)
	warningsOut := append(warningCopy, decision.Warnings...)
	meta.Warnings = warningsOut

	conf := ComputeConfidence(cls, sig, len(bars), decision.State, missingTotal, nil)

	indicator := snapshotOf(pack)
	keyLevel := KeyLevel{BreakoutPrice: sig.Resistance, Support: sig.Support, Resistance: sig.Resistance}
	reason := reasonText(cls, sig)

	pattern := decision.Pattern
	state := decision.State
	since := decision.Since
	structure := sig.Structure
	transition := append([]string{}, decision.TransitionReason...)

	result := PatternResult{
		StockCode:        info.Code,
		TradeDate:        tradeDate,
		Pattern:          &pattern,
		PatternState:     &state,
		PatternSince:     &since,
		PatternDays:      decision.Days,
		Confidence:       conf.Confidence,
		Reason:           reason,
		Hits:             append([]string{}, cls.Hits...),
		Structure:        &structure,
		EventInfo:        NewEventInfo(),
		Indicator:        indicator,
		KeyLevel:         keyLevel,
		Meta:             meta,
		Status:           "ok",
		TransitionReason: transition,
	}
	if err := e.save(result); err != nil {
		result.Meta.Warnings = append(result.Meta.Warnings, "REPO_SAVE_FAILED")
	}
	return result
}

func (e *Engine) buildEvent(
	pack IndicatorPack, sig SignalBundle, event EventInfo, meta ResultMeta, tradeDate, code string,
) PatternResult {
	indicator := snapshotOf(pack)
	reason := fmt.Sprintf("%s，%s 影响度 %.2f，技术信号失效，窗口至 %s",
		event.EventType, event.Side, event.Degree, orDash(event.ExpireDate))
	pattern := PatternEvent
	state := StateConfirmed
	structure := sig.Structure
	result := PatternResult{
		StockCode:    code,
		TradeDate:    tradeDate,
		Pattern:      &pattern,
		PatternState: &state,
		PatternDays:  0,
		Confidence:   event.Degree,
		Reason:       reason,
		Hits:         []string{},
		Structure:    &structure,
		EventInfo:    event,
		Indicator:    indicator,
		KeyLevel:     KeyLevel{BreakoutPrice: sig.Resistance, Support: sig.Support, Resistance: sig.Resistance},
		Meta:         meta,
		Status:       "ok",
	}
	return result
}

func snapshotOf(pack IndicatorPack) IndicatorSnapshot {
	t := len(pack.Bars) - 1
	get := func(period int) *float64 {
		if series, ok := pack.MA[period]; ok && t < len(series) {
			return OptFloat(series[t])
		}
		return nil
	}
	at := func(series []float64) *float64 {
		if t >= 0 && t < len(series) {
			return OptFloat(series[t])
		}
		return nil
	}
	var adxDelta *float64
	if t >= 5 && t < len(pack.ADX) && Valid(pack.ADX[t]) && Valid(pack.ADX[t-5]) {
		v := pack.ADX[t] - pack.ADX[t-5]
		adxDelta = &v
	}
	var bias12 *float64
	if series, ok := pack.Bias[12]; ok && t < len(series) {
		bias12 = OptFloat(series[t])
	}
	return IndicatorSnapshot{
		MA5: get(5), MA10: get(10), MA20: get(20), MA60: get(60),
		RSI6: at(pack.RSI6), ADX: at(pack.ADX), ADXDelta5: adxDelta,
		MACDDif: at(pack.DIF), MACDDea: at(pack.DEA), MACDHist: at(pack.HIST),
		BIAS6: func() *float64 {
			if series, ok := pack.Bias[6]; ok && t < len(series) {
				return OptFloat(series[t])
			}
			return nil
		}(),
		BIAS12:   bias12,
		VolRatio: at(pack.VolRatio),
	}
}

func countMissing(bars []Bar) int {
	missing := 0
	for _, b := range bars {
		if b.Open == 0 || b.High == 0 || b.Low == 0 || b.Close == 0 {
			missing++
		}
	}
	return missing
}

func tReasons(sig SignalBundle) []string {
	reasons := make([]string, 0)
	if sig.Tangled {
		reasons = append(reasons, "均线缠绕")
	}
	if sig.ADX != nil && *sig.ADX < 20 {
		reasons = append(reasons, "ADX 低迷")
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "R/L 门槛均不成立，方向待确认")
	}
	return reasons
}

func reasonText(cls *Classification, sig SignalBundle) string {
	switch cls.Pattern {
	case PatternRightUp:
		part := "红柱放大，"
		if sig.MACDGolden {
			part = "MACD 金叉，"
		}
		return fmt.Sprintf("放量突破前高/平台 %s，收盘站上 MA20，%s回踩 %s 不破",
			fmt2(sig.Resistance), part, fmt2(sig.Support))
	case PatternRightDown:
		part := "绿柱放大，"
		if sig.MACDDead {
			part = "MACD 死叉，"
		}
		return fmt.Sprintf("放量跌破颈线/平台 %s，收盘跌破 MA20，%s反抽 %s 不过",
			fmt2(sig.Support), part, fmt2(sig.Resistance))
	case PatternLeftDown:
		adx := ""
		if sig.ADX != nil {
			adx = fmt.Sprintf("ADX %.1f 回落，", *sig.ADX)
		}
		trend := "下跌结构延续"
		switch sig.Structure {
		case StructureUp:
			trend = "价格跌破 MA20 但中期结构仍为上升，属深度回踩"
		case StructureRange:
			trend = "箱体内回落，尚未形成下跌结构"
		}
		return fmt.Sprintf("%s，%s动能衰减，观察前低 %s 支撑", trend, adx, fmt2(sig.Support))
	case PatternLeftUp:
		adx := ""
		if sig.ADX != nil {
			adx = fmt.Sprintf("ADX %.1f 回落，", *sig.ADX)
		}
		trend := "上涨结构延续"
		switch sig.Structure {
		case StructureDown:
			trend = "价格站上 MA20 但中期结构仍为下降，属弱反弹"
		case StructureRange:
			trend = "箱体内反弹，尚未形成上涨结构"
		}
		return fmt.Sprintf("%s，%s动能衰减，关注前高 %s 压力", trend, adx, fmt2(sig.Resistance))
	}
	return "无明确趋势方向，均线缠绕/箱体整理或突破待确认"
}

func fmt2(v *float64) string {
	if v == nil {
		return "—"
	}
	return fmt.Sprintf("%.2f", *v)
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// save 落库并记日志；返回错误由调用方转成 REPO_SAVE_FAILED 警告，
// 不能静默吞掉——JSONL 写失败等于这次判定没留下任何痕迹。
func (e *Engine) save(result PatternResult) error {
	if e.repository != nil {
		if err := e.repository.Save(result); err != nil {
			if e.log != nil {
				e.log.Errorf("%s @ %s 结果落盘失败: %v", result.StockCode, result.TradeDate, err)
			}
			return err
		}
	}
	if e.log != nil {
		pattern := "None"
		if result.Pattern != nil {
			pattern = *result.Pattern
		}
		e.log.Infof("%s @ %s -> %s conf=%.2f hits=%v",
			result.StockCode, result.TradeDate, pattern, result.Confidence, result.Hits)
	}
	return nil
}

func (e *Engine) errorResult(code, tradeDate, errCode, message string) PatternResult {
	if e.log != nil {
		e.log.Warnf("%s @ %s -> %s: %s", code, tradeDate, errCode, message)
	}
	return PatternResult{
		StockCode: code,
		TradeDate: tradeDate,
		Status:    "error",
		ErrorCode: &errCode,
		Reason:    message,
		Hits:      []string{},
		EventInfo: NewEventInfo(),
		Meta: ResultMeta{
			RuleVersion: e.cfg.RuleVersion,
			ParamsHash:  e.cfg.ParamsHash(),
		},
	}
}
