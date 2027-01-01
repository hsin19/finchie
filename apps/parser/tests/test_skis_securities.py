"""Shin Kong Securities' monthly statement. Names and figures are synthetic (ADR 0006); word positions follow
the broker's layout: trades with a `合計` row on two lines, a prepaid buy's `預繳金` row, and holdings two to a
row, as of a day into the next month."""

from datetime import date
from decimal import Decimal

import pytest
from fakes import FakeDocument, replaced, securities, trade_detail, words

from finchie_parser.errors import LayoutError
from finchie_parser.model import AccountKind, Balance, LineKind, Statement, Trade
from finchie_parser.parsers.skis_securities import SkisSecuritiesParser
from finchie_parser.pdf import Word

D = Decimal
# The PDF's text writes `月` and `一` in compatibility forms (`⽉`, `⼀`).
PAGE_1 = """新光證券⽉對帳單
www.sk88.com.tw
親愛的 王 O 明 (12**345) 先⽣/⼩姐，您好！
以下是 115 年 07 ⽉的綜合證券⽉對帳單"""

HEADINGS = words("""
463 交易資料明細 24 84
479 成交 30 44 | 融資⾃備款 285 320 | 融資⾦額/ 335 369 | 融資利息 382 410 | 券⼿續費 423 451
483 證券名稱 51 79 | 成交股數 85 113 | 單價 123 137 | 類別 152 166 | 價⾦ 183 197 | ⼿續費 214 235
483 交易稅 252 273 | 應收付⾦額 479 514
487 ⽇期 30 44 | 融券保證⾦ 285 320 | 融券擔保品 334 369 | 融券利息 382 410 | 補充保費 423 451
""")
# A sale pays tax, a buy does not; the last buy is paid in advance, nothing left to pay.
TRADES = words("""
499 07/03 25 44 | 範例電子 51 90 | 2,000 96 113 | 50.5 120 137 | 集賣 152 166 | 101,000 177 197
499 143 228 235 | 303 262 273 | 100,554(收) 481 514
511 07/10 25 44 | 範例⼀號ETF 51 90 | 1,000 96 113 | 20.00 120 137 | 集買 152 166 | 20,000 177 197
511 28 228 235 | 20,028(付) 481 514
535 07/20 25 44 | 範例電子 51 90 | 500 96 113 | 48.0 120 137 | 集買 152 166 | 24,000 177 197 | 34 228 235
535 0(付) 498 514
548 預繳⾦ 175 196 | = 199 206 | 24,034 209 234 | 抵繳⾦額 261 289 | = 292 299 | 0 302 307
548 留置款 352 373 | = 376 383 | 0 386 390 | 借貸還款 443 471 | = 474 481 | 0 484 488
""")
TOTALS = words("""
607 合計 88 102 | 145,000 173 197 | 205 224 235 | 303 262 273 | 0 406 410 | 0 447 451 | 80,526(收) 481 514
620 0 406 410 | 0 447 451
""")
HOLDINGS = words("""
650 115/08/04 24 69 | 的庫存資料明細 72 142
667 名稱 24 38 | 普通 105 119 | 融資 149 163 | 融券 193 207 | 借貸擔保品 215 250
667 證券名稱 260 288 | 普通 317 331 | 融資 361 375 | 融券 405 419 | 借貸擔保品 427 462
680 範例⼀號ETF 24 76 | 1,000 103 119 | 範例電子 260 288 | 3,500 315 331
691 範例航運 24 52 | 12,000 99 119
724 其他說明及宣導事項 24 114
""")
WORDS = [*HEADINGS, *TRADES, *TOTALS, *HOLDINGS]


def parse(words: list[Word] = WORDS) -> Statement:
    return securities(SkisSecuritiesParser().parse(FakeDocument([PAGE_1], words={0: words}), ocr=None))


