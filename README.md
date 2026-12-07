# yaoyao-stock-go

股票形态识别系统的 Go 实现（L- / L+ / T / R+ / R- / E），移植自 Python 项目 `yaoyao-stock-pattern`。
判定口径、置信度算法、状态机规则、输出字段与参数指纹均与原 Python 版保持一致，并已通过同一组验收用例与同输入对账验证。

## 快速开始

```powershell
# 单标的判定（CSV 数据目录，每个代码一个 <code>.csv）
go run ./cmd/yaoyao 600000 2026-11-10 --data-dir data

# 人工事件（E 形态，直接短路技术形态）
go run ./cmd/yaoyao 600000 2026-11-10 --data-dir data `
    --event-side bear --event-degree 0.8 --event-note "立案调查"

# 参数重载 + 严格模式 + 落盘
go run ./cmd/yaoyao 600000 2026-11-10 --data-dir data `
    --config-override '{"adx":{"trend":22}}' --strict-mode `
    --output report.txt --out-jsonl results.jsonl --log-dir logs
```

构建单文件可执行程序：

```powershell
go build -trimpath -s -w -o yaoyao.exe ./cmd/yaoyao
#-trimpath 去掉编译产物里嵌入的绝对文件路径，加上之后，路径会被裁剪成模块相对路径
#-ldflags "..." 把参数传给链接器（linker）。注意引号是 必须的 ，因为里面含空格，PowerShell/bash 下都需要包裹。
#-s省略 符号表 （symbol table）和调试信息中的 DWARF 部分。
#-w省略DWARF调试信息。 -s -w 合起来的效果二进制体积明显缩小、gdb、delve 断点调试基本失效
```


```powershell
#想在 Windows 上编出 Linux 版本
set GOOS=linux&& set GOARCH=amd64&& go build -trimpath -ldflags "-s -w" -o bin/baostock-go ./cmd/baostock-go
```


项目构建（假设使用goland IDE）：

```powershell
# 创建go.mod文件，依赖包列表生成
go mod init
# 补全以来信息
go mod tidy
# 仅下载模块到本地缓存
go mod download
# 把依赖复制到 vendor/
go mod vendor
```


``` goland xml workspace.xml
# 运行类型( for goland )
Run kind: package
# 包路径
Package path: yaoyao-stock-go/cmd/yaoyao
# 工作目录
working directory: D:\work\yaoyao-stock-go
# exe输出目录
Output directory: D:\work\yaoyao-stock-go
```

## 命令行参数

| 参数 | 说明 |
| --- | --- |
| `<code> <date>` | 位置参数：证券代码、交易日（YYYY-MM-DD） |
| `--data-dir` | CSV 数据目录；传 `Baostock` / `AKShare` 走在线源（默认前复权），其余按目录读 CSV |
| `--event-side` | 人工事件方向：`bull` / `bear` / `neutral` |
| `--event-degree` | 人工事件影响程度 0~1 |
| `--event-note` | 事件摘要，写入 `reason` 与 `event_info` |
| `--config-override` | JSON 字符串覆盖默认参数，如 `{"adx":{"trend":22}}` |
| `--strict-mode`, `--strict` | 严格模式：非交易日 / 数据缺失直接报错，不做降级（对应请求字段 `strict_mode`） |
| `--output` | 人读报告输出文件；**只给文件名时落到 `output/` 目录**（如 `report002246_1204.txt` → `output/report002246_1204.txt`），给绝对路径或带目录的相对路径则原样使用 |
| `--out-jsonl` | 结果追加写入 JSONL |
| `--snapshot-id` | 数据快照标识，写入 `meta.data_snapshot_id`（缺省为 `<交易日>_close`） |
| `--log-level` | `DEBUG` / `INFO` / `WARNING` / `ERROR`，默认 `INFO` |
| `--log-dir` | 日志目录，默认 `./logs`，单文件 5MB × 5 份轮转 |
| `--state-dir` | 状态机快照目录；设置后 `pattern_days` / `streak` 可跨进程续跑，**定时任务必须设置** |
| `--adjust` | 在线源复权方式：`forward`（默认）/ `backward` / `none`；回测建议 `backward` |
| `--series` | 以给定日期为终点连续判定，输出每日结论表 |
| `--series-bars` | `--series` 的回看交易日数，默认 20 |

退出码：`0` 判定成功；`1` 业务错误（数据缺失、上市不足等）；`2` 用法或参数错误。

## 判定流程

严格按原项目 README 的分层顺序执行，任一层短路即结束：

1. **入参与环境校验**：参数重载合法、股票代码合法、交易日校验（非交易日可回退最近交易日并记 `NON_TRADING_DAY_SHIFT`，严格模式下直接报错）。
2. **数据质量**：上市交易日不足 60 天报 `E_LISTED_TOO_SHORT`；字段缺失率 > 5% 报 `E_DATA_MISSING`；历史不足 120 天记 `SHORT_HISTORY`。
3. **E 事件**：人工事件优先，其次公告事件源，最后自动量价识别（涨跌停、异动、跳空、成交额放大）；命中即短路为 E。
4. **R+ / R- / L- / L+**：四道硬门槛（结构、突破/破位、均线、动量）全部成立才出标签，顺序 R+ → R- → L- → L+。
5. **T**：R/L 门槛均不成立时的兜底。
6. **状态机**：确认制、迟滞带、最短持续期、迁移合法性（禁止 L- 直接跳 R-，须经 T），产出 `pattern_state` / `pattern_since` / `pattern_days` 与告警。
7. **置信度**：基础分 0.35 + 权重项 + 加分项，经质量因子（缺失率、短历史上限 0.5）、确认因子（pending 0.7）调整，四舍五入到 4 位。

## 代码结构

```
cmd/yaoyao/main.go            命令行入口、参数解析
internal/yaoyao/
  model.go                    枚举、Bar/SecurityInfo/请求/结果、JSON 输出（字段顺序对齐 Python）
  util.go                     代码规范化、交易日推导、Python 风格浮点 repr
  config.go                   11 个子配置、参数校验、JSON 覆盖、params_hash（规范化 JSON + sha256 前 8 位）
  indicator.go                SMA/EMA/RSI(Wilder)/MACD/ADX/BIAS/量比/摆动点/结构
  signal.go                   S1–S14 信号层
  classifier.go               R+/R-/L-/L+ 硬门槛分类
  confidence.go               置信度拆解
  state_machine.go            形态状态机（确认制 / 迟滞带 / 最短持续期 / 事件中断）
  state_store.go              状态机快照持久化 <dir>/<code>.state.json（原子写）
  event.go                    E 模块
  engine.go                   判定主流程、序列判定、日志与落盘
  barscsv.go                  回看 K 线落盘 output/<code>_<交易日>_<时间戳>.csv（字段同 data/<code>.csv，每次留快照不覆盖）
  report.go                   人读报告（中文全角宽度对齐）
  provider.go                 DataProvider 接口、CSV / 内存 / 在线占位源
  baostock_provider.go        BaoStock 在线源：前复权日线、证券资料、交易日历（惰性登录 + 缓存）
  akshare_provider.go         AKShare 在线源：子进程调用 Python，含限流识别、信息/日历缓存
  akshare_bridge.py           Python 桥接脚本，go:embed 进二进制，无需随程序分发
  repository.go               JSONL 结果仓库
  logx.go                     分级日志 + 轮转
  *_test.go                   验收用例 + 参数指纹基准 + 假服务器协议用例
