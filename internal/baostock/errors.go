package baostock

import (
	"errors"
	"fmt"
)

// Error 是带错误码的业务错误，错误码与 Python 版 BSERR_* 常量一致。
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Code == "" {
		return e.Msg
	}
	return fmt.Sprintf("[%s] %s", e.Code, e.Msg)
}

// NewError 构造带错误码的错误。
func NewError(code, msg string) *Error { return &Error{Code: code, Msg: msg} }

// ErrorCode 返回错误码；非 *Error 类型返回空串。
func ErrorCode(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// IsErrorCode 判断错误是否携带指定错误码。
func IsErrorCode(err error, code string) bool {
	return ErrorCode(err) == code
}

// AsError 把任意 error 转成 *Error，非业务错误归入未知错误。
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return NewError(ErrCodeUnknown, err.Error())
}