def test_skis_reads_the_month_its_trades_and_its_holdings_as_balances_on_their_day() -> None:
    statement = parse()
    # Its trades end with the month; it closes on the day the holdings print, into the next month.
    assert (statement.period_start, statement.period_end) == (date(2026, 7, 1), date(2026, 7, 31))
    assert statement.closing_date == date(2026, 8, 4)
    [brokerage] = statement.accounts
    assert (brokerage.kind, brokerage.number) == (AccountKind.SECURITIES, "12**345")
    assert brokerage.balances == [
        Balance("範例一號ETF", date(2026, 8, 4), D(1000)),
        Balance("範例電子", date(2026, 8, 4), D(3500)),
        Balance("範例航運", date(2026, 8, 4), D(12000)),
    ]
    # Shares sold are negative.
    assert [(t.date, t.unit, t.description, t.kind, t.amount) for t in brokerage.lines] == [
        (date(2026, 7, 3), "範例電子", "範例電子", LineKind.SELL, D(-2000)),
        (date(2026, 7, 10), "範例一號ETF", "範例一號ETF", LineKind.BUY, D(1000)),
        (date(2026, 7, 20), "範例電子", "範例電子", LineKind.BUY, D(500)),
    ]
    assert [trade_detail(t) for t in brokerage.lines] == [
        Trade(D("50.5"), "集賣", D(101000), D(143), D(303), D(100554)),
        Trade(D("20.00"), "集買", D(20000), D(28), D(0), D(-20028)),
        Trade(D("48.0"), "集買", D(24000), D(34), D(0), D(0), prepaid=D(24034)),
    ]
    assert [(c.name, c.unit, c.computed, c.stated) for c in statement.checks] == [
        ("價金", "TWD", D(145000), D(145000)),
        ("手續費", "TWD", D(205), D(205)),
        ("交易稅", "TWD", D(303), D(303)),
        ("應收付金額", "TWD", D(80526), D(80526)),
    ]
    assert statement.balanced


def test_skis_reads_trades_running_onto_the_next_page_past_its_number() -> None:
    # The trades fill page 1 down to its number, printed alone at its foot; their totals open page 2.
    first = [*HEADINGS, *TRADES, *words("807 1 295 300")]
    second = [*(Word(w.text, w.x0, w.x1, w.top - 590) for w in [*TOTALS, *HOLDINGS]), *words("807 2 295 300")]
    document = FakeDocument([PAGE_1], words={0: first, 1: second})
    assert securities(SkisSecuritiesParser().parse(document, ocr=None)) == parse()


def test_skis_reports_every_total_that_does_not_add_up_not_only_the_first() -> None:
    wrong = {"145,000": "146,000", "205": "206", "80,526(收)": "80,000(收)"}
    statement = parse([Word(wrong.get(w.text, w.text), w.x0, w.x1, w.top) for w in WORDS])
    assert [(c.name, c.balanced) for c in statement.checks] == [
        ("價金", False),
        ("手續費", False),
        ("交易稅", True),
        ("應收付金額", False),
    ]
    assert not statement.balanced


def test_skis_without_trades_has_nothing_to_check() -> None:
    statement = parse([*HEADINGS, *HOLDINGS])
    assert statement.checks == []
    assert statement.accounts[0].lines == []
    assert len(statement.accounts[0].balances) == 3


@pytest.mark.parametrize(
    ("words", "error"),
    [
        # A security held twice.
        ([*WORDS[:-1], *words("702 範例航運 24 52 | 1,000 99 119"), WORDS[-1]], "held twice"),
        # A margin buy: its category says so.
        (replaced(WORDS, "集買", "資買", top=511), "margin or short"),
        # An amount in a margin column of a trade's second line.
        ([*HEADINGS, *TRADES, *words("516 1,200 300 320"), *TOTALS, *HOLDINGS], "margin or short"),
        # Shares under `融資` in the holdings.
        ([*WORDS[:-1], *words("702 範例銀行 24 52 | 2,000 143 163"), WORDS[-1]], "margin, short, or pledged"),
        # A trade dated outside the month.
        (replaced(WORDS, "07/03", "08/01"), "outside the statement period"),
        # Holdings as of a day within the month, which its trades after it would not count.
        (replaced(WORDS, "115/08/04", "115/07/30"), "not after the month ends"),
        # Holdings as of the month's last day, within the period another statement may stand over.
        (replaced(WORDS, "115/08/04", "115/07/31"), "not after the month ends"),
    ],
)
def test_skis_refuses_what_it_has_not_seen_rather_than_misreading_it(words: list[Word], error: str) -> None:
    with pytest.raises(LayoutError, match=error):
        parse(words)
