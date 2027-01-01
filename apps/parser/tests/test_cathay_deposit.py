"""Cathay's e-passbook (`電子存摺`). Numbers and names are synthetic (ADR 0006); word positions follow the
passbook's layout: cover page with account number and type, then 22-line passbook pages where each line
has optional remarks half a row above and description and counterparty details half a row below."""

from datetime import date
from decimal import Decimal

import pytest
from fakes import FakeDocument, check, deposit, deposit_rows, replaced, words

from finchie_parser.errors import LayoutError
from finchie_parser.model import Balance, LineKind, Statement
from finchie_parser.parsers.cathay_deposit import CathayDepositParser
from finchie_parser.pdf import Word

D = Decimal
ACCOUNT = "123-45-678901-2"
COVER = f"""開戶日期：2020年01月01日
臺幣存款
帳號 | {ACCOUNT} 類別 | 數位存款帳戶１—１類
銀行代號 | 013"""

HEADINGS = words("""
90.6 匯率 378.6 396.8 | 備註 466.8 485
97 行次 55.5 73.5 | 日期 96 114 | 提出 163.6 181.6 | 存入 240.9 258.9 | 餘額 318.1 336.1
104.1 說明 378.6 396.6 | 交易資訊 459.1 495.1
""")
# A card bill's auto-debit, remarks above and description below; interest; a transfer out with the bank code,
# account number, and merchant in `交易資訊`; a transfer in with its counterparty only; then an unused line
# number and the page's foot.
LINES = words("""
122.6 國泰世華卡 418.5 457.2 | 信用卡款 459.1 490
128.4 1 62.5 67 | 2026/05/19 82.5 125 | 500 191.3 204.8 | 9,500 334.8 359.3
134.2 信用卡款 372.2 403.1
160.6 2 62.2 67.2 | 2026/06/20 82.5 125 | 50 273.1 282.1 | 9,550 334.8 359.3
166.4 存款息 372.2 395.4
192.9 3 62.2 67.2 | 2026/07/16 82.5 125 | 350 191.3 204.8 | 9,200 334.8 359.3
198.7 網銀轉帳 372.2 403.1 | (013)0000111122223333範＊商店 418.5 520.9
225.1 4 62.2 67.2 | 2026/08/18 82.5 125 | 10,000 257.6 282.1 | 19,200 334.8 359.3
230.9 跨行轉入 372.2 403.1 | (812)0012345***678901 418.5 502.3
257.4 5 62.2 67.2
740.6 20 60 69
744.4 1 534.4 542.1
""")


def parse(page: list[Word], page_text: str = f"帳號：{ACCOUNT}") -> Statement:
    return deposit(CathayDepositParser().parse(FakeDocument([COVER, page_text], words={1: page}), ocr=None))


def test_cathay_deposit_reads_cover_lines_and_counterparties() -> None:
    statement = parse(HEADINGS + LINES)
    assert (statement.institution, statement.period_start, statement.closing_date) == (
        "cathay",
        date(2026, 5, 19),
        date(2026, 8, 18),
    )
    (account,) = statement.accounts
    assert (account.number, account.name) == (ACCOUNT, "數位存款帳戶1—1類")
    # The balance before the first line opens the passbook, on the day before it.
    assert account.balances == [
        Balance("TWD", date(2026, 5, 18), D(10000)),
        Balance("TWD", date(2026, 8, 18), D(19200)),
    ]
    assert check(statement, f"數位存款帳戶1—1類 {ACCOUNT} TWD 餘額").balanced
    assert {line.unit for line in account.lines} == {"TWD"}
    assert deposit_rows(account.lines) == [
        (date(2026, 5, 19), "信用卡款", D(-500), LineKind.OTHER, "國泰世華卡 信用卡款", "", D(9500)),
        (date(2026, 6, 20), "存款息", D(50), LineKind.INTEREST, "", "", D(9550)),
        (date(2026, 7, 16), "網銀轉帳", D(-350), LineKind.OTHER, "範*商店", "013 0000111122223333", D(9200)),
        (date(2026, 8, 18), "跨行轉入", D(10000), LineKind.OTHER, "", "812 0012345***678901", D(19200)),
    ]


def test_cathay_deposit_catches_a_running_balance_that_does_not_add_up() -> None:
    statement = parse(HEADINGS + replaced(LINES, "19,200", "19,000"))
    (only,) = statement.checks
    assert (only.name, only.balanced) == (f"數位存款帳戶1—1類 {ACCOUNT} TWD 2026-08-18 跨行轉入 的餘額", False)
    assert not statement.balanced


def test_cathay_deposit_refuses_an_empty_passbook_or_mismatched_page_account() -> None:
    with pytest.raises(LayoutError, match="no transactions"):
        parse(HEADINGS)
    with pytest.raises(LayoutError, match="cover is"):
        parse(HEADINGS + LINES, page_text="帳號：999-99-999999-9")
