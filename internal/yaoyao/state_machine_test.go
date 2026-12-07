// 状态机测试，对应 Python 版 tests/test_state_machine.py（验收 C7/C10）。
package yaoyao

import (
	"reflect"
	"testing"
)

func TestRightPendingThenConfirmed(t *testing.T) {
	sm := NewStateMachine(DefaultConfig())
	sig := SignalBundle{}
	d1 := sm.Update(PatternRightUp, true, sig, "2026-01-05", []string{"S5"})
	if d1.State != StatePending {
		t.Fatalf("首日应 pending，实际 %s", d1.State)
	}
	d2 := sm.Update(PatternRightUp, false, sig, "2026-01-06", []string{"S5"})
	if d2.State != StateConfirmed {
		t.Fatalf("次日应 confirmed，实际 %s", d2.State)
	}
	if d2.Days != 2 {
		t.Fatalf("持续天数应为 2，实际 %d", d2.Days)
	}
}

func TestLeftNeedsThreeDays(t *testing.T) {
	sm := NewStateMachine(DefaultConfig())
	sig := SignalBundle{}
	var d Decision
	for _, day := range []string{"2026-01-05", "2026-01-06", "2026-01-07"} {
		d = sm.Update(PatternLeftDown, false, sig, day, []string{"S8"})
	}
	if d.State != StateConfirmed {
		t.Fatalf("连续三日应 confirmed，实际 %s", d.State)
	}
	if d.Days != 3 {
		t.Fatalf("持续天数应为 3，实际 %d", d.Days)
	}
}

func TestIllegalLeftDownToRightDown(t *testing.T) {
	sm := NewStateMachine(DefaultConfig())
	sig := SignalBundle{}
	sm.Update(PatternLeftDown, false, sig, "2026-01-05", []string{"S8"})
	d := sm.Update(PatternRightDown, false, sig, "2026-01-06", []string{"S6"})
	if d.Accepted {
		t.Fatal("L- 直接跳 R- 应被拒绝")
	}
	if d.Pattern != PatternLeftDown {
		t.Fatalf("应保持 L-，实际 %s", d.Pattern)
	}
	if !contains(d.Warnings, "ILLEGAL_TRANSITION") {
		t.Fatalf("缺少 ILLEGAL_TRANSITION: %v", d.Warnings)
	}
}

func TestLegalViaTransition(t *testing.T) {
	sm := NewStateMachine(DefaultConfig())
	sig := SignalBundle{}
	sm.Update(PatternLeftDown, false, sig, "2026-01-05", []string{"S8"})
	dT := sm.Update(PatternTransition, false, sig, "2026-01-06", []string{})
	if !dT.Accepted {
		t.Fatal("L- → T 应合法")
	}
	dR := sm.Update(PatternRightUp, true, sig, "2026-01-07", []string{"S5"})
	if !dR.Accepted {
		t.Fatal("T → R+ 应合法")
	}
	if dR.Pattern != PatternRightUp {
		t.Fatalf("应切到 R+，实际 %s", dR.Pattern)
	}
}

func TestFalseBreakoutWarning(t *testing.T) {
	sm := NewStateMachine(DefaultConfig())
	sig := SignalBundle{}
	sm.Update(PatternRightUp, true, sig, "2026-01-05", []string{"S5"})
	d := sm.Update(PatternTransition, false, sig, "2026-01-06", []string{})
	if !contains(d.Warnings, "FALSE_BREAKOUT") {
		t.Fatalf("缺少 FALSE_BREAKOUT: %v", d.Warnings)
	}
}

func TestHysteresisHoldsRightUp(t *testing.T) {
	sm := NewStateMachine(DefaultConfig())
	sig := SignalBundle{}
	sm.Update(PatternRightUp, false, sig, "2026-01-05", []string{"S5"})
	// 无 S6 有效破位的回踩，迟滞带压住，不切 L-
	d := sm.Update(PatternLeftDown, false, sig, "2026-01-06", []string{"S8"})
	if d.Accepted {
		t.Fatal("迟滞带内不应接受 L-")
	}
	if d.Pattern != PatternRightUp {
		t.Fatalf("应保持 R+，实际 %s", d.Pattern)
	}
	if d.State != StateWeakening {
		t.Fatalf("应进入 weakening，实际 %s", d.State)
	}
	if !contains(d.Warnings, "HYSTERESIS_HOLD") {
		t.Fatalf("缺少 HYSTERESIS_HOLD: %v", d.Warnings)
	}
}

