"""Shin Kong Securities' monthly statement. Names and figures are synthetic (ADR 0006); word positions follow
the broker's layout: trades with a 合計 row on two lines, a prepaid buy's 預繳金 row, and holdings two to a
row, as of a day into the next month."""

from datetime import date
from decimal import Decimal

import pytest
from fakes import FakeDocument, row, securities, trade_detail

from finchie_parser.errors import LayoutError
from finchie_parser.model import AccountKind, Balance, LineKind, Statement, Trade
from finchie_parser.parsers.skis_securities import SkisSecuritiesParser
from finchie_parser.pdf import Word

# The PDF's text writes 月 and 一 in compatibility forms (⽉, ⼀).
PAGE_1 = """新光證券⽉對帳單
www.sk88.com.tw
親愛的 王 O 明 (12**345) 先⽣/⼩姐，您好！
以下是 115 年 07 ⽉的綜合證券⽉對帳單"""


HEADINGS = [
    *row(463, ("交易資料明細", 24, 84)),
    *row(
        479,
        ("成交", 30, 44),
        ("融資⾃備款", 285, 320),
        ("融資⾦額/", 335, 369),
        ("融資利息", 382, 410),
        ("券⼿續費", 423, 451),
    ),
    *row(
        483,
        ("證券名稱", 51, 79),
        ("成交股數", 85, 113),
        ("單價", 123, 137),
        ("類別", 152, 166),
        ("價⾦", 183, 197),
        ("⼿續費", 214, 235),
        ("交易稅", 252, 273),
        ("應收付⾦額", 479, 514),
    ),
    *row(
        487,
        ("⽇期", 30, 44),
        ("融券保證⾦", 285, 320),
        ("融券擔保品", 334, 369),
        ("融券利息", 382, 410),
        ("補充保費", 423, 451),
    ),
]


def trade(
    top: float, when: str, name: str, shares: str, price: str, category: str, *amounts: tuple[str, float, float]
) -> list[Word]:
    return row(
        top, (when, 25, 44), (name, 51, 90), (shares, 96, 113), (price, 120, 137), (category, 152, 166), *amounts
    )


TRADES = [
    # A sale pays tax; a buy does not.
    *trade(
        499,
        "07/03",
        "範例電子",
        "2,000",
        "50.5",
        "集賣",
        ("101,000", 177, 197),
        ("143", 228, 235),
        ("303", 262, 273),
        ("100,554(收)", 481, 514),
    ),
    *trade(
        511,
        "07/10",
        "範例⼀號ETF",
        "1,000",
        "20.00",
        "集買",
        ("20,000", 177, 197),
        ("28", 228, 235),
        ("20,028(付)", 481, 514),
    ),
    # Paid in advance: nothing left to pay.
    *trade(
        535, "07/20", "範例電子", "500", "48.0", "集買", ("24,000", 177, 197), ("34", 228, 235), ("0(付)", 498, 514)
    ),
    *row(
        548,
        ("預繳⾦", 175, 196),
        ("=", 199, 206),
        ("24,034", 209, 234),
        ("抵繳⾦額", 261, 289),
        ("=", 292, 299),
        ("0", 302, 307),
        ("留置款", 352, 373),
        ("=", 376, 383),
        ("0", 386, 390),
        ("借貸還款", 443, 471),
        ("=", 474, 481),
        ("0", 484, 488),
    ),
]
TOTALS = [
    *row(
        607,
        ("合計", 88, 102),
        ("145,000", 173, 197),
        ("205", 224, 235),
        ("303", 262, 273),
        ("0", 406, 410),
        ("0", 447, 451),
        ("80,526(收)", 481, 514),
    ),
    *row(620, ("0", 406, 410), ("0", 447, 451)),
]
HOLDINGS = [
    *row(650, ("115/08/04", 24, 69), ("的庫存資料明細", 72, 142)),
    *row(
        667,
        ("名稱", 24, 38),
        ("普通", 105, 119),
        ("融資", 149, 163),
        ("融券", 193, 207),
        ("借貸擔保品", 215, 250),
        ("證券名稱", 260, 288),
        ("普通", 317, 331),
        ("融資", 361, 375),
        ("融券", 405, 419),
        ("借貸擔保品", 427, 462),
    ),
    *row(680, ("範例⼀號ETF", 24, 76), ("1,000", 103, 119), ("範例電子", 260, 288), ("3,500", 315, 331)),
    *row(691, ("範例航運", 24, 52), ("12,000", 99, 119)),
    *row(724, ("其他說明及宣導事項", 24, 114)),
]
WORDS = [*HEADINGS, *TRADES, *TOTALS, *HOLDINGS]


def parse(words: list[Word] = WORDS) -> Statement:
    return securities(SkisSecuritiesParser().parse(FakeDocument([PAGE_1], words={0: words}), ocr=None))


