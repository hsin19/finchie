"""Shin Kong Securities' daily trade report. Names, codes, and figures are synthetic (ADR 0006); word positions
follow the broker's layout: each trade with its code and currency and every margin column at 0, a `台幣合計`
row on two lines, and holdings two to a row with their codes, as of the report's day."""

from datetime import date
from decimal import Decimal

import pytest
from fakes import FakeDocument, replaced, securities, trade_detail, words

from finchie_parser.errors import LayoutError
from finchie_parser.model import AccountKind, Balance, LineKind, Statement, Trade
from finchie_parser.parsers.skis_daily import SkisDailyParser
from finchie_parser.pdf import Word

D = Decimal
PAGE_1 = """新光證券帳務回報通知
www.sk88.com.tw
親愛的 王 O 明 ( 12**345 ) 先生/小姐，您好！
以下是 2026 年 11 月 20 日的綜合證券帳務回報通知 交割日期：2026 年 11 月 24 日"""

# A cash trade prints 0 in every margin column.
ZEROS = "0 343 347 | 0 389 393 | 0 427 431 | 0 465 469"
# A code of digits alone, like an amount; a sale pays tax.
WORDS = words(f"""
414 交易資料明細 33 92
430 成交 38 52 | 融資自備款 312 347 | 融資金額/ 359 393 | 融資利息 403 431 | 券手續費 441 469
434 股票 56 70 | 證券名稱 82 110 | 成交股數 142 170 | 單價 174 187 | 類別 200 214 | 價金 228 242
434 手續費 253 274 | 交易稅 282 303 | 幣別 473 487 | 應收付金額 515 550
438 日期 38 52 | 融券保證金 312 347 | 融券擔保品 358 393 | 融券利息 403 431 | 補充保費 441 469
451 11/20 34 52 | 9901 56 71 | 範例電子 82 131 | 2,000 153 170 | 50.5 174 187 | 現賣 200 214
451 101,000 218 242 | 143 263 274 | 303 292 303 | {ZEROS} | TWD 473 484 | 100,554(收) 513 550
463 11/20 34 52 | 00999A 56 71 | 範例一號ETF 82 131 | 1,000 153 170 | 20.00 174 187 | 現買 200 214
463 20,000 221 242 | 28 267 274 | 0 300 303 | {ZEROS} | TWD 473 484 | 20,028(付) 517 550
486 台幣合計 109 137 | 121,000 218 242 | 171 263 274 | 303 292 303 | 0 427 431 | 0 465 469 | 80,526(收) 513 550
498 0 427 431 | 0 465 469
527 庫存資料明細 33 92 | 115/11/20 96 148
545 股票 33 47 | 證券名稱 59 87 | 普通 135 149 | 融資 176 190 | 融券 217 231 | 借貸擔保品 236 271
545 股票 278 292 | 證券名稱 304 332 | 普通 386 400 | 融資 427 441 | 融券 468 481 | 借貸擔保品 487 522
558 00999A 33 56 | 範例一號ETF 59 109 | 1,000 132 149 | 0 186 190 | 0 227 231 | 0 268 271
558 9901 278 293 | 範例電子 304 332 | 3,500 383 400 | 0 437 441 | 0 478 481 | 0 518 522
569 9902 33 48 | 範例航運 59 87 | 12,000 129 149 | 0 186 190 | 0 227 231 | 0 268 271
600 其他說明及宣導事項 33 114
""")


def parse(words: list[Word] = WORDS) -> Statement:
    return securities(SkisDailyParser().parse(FakeDocument([PAGE_1], words={0: words}), ocr=None))


def test_skis_daily_reads_the_day_its_trades_by_name_and_its_holdings_without_their_codes() -> None:
    statement = parse()
    # One day: its trades and its holdings at its end.
    day = date(2026, 11, 20)
    assert (statement.period_start, statement.period_end, statement.closing_date) == (day, None, day)
    [brokerage] = statement.accounts
    assert (brokerage.kind, brokerage.number) == (AccountKind.SECURITIES, "12**345")
    assert brokerage.balances == [
        Balance("範例一號ETF", day, D(1000)),
        Balance("範例電子", day, D(3500)),
        Balance("範例航運", day, D(12000)),
    ]
    assert [(t.date, t.unit, t.description, t.kind, t.amount, trade_detail(t)) for t in brokerage.lines] == [
        (
            day,
            "範例電子",
            "範例電子",
            LineKind.SELL,
            D(-2000),
            Trade(D("50.5"), "現賣", D(101000), D(143), D(303), D(100554)),
        ),
        (
            day,
            "範例一號ETF",
            "範例一號ETF",
            LineKind.BUY,
            D(1000),
            Trade(D("20.00"), "現買", D(20000), D(28), D(0), D(-20028)),
        ),
    ]
    # Each total of its TWD row, against the trades.
    assert [(c.name, c.unit, c.computed, c.stated) for c in statement.checks] == [
        ("價金", "TWD", D(121000), D(121000)),
        ("手續費", "TWD", D(171), D(171)),
        ("交易稅", "TWD", D(303), D(303)),
        ("應收付金額", "TWD", D(80526), D(80526)),
    ]
    assert statement.balanced


@pytest.mark.parametrize(
    ("words", "error"),
    [
        # A trade in another currency.
        (replaced(WORDS, "TWD", "USD", top=463), "in USD, not seen yet"),
        # An amount in a margin column.
        (replaced(WORDS, "0", "1,200", top=451), "margin or short"),
        # A trade dated another day.
        (replaced(WORDS, "11/20", "11/19", top=463), "outside the statement period"),
        # Holdings as of another day.
        (replaced(WORDS, "115/11/20", "115/11/21"), "not the report's day"),
    ],
)
def test_skis_daily_refuses_what_it_has_not_seen_rather_than_misreading_it(words: list[Word], error: str) -> None:
    with pytest.raises(LayoutError, match=error):
        parse(words)
