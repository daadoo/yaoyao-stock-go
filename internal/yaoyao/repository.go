// 结果持久化抽象（README 1.6 / 8），对应 Python 版 repository.py。
// 本期内置内存与 JSONL 文件实现；MySQL 落库实现同一接口即可接入。
package yaoyao

import (
	"os"
)

// ResultRepository 是结果存储协议。
type ResultRepository interface {
	Save(result PatternResult) error
}

// InMemoryRepository 内存存储。
type InMemoryRepository struct {
	Records []PatternResult
}

// Save 追加一条结果。
func (r *InMemoryRepository) Save(result PatternResult) error {
	r.Records = append(r.Records, result)
	return nil
}

// JSONLRepository 追加写 JSONL，每行一条判定结果。
type JSONLRepository struct {
	Path string
}

// NewJSONLRepository 创建 JSONL 存储。
func NewJSONLRepository(path string) *JSONLRepository {
	return &JSONLRepository{Path: path}
}

// Save 序列化并追加一行。
//
// 用 ToJSONBytes 而不是 Marshal(ToMap())：后者会按键名排序，
// 与 README 约定、Python 版输出的字段序不一致。
func (r *JSONLRepository) Save(result PatternResult) error {
	payload, err := result.ToJSONBytes()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(r.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(payload, '\n'))
	return err
}
