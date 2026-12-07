// 形态状态机（README 2.5），对应 Python 版 state_machine.py。
// 职责：确认制、迟滞带、最短持续期、迁移合法性校验。
// E 形态由引擎短路，但会调用 Interrupt 推进日历，避免事件期间状态冻结。
package yaoyao

// defaultHoldLimit 是迟滞/最短持续期连续压制多少个交易日后强制接受候选。
// 不放进 Config 是为了保持 params_hash 与 Python 版一致（默认 3a636a1c）。
const defaultHoldLimit = 3

// MachineState 是状态机内部状态。字段全部可序列化，用于跨进程持久化（state_store.go）。
type MachineState struct {
	Pattern  string `json:"pattern"`
	State    string `json:"state"`
	Since    string `json:"since"`
	Days     int    `json:"days"`
	Streak   int    `json:"streak"`
	LastDate string `json:"last_date"`
	// HoldDays 是连续被迟滞/最短持续期压制的天数。
	HoldDays int `json:"hold_days"`
	// Interrupted 表示上一交易日被 E 事件中断，下一次形态判定需重新起算。
	Interrupted bool `json:"interrupted"`
}

// Decision 是状态机决策。
type Decision struct {
	Pattern          string
	State            string
	Since            string
	Days             int
	Accepted         bool
	Warnings         []string
	TransitionReason []string
}

var legalTransitions = map[string]map[string]bool{
	PatternLeftDown:   {PatternTransition: true, PatternRightUp: true},
	PatternLeftUp:     {PatternTransition: true, PatternRightDown: true},
	PatternRightUp:    {PatternTransition: true, PatternRightDown: true},
	PatternRightDown:  {PatternTransition: true, PatternRightUp: true},
	PatternTransition: {PatternLeftDown: true, PatternLeftUp: true, PatternRightUp: true, PatternRightDown: true},
}

func isLegal(prev, next string) bool {
	if prev == "" || prev == next {
		return true
	}
	if next == PatternEvent {
		return true
	}
	return legalTransitions[prev][next]
}

// StateMachine 是形态状态机。
type StateMachine struct {
	cfg   Config
	state MachineState
}

// NewStateMachine 创建状态机。
func NewStateMachine(cfg Config) *StateMachine {
	return &StateMachine{cfg: cfg}
}

// State 返回当前内部状态（测试与调试用）。
func (m *StateMachine) State() MachineState { return m.state }

// Snapshot 返回可直接序列化的内部状态。
func (m *StateMachine) Snapshot() MachineState { return m.state }

// Restore 用外部快照恢复状态机（跨进程续跑）。
func (m *StateMachine) Restore(st MachineState) { m.state = st }

// Interrupt 记录一次 E 事件：推进日历但不清空形态，下一次 Update 重新起算。
// 没有这一步时，事件日不在状态机里，事件结束后 Days 会直接跳过若干天。
func (m *StateMachine) Interrupt(date string) {
	if m.state.Pattern == "" {
		return
	}
	m.state.LastDate = date
	m.state.Interrupted = true
}

func (m *StateMachine) resolveState(candidate string, pending bool, streak int, same bool, prev MachineState) string {
	if candidate == PatternTransition {
		return StateConfirmed
	}
	if candidate == PatternRightUp || candidate == PatternRightDown {
		if !same {
			if pending {
				return StatePending
			}
			return StateConfirmed
		}
		if prev.State == StatePending {
			return StateConfirmed
		}
		return prev.State
	}
	if streak >= m.cfg.State.LConfirmDays {
		return StateConfirmed
	}
	return StatePending
}

func (m *StateMachine) hold(prev MachineState, date string, hits []string, warning string) Decision {
	m.state = MachineState{
		Pattern: prev.Pattern, State: StateWeakening, Since: prev.Since,
		Days: prev.Days + 1, Streak: prev.Streak, LastDate: date,
		HoldDays: prev.HoldDays + 1,
	}
	since := prev.Since
	if since == "" {
		since = date
	}
	return Decision{
		Pattern: prev.Pattern, State: StateWeakening, Since: since,
		Days: prev.Days + 1, Accepted: false,
		Warnings: []string{warning}, TransitionReason: hits,
	}
}

// holdExpired 判断压制是否已到上限：到上限说明原形态确实失效，
// 继续 weakening 只会让 Days 虚假累加，因此强制接受候选并重新起算。
func (m *StateMachine) holdExpired(prev MachineState) bool {
	return prev.HoldDays+1 >= defaultHoldLimit
}

