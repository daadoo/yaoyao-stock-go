// 日志：控制台 + 按大小滚动文件，格式对齐 Python 版。
// 对应 Python 版 utils.py 中的 get_logger / resolve_log_dir。
package yaoyao

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 日志级别。
const (
	LevelDebug = iota
	LevelInfo
	LevelWarning
	LevelError
)

var levelNames = map[int]string{
	LevelDebug:   "DEBUG",
	LevelInfo:    "INFO",
	LevelWarning: "WARNING",
	LevelError:   "ERROR",
}

// ParseLevel 解析日志级别名；非法值回退 INFO。
func ParseLevel(name string) int {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "DEBUG":
		return LevelDebug
	case "WARNING":
		return LevelWarning
	case "ERROR":
		return LevelError
	}
	return LevelInfo
}

const (
	defaultLogDir    = "logs"
	logFileName      = "yaoyao.log"
	logMaxBytes      = 5_000_000
	logBackupCount   = 5
	logTimestampForm = "2006-01-02 15:04:05,000"
)

// ResolveLogDir 返回日志目录绝对路径（支持环境变量 YAOYAO_LOG_DIR）。
func ResolveLogDir(dir string) string {
	if strings.TrimSpace(dir) == "" {
		if env := os.Getenv("YAOYAO_LOG_DIR"); env != "" {
			dir = env
		} else {
			dir = defaultLogDir
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return dir
	}
	return abs
}

// Logger 是项目统一日志器。
type Logger struct {
	mu        sync.Mutex
	level     int
	path      string
	file      *os.File
	consoleOK bool
}

// NewLogger 创建日志器：默认写入 <cwd>/logs/yaoyao.log，单文件 5MB、保留 5 个备份。
// 目录不可写时降级为仅控制台，返回的第二个值仍为期望路径。
func NewLogger(level int, logDir string) *Logger {
	l := &Logger{level: level, consoleOK: true}
	targetDir := ResolveLogDir(logDir)
	l.path = filepath.Join(targetDir, logFileName)
	if err := os.MkdirAll(targetDir, 0o755); err == nil {
		if f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			l.file = f
		}
	}
	if l.file == nil {
		fmt.Fprintf(os.Stderr, "%s [WARNING] yaoyao: 日志目录不可写，仅输出到控制台: %s\n", time.Now().Format(logTimestampForm), targetDir)
	}
	return l
}

// Close 关闭日志文件。
func (l *Logger) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	err := l.file.Close()
	l.file = nil
	return err
}

// Path 返回日志文件路径。
func (l *Logger) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

func (l *Logger) logf(level int, format string, args ...any) {
	if l == nil || level < l.level {
		return
	}
	msg := fmt.Sprintf(format, args...)
	line := fmt.Sprintf("%s [%s] yaoyao: %s", time.Now().Format(logTimestampForm), levelNames[level], msg)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.consoleOK {
		fmt.Fprintln(os.Stdout, line)
	}
	if l.file != nil {
		if info, err := l.file.Stat(); err == nil && info.Size() >= logMaxBytes {
			l.rotate()
		}
		_, _ = l.file.WriteString(line + "\n")
	}
}

func (l *Logger) rotate() {
	_ = l.file.Close()
	for i := logBackupCount - 1; i >= 1; i-- {
		old := fmt.Sprintf("%s.%d", l.path, i)
		newName := fmt.Sprintf("%s.%d", l.path, i+1)
		_ = os.Rename(old, newName)
	}
	_ = os.Rename(l.path, l.path+".1")
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		l.file = f
	} else {
		l.file = nil
	}
}

// Debugf 输出 DEBUG 日志。
func (l *Logger) Debugf(format string, args ...any) { l.logf(LevelDebug, format, args...) }

// Infof 输出 INFO 日志。
func (l *Logger) Infof(format string, args ...any) { l.logf(LevelInfo, format, args...) }

// Warnf 输出 WARNING 日志。
func (l *Logger) Warnf(format string, args ...any) { l.logf(LevelWarning, format, args...) }

// Errorf 输出 ERROR 日志。
func (l *Logger) Errorf(format string, args ...any) { l.logf(LevelError, format, args...) }
