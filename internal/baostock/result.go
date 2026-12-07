package baostock

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Result 是一次查询结果，字段含义对齐 Python 版的 ResultData。
//
// 业务错误（例如无效证券代码）不会作为 error 返回，而是记录在 ErrorCode/ErrorMsg，
// 可通过 OK()、AsError() 判断；网络与协议错误才通过 error 返回。
type Result struct {
	// ErrorCode 为服务端错误码，"0" 表示成功。
	ErrorCode string
	// ErrorMsg 为服务端错误描述。
	ErrorMsg string
	// Method 为服务端回显的方法名。
	Method string
	// UserID 为服务端回显的登录账号。
	UserID string
	// PageNum 为当前页码，从 1 开始。
	PageNum int
	// PageSize 为当前页容量。
	PageSize int
	// MsgType 为响应消息类型。
	MsgType string
	// Fields 为数据列名，按服务端返回顺序排列。
	Fields []string
	// Extra 保存方法相关的附加回显字段（代码、日期、字段串等）。
	Extra []string

	rows     [][]string
	cur      int
	nextPage func(page int) (*Result, error)
	err      error
}

// newResult 把已解码的响应转换为 Result。
func newResult(resp *response) (*Result, error) {
	if resp == nil || len(resp.parts) < 2 {
		return nil, NewError(ErrCodeParseData, "响应消息体字段不足")
	}
	parts := resp.parts
	r := &Result{
		MsgType:   resp.msgType,
		ErrorCode: parts[0],
		ErrorMsg:  parts[1],
	}
	if len(parts) > 2 {
		r.Method = parts[2]
	}
	if len(parts) > 3 {
		r.UserID = parts[3]
	}
	if len(parts) > 4 {
		r.PageNum, _ = strconv.Atoi(strings.TrimSpace(parts[4]))
	}
	if len(parts) > 5 {
		r.PageSize, _ = strconv.Atoi(strings.TrimSpace(parts[5]))
	}

	if r.ErrorCode != ErrCodeSuccess {
		if len(parts) > 2 {
			r.Extra = append([]string(nil), parts[2:]...)
		}
		return r, nil
	}

	if len(parts) > 6 {
		rows, err := parseRecord(parts[6])
		if err != nil {
			return nil, NewError(ErrCodeParseData, "解析行情数据失败："+err.Error())
		}
		r.rows = rows
	}
	if len(parts) > 7 {
		r.Extra = append([]string(nil), parts[7:]...)
	}
	return r, nil
}

// parseRecord 解析 {"record": [...]} 结构；空串视为无数据。
func parseRecord(text string) ([][]string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	var doc struct {
		Record [][]json.RawMessage `json:"record"`
	}
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(doc.Record))
	for _, record := range doc.Record {
		row := make([]string, len(record))
		for i, cell := range record {
			row[i] = decodeCell(cell)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// decodeCell 兼容字符串、数字与 null 三种取值。
func decodeCell(raw json.RawMessage) string {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return ""
	}
	if text[0] == '"' {
		var v string
		if err := json.Unmarshal(raw, &v); err == nil {
			return v
		}
		return strings.Trim(text, `"`)
	}
	return text
}

// OK 表示服务端返回成功。
func (r *Result) OK() bool { return r != nil && r.ErrorCode == ErrCodeSuccess }

// AsError 把业务错误转换为 *Error；成功时返回 nil。
func (r *Result) AsError() *Error {
	if r == nil {
		return NewError(ErrCodeUnknown, "结果为空")
	}
	if r.OK() {
		return nil
	}
	return NewError(r.ErrorCode, r.ErrorMsg)
}

// Err 返回本次查询或翻页过程中产生的错误。
func (r *Result) Err() error {
	if r == nil {
		return NewError(ErrCodeUnknown, "结果为空")
	}
	if r.err != nil {
		return r.err
	}
	return r.AsError()
}

// Next 判断当前页是否还有未读记录；当前页读完后按 Python 版规则自动请求下一页。
//
// 只有当前页记录数等于页容量时才继续翻页，小于页容量即认为已到末页。
func (r *Result) Next() bool {
	if r == nil || r.err != nil || !r.OK() {
		return false
	}
	if r.cur < len(r.rows) {
		return true
	}
	if len(r.rows) == 0 || r.PageSize <= 0 || len(r.rows) < r.PageSize || r.nextPage == nil {
		return false
	}
	next, err := r.nextPage(r.PageNum + 1)
	if err != nil {
		r.err = err
		return false
	}
	if next == nil || !next.OK() || len(next.rows) == 0 {
		if next != nil && !next.OK() {
			r.err = next.AsError()
		}
		return false
	}
	r.rows = next.rows
	r.Fields = next.Fields
	r.PageNum = next.PageNum
	r.PageSize = next.PageSize
	r.cur = 0
	return true
}

// GetRowData 返回当前行并向后移动游标；无数据时返回 nil。
func (r *Result) GetRowData() []string {
	if r == nil || r.cur >= len(r.rows) {
		return nil
	}
	row := r.rows[r.cur]
	r.cur++
	return row
}

// GetAll 拉取全部分页数据，不改变当前游标。
func (r *Result) GetAll() ([][]string, error) {
	if r == nil {
		return nil, NewError(ErrCodeUnknown, "结果为空")
	}
	c := *r
	c.cur = 0
	var out [][]string
	for c.Next() {
		row := c.GetRowData()
		out = append(out, append([]string(nil), row...))
	}
	if c.err != nil {
		return nil, c.err
	}
	if !r.OK() {
		return nil, r.AsError()
	}
	return out, nil
}

// Rows 返回当前页已加载的记录（只读副本）。
func (r *Result) Rows() [][]string {
	if r == nil {
		return nil
	}
	out := make([][]string, 0, len(r.rows))
	for _, row := range r.rows {
		out = append(out, append([]string(nil), row...))
	}
	return out
}

// FieldIndex 返回列名下标，不存在时返回 -1。
func (r *Result) FieldIndex(name string) int {
	if r == nil {
		return -1
	}
	for i, field := range r.Fields {
		if field == name {
			return i
		}
	}
	return -1
}

// RowMap 把一行记录按列名映射为 map，便于按字段取值。
func (r *Result) RowMap(row []string) map[string]string {
	out := make(map[string]string, len(r.Fields))
	for i, field := range r.Fields {
		if i < len(row) {
			out[field] = row[i]
		}
	}
	return out
}
