"""CTBC's bank statement. Numbers are synthetic (ADR 0006). Its text layer spells only digits, so the
fixtures are two layers, as the bank's PDF reads: positioned digits, and the Chinese an OCR reads beside
them, its boxes about 3 points above the text-layer row they share."""

from dataclasses import replace
from datetime import date
from decimal import Decimal

import pytest
from fakes import FakeDocument, FakeOcr, check, deposit, deposit_detail, replaced, words

from finchie_parser.errors import ConfigurationError, LayoutError
from finchie_parser.model import Balance, LineKind, Statement
from finchie_parser.ocr import OcrLine
from finchie_parser.parsers.ctbc_deposit import CtbcDepositParser
from finchie_parser.pdf import Word

D = Decimal
PAGE_1 = """P 1 2
2026/09/13 2026/10/12
https://www.ctbcbank.com/twrbo/zh_tw/index.html"""
SAVINGS, DIGITAL, DOLLARS = "11111**2222*", "33333**4444*", "55555**6666*"


def said(table: str) -> list[OcrLine]:
    """OCR boxes, a printed row to a line: the top of its text-layer words, then each box as `text left`."""
    boxes = []
    for line in table.strip().splitlines():
        top, _, row = line.strip().partition(" ")
        for box in row.split(" | "):
            text, left = box.rsplit(" ", 1)
            boxes.append(OcrLine(text, float(top) - 9, float(top) + 3, float(left)))
    return boxes


TEXT = words(f"""
199 {SAVINGS} 133 181 | 26 283 292
210 {DIGITAL} 133 181 | 15,124 268 292
298 {DOLLARS} 133 181 | 0.00 277 292
429 {DIGITAL} 40 88 | 15,115 512 536
440 2026/09/21 107 146 | 9 438 442 | 15,124 512 536
450 0 354 359 | 1 426 430
464 0 367 371 | 9 438 442 | 15,124 512 536
""")
# At 285, `幣別` merged with its neighbour, as OCR sometimes reads it: the currency is found by name.
OCR = said("""
170 台幣存款帳戶 32
186 帳戶種類 35 | 帳號 160 | 帳戶餘額 253
199 活儲有摺 34
210 台幣數二 34
268 外幣存款帳戶 32
285 帳戶種類 35 | 帳號幣別 160 | 帳戶餘額 253
298 外幣活期 35 | 美元 190
400 台幣無摺帳戶交易明細 33
416 帳號 34 | 日期 126 | 摘要 264 | 支出 352 | 存入 423 | 帳戶餘額 501
429 上期結餘 249
440 利息 264
450 本次合計 248 | 支出0筆 331 | 存入1筆 402
464 本期結餘 248
500 優惠權益與服務 256
""")


def parse(text: list[Word] = TEXT, ocr: list[OcrLine] = OCR) -> Statement:
    return deposit(CtbcDepositParser().parse(FakeDocument([PAGE_1], words={1: text}), ocr=FakeOcr({1: ocr})))


def renamed(old: str, new: str, left: float | None = None) -> list[OcrLine]:
    return [replace(o, text=new, left=o.left if left is None else left) if o.text == old else o for o in OCR]


def test_ctbc_deposit_reads_the_holdings_from_ocr_and_a_block_of_lines_from_the_balance_brought_forward() -> None:
    statement = parse()
    assert (statement.period_start, statement.closing_date) == (date(2026, 9, 13), date(2026, 10, 12))
    end = date(2026, 10, 12)
    # Names and currencies from OCR.
    assert [(a.name, a.number, a.balances[-1]) for a in statement.accounts] == [
        ("活儲有摺", SAVINGS, Balance("TWD", end, D(26))),
        ("台幣數二", DIGITAL, Balance("TWD", end, D(15124))),
        ("外幣活期", DOLLARS, Balance("USD", end, D("0.00"))),
    ]
    digital = statement.accounts[1]
    assert digital.balances[0] == Balance("TWD", date(2026, 9, 12), D(15115))
    assert [(x.date, x.description, x.amount, x.kind, deposit_detail(x).balance) for x in digital.lines] == [
        (date(2026, 9, 21), "利息", D(9), LineKind.INTEREST, D(15124))
    ]
    assert check(statement, f"台幣數二 {DIGITAL} TWD 本期結餘").balanced
    # The other accounts print no lines here: nothing to check them against.
    assert len(statement.checks) == 1


def test_ctbc_deposit_reads_a_balance_right_of_the_number_whatever_digits_the_account_kind_has() -> None:
    # Until mid-2026 `台幣數二` was `MyWay數2`, whose MyWay and 2 the text layer holds.
    digital = parse(words("210 MyWay 37 63 | 2 71 75") + TEXT, renamed("台幣數二", "MyWay數2")).accounts[1]
    assert (digital.name, digital.number, digital.balances[-1].amount) == ("MyWay數2", DIGITAL, D(15124))


def test_ctbc_deposit_keeps_a_reference_number_in_the_description_out_of_the_amounts() -> None:
    # `網購退支付寶` and its order number: the text layer holds the number, left of the amounts' columns.
    text = [w for w in TEXT if w.top != 440]
    text += words("440 2026/09/21 107 146 | 5000000001234567 214 283 | 9 438 442 | 15,124 512 536")
    [line] = parse(text, renamed("利息", "網購退支付寶5000000001234567", left=162)).accounts[1].lines
    assert (line.description, line.amount) == ("網購退支付寶5000000001234567", D(9))


def test_ctbc_deposit_without_ocr_is_a_configuration_error_not_a_layout_change() -> None:
    assert CtbcDepositParser.needs_ocr
    with pytest.raises(ConfigurationError, match="need OCR"):
        CtbcDepositParser().parse(FakeDocument([PAGE_1], words={1: TEXT}), ocr=None)


@pytest.mark.parametrize(
    ("text", "ocr", "error"),
    [
        (TEXT, renamed("美元", "瑞典克朗"), "no known currency"),
        (replaced(TEXT, "15,124", "15,125", top=464), OCR, "differs from its holding"),
    ],
)
def test_ctbc_deposit_refuses_an_unknown_currency_and_a_closing_balance_that_differs_from_the_holding(
    text: list[Word], ocr: list[OcrLine], error: str
) -> None:
    with pytest.raises(LayoutError, match=error):
        parse(text, ocr)
