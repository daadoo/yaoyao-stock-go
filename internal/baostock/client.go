package baostock

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config 是客户端配置。
type Config struct {
	// Server 为服务器域名，默认 public-api.baostock.com。
	Server string
	// Port 为服务端口，默认 10030。
	Port int
	// Version 为客户端版本号，默认 00.9.40。
	Version string
	// UserID 与 Password 为登录账号，默认 anonymous/123456。
	UserID   string
	Password string
	// APIKey 为可选 VIP API Key（bs- 前缀，33 位）。
	APIKey string
	// Timeout 为单次请求的连接、写入与读取总超时，默认 15 秒。
	Timeout time.Duration
}

// DefaultConfig 返回默认配置，与 Python 版默认值一致。
func DefaultConfig() Config {
	return Config{
		Server:   DefaultServer,
		Port:     DefaultPort,
		Version:  ClientVersion,
		UserID:   DefaultUserID,
		Password: DefaultPassword,
		Timeout:  15 * time.Second,
	}
}

// Option 用于修改配置。
type Option func(*Config)

// WithServer 设置服务器域名。
func WithServer(server string) Option {
	return func(c *Config) {
		if server != "" {
			c.Server = server
		}
	}
}

// WithAddress 设置 host:port 形式的服务器地址。
func WithAddress(addr string) Option {
	return func(c *Config) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			c.Server = addr
			return
		}
		c.Server = host
		if p, perr := strconv.Atoi(port); perr == nil {
			c.Port = p
		}
	}
}

// WithPort 设置端口。
func WithPort(port int) Option {
	return func(c *Config) {
		if port > 0 {
			c.Port = port
		}
	}
}

// WithTimeout 设置单次请求超时。
func WithTimeout(d time.Duration) Option {
	return func(c *Config) {
		if d > 0 {
			c.Timeout = d
		}
	}
}

// WithUserID 设置登录账号。
func WithUserID(userID string) Option {
	return func(c *Config) { c.UserID = userID }
}

// WithPassword 设置登录密码。
func WithPassword(password string) Option {
	return func(c *Config) { c.Password = password }
}

// WithAPIKey 设置 VIP API Key。
func WithAPIKey(key string) Option {
	return func(c *Config) { c.APIKey = key }
}

// WithVersion 设置客户端版本号（仅在服务端升级版本校验时使用）。
func WithVersion(version string) Option {
	return func(c *Config) {
		if version != "" {
			c.Version = version
		}
	}
}

// NewConfig 基于默认配置应用全部 Option。
func NewConfig(opts ...Option) Config {
	cfg := DefaultConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.Server == "" {
		cfg.Server = DefaultServer
	}
	if cfg.Port <= 0 {
		cfg.Port = DefaultPort
	}
	if cfg.Version == "" {
		cfg.Version = ClientVersion
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	return cfg
}

// Client 是一个有状态的 baostock 会话。
//
// 服务端以 socket 会话维护登录态，因此 Client 对同一条连接串行发送请求；
// 多个标的并发查询请各自创建 Client，或使用高级封装的 Provider。
type Client struct {
	cfg Config

	mu       sync.Mutex
	conn     net.Conn
	loggedIn bool
	userID   string
}

// NewClient 创建客户端，此时尚未建立连接。
func NewClient(opts ...Option) *Client {
	return &Client{cfg: NewConfig(opts...)}
}

// Config 返回客户端配置副本。
func (c *Client) Config() Config { return c.cfg }

// IsLoggedIn 返回当前是否已登录。
func (c *Client) IsLoggedIn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loggedIn
}

// UserID 返回当前登录账号。
func (c *Client) UserID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.userID
}

// SetAPIKey 设置 API Key（对齐 Python 的 set_API_key）。
func (c *Client) SetAPIKey(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg.APIKey = key
}

// Login 连接服务器并登录。重复调用会先关闭旧连接。
func (c *Client) Login(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	user := c.cfg.UserID
	if user == "" {
		return NewError(ErrCodeUserNameEmpty, "用户ID不能为空。")
	}
	password := c.cfg.Password
	if password == "" {
		return NewError(ErrCodePasswordEmpty, "密码不能为空。")
	}

	apiKey := strings.TrimSpace(c.cfg.APIKey)
	if apiKey != "" && !validAPIKey(apiKey) {
		return NewError(ErrCodeAPIKeyFormat, "APIKey格式不正确.")
	}

	if err := c.connectLocked(ctx, apiKey); err != nil {
		return err
	}

	options := "0"
	if apiKey != "" {
		options = apiKey
	}
	body := strings.Join([]string{"login", user, password, options}, messageSplit)
	resp, err := c.roundTripLocked(ctx, MsgLoginRequest, body)
	if err != nil {
		c.closeLocked()
		return err
	}
	result, err := newResult(resp)
	if err != nil {
		c.closeLocked()
		return err
	}
	if !result.OK() {
		c.closeLocked()
		return result.AsError()
	}
	c.loggedIn = true
	c.userID = user
	if strings.TrimSpace(result.UserID) != "" {
		c.userID = result.UserID
	}
	return nil
}

