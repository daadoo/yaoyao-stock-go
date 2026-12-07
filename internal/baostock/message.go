package baostock

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"hash/crc32"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// response 是一条已完成解码的服务端消息。
type response struct {
	msgType string
	bodyLen int
	parts   []string
}

// buildRequest 按默认版本号组装请求，见 buildRequestWithVersion。
func buildRequest(msgType, body string) []byte {
	return buildRequestWithVersion(ClientVersion, msgType, body)
}

// buildRequestWithVersion 按 Python 版 send_msg 的格式组装请求：
// 消息头(21 字节) + 消息体 + \x01 + CRC32 + \n。
//
// 消息体长度按字符数计（Python 用 len(str)），而不是字节数。
func buildRequestWithVersion(version, msgType, body string) []byte {
	header := version + messageSplit + msgType + messageSplit + zeroPad(utf8.RuneCountInString(body), MessageHeaderBodyLength)
	headBody := header + body
	check := crc32.ChecksumIEEE([]byte(headBody))
	return []byte(headBody + messageSplit + strconv.FormatUint(uint64(check), 10) + delimiter)
}

// parseRequest 仅用于测试与调试：校验请求的头部长度与 CRC32。
func parseRequest(raw []byte) (msgType, body string, check uint32, err error) {
	line := strings.TrimSuffix(string(raw), delimiter)
	if len(line) < MessageHeaderLength {
		return "", "", 0, NewError(ErrCodeMessageFormat, "请求长度不足")
	}
	// 消息头固定 21 字节：版本号 \x01 消息类型 \x01 10 位长度，其后紧跟消息体。
	head := line[:MessageHeaderLength]
	headParts := strings.Split(head, messageSplit)
	if len(headParts) != 3 {
		return "", "", 0, NewError(ErrCodeMessageFormat, "消息头字段不足")
	}
	if headParts[0] != ClientVersion {
		return "", "", 0, NewError(ErrCodeMessageFormat, "客户端版本号不匹配")
	}
	msgType = headParts[1]
	lengthStr := headParts[2]
	if len(lengthStr) != MessageHeaderBodyLength || !isDigits(lengthStr) {
		return "", "", 0, NewError(ErrCodeMessageFormat, "消息体长度字段不正确："+lengthStr)
	}

	// 消息体本身允许包含 \x01（Python 版就是按字段拼接），因此从右往左取 CRC。
	rest := line[MessageHeaderLength:]
	idx := strings.LastIndex(rest, messageSplit)
	if idx < 0 {
		return "", "", 0, NewError(ErrCodeMessageFormat, "缺少 CRC32 分隔符")
	}
	body = rest[:idx]
	crcStr := rest[idx+1:]
	if !isDigits(crcStr) {
		return "", "", 0, NewError(ErrCodeMessageFormat, "CRC32 不是数字："+crcStr)
	}
	check = crc32.ChecksumIEEE([]byte(head + body))
	if crcStr != strconv.FormatUint(uint64(check), 10) {
		return "", "", 0, NewError(ErrCodeMessageFormat, "CRC32 校验失败")
	}
	return msgType, body, check, nil
}

// parseResponse 解析服务端响应：按消息头取类型与长度，压缩类型先解压，再去掉尾巴。
func parseResponse(raw []byte) (*response, error) {
	if len(raw) < MessageHeaderLength {
		return nil, NewError(ErrCodeParseData, "响应长度不足 "+strconv.Itoa(len(raw))+" 字节")
	}
	head := string(raw[:MessageHeaderLength])
	headParts := strings.Split(head, messageSplit)
	if len(headParts) < 3 {
		return nil, NewError(ErrCodeParseData, "响应消息头格式不正确")
	}
	msgType := headParts[1]
	bodyLen, err := strconv.Atoi(strings.TrimSpace(headParts[2]))
	if err != nil {
		return nil, NewError(ErrCodeParseData, "响应消息体长度不是数字："+headParts[2])
	}

	body := raw[MessageHeaderLength:]
	if compressedMessageTypes[msgType] {
		if bodyLen <= 0 || MessageHeaderLength+bodyLen > len(raw) {
			return nil, NewError(ErrCodeUnzipFail, fmt.Sprintf("压缩消息体长度异常：header=%d, actual=%d", bodyLen, len(raw)-MessageHeaderLength))
		}
		payload := raw[MessageHeaderLength : MessageHeaderLength+bodyLen]
		zr, zerr := zlib.NewReader(bytes.NewReader(payload))
		if zerr != nil {
			return nil, NewError(ErrCodeUnzipFail, "zlib 解压失败："+zerr.Error())
		}
		decoded, rerr := io.ReadAll(zr)
		closeErr := zr.Close()
		if rerr != nil {
			return nil, NewError(ErrCodeUnzipFail, "zlib 解压读取失败："+rerr.Error())
		}
		if closeErr != nil {
			return nil, NewError(ErrCodeUnzipFail, "zlib 解压关闭失败："+closeErr.Error())
		}
		body = decoded
	}

	text := cleanBody(body)
	parts := strings.Split(text, messageSplit)
	if len(parts) < 2 {
		return nil, NewError(ErrCodeParseData, "响应消息体字段不足")
	}
	return &response{msgType: msgType, bodyLen: bodyLen, parts: parts}, nil
}

// cleanBody 去掉结尾的 CDATA 标记、换行和多余分隔符。
func cleanBody(body []byte) string {
	s := string(body)
	s = strings.TrimRight(s, "\r\n")
	if strings.HasSuffix(s, cdataMarker) {
		s = strings.TrimSuffix(s, cdataMarker)
	}
	s = strings.TrimSuffix(s, messageSplit)
	return s
}

// zeroPad 在左侧补零到指定宽度。
func zeroPad(n, width int) string {
	s := strconv.Itoa(n)
	if len(s) >= width {
		return s
	}
	return strings.Repeat("0", width-len(s)) + s
}
