"""Shin Kong Securities' daily trade report. Names, codes, and figures are synthetic (ADR 0006); word positions
follow the broker's layout: each trade with its code and currency and every margin column at 0, a 台幣合計
row on two lines, and holdings two to a row with their codes, as of the report's day."""

from datetime import date
from decimal import Decimal

import pytest
from fakes import FakeDocument, row, securities, trade_detail

from finchie_parser.errors import LayoutError
from finchie_parser.model import AccountKind, Balance, LineKind, Statement, Trade
from finchie_parser.parsers.skis_daily import SkisDailyParser
from finchie_parser.pdf import Word

PAGE_1 = """新光證券帳務回報通知
www.sk88.com.tw
親愛的 王 O 明 ( 12**345 ) 先生/小姐，您好！
以下是 2026 年 11 月 20 日的綜合證券帳務回報通知 交割日期：2026 年 11 月 24 日"""

HEADINGS = [
    *row(414, ("交易資料明細", 33, 92)),
    *row(
        430,
        ("成交", 38, 52),
        ("融資自備款", 312, 347),
        ("融資金額/", 359, 393),
        ("融資利息", 403, 431),
        ("券手續費", 441, 469),
    ),
    *row(
        434,
        ("股票", 56, 70),
        ("證券名稱", 82, 110),
        ("成交股數", 142, 170),
        ("單價", 174, 187),
        ("類別", 200, 214),
        ("價金", 228, 242),
        ("手續費", 253, 274),
        ("交易稅", 282, 303),
        ("幣別", 473, 487),
        ("應收付金額", 515, 550),
    ),
    *row(
        438,
        ("日期", 38, 52),
        ("融券保證金", 312, 347),
        ("融券擔保品", 358, 393),
        ("融券利息", 403, 431),
        ("補充保費", 441, 469),
    ),
]

# A cash trade prints 0 in every margin column.
MARGIN_ZEROS = (("0", 343, 347), ("0", 389, 393), ("0", 427, 431), ("0", 465, 469))


def trade(top: float, code: str, name: str, *columns: tuple[str, float, float], when: str = "11/20") -> list[Word]:
    return row(top, (when, 34, 52), (code, 56, 71), (name, 82, 131), *columns)


TRADES = [
    # A code of digits alone, like an amount; a sale pays tax.
    *trade(
        451,
        "9901",
        "範例電子",
        ("2,000", 153, 170),
        ("50.5", 174, 187),
        ("現賣", 200, 214),
        ("101,000", 218, 242),
        ("143", 263, 274),
        ("303", 292, 303),
        *MARGIN_ZEROS,
        ("TWD", 473, 484),
        ("100,554(收)", 513, 550),
    ),
    *trade(
        463,
        "00999A",
        "範例一號ETF",
        ("1,000", 153, 170),
        ("20.00", 174, 187),
        ("現買", 200, 214),
        ("20,000", 221, 242),
        ("28", 267, 274),
        ("0", 300, 303),
        *MARGIN_ZEROS,
        ("TWD", 473, 484),
        ("20,028(付)", 517, 550),
    ),
]
TOTALS = [
    *row(
        486,
        ("台幣合計", 109, 137),
        ("121,000", 218, 242),
        ("171", 263, 274),
        ("303", 292, 303),
        ("0", 427, 431),
        ("0", 465, 469),
        ("80,526(收)", 513, 550),
    ),
    *row(498, ("0", 427, 431), ("0", 465, 469)),
]
HOLDINGS = [
    *row(527, ("庫存資料明細", 33, 92), ("115/11/20", 96, 148)),
    *row(
        545,
        ("股票", 33, 47),
        ("證券名稱", 59, 87),
        ("普通", 135, 149),
        ("融資", 176, 190),
        ("融券", 217, 231),
        ("借貸擔保品", 236, 271),
        ("股票", 278, 292),
        ("證券名稱", 304, 332),
        ("普通", 386, 400),
        ("融資", 427, 441),
        ("融券", 468, 481),
        ("借貸擔保品", 487, 522),
    ),
    *row(
        558,
        ("00999A", 33, 56),
        ("範例一號ETF", 59, 109),
        ("1,000", 132, 149),
        ("0", 186, 190),
        ("0", 227, 231),
        ("0", 268, 271),
        ("9901", 278, 293),
        ("範例電子", 304, 332),
        ("3,500", 383, 400),
        ("0", 437, 441),
        ("0", 478, 481),
        ("0", 518, 522),
    ),
    *row(
        569,
        ("9902", 33, 48),
        ("範例航運", 59, 87),
        ("12,000", 129, 149),
        ("0", 186, 190),
        ("0", 227, 231),
        ("0", 268, 271),
    ),
    *row(600, ("其他說明及宣導事項", 33, 114)),
]
WORDS = [*HEADINGS, *TRADES, *TOTALS, *HOLDINGS]