// Logout 发送登出消息并关闭连接；未登录时也返回成功。
func (c *Client) Logout(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.conn == nil || !c.loggedIn {
		c.closeLocked()
		return nil
	}
	now := time.Now().Format("20060102150405")
	body := strings.Join([]string{"logout", c.userID, now}, messageSplit)
	resp, err := c.roundTripLocked(ctx, MsgLogoutRequest, body)
	c.closeLocked()
	if err != nil {
		return err
	}
	result, perr := newResult(resp)
	if perr != nil {
		return perr
	}
	if !result.OK() {
		return result.AsError()
	}
	return nil
}

// Close 关闭底层连接，不发送登出消息。
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closeLocked()
}

func (c *Client) connectLocked(ctx context.Context, apiKey string) error {
	c.closeLocked()

	server := c.cfg.Server
	if apiKey != "" && strings.HasPrefix(apiKey, "bs-") {
		server = VIPServer
	}
	addr := net.JoinHostPort(server, strconv.Itoa(c.cfg.Port))
	dialer := &net.Dialer{Timeout: c.cfg.Timeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			return NewError(ErrCodeConnectTimeout, "服务器连接超时："+err.Error())
		}
		return NewError(ErrCodeConnectFail, "服务器连接失败："+err.Error())
	}
	c.conn = conn
	return nil
}

func (c *Client) closeLocked() error {
	c.loggedIn = false
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err
}

// do 发送一个需要登录的业务请求，并把错误统一转换为 *Error。
// 网络类失败会关闭连接，登录态置为未登录，避免后续请求复用坏连接。
func (c *Client) do(ctx context.Context, msgType, body string) (*Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.loggedIn || c.conn == nil {
		return nil, NewError(ErrCodeNoLogin, "you don't login.")
	}
	resp, err := c.roundTripLocked(ctx, msgType, body)
	if err != nil {
		if isNetworkFailure(err) {
			c.closeLocked()
		}
		return nil, err
	}
	return newResult(resp)
}

func (c *Client) roundTripLocked(ctx context.Context, msgType, body string) (*response, error) {
	if c.conn == nil {
		return nil, NewError(ErrCodeConnectFail, "网络连接不存在")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	deadline := time.Now().Add(c.cfg.Timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}

	if err := c.conn.SetWriteDeadline(deadline); err != nil {
		return nil, NewError(ErrCodeSocket, "设置写超时失败："+err.Error())
	}
	request := buildRequestWithVersion(c.cfg.Version, msgType, body)
	if _, err := c.conn.Write(request); err != nil {
		return nil, wrapNetworkErr(err, ErrCodeSendFail, "网络发送失败")
	}
	if err := c.conn.SetReadDeadline(deadline); err != nil {
		return nil, NewError(ErrCodeSocket, "设置读超时失败："+err.Error())
	}

	buf := make([]byte, 0, 8192)
	chunk := make([]byte, 8192)
	suffix := []byte(cdataSuffix)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := c.conn.Read(chunk)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(buf) > 0 {
					break
				}
				return nil, NewError(ErrCodeConnectionClose, "网络接收时连接断开")
			}
			return nil, wrapNetworkErr(err, ErrCodeRecvFail, "网络接收错误")
		}
		if len(buf) >= len(suffix) && bytes.HasSuffix(buf, suffix) {
			break
		}
		if len(buf) > maxResponseBytes {
			return nil, NewError(ErrCodeUnknown, "响应报文超过 64MB 上限")
		}
	}
	// 整段响应读完后延长一次截止时间，避免解析被上一次剩余时间挤掉。
	_ = c.conn.SetReadDeadline(time.Now().Add(c.cfg.Timeout))
	return parseResponse(buf)
}

// wrapNetworkErr 把底层网络错误转换为带 BSERR_* 错误码的 *Error。
func wrapNetworkErr(err error, code, prefix string) *Error {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		if code == ErrCodeSendFail {
			return NewError(ErrCodeSendTimeout, prefix+"：接收超时 "+err.Error())
		}
		return NewError(ErrCodeRecvTimeout, "网络接收超时："+err.Error())
	}
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return NewError(ErrCodeConnectionClose, prefix+"：连接断开 "+err.Error())
	}
	return NewError(code, prefix+"："+err.Error())
}

func isNetworkFailure(err error) bool {
	var e *Error
	if !errors.As(err, &e) {
		return true
	}
	return strings.HasPrefix(e.Code, "10002")
}

const apiKeyAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// validAPIKey 复刻 Python 版 valid_API_key：33 位、bs- 前缀、Base62 字符集与 1 位校验和。
func validAPIKey(key string) bool {
	if len(key) != 33 || !strings.HasPrefix(key, "bs-") {
		return false
	}
	roleCode := key[3:5]
	payload := key[5:32]
	checksum := key[32]
	body := roleCode + payload + string(checksum)
	for _, ch := range body {
		if !strings.ContainsRune(apiKeyAlphabet, ch) {
			return false
		}
	}
	return checksum == apiKeyChecksum(roleCode, payload)
}

func apiKeyChecksum(roleCode, payload string) byte {
	total := 0
	for _, ch := range roleCode + payload {
		total += strings.IndexRune(apiKeyAlphabet, ch)
	}
	return apiKeyAlphabet[total%len(apiKeyAlphabet)]
}

// String 返回便于日志输出的客户端描述。
func (c *Client) String() string {
	return fmt.Sprintf("baostock client %s -> %s:%d", c.cfg.Version, c.cfg.Server, c.cfg.Port)
}
