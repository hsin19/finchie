"""Next Bank's combined statement. Numbers and codes are synthetic (ADR 0006); word positions follow the
bank's layout: a section per account and currency with its balance in the heading, lines dated by month
and day, `收入` before `支出` (printed negative), memos that wrap around their line, and pockets after the
accounts."""

from datetime import date
from decimal import Decimal

import pytest
from fakes import FakeDocument, deposit, deposit_detail, deposit_rows, replaced, words

from finchie_parser.errors import LayoutError
from finchie_parser.model import Balance, Check, LineKind, Statement
from finchie_parser.parsers.nextbank_deposit import NextBankDepositParser
from finchie_parser.pdf import Word

D = Decimal
PAGE_1 = """2026年12月綜合對帳單
帳單期間 2026/12/01~2026/12/31"""
TWD, FX = "123456****7890", "123456****1111"
HEADINGS = "交易日期 49 83 | 摘要 117 134 | 收入 184 201 | 支出 245 262 | 餘額 305 322 | 備註 434 451"
MEMO = "玉山銀行-0012345678901;FT0002"
# The memo of the line at 510 wraps: one row above the line's, one below.
PAGE_2 = words(f"""
339 新臺幣帳戶明細 52 139
369 帳號：{TWD} 43 136 | ｜ 144 152 | TWD 160 180 | ｜ 188 196 | 新臺幣餘額：NT$10,150 204 305
402 {HEADINGS}
431 上期餘額 109 143 | 10,000 303 336
460 12/21 56 75 | 利息存入 109 143 | 300 201 217 | 10,300 303 336 | REF0001 346 443
480 12/28 56 75 | 轉帳支出 109 143 | -50 254 277 | 10,250 303 336 | {MEMO} 346 512
503 INB0001;BPAY 346 407
510 12/30 56 75 | 匯出 117 134 | -100 254 277 | 10,150 303 336
517 GLOBAL;REF0003 344 440
540 外幣帳戶明細 52 127
570 帳號：{FX} 43 136 | ｜ 144 152 | USD 160 180 | ｜ 188 196 | 美元餘額：12.50 204 305
604 {HEADINGS}
""")
# The page breaks after the US$ section's headings.
PAGE_3 = words(f"""
40 {HEADINGS}
60 上期餘額 109 143 | 12.00 301 336
80 12/31 56 75 | 利息存入 109 143 | 0.50 201 217 | 12.50 301 336
110 帳號：{FX} 43 136 | ｜ 144 152 | JPY 160 180 | ｜ 188 196 | 日圓餘額：1,000 204 305
140 {HEADINGS}
180 活存口袋明細 52 139 | 新臺幣參考總額：NT$800 200 320
200 旅行基金 52 120
220 序號：AB12C 52 120 | ｜ 125 130 | 開立日期：2026/01/01 135 230 | ｜ 235 240 | 餘額：NT$800 245 300
240 本月無交易紀錄 52 130
300 注意事項 52 90
""")
NEW_YEAR = replaced(PAGE_3, "12/31", "1/1")


def parse(page_3: list[Word] = PAGE_3, page_1: str = PAGE_1, page_2: list[Word] = PAGE_2) -> Statement:
    return deposit(NextBankDepositParser().parse(FakeDocument([page_1], words={1: page_2, 2: page_3}), ocr=None))


def test_nextbank_deposit_reads_a_section_per_account_and_currency_and_each_pocket() -> None:
    statement = parse()
    assert (statement.period_start, statement.closing_date) == (date(2026, 12, 1), date(2026, 12, 31))
    before, end = date(2026, 11, 30), date(2026, 12, 31)
    assert [(a.name, a.number, a.balances) for a in statement.accounts] == [
        ("新臺幣帳戶", TWD, [Balance("TWD", before, D(10000)), Balance("TWD", end, D(10150))]),
        # One account in two currencies: one report, each currency's balances in it.
        (
            "外幣帳戶",
            FX,
            [Balance("USD", before, D("12.00")), Balance("USD", end, D("12.50")), Balance("JPY", end, D(1000))],
        ),
        ("旅行基金", "AB12C", [Balance("TWD", end, D(800))]),
    ]
    # Income before expense; `支出` printed "-50": money out, not a negative expense. A wrapped memo joins its
    # line in printed order, and a transfer's memo names its other side.
    assert deposit_rows(statement.accounts[0].lines) == [
        (date(2026, 12, 21), "利息存入", D(300), LineKind.INTEREST, "REF0001", "", D(10300)),
        (date(2026, 12, 28), "轉帳支出", D(-50), LineKind.OTHER, MEMO, "808 0012345678901", D(10250)),
        (date(2026, 12, 30), "匯出", D(-100), LineKind.OTHER, "INB0001;BPAY GLOBAL;REF0003", "", D(10150)),
    ]
    # Each line in its currency.
    assert [(x.unit, x.amount, x.kind) for x in statement.accounts[1].lines] == [("USD", D("0.50"), LineKind.INTEREST)]
    # The yen has neither lines nor a balance brought forward, the pocket no lines: nothing to check.
    assert statement.checks == [
        Check(f"新臺幣帳戶 {TWD} TWD 餘額", "TWD", D(10150), D(10150)),
        Check(f"外幣帳戶 {FX} USD 餘額", "USD", D("12.50"), D("12.50")),
    ]
    assert statement.balanced


@pytest.mark.parametrize(
    ("memo", "counterparty"),
    [
        # To a payee, by the code in brackets.
        ("轉出至帳戶暱稱(台新銀行 812- 0028881234567890);FT0002", "812 0028881234567890"),
        # A bank it has no code for, by name.
        ("某某銀行-123456;FT0002", "某某銀行 123456"),
    ],
)
def test_nextbank_deposit_reads_the_other_side_of_a_transfer_from_its_memo(memo: str, counterparty: str) -> None:
    statement = parse(page_2=replaced(PAGE_2, MEMO, memo))
    assert deposit_detail(statement.accounts[0].lines[1]).counterparty == counterparty


def test_nextbank_deposit_dates_a_month_and_day_within_a_period_across_a_year_end() -> None:
    statement = parse(NEW_YEAR, page_1="帳單期間 2026/12/15~2027/01/14")
    assert statement.accounts[0].lines[0].date == date(2026, 12, 21)
    assert statement.accounts[1].lines[0].date == date(2027, 1, 1)


@pytest.mark.parametrize(
    ("page_3", "error"),
    [
        # Under the yen section's headings, which has no lines.
        ([*PAGE_3, *words("160 STRAY 346 400")], "no line next to it"),
        (NEW_YEAR, "outside the statement period"),
        # A pocket's lines, until their layout is seen.
        ([w for w in PAGE_3 if w.text != "本月無交易紀錄"] + words("240 12/05 56 75 | 轉入 109 143"), "pocket"),
    ],
)
def test_nextbank_deposit_refuses_what_it_cannot_place(page_3: list[Word], error: str) -> None:
    with pytest.raises(LayoutError, match=error):
        parse(page_3)
