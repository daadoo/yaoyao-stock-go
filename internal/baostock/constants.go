package baostock

// 服务器与协议常量（对齐 baostock/common/contants.py）。
const (
	// ClientVersion 是客户端版本号，服务端会校验。
	ClientVersion = "00.9.40"
	// DefaultServer 是普通用户服务器。
	DefaultServer = "public-api.baostock.com"
	// VIPServer 是携带 API Key 时使用的服务器。
	VIPServer = "vip-api.baostock.com"
	// DefaultPort 是服务端口。
	DefaultPort = 10030
	// DefaultUserID 是免注册账号。
	DefaultUserID = "anonymous"
	// DefaultPassword 是免注册账号的密码。
	DefaultPassword = "123456"
	// DefaultStartDate 是查询接口的默认起始日期。
	DefaultStartDate = "2015-01-01"
	// StockCodeLength 是证券代码长度，形如 sh.600000。
	StockCodeLength = 9
	// DefaultPerPageCount 是默认每页条数。
	DefaultPerPageCount = 2000
	// AttributeSplit 是字段列表分隔符。
	AttributeSplit = ","
	// MessageHeaderLength 是消息头固定长度。
	MessageHeaderLength = 21
	// MessageHeaderBodyLength 是消息头中消息体长度字段的位数。
	MessageHeaderBodyLength = 10

	messageSplit = "\x01"
	delimiter    = "\n"
	cdataSuffix  = "<![CDATA[]]>\n"
	cdataMarker  = "<![CDATA[]]>"
)

// 复权标志（对齐 adjustflag 参数）。
const (
	// AdjustBackward 后复权。
	AdjustBackward = "1"
	// AdjustForward 前复权。
	AdjustForward = "2"
	// AdjustNone 不复权（服务端默认）。
	AdjustNone = "3"
)

// 数据类型（frequency）。
const (
	FrequencyDaily = "d"
	FrequencyWeek  = "w"
	FrequencyMonth = "m"
	FrequencyMin5  = "5"
	FrequencyMin15 = "15"
	FrequencyMin30 = "30"
	FrequencyMin60 = "60"
)

// 消息类型（对齐 contants.py 的 MESSAGE_TYPE_*）。
const (
	MsgLoginRequest   = "00"
	MsgLoginResponse  = "01"
	MsgLogoutRequest  = "02"
	MsgLogoutResponse = "03"
	MsgException      = "04"

	MsgTradeDatesRequest  = "33"
	MsgTradeDatesResponse = "34"
	MsgAllStockRequest    = "35"
	MsgAllStockResponse   = "36"

	MsgStockBasicRequest  = "45"
	MsgStockBasicResponse = "46"

	MsgHistoryKDataPlusRequest   = "95"
	MsgHistoryKDataPlusResponse  = "96"
	MsgDailyKAStockRequest       = "98"
	MsgDailyKAStockResponse      = "99"
	MsgDailyKETFRequest          = "9A"
	MsgDailyKETFResponse         = "9B"
	MsgDailyAdjustFactorRequest  = "9C"
	MsgDailyAdjustFactorResponse = "9D"
)

// 错误码（对齐 contants.py 的 BSERR_*）。
const (
	ErrCodeSuccess = "0"

	ErrCodeNoLogin             = "10001001"
	ErrCodeUserNameOrPassword  = "10001002"
	ErrCodeGetUserInfoFail     = "10001003"
	ErrCodeClientVersionExpire = "10001004"
	ErrCodeLoginCountLimit     = "10001005"
	ErrCodeAccessInsufficient  = "10001006"
	ErrCodeNeedActivate        = "10001007"
	ErrCodeUserNameEmpty       = "10001008"
	ErrCodePasswordEmpty       = "10001009"
	ErrCodeLogoutFail          = "10001010"
	ErrCodeBlacklistUser       = "10001011"
	ErrCodeAPIKeyFormat        = "10001012"

	ErrCodeSocket          = "10002001"
	ErrCodeConnectFail     = "10002002"
	ErrCodeConnectTimeout  = "10002003"
	ErrCodeConnectionClose = "10002004"
	ErrCodeSendFail        = "10002005"
	ErrCodeSendTimeout     = "10002006"
	ErrCodeRecvFail        = "10002007"
	ErrCodeRecvTimeout     = "10002008"

	ErrCodeParseData          = "10004001"
	ErrCodeUnzipFail          = "10004002"
	ErrCodeUnknown            = "10004003"
	ErrCodeOutOfBounds        = "10004004"
	ErrCodeParamEmpty         = "10004005"
	ErrCodeParam              = "10004006"
	ErrCodeStartDate          = "10004007"
	ErrCodeEndDate            = "10004008"
	ErrCodeStartOverEnd       = "10004009"
	ErrCodeDate               = "10004010"
	ErrCodeInvalidCode        = "10004011"
	ErrCodeInvalidField       = "10004012"
	ErrCodeBeyondDate         = "10004013"
	ErrCodeMixedMarket        = "10004014"
	ErrCodeNoSupportCode      = "10004015"
	ErrCodeTooManyRows        = "10004016"
	ErrCodeNoSupportOrderInfo = "10004017"
	ErrCodeFieldRepeat        = "10004018"
	ErrCodeMessageFormat      = "10004019"
	ErrCodeMessageType        = "10004020"
	ErrCodeSystem             = "10005001"
)

// compressedMessageTypes 是响应体使用 zlib 压缩的消息类型。
var compressedMessageTypes = map[string]bool{
	MsgHistoryKDataPlusResponse:  true,
	MsgDailyKAStockResponse:      true,
	MsgDailyKETFResponse:         true,
	MsgDailyAdjustFactorResponse: true,
}

// maxResponseBytes 是单条响应报文的上限。
const maxResponseBytes = 64 << 20
