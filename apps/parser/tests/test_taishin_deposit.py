"""Taishin's combined statement. Numbers and names are synthetic (ADR 0006); word positions follow the
bank's layout: the account summaries, a foreign currency half a row above its account, and tables of
lines whose headings carry over a page break."""

from datetime import date
from decimal import Decimal

import pytest
from fakes import FakeDocument, deposit, deposit_rows, replaced, words

from finchie_parser.errors import LayoutError
from finchie_parser.model import Balance, Check, LineKind, Statement
from finchie_parser.parsers.taishin_deposit import TaishinDepositParser
from finchie_parser.pdf import Word

D = Decimal
PAGE_1 = """台 新 銀 行 綜 合 對 帳 單 2026年09月
資料期間：2026/09/01~2026/09/30"""
SAVINGS, RICHART, DOLLARS = "123456****7890", "654321****0987", "11111****222"

# The same account's US$ and yen, each a summary row of its own.
SUMMARIES = words(f"""
268 新臺幣帳戶概要區 47 122
287 帳號類別 78 113 | 帳戶號碼 163 198 | 帳戶餘額 433 468 | 備註 509 526
304 新臺幣活存 50 93 | {SAVINGS} 150 211 | $5,000 458 486
321 新臺幣活存 50 93 | {RICHART} 150 211 | $12,000 453 486 | Richart 521 545
339 合計 47 65 | $17,000 451 484
430 外幣帳戶概要區 47 113
448 帳戶餘額 404 438 | 帳戶餘額 458 493
454 帳號類別 56 90 | 帳戶號碼 116 151 | 幣別/匯率 356 392 | 備註 529 546
462 (原幣) 410 433 | (新臺幣) 460 492
477 USD 366 382
484 外幣活存 56 90 | {DOLLARS} 108 160 | $10.50 425 445 | $330 481 499 | Richart 513 538
491 31.420 362 386
508 合計 47 65 | $330 486 494
523 JPY 366 382
530 外幣活存 56 90 | {DOLLARS} 108 160 | $1,000 420 445 | $64 481 499 | Richart 513 538
537 0.2050 362 386
""")
AMOUNTS = "支出金額 272 306 | 存入金額 331 366 | 帳戶餘額 396 430 | 備註 489 507"
# A withdrawal under `支出金額`, then a deposit under `存入金額`.
TWD_LINES = words(f"""
636 新臺幣帳戶的往來明細 49 142
654 帳號 75 92 | 日期 135 152 | 摘要 185 203 | 支票號碼 222 257
654 {AMOUNTS}
671 {RICHART} 53 114 | 2026/09/22 124 163 | 媒體轉帳 177 211 | $3,000 293 317 | $9,000 414 446 | 台新卡費 450 490
688 {RICHART} 53 114 | 2026/09/30 124 163 | 存款息 181 207 | $3,000 353 377 | $12,000 414 446
""")
# On the next page: the table's headings, then a line printing an amount in both columns.
FX_PAGE = words(f"""
40 外幣帳戶的往來明細 49 133
58 帳號 75 92 | 日期 135 152 | 摘要 185 203 | 幣別 231 248
58 {AMOUNTS}
75 {DOLLARS} 57 109 | 2026/09/01 124 163 | INTEREST 175 213 | USD 231 247 | $0.10 297 317 | $0.60 357 377
75 $10.50 427 446
92 {DOLLARS} 57 109 | 2026/09/15 124 163 | 外幣轉入 175 213 | JPY 231 247 | $1,000 357 377 | $1,000 427 446
""")


def parse(pages: dict[int, list[Word]]) -> Statement:
    return deposit(TaishinDepositParser().parse(FakeDocument([PAGE_1], words=pages), ocr=None))


def test_taishin_deposit_reads_every_account_from_the_summaries_and_its_lines_in_each_currency() -> None:
    statement = parse({1: SUMMARIES + TWD_LINES, 2: FX_PAGE})
    assert (statement.period_start, statement.closing_date) == (date(2026, 9, 1), date(2026, 9, 30))
    end = date(2026, 9, 30)
    assert [(a.name, a.number, a.balances) for a in statement.accounts] == [
        ("新臺幣活存", SAVINGS, [Balance("TWD", end, D(5000))]),
        ("新臺幣活存 Richart", RICHART, [Balance("TWD", end, D(12000))]),
        # The original currencies' balances, not their NT$ worth.
        ("外幣活存 Richart", DOLLARS, [Balance("USD", end, D("10.50")), Balance("JPY", end, D(1000))]),
    ]
    assert deposit_rows(statement.accounts[1].lines) == [
        (date(2026, 9, 22), "媒體轉帳", D(-3000), LineKind.OTHER, "台新卡費", "", D(9000)),
        (date(2026, 9, 30), "存款息", D(3000), LineKind.INTEREST, "", "", D(12000)),
    ]
    # One report for an account in two currencies, with the lines of both; across a page break, a line
    # with amounts in both columns nets them.
    dollars = statement.accounts[2].lines
    assert [x.unit for x in dollars] == ["USD", "JPY"]
    assert deposit_rows(dollars) == [
        (date(2026, 9, 1), "INTEREST", D("0.50"), LineKind.INTEREST, "", "", D("10.50")),
        (date(2026, 9, 15), "外幣轉入", D(1000), LineKind.OTHER, "", "", D(1000)),
    ]
    # Each account and currency checked; one without lines left alone.
    assert statement.checks == [
        Check(f"新臺幣活存 Richart {RICHART} TWD 帳戶餘額", "TWD", D(12000), D(12000)),
        Check(f"外幣活存 Richart {DOLLARS} USD 帳戶餘額", "USD", D("10.50"), D("10.50")),
        Check(f"外幣活存 Richart {DOLLARS} JPY 帳戶餘額", "JPY", D(1000), D(1000)),
    ]
    assert statement.balanced


def test_taishin_deposit_flags_only_the_currency_whose_lines_do_not_add_up() -> None:
    # The yen balance the summary prints is not where the yen lines lead.
    statement = parse({1: replaced(SUMMARIES, "$1,000", "$1,100", top=530) + TWD_LINES, 2: FX_PAGE})
    assert [(c.unit, c.balanced) for c in statement.checks] == [("TWD", True), ("USD", True), ("JPY", False)]
    assert not statement.balanced


@pytest.mark.parametrize(
    ("page", "error"),
    [
        # Lines of an account the summaries do not list.
        ([w for w in SUMMARIES if w.top != 304] + replaced(TWD_LINES, RICHART, SAVINGS), "do not list"),
        # A foreign account without its currency.
        ([w for w in SUMMARIES if w.text != "USD"], "no single currency"),
    ],
)
def test_taishin_deposit_refuses_what_it_cannot_place(page: list[Word], error: str) -> None:
    with pytest.raises(LayoutError, match=error):
        parse({1: page})
