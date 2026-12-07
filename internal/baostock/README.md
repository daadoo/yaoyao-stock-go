# baostock（证券宝 Go 客户端）

BaoStock 证券数据平台的 Go 客户端，实现依据官方 Python SDK **0.9.4**（`baostock-0.9.4-py3-none-any.whl` 源码），与 Python 版共用同一套 socket 协议、消息类型和错误码。

本包零第三方依赖，不引用 yaoyao-stock-go 的任何类型，可以整体抽出作为独立 module 发布。

## 协议要点

| 项 | 值 |
| --- | --- |
| 客户端版本号 | `00.9.40` |
| 服务器 | `public-api.baostock.com:10030`（VIP：`vip-api.baostock.com`） |
| 请求报文 | `版本 \x01 消息类型 \x01 10位消息体长度` + 消息体 + `\x01` + CRC32 + `\n` |
| CRC32 | `zlib.crc32` 同款（IEEE，`hash/crc32`） |
| 响应结束符 | `<![CDATA[]]>\n` |
| 压缩响应 | 消息类型 `96 / 99 / 9B / 9D`，body 为 zlib 压缩，长度取消息头 |
| 分页 | 每页 2000 条，页码从 1 开始；末页记录数小于页容量即停止 |
| 匿名账号 | `anonymous` / `123456` |

请求的消息体长度按**字符数**计算（对齐 Python `len(str)`），不是字节数。

## 快速开始

```go
client := baostock.NewClient(baostock.WithTimeout(20 * time.Second))
if err := client.Login(context.Background()); err != nil {
    log.Fatal(err)
}
defer client.Logout(context.Background())

result, err := client.QueryHistoryKDataPlus(context.Background(), baostock.KDataRequest{
    Code:       "sh.600000",
    Fields:     baostock.SplitFields("date,open,high,low,close,volume,amount"),
    StartDate:  "2026-09-01",
    EndDate:    "2026-11-30",
    AdjustFlag: baostock.AdjustForward, // 前复权
})
if err != nil {
    log.Fatal(err)
}
rows, err := result.GetAll() // 自动翻页
```

结果集兼容 Python 版 `ResultData` 的用法：

```go
for result.Next() {
    row := result.GetRowData()
    fmt.Println(result.RowMap(row)["close"])
}
```

| 方法 | 说明 |
| --- | --- |
| `Login` / `Logout` / `Close` | 会话管理；重复登录会重建连接 |
| `QueryHistoryKDataPlus` | 历史 K 线，等价 `query_history_k_data_plus` |
| `QueryTradeDates` | 交易日历，等价 `query_trade_dates` |
| `QueryStockBasic` | 证券基本资料，等价 `query_stock_basic` |
| `QueryAllStock` | 某日全部证券，等价 `query_all_stock` |
| `Result.Next` / `GetRowData` / `GetAll` / `RowMap` | 分页遍历与字段取值 |

## 错误处理

- 传输层、协议、参数错误通过 `error` 返回，可用 `baostock.ErrorCode(err)` / `baostock.IsErrorCode(err, baostock.ErrCodeNoLogin)` 取错误码。
- 服务端业务错误（如无效代码）不返回 error，而是放在 `Result.ErrorCode`，用 `result.OK()` / `result.AsError()` 判断。
- 网络失败后客户端会自动关闭连接并清除登录态，下次 `Login` 重建会话。

## 与 Python 版的差异

| 项 | Python 版 | 本包 |
| --- | --- | --- |
| 会话状态 | 模块级单例 + 全局 `context` | `*Client` 实例，可多实例、并发安全（单连接串行） |
| 错误返回 | 只写 `ResultData.error_code` | 同时提供 Go `error`，错误码字符串不变 |
| 代码格式 | 仅接受 9 位 `sh.600000` / `600000.sh` | 额外接受 `sh600000`、`600000sh`、`600000`（按首位推断市场） |
| 分页终止 | 与常量 2000 比较 | 与服务端回显的页容量比较，语义等价且支持自定义页大小 |
| 响应 CRC | 不校验 | 同样不校验（对齐真实服务端行为） |
| 打印 | 直接 `print` 到 stdout | 不打印，由调用方决定日志 |

## 独立发布

本目录只有标准库依赖，可以一行命令变成独立 module：

```powershell
Copy-Item internal\baostock D:\work\baostock-go -Recurse
cd D:\work\baostock-go
go mod init github.com/<你的账号>/baostock-go
go build ./...
```

module 路径末段为 `baostock-go`、包名为 `baostock`，导入时写：

```go
import baostock "github.com/<你的账号>/baostock-go"
```

发布前建议补：LICENSE、CI（`go test ./...` + `go vet ./...`）、`-run TestLiveServer` 的可选集成测试（需设置 `BAOSTOCK_LIVE=1`）。

## 已知边界

- 只实现了 yaoyao 需要的四类查询；季频财务、复权因子、行业分类、指数成分股等接口尚未实现。
- 指数行情字段与个股不同：`sh.000001` 等不支持 `adjustflag/tradestatus/isST`，调用方需自行裁剪字段；yaoyao 的 Provider 已按代码前缀处理。
- 单账号并发受服务端会话限制，本包用互斥锁保证同一连接串行收发；高并发请使用多个 `Client`。
- 除权除息日的前复权序列会整体变化，跨日期比对历史结果时应固定 `EndDate` 并记录 `adjustflag`。
