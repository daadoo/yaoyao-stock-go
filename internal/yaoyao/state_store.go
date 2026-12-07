// 状态机快照持久化：<dir>/<code>.state.json。
//
// 单日 CLI 每次都是新进程，没有落盘时 Days/Streak 永远从 1 开始，
// 确认制（L 类需连续 3 日）和最短持续期在定时任务里等于失效。
package yaoyao

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// StateStore 按股票代码读写状态机快照。
type StateStore struct {
	Dir string
}

// NewStateStore 创建快照存储；dir 为空时所有操作退化为空操作。
func NewStateStore(dir string) *StateStore {
	return &StateStore{Dir: dir}
}

const stateFileVersion = 1

type stateFile struct {
	Version    int          `json:"version"`
	Code       string       `json:"code"`
	ParamsHash string       `json:"params_hash"`
	UpdatedAt  string       `json:"updated_at"`
	State      MachineState `json:"state"`
}

// PathFor 返回某代码的快照路径。
func (s *StateStore) PathFor(code string) string {
	return filepath.Join(s.Dir, code+".state.json")
}

// Load 读取快照。文件不存在返回零值状态且 err == nil，表示「从零开始」。
func (s *StateStore) Load(code string) (MachineState, error) {
	if s == nil || s.Dir == "" {
		return MachineState{}, nil
	}
	path := s.PathFor(code)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return MachineState{}, nil
	}
	if err != nil {
		return MachineState{}, fmt.Errorf("读取状态快照 %s: %w", path, err)
	}
	var f stateFile
	if err := json.Unmarshal(data, &f); err != nil {
		return MachineState{}, fmt.Errorf("解析状态快照 %s: %w", path, err)
	}
	if f.Version != stateFileVersion {
		return MachineState{}, fmt.Errorf("状态快照 %s 版本 %d 不兼容（期望 %d）", path, f.Version, stateFileVersion)
	}
	return f.State, nil
}

// Save 原子写快照：先写临时文件再 rename，避免进程中断留下半截 JSON。
func (s *StateStore) Save(code string, st MachineState, paramsHash string) error {
	if s == nil || s.Dir == "" {
		return nil
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return fmt.Errorf("创建状态目录 %s: %w", s.Dir, err)
	}
	payload, err := json.MarshalIndent(stateFile{
		Version:    stateFileVersion,
		Code:       code,
		ParamsHash: paramsHash,
		UpdatedAt:  time.Now().Format(time.RFC3339),
		State:      st,
	}, "", "  ")
	if err != nil {
		return err
	}
	path := s.PathFor(code)
	tmp, err := os.CreateTemp(s.Dir, code+".state-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(append(payload, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("写入临时文件 %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件 %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("提交状态快照 %s: %w", path, err)
	}
	return nil
}
