// 状态机快照持久化测试。
package yaoyao

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStateStoreMissingFileIsFresh(t *testing.T) {
	store := NewStateStore(t.TempDir())
	st, err := store.Load("600000")
	if err != nil {
		t.Fatalf("文件不存在不应报错: %v", err)
	}
	if st.Pattern != "" || st.Days != 0 {
		t.Fatalf("应返回零值状态，实际 %+v", st)
	}
}

func TestStateStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := NewStateStore(dir)
	want := MachineState{
		Pattern: PatternLeftUp, State: StateConfirmed, Since: "2026-11-24",
		Days: 3, Streak: 3, LastDate: "2026-11-26", HoldDays: 0,
	}
	if err := store.Save("002246", want, "3a636a1c"); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	got, err := store.Load("002246")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if got != want {
		t.Fatalf("往返不一致\nwant=%+v\ngot =%+v", want, got)
	}
	if _, err := os.Stat(filepath.Join(dir, "002246.state.json")); err != nil {
		t.Fatalf("快照文件应存在: %v", err)
	}
}

func TestStateStoreCreatesNestedDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	store := NewStateStore(dir)
	if err := store.Save("600000", MachineState{Pattern: PatternTransition}, ""); err != nil {
		t.Fatalf("应自动创建多级目录: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "600000.state.json")); err != nil {
		t.Fatalf("快照文件应存在: %v", err)
	}
}

func TestStateStoreRejectsVersionMismatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "600000.state.json")
	payload := `{"version":99,"code":"600000","state":{"pattern":"T"}}`
	if err := os.WriteFile(path, []byte(payload), 0o644); err != nil {
		t.Fatalf("准备文件失败: %v", err)
	}
	if _, err := NewStateStore(dir).Load("600000"); err == nil {
		t.Fatal("版本不兼容应报错")
	}
}

func TestStateStoreCorruptedFileReportsError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "600000.state.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("准备文件失败: %v", err)
	}
	if _, err := NewStateStore(dir).Load("600000"); err == nil {
		t.Fatal("损坏的快照应报错，而不是静默当成新状态")
	}
}

func TestStateStoreEmptyDirIsNoop(t *testing.T) {
	store := NewStateStore("")
	if err := store.Save("600000", MachineState{Pattern: PatternTransition}, ""); err != nil {
		t.Fatalf("空目录应静默跳过: %v", err)
	}
	if st, err := store.Load("600000"); err != nil || st.Pattern != "" {
		t.Fatalf("空目录读取应返回零值: %v %+v", err, st)
	}
}

func TestStateStoreNoTempLeftover(t *testing.T) {
	dir := t.TempDir()
	store := NewStateStore(dir)
	for i := 0; i < 3; i++ {
		if err := store.Save("600000", MachineState{Pattern: PatternTransition, Days: i}, ""); err != nil {
			t.Fatalf("第 %d 次保存失败: %v", i, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取目录失败: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("只应留下最终快照，实际 %d 个文件", len(entries))
	}
}
