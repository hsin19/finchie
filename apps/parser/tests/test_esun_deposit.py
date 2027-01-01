"""E.SUN's combined statement. Fixture text, numbers, and names are synthetic (ADR 0006); word positions
follow the bank's layout, where only a column tells a withdrawal from a deposit."""

from datetime import date
from decimal import Decimal

import pytest
from fakes import FakeDocument, check, deposit, deposit_rows, replaced, words

from finchie_parser.errors import LayoutError
from finchie_parser.model import Balance, Check, LineKind, Statement
from finchie_parser.parsers.esun_deposit import EsunDepositParser
from finchie_parser.pdf import Word

D = Decimal
PAGE_1 = """2026年09月 綜 合 對 帳 單
資料參考日：2026/09/30
對帳單期間：2026/09/01－2026/09/30
親愛的 王＊明 您好，"""

PAGE_2 = """存款 資料日期:2026/09/30
項目 銀行帳號 幣別 存款餘額(元)
臺幣活存 1234567***890 TWD 1,200.00
外幣活存 7654321***098 USD 12.34
幣別說明：新臺幣(TWD)、美元(USD)
臺幣活存交易明細"""

TABLE = words("""
240 銀行帳號 35 71 | 1234567***890 80 145
260 交易日期 35 67 | 摘要 118 134 | 提款 208 224 | 存款 293 309
260 轉入帳戶/備註 321 373 | 對方帳號 406 438 | 餘額 558 574
""")
# A deposit sits under `存款`, a withdrawal under `提款`; the balance is always the right-most amount.
ATM_IN = words("""
279 115/09/03 35 73 | ＡＴＭ跨行轉 86 134 | 500.00 297 317 | 永*銀行 333 361
279 807 388 399 | 0000000000***123 402 455 | 1,500.00 553 574
""")
CARD_OUT = words("299 115/09/10 35 72 | 玉山卡款扣繳 86 134 | 300.00 201 232 | 王*明 337 357 | 1,200.00 533 574")


def parse(*rows: list[Word], table: list[Word] = TABLE) -> Statement:
    page = [*table, *(word for row in rows for word in row)]
    return deposit(EsunDepositParser().parse(FakeDocument([PAGE_1, PAGE_2], words={1: page}), ocr=None))


def test_esun_deposit_reads_every_account_and_tells_withdrawals_from_deposits_by_their_column() -> None:
    statement = parse(ATM_IN, CARD_OUT)
    assert (statement.institution, statement.period_start, statement.closing_date) == (
        "esun",
        date(2026, 9, 1),
        date(2026, 9, 30),
    )
    # No opening balance printed: only the closing one, on the statement's last day.
    assert [(a.name, a.number, a.balances) for a in statement.accounts] == [
        ("臺幣活存", "1234567***890", [Balance("TWD", date(2026, 9, 30), D("1200.00"))]),
        ("外幣活存", "7654321***098", [Balance("USD", date(2026, 9, 30), D("12.34"))]),
    ]
    lines = statement.accounts[0].lines
    assert {line.unit for line in lines} == {"TWD"}
    # The note and the other side's account kept apart.
    assert deposit_rows(lines) == [
        (date(2026, 9, 3), "ATM跨行轉", D("500.00"), LineKind.OTHER, "永*銀行", "807 0000000000***123", D("1500.00")),
        (date(2026, 9, 10), "玉山卡款扣繳", D("-300.00"), LineKind.OTHER, "王*明", "", D("1200.00")),
    ]
    # The US$ account has no lines and no opening balance: nothing to check it against.
    assert statement.accounts[1].lines == []
    assert statement.checks == [Check("臺幣活存 1234567***890 TWD 存款餘額", "TWD", D("1200.00"), D("1200.00"))]
    assert statement.balanced


def test_esun_deposit_flags_lines_that_do_not_reach_the_printed_balance() -> None:
    # The withdrawal dropped: the deposit's running balance no longer leads to the closing balance.
    statement = parse(ATM_IN)
    closing = check(statement, "臺幣活存 1234567***890 TWD 存款餘額")
    assert (closing.computed, closing.stated, closing.balanced) == (D("1500.00"), D("1200.00"), False)
    assert not statement.balanced


@pytest.mark.parametrize(
    ("rows", "table", "error"),
    [
        # Lines of an account the balances do not list.
        ([ATM_IN], replaced(TABLE, "1234567***890", "9999999***999"), "do not list"),
        # A row without its amount and balance.
        (
            [words("279 115/09/03 35 73 | ＡＴＭ跨行轉 86 134 | 1,500.00 553 574")],
            TABLE,
            "expected an amount and a balance",
        ),
    ],
)
def test_esun_deposit_refuses_rows_it_cannot_place(rows: list[list[Word]], table: list[Word], error: str) -> None:
    with pytest.raises(LayoutError, match=error):
        parse(*rows, table=table)