func TestHysteresisReleasesAfterHoldLimit(t *testing.T) {
	sm := NewStateMachine(DefaultConfig())
	sig := SignalBundle{}
	sm.Update(PatternRightUp, false, sig, "2026-01-05", []string{"S5"})

	// 连续压制：第 2、3 个交易日仍 hold，第 4 个交易日到达上限后强制接受
	sm.Update(PatternLeftDown, false, sig, "2026-01-06", []string{"S8"})
	sm.Update(PatternLeftDown, false, sig, "2026-01-07", []string{"S8"})
	d := sm.Update(PatternLeftDown, false, sig, "2026-01-08", []string{"S8"})

	if !d.Accepted || d.Pattern != PatternLeftDown {
		t.Fatalf("压制到上限后应接受 L-，实际 accepted=%v pattern=%s", d.Accepted, d.Pattern)
	}
	if !contains(d.Warnings, "HOLD_EXPIRED") {
		t.Fatalf("缺少 HOLD_EXPIRED: %v", d.Warnings)
	}
	if d.Days != 1 || d.Since != "2026-01-08" {
		t.Fatalf("强制接受应重新起算，实际 days=%d since=%s", d.Days, d.Since)
	}
}

func TestHoldLimitPreventsWeakeningStickiness(t *testing.T) {
	sm := NewStateMachine(DefaultConfig())
	sig := SignalBundle{}
	sm.Update(PatternRightUp, false, sig, "2026-01-05", []string{"S5"})
	// 连续 10 天反向也不应永远卡在 weakening
	days := []string{"2026-01-06", "2026-01-07", "2026-01-08", "2026-01-09", "2026-01-12"}
	var last Decision
	for _, day := range days {
		last = sm.Update(PatternLeftDown, false, sig, day, []string{"S8"})
	}
	if last.State == StateWeakening {
		t.Fatal("压制超过上限后不应继续 weakening")
	}
}

func TestMinDurationHold(t *testing.T) {
	sm := NewStateMachine(DefaultConfig())
	sig := SignalBundle{}
	sm.Update(PatternLeftDown, false, sig, "2026-01-05", []string{"S8"})
	// 第 2 天切 R+，但 L- 只有 1 天，未满 min_duration=2，先压住
	d := sm.Update(PatternRightUp, false, sig, "2026-01-06", []string{"S5"})
	if d.Accepted {
		t.Fatal("未满最短持续期不应接受 R+")
	}
	if !contains(d.Warnings, "MIN_DURATION_HOLD") {
		t.Fatalf("缺少 MIN_DURATION_HOLD: %v", d.Warnings)
	}
}

func TestInterruptResetsAfterEvent(t *testing.T) {
	sm := NewStateMachine(DefaultConfig())
	sig := SignalBundle{}
	sm.Update(PatternLeftUp, false, sig, "2026-01-05", []string{"S8"})
	sm.Update(PatternLeftUp, false, sig, "2026-01-06", []string{"S8"})
	sm.Interrupt("2026-01-07") // E 事件日

	d := sm.Update(PatternLeftUp, false, sig, "2026-01-08", []string{"S8"})
	if !d.Accepted {
		t.Fatal("事件后应恢复形态判定")
	}
	if d.Days != 1 || sm.State().Streak != 1 {
		t.Fatalf("事件后应重新起算，实际 days=%d streak=%d", d.Days, sm.State().Streak)
	}
	if !contains(d.Warnings, "RESUMED_AFTER_EVENT") {
		t.Fatalf("缺少 RESUMED_AFTER_EVENT: %v", d.Warnings)
	}
}

func TestSnapshotRestoreKeepsCounters(t *testing.T) {
	cfg := DefaultConfig()
	sig := SignalBundle{}
	first := NewStateMachine(cfg)
	first.Update(PatternLeftUp, false, sig, "2026-01-05", []string{"S8"})
	first.Update(PatternLeftUp, false, sig, "2026-01-06", []string{"S8"})

	restored := NewStateMachine(cfg)
	restored.Restore(first.Snapshot())

	want := first.Update(PatternLeftUp, false, sig, "2026-01-07", []string{"S8"})
	got := restored.Update(PatternLeftUp, false, sig, "2026-01-07", []string{"S8"})
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("恢复后推进结果应一致\nwant=%+v\ngot =%+v", want, got)
	}
}
