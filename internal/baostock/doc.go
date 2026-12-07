// Package baostock 是 BaoStock 证券数据平台的 Go 客户端。
//
// 实现以官方 Python SDK 0.9.4 的源码为准（baostock/common/contants.py、
// util/socketutil.py、login/loginout.py、security/history.py、
// metadata/stock_metadata.py、data/resultset.py），与之保持以下行为一致：
//
//   - 客户端版本号 "00.9.40"，默认服务器 public-api.baostock.com:10030（TCP）；
//     使用 VIP API Key（bs- 前缀）时连 vip-api.baostock.com；
//   - 请求报文 = 版本号 \x01 消息类型 \x01 10 位消息体长度 + 消息体 + \x01 + CRC32 + \n，
//     CRC32 只覆盖“消息头 + 消息体”，使用与 zlib.crc32 相同的 IEEE 多项式；
//   - 响应以 "<![CDATA[]]>\n" 结束；消息类型 96/99/9B/9D 的响应体是 zlib 压缩；
//   - 响应体按 \x01 切分，前六位依次为 error_code、error_msg、method、user_id、
//     cur_page_num、per_page_count，第七位是 {"record": [...]} 形式的 JSON；
//   - 分页每页 2000 条，页码从 1 开始；当前页记录数小于页大小时不再请求下一页；
//   - 错误码字符串与 Python 版 BSERR_* 常量完全一致。
//
// 与 Python 版的差异（均为 Go 侧更符合工程习惯的部分）：
//   - Python 版用模块级单例和全局 context 保存 socket 与登录态，Go 版封装为 *Client，
//     支持多实例、context 超时与并发安全；
//   - Python 版参数错误通过 ResultData.error_code 返回，Go 版同时提供 error 返回值；
//   - Python 版未校验响应 CRC，Go 版同样不校验（与服务端实际行为保持一致）。
//
// 本包不依赖任何第三方库，也不依赖 yaoyao-stock-go 的其他包，可以整体
// 复制出去作为独立 module 发布（见 README.md）。
package baostock