def parse(words: list[Word] = WORDS) -> Statement:
    return securities(SkisDailyParser().parse(FakeDocument([PAGE_1], words={0: words}), ocr=None))


def replaced(old: str, new: str, top: float | None = None) -> list[Word]:
    return [Word(new, w.x0, w.x1, w.top) if w.text == old and top in (None, w.top) else w for w in WORDS]


def test_skis_daily_reads_the_day_the_account_and_the_holdings_without_their_codes() -> None:
    statement = parse()
    # One day: its trades and its holdings at its end.
    assert (statement.period_start, statement.period_end, statement.closing_date) == (
        date(2026, 11, 20),
        None,
        date(2026, 11, 20),
    )
    [brokerage] = statement.accounts
    assert (brokerage.kind, brokerage.number) == (AccountKind.SECURITIES, "12**345")
    assert brokerage.balances == [
        Balance("範例一號ETF", date(2026, 11, 20), Decimal(1000)),
        Balance("範例電子", date(2026, 11, 20), Decimal(3500)),
        Balance("範例航運", date(2026, 11, 20), Decimal(12000)),
    ]


def test_skis_daily_reads_trades_by_name_with_their_money() -> None:
    [brokerage] = parse().accounts
    assert [(t.date, t.unit, t.description, t.kind, t.amount) for t in brokerage.lines] == [
        (date(2026, 11, 20), "範例電子", "範例電子", LineKind.SELL, Decimal(-2000)),
        (date(2026, 11, 20), "範例一號ETF", "範例一號ETF", LineKind.BUY, Decimal(1000)),
    ]
    assert [trade_detail(t) for t in brokerage.lines] == [
        Trade(Decimal("50.5"), "現賣", Decimal(101000), Decimal(143), Decimal(303), Decimal(100554)),
        Trade(Decimal("20.00"), "現買", Decimal(20000), Decimal(28), Decimal(0), Decimal(-20028)),
    ]


def test_skis_daily_checks_each_total_of_its_twd_row_against_the_trades() -> None:
    statement = parse()
    assert [(c.name, c.unit, c.computed, c.stated) for c in statement.checks] == [
        ("價金", "TWD", Decimal(121000), Decimal(121000)),
        ("手續費", "TWD", Decimal(171), Decimal(171)),
        ("交易稅", "TWD", Decimal(303), Decimal(303)),
        ("應收付金額", "TWD", Decimal(80526), Decimal(80526)),
    ]
    assert statement.balanced


@pytest.mark.parametrize(
    ("words", "error"),
    [
        # A trade in another currency.
        (replaced("TWD", "USD", top=463), "in USD, not seen yet"),
        # An amount in a margin column.
        (replaced("0", "1,200", top=451), "margin or short"),
        # A trade dated another day.
        (replaced("11/20", "11/19", top=463), "outside the statement period"),
        # Holdings as of another day.
        (replaced("115/11/20", "115/11/21"), "not the report's day"),
    ],
)
def test_skis_daily_refuses_what_it_has_not_seen_rather_than_misreading_it(words: list[Word], error: str) -> None:
    with pytest.raises(LayoutError, match=error):
        parse(words)
