#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""AKShare 桥接脚本：由 Go 侧通过子进程调用，stdout 只输出一个 JSON 对象。

用法（Go 侧调用，:-c 嵌入执行）：
    python -c <script> kdata   --code 600000 --start 2026-01-01 --end 2026-12-01 [--adjust forward] [--with-raw]
    python -c <script> info    --code 600000
    python -c <script> trade-dates

退出码：0 成功；1 业务/环境错误（JSON 里 ok=false，kind 区分类型）。

单位约定：东方财富的成交量是「手」，这里统一乘 100 转成「股」，
与 BaoStock / data/<code>.csv 的口径一致；成交额是「元」。
"""

import argparse
import json
import sys

# Windows 控制台默认 cp936，输出中文会 UnicodeEncodeError
try:
    sys.stdout.reconfigure(encoding="utf-8")
    sys.stderr.reconfigure(encoding="utf-8")
except Exception:
    pass


def emit(obj):
    sys.stdout.write(json.dumps(obj, ensure_ascii=False) + "\n")
    sys.stdout.flush()


def fail(msg, kind="error"):
    emit({"ok": False, "error": str(msg), "kind": kind})
    sys.exit(1)


def kind_of(exc):
    name = type(exc).__name__.lower()
    text = str(exc)
    if "ratelimit" in name or "限流" in text or "断开" in text:
        return "rate_limit"
    if "timeout" in name or "timed out" in text.lower():
        return "timeout"
    if isinstance(exc, ImportError):
        return "no_module"
    return "error"


def num(v):
    try:
        if v is None:
            return None
        f = float(v)
        if f != f:  # NaN
            return None
        return f
    except Exception:
        return None


def import_ak():
    try:
        import akshare as ak
    except ImportError as e:
        fail("未安装 akshare：pip install akshare（%s）" % e, "no_module")
    return ak


def pick_api(ak, names):
    for n in names:
        fn = getattr(ak, n, None)
        if callable(fn):
            return fn
    return None


def frame_bars(df):
    """DataFrame（东财中文列）→ Bar 列表。成交量为手，乘 100 换算成股。"""
    if df is None or len(df) == 0:
        return []
    out = []
    for rec in df.to_dict("records"):
        raw_date = rec.get("日期")
        date = str(raw_date)[:10]
        vol = num(rec.get("成交量"))
        out.append({
            "date": date,
            "open": num(rec.get("开盘")),
            "high": num(rec.get("最高")),
            "low": num(rec.get("最低")),
            "close": num(rec.get("收盘")),
            "volume": vol * 100 if vol is not None else None,
            "amount": num(rec.get("成交额")),
            "pre_close": None,
            "close_raw": None,
        })
    return out


def cmd_kdata(args):
    ak = import_ak()
    fn = pick_api(ak, ("stock_zh_a_hist_em", "stock_zh_a_hist"))
    if fn is None:
        fail("当前 akshare 版本缺少 stock_zh_a_hist 接口", "no_api")

    adjust = {"forward": "qfq", "backward": "hfq", "none": ""}.get(args.adjust, "qfq")
    start = args.start.replace("-", "")
    end = args.end.replace("-", "")

    try:
        df = fn(symbol=args.code, period="daily",
                start_date=start, end_date=end, adjust=adjust)
    except Exception as e:
        fail(e, kind_of(e))

    bars = frame_bars(df)

    # 不复权收盘价：同一进程内多查一次，避免再造一次解释器启动开销
    if args.with_raw and adjust != "" and bars:
        try:
            raw_df = fn(symbol=args.code, period="daily",
                        start_date=start, end_date=end, adjust="")
            raw_map = {b["date"]: b["close"] for b in frame_bars(raw_df)}
            for b in bars:
                b["close_raw"] = raw_map.get(b["date"])
        except Exception:
            pass  # 只是展示字段，失败不影响判定

    # pre_close 用同一复权序列的上一根收盘递推，语义与 BaoStock 的 preclose 一致
    prev = None
    for b in bars:
        b["pre_close"] = prev
        prev = b["close"]

    emit({"ok": True, "bars": bars})


def board_of(code):
    if code.startswith("688") or code.startswith("689"):
        return "star"
    if code.startswith("300") or code.startswith("301"):
        return "gem"
    if code.startswith(("8", "4", "92")):
        return "bse"
    return "main"


def is_st(name):
    n = (name or "").upper()
    return n.startswith("ST") or n.startswith("*ST")


def cmd_info(args):
    ak = import_ak()
    code = args.code
    info = {"code": code, "name": "", "board": board_of(code),
            "is_st": False, "list_date": None}

    # 主路径：东财个股信息（push2，可能被限流）
    fn = getattr(ak, "stock_individual_info_em", None)
    if callable(fn):
        try:
            df = fn(symbol=code)
            m = dict(zip(df["item"].astype(str), df["value"]))
            name = str(m.get("股票简称") or "").strip()
            if name:
                info["name"] = name
            listed = str(m.get("上市时间") or "").strip()
            if len(listed) == 8 and listed.isdigit():
                info["list_date"] = "%s-%s-%s" % (listed[:4], listed[4:6], listed[6:])
            info["is_st"] = is_st(info["name"])
            emit({"ok": True, "info": info})
            return
        except Exception:
            pass  # 降级到全市场代码表

    # 降级路径：全市场代码-名称表（分页，较慢，但通常不限流）
    fn2 = getattr(ak, "stock_info_a_code_name", None)
    if callable(fn2):
        try:
            df = fn2()
            hit = df[df["code"].astype(str) == code]
            if len(hit) > 0:
                info["name"] = str(hit.iloc[0]["name"]).strip()
                info["is_st"] = is_st(info["name"])
            emit({"ok": True, "info": info})
            return
        except Exception as e:
            fail(e, kind_of(e))

    fail("当前 akshare 版本缺少证券信息接口", "no_api")


def cmd_trade_dates(_args):
    ak = import_ak()
    fn = pick_api(ak, ("calendar_trade_date_hist_sina", "tool_trade_date_hist_sina"))
    if fn is None:
        fail("当前 akshare 版本缺少交易日历接口", "no_api")
    try:
        df = fn()
    except Exception as e:
        fail(e, kind_of(e))
    dates = [str(d)[:10] for d in df["trade_date"].tolist()]
    emit({"ok": True, "dates": dates})


def main():
    parser = argparse.ArgumentParser(prog="akshare_bridge")
    sub = parser.add_subparsers(dest="cmd", required=True)

    p = sub.add_parser("kdata")
    p.add_argument("--code", required=True)
    p.add_argument("--start", required=True)
    p.add_argument("--end", required=True)
    p.add_argument("--adjust", default="forward", choices=["forward", "backward", "none"])
    p.add_argument("--with-raw", action="store_true")
    p.set_defaults(func=cmd_kdata)

    p = sub.add_parser("info")
    p.add_argument("--code", required=True)
    p.set_defaults(func=cmd_info)

    p = sub.add_parser("trade-dates")
    p.set_defaults(func=cmd_trade_dates)

    args = parser.parse_args()
    args.func(args)


if __name__ == "__main__":
    main()