def test_skis_reads_the_month_the_account_and_the_holdings_as_balances_on_their_day() -> None:
    statement = parse()
    # Its trades end with the month; it closes on the day the holdings print, into the next month.
    assert (statement.period_start, statement.period_end) == (date(2026, 7, 1), date(2026, 7, 31))
    assert statement.closing_date == date(2026, 8, 4)
    [brokerage] = statement.accounts
    assert (brokerage.kind, brokerage.number) == (AccountKind.SECURITIES, "12**345")
    assert brokerage.balances == [
        Balance("範例一號ETF", date(2026, 8, 4), Decimal(1000)),
        Balance("範例電子", date(2026, 8, 4), Decimal(3500)),
        Balance("範例航運", date(2026, 8, 4), Decimal(12000)),
    ]


def test_skis_reads_trades_running_onto_the_next_page_past_its_number() -> None:
    # The trades fill page 1 down to its number, printed alone at its foot; their totals open page 2.
    first = [*HEADINGS, *TRADES, *row(807, ("1", 295, 300))]
    second = [*(Word(w.text, w.x0, w.x1, w.top - 590) for w in [*TOTALS, *HOLDINGS]), *row(807, ("2", 295, 300))]
    document = FakeDocument([PAGE_1], words={0: first, 1: second})
    assert securities(SkisSecuritiesParser().parse(document, ocr=None)) == parse()


def test_skis_reads_trades_as_lines_of_shares_sold_negative_with_their_money() -> None:
    [brokerage] = parse().accounts
    assert [(t.date, t.unit, t.description, t.kind, t.amount) for t in brokerage.lines] == [
        (date(2026, 7, 3), "範例電子", "範例電子", LineKind.SELL, Decimal(-2000)),
        (date(2026, 7, 10), "範例一號ETF", "範例一號ETF", LineKind.BUY, Decimal(1000)),
        (date(2026, 7, 20), "範例電子", "範例電子", LineKind.BUY, Decimal(500)),
    ]
    assert [trade_detail(t) for t in brokerage.lines] == [
        Trade(Decimal("50.5"), "集賣", Decimal(101000), Decimal(143), Decimal(303), Decimal(100554)),
        Trade(Decimal("20.00"), "集買", Decimal(20000), Decimal(28), Decimal(0), Decimal(-20028)),
        # Paid in advance.
        Trade(Decimal("48.0"), "集買", Decimal(24000), Decimal(34), Decimal(0), Decimal(0), prepaid=Decimal(24034)),
    ]


def test_skis_checks_each_total_against_the_trades() -> None:
    statement = parse()
    assert [(c.name, c.unit, c.computed, c.stated) for c in statement.checks] == [
        ("價金", "TWD", Decimal(145000), Decimal(145000)),
        ("手續費", "TWD", Decimal(205), Decimal(205)),
        ("交易稅", "TWD", Decimal(303), Decimal(303)),
        ("應收付金額", "TWD", Decimal(80526), Decimal(80526)),
    ]
    assert statement.balanced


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


def test_skis_refuses_a_security_held_twice() -> None:
    twice = [*WORDS[:-1], *row(702, ("範例航運", 24, 52), ("1,000", 99, 119)), WORDS[-1]]
    with pytest.raises(LayoutError, match="held twice"):
        parse(twice)


@pytest.mark.parametrize(
    ("words", "error"),
    [
        # A margin buy: its category says so.
        (
            [Word("資買", w.x0, w.x1, w.top) if w.text == "集買" and w.top == 511 else w for w in WORDS],
            "margin or short",
        ),
        # An amount in a margin column of a trade's second line.
        (
            [*WORDS[: -len(HOLDINGS) - len(TOTALS)], *row(516, ("1,200", 300, 320)), *TOTALS, *HOLDINGS],
            "margin or short",
        ),
        # Shares under 融資 in the holdings.
        ([*WORDS[:-1], *row(702, ("範例銀行", 24, 52), ("2,000", 143, 163)), WORDS[-1]], "margin, short, or pledged"),
        # A trade dated outside the month.
        (
            [Word("08/01", w.x0, w.x1, w.top) if w.text == "07/03" else w for w in WORDS],
            "outside the statement period",
        ),
        # Holdings as of a day within the month, which its trades after it would not count.
        (
            [Word("115/07/30", w.x0, w.x1, w.top) if w.text == "115/08/04" else w for w in WORDS],
            "not after the month ends",
        ),
        # Holdings as of the month's last day, within the period another statement may stand over.
        (
            [Word("115/07/31", w.x0, w.x1, w.top) if w.text == "115/08/04" else w for w in WORDS],
            "not after the month ends",
        ),
    ],
)
def test_skis_refuses_what_it_has_not_seen_rather_than_misreading_it(words: list[Word], error: str) -> None:
    with pytest.raises(LayoutError, match=error):
        parse(words)