internal/baostock/            BaoStock 协议客户端（零第三方依赖，可独立发布）
  client.go                   socket 会话、登录登出、超时、错误码映射
  message.go                  21 字节消息头、CRC32、zlib 解压、CDATA 边界
  query.go                    K 线 / 交易日 / 全部证券 / 证券资料
  result.go                   分页结果集（Next / GetRowData / GetAll）
  code.go                     代码归一化、板块识别
cmd/baostock-go/main.go       独立部署的下载工具（login / kdata / trade-dates / stock-basic / all-stock）
data/600000.csv               示例行情（来自 Python 版 demo-data）
```

## 在线数据源（AKShare）

`--data-dir AKShare` 通过**子进程调用本机 Python 的 akshare 库**取数，服务端仍是东方财富。桥接脚本 `internal/yaoyao/akshare_bridge.py` 用 `go:embed` 编进二进制，运行时以 `python -c <脚本>` 执行，因此分发时只需要一个 exe + 一个装好 akshare 的 Python 环境，不需要额外拷贝 .py 文件。

```powershell
pip install akshare
$env:YAOYAO_PYTHON = "C:\path\to\venv\Scripts\python.exe"   # 可选，默认依次找 YAOYAO_PYTHON / .venv / PATH
.\bin\yaoyao.exe 600000 2026-11-10 --data-dir akshare
```

- **解释器发现顺序**：`AkshareOptions.Python` → 环境变量 `YAOYAO_PYTHON` → 当前目录下 `.venv`/`venv`/`env` → `PATH` 里的 `python3`/`python`。命中后会执行一次 `print(sys.version_info[0])` 冒烟测试，排除 Windows 应用商店的占位程序和非 Python 3。
- **每次调用有固定开销**：`import akshare` 冷启动约 2.7 秒，200MB 依赖。单次判定要取证券信息 + 交易日历 + 日线，首次约 8~10 秒。证券信息按代码缓存、交易日历缓存 6 小时，同一进程内重复判定不再付启动成本。
- **成交量单位已换算**：东财返回「手」，脚本统一乘 100 转「股」，与 BaoStock / CSV 口径一致。**不要**在 Go 侧再乘一次。
- **限流是一等错误**：东财 push2 对短时间高频请求会直接断连，akshare 抛 `Push2RateLimitError`。桥接脚本把它映射成 `kind=rate_limit`，Go 侧返回可被 `errors.Is(err, ErrAkshareRateLimited)` 识别的错误，提示里带原文（首次一般 5 分钟恢复，反复触发可能 40 分钟以上）。
- **证券信息会降级**：`stock_individual_info_em` 失败时退回 `stock_info_a_code_name()`（分页 18 页、约 10 秒）；两者都失败只给代码 + 板块，不阻塞判定。
- **交易日历走新浪**：`calendar_trade_date_hist_sina` 返回的是 JS 加密串，akshare 内置 41KB 混淆解码器，Go 侧直接复用——这是用 Python 封装最实在的收益。

脚本也可独立使用（便于对账）：

```powershell
python internal/yaoyao/akshare_bridge.py trade-dates
python internal/yaoyao/akshare_bridge.py info --code 600000
python internal/yaoyao/akshare_bridge.py kdata --code 600000 --start 2026-10-01 --end 2026-11-10 --adjust forward --with-raw
```

stdout 只输出一行 JSON（`{"ok":true,...}` 或 `{"ok":false,"error":"...","kind":"rate_limit"}`），退出码 0/1。

> 与 BaoStock 的指标差异来自**数据口径**，不是接入错误：`data/600000.csv` 是 Python 版 demo 数据，不是真实行情快照，两者价格路径本身不同。要跨源对账，请先用同一源重新导出 CSV，再比较判定结果。

## 在线数据源（Baostock）

`internal/baostock` 按官方 Python SDK 0.9.4 源码实现私有 socket 协议：`00.9.40` 版本头、`\x01` 分隔、21 字节消息头、CRC32 校验、`<![CDATA[]]>\n` 结束符、96/99/9B/9D 响应 zlib 解压、每页 2000 条分页。请求格式与错误码字符串与 Python 版逐项一致。

在 yaoyao 中直接使用：

```powershell
go run ./cmd/yaoyao 600000 2026-11-10 --data-dir Baostock
```

- 匿名账号 `anonymous/123456`，无需注册；`BAOSTOCK_API_KEY` 可走 VIP 服务器（33 位 `bs-` 前缀，含 Base62 校验和）。
- 日线统一取**前复权**（`adjustflag=2`）作为判定口径；`close_raw` 默认同时取回（多一次查询，约 +6s），保证落盘 CSV 与 `data/<code>.csv` 列内容同构，不需要时把 `BaostockOptions.IncludeRawClose` 置 `false`。
- `--adjust backward` 切换为后复权：回测时用后复权，避免前复权因子随未来分红变化导致历史价位漂移。
- 停牌日（`tradestatus != 1`）不进入 K 线序列，因此停牌会自然表现为“最后一根 K 线早于交易日”。
- ST 判定基于证券名称前缀（`ST` / `*ST` 后接中文），Baostock 基本资料没有独立的 ST 字段。
- 交易日历缓存 6 小时；证券资料按代码缓存；登录惰性执行，构造数据源不联网。

独立部署下载工具：

```powershell
go build -trimpath -ldflags "-s -w" -o bin\baostock-go.exe ./cmd/baostock-go
bin\baostock-go.exe kdata -code sh.600000 -start 2025-11-01 -end 2026-11-30 -format yaoyao -out data\600000.csv
bin\baostock-go.exe trade-dates -start 2026-11-01 -end 2026-11-30
```

`-format yaoyao` 输出的列与 `CsvProvider` 完全兼容（`date,open,high,low,close,volume,amount,pre_close,close_raw`），可直接作为离线数据目录使用。交叉编译纯 Go，无需 cgo：

```powershell
$env:GOOS="linux"; $env:GOARCH="amd64"; go build -o baostock-go ./cmd/baostock-go
```

## 状态持久化与序列判定

状态机只在内存里时，单日 CLI 每次新进程都会把 `pattern_days` 重置成 1，`L` 类「连续 3 日确认」和最短持续期在定时任务里等于失效。加上 `--state-dir` 后，每次判定前读取 `<dir>/<code>.state.json`、判定后原子写回：

```powershell
yaoyao 002246 2026-12-01 --data-dir Baostock --state-dir state
yaoyao 002246 2026-12-02 --data-dir Baostock --state-dir state   # 持续 2 日，不是 1 日
```

- 快照记 `pattern / state / since / days / streak / last_date / hold_days / interrupted`。日期比本次交易日新时拒绝恢复并记 `STATE_OUT_OF_ORDER`，防止回看历史污染当前状态。
- 事件（E）期间调用 `Interrupt` 推进日历；事件后首个形态判定记 `RESUMED_AFTER_EVENT` 并重新起算，`Days` 不会跨事件累加。
- 迟滞带/最短持续期连续压制 3 个交易日后强制接受候选并记 `HOLD_EXPIRED`，避免长期卡在 `weakening`。
- 想看某段时间的完整迁移过程用 `--series`，一次进程内推进，不依赖快照：

```powershell
yaoyao 002246 2026-12-02 --data-dir output --series --series-bars 10
```

## 与 Python 版的行为差异

| 项 | Python 版 | Go 版 |
| --- | --- | --- |
| 在线数据源 | AKShare / Baostock 均可用 | 两者均已接入：Baostock 走官方 0.9.4 socket 协议，AKShare 走子进程调用 Python 库 |
| 数据源接口错误 | 异常抛出 | 方法返回 `(T, error)`，由引擎统一映射为业务错误码 |
| 参数重载二级键 | 未知二级键抛 `TypeError`（缺陷） | 统一返回 `E_PARAM_INVALID`，含二级键校验 |
| 判定流程 / 指标公式 / 置信度 / 状态机 | — | 逐项照抄，含 EMA 非标准种子、ADX 平滑下标等细节 |
| `params_hash` | `json.dumps(sort_keys=True)` + sha256 前 8 位 | 复刻同格式（分隔符 `", "` / `": "`、整数补 `.0`），默认配置实测同为 `3a636a1c` |

## 验证状态

```powershell
go build ./...   # 通过
go vet ./...     # 通过
go test ./...    # 91 个用例全部通过（internal/yaoyao 75 + internal/baostock 16）
```

覆盖率：`internal/yaoyao` 约 63%，`internal/baostock` 约 68%；`cmd/` 两个包仍无测试。

在线源真实服务器冒烟（默认跳过，需显式开启）：

```powershell
$env:BAOSTOCK_LIVE="1"; go test ./internal/baostock -run TestLiveServer -v
$env:BAOSTOCK_LIVE="1"; go test ./internal/yaoyao -run TestLiveBaostockProvider -v
```

已实测：登录、59 根前复权日线、4354 条日历（跨 3 页分页）、证券基本资料均正确；`sh.600000` 截至 `2026-11-30` 可取满 250 根，引擎输出与 CSV 路径一致（`T / confirmed / 0.63`，关键位 `10.23 / 9.45 / 10.23`）。

AKShare 链路已端到端跑通（`akshare 1.20.74` / Python 3.13）：`600000 @ 2026-11-10 --data-dir akshare` 取回 250 根、落盘 CSV、判定 `T confirmed 0.63`；交易日历 8797 条（截至 2026-12-31）、证券资料「浦发银行」正确。实测指标与 `data/600000.csv` 不同（MA5 10.06 vs 10.67、RSI6 72.12 vs 95.75），原因是后者为 Python 版 demo 数据而非真实行情快照，非接入错误。

与官方 Python SDK 逐字节对账：同一区间（`sh.600000`，`2026-09-01` ~ `2026-11-30`，`adjustflag=2`，7 个字段）Python 0.9.4 与 `baostock-go kdata -format csv` 输出 **59 行数据完全相同，含 CRLF 行尾**。

同输入对账（`600000` / `2026-11-10`，`data/600000.csv`）Python 与 Go 输出一致：

| 字段 | Python | Go |
| --- | --- | --- |
| pattern / state / conf | T / confirmed / 0.63 | T / confirmed / 0.63 |
| MA5/10/20/60 | 10.67 / 10.29 / 9.94 / 9.80 | 10.67 / 10.29 / 9.94 / 9.80 |
| RSI6 / ADX | 95.75 / 35.16 | 95.75 / 35.16 |
| DIF / DEA / HIST | 0.27 / 0.13 / 0.28 | 0.27 / 0.13 / 0.28 |
| BIAS6 / 量比 | 3.76 / 0.96 | 3.76 / 0.96 |
| 关键位（突破/支撑/压力） | 10.85 / 9.45 / 10.85 | 10.85 / 9.45 / 10.85 |
| params_hash | 3a636a1c | 3a636a1c |

## 后续可做

- **回测**：`cmd/backtest`，T+1 入场、N 日收益、按形态分组统计；`--adjust backward` 已就绪。
- **批量判定**：多标的扫描 + CSV 汇总，复用同一 Baostock 会话，避免逐票重新登录。
- **把东财 HTTP 接口重写成纯 Go**，去掉 AKShare 的 Python 运行时依赖（核心接口约 700–1000 行；难点是新浪交易日历的 41KB 混淆 JS，需要 goja）。
- `DataProvider` 补 `context` 与 `Close`，让超时与连接回收由接口层统一管理。
- `cmd/yaoyao` 参数解析端到端用例（当前 `splitArgs`、`sameDir`、状态目录守卫无测试）。


## 附录A

右侧R+成立标准
- 1.低点抬高 且 不创新低
- 2.放量突破前高 / 平台
- 3.收盘站上 MA20 且 MA20 向上
- 4.MACD 金叉 / 红柱放大 且 RSI6 ≥ 50