// accept 接受候选形态并推进计数；reset 为 true 表示重新起算（首日 / 事件后 / 压制超时）。
func (m *StateMachine) accept(
	candidate string, pending bool, date string, hits []string, warnings []string, reset bool,
) Decision {
	prev := m.state
	same := !reset && prev.Pattern == candidate

	streak, days, since := 1, 1, date
	if same {
		streak, days, since = prev.Streak+1, prev.Days+1, prev.Since
	}

	state := m.resolveState(candidate, pending, streak, same, prev)
	m.state = MachineState{
		Pattern: candidate, State: state, Since: since,
		Days: days, Streak: streak, LastDate: date,
	}
	return Decision{
		Pattern: candidate, State: state, Since: since, Days: days,
		Accepted: true, Warnings: warnings, TransitionReason: hits,
	}
}

// Update 推进一天：候选形态 + 信号 → 决策。
func (m *StateMachine) Update(candidate string, candidatePending bool, sig SignalBundle, date string, hits []string) Decision {
	prev := m.state

	// 首日：直接落候选
	if prev.Pattern == "" {
		return m.accept(candidate, candidatePending, date, hits, nil, true)
	}

	// E 事件后首个交易日：视为断档，重新起算，不把事件期间的天数补进 Days/Streak
	if prev.Interrupted && candidate != PatternEvent {
		return m.accept(candidate, candidatePending, date, hits, []string{"RESUMED_AFTER_EVENT"}, true)
	}

	// 迟滞带：R+ 不被单日回踩打回 L-（需 S6 有效破位）；R- 对称。
	// 必须放在非法迁移拦截之前：R+ → L- 本来不在迁移表里，
	// 先拦迁移会让迟滞带永远走不到，weakening 逻辑形同虚设。
	if m.cfg.State.Hysteresis {
		if prev.Pattern == PatternRightUp && candidate == PatternLeftDown {
			if sig.Breakdown {
				return m.accept(candidate, candidatePending, date, hits, []string{"BREAKDOWN_CONFIRMED"}, false)
			}
			if m.holdExpired(prev) {
				return m.accept(candidate, candidatePending, date, hits, []string{"HOLD_EXPIRED"}, true)
			}
			return m.hold(prev, date, hits, "HYSTERESIS_HOLD")
		}
		if prev.Pattern == PatternRightDown && candidate == PatternLeftUp {
			if sig.Breakout {
				return m.accept(candidate, candidatePending, date, hits, []string{"BREAKOUT_CONFIRMED"}, false)
			}
			if m.holdExpired(prev) {
				return m.accept(candidate, candidatePending, date, hits, []string{"HOLD_EXPIRED"}, true)
			}
			return m.hold(prev, date, hits, "HYSTERESIS_HOLD")
		}
	}

	// 非法迁移拦截
	if !isLegal(prev.Pattern, candidate) {
		m.state.Days = prev.Days + 1
		m.state.LastDate = date
		m.state.Interrupted = false
		state := prev.State
		if state == "" {
			state = StateWeakening
		}
		since := prev.Since
		if since == "" {
			since = date
		}
		return Decision{
			Pattern: prev.Pattern, State: state, Since: since,
			Days: prev.Days + 1, Accepted: false,
			Warnings: []string{"ILLEGAL_TRANSITION"}, TransitionReason: hits,
		}
	}

	// 待确认的突破/破位次日未守住：假突破撤销
	var falseBreakoutWarn []string
	if prev.State == StatePending &&
		(prev.Pattern == PatternRightUp || prev.Pattern == PatternRightDown) &&
		candidate != prev.Pattern {
		falseBreakoutWarn = []string{"FALSE_BREAKOUT"}
	}

	// 最短持续期：非 E/T 形态未满 min_duration，内部冲突保持原标签
	if prev.Pattern != PatternEvent && prev.Pattern != PatternTransition &&
		prev.Days < m.cfg.State.MinDuration &&
		candidate != PatternEvent && candidate != PatternTransition &&
		candidate != prev.Pattern {
		if m.holdExpired(prev) {
			return m.accept(candidate, candidatePending, date, hits, []string{"HOLD_EXPIRED"}, true)
		}
		return m.hold(prev, date, hits, "MIN_DURATION_HOLD")
	}

	// 接受候选，更新计数
	return m.accept(candidate, candidatePending, date, hits, falseBreakoutWarn, false)
}
