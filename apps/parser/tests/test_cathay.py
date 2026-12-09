from datetime import date
from decimal import Decimal

import pytest
from fakes import FakeDocument, account, card, card_rows, check

from finchie_parser.errors import LayoutError
from finchie_parser.model import AccountKind, Balance, CardBill, Check, Expiry, LapseRule, LineKind
from finchie_parser.parsers import Parsed
from finchie_parser.parsers.cathay import CathayParser

D = Decimal
PAGE_1 = """信用卡帳單 115年04月
王Ｏ明 先生
115/04/01 80,000"""


def page(*rows: str, total: str) -> str:
    """Page 2: its rows, then the new charges, the total due, and the auto-debit notice, each `total`."""
    notice = f"◎ 您的新臺幣帳款將於 115/04/17 (遇假日順延)之次一營業日自帳號扣款{total}元整"
    return "\n".join(
        ["您本月消費明細如下：", *rows, f"正卡本期消費 {total}", f"本期應繳總額 {total}", notice, "國泰世華CUBE App"]
    )


CAFE = "03/12 03/14 CAFE PARIS 600 4321 FR EUR 17.50 03/12"
FEE = "03/12 04/01 國外交易手續費 -CAFEPA 9 4321"
PAGE_2 = page(
    "上期帳單總額 500",
    "03/18 03/18 本行自動扣繳 -500",
    "繳款小計 -500",
    "03/05 03/08 測試計程車隊 250 4321 TW TWD",
    "03/09 03/10 台灣麥當勞ＭＯＰ－１ 180 4321 8765 TW TWD",
    CAFE,
    total="1,030",
)
PAYMENTS_PAGE = page(
    "上期帳單總額 1,500",
    "03/18 03/18 本行自動扣繳 -500",
    "03/20 03/20 ATM轉帳 822 -1,000",
    "繳款小計 -1,500",
    "03/05 03/08 測試計程車隊 250 4321 TW TWD",
    total="250",
)
# 信用卡回饋總覽 on page 1; its headings are unmapped glyphs, so only the row and the note are text.
POINTS = """小樹點(信用卡) 3,177 29 0 0 3,206
◎提醒您，您有88點小樹點(信用卡)於本月到期；共計有669點小樹點(信用卡)將於116年3月31日前陸續到期。"""


def parse(page_2: str = PAGE_2, page_1: str = PAGE_1) -> Parsed:
    return CathayParser().parse(FakeDocument([page_1, page_2]), ocr=None)


def test_cathay_reads_the_bill_and_its_rows_with_and_without_wallet_card() -> None:
    statement = card(parse())
    assert statement.closing_date == date(2026, 4, 1)
    assert statement.card_bill == CardBill(date(2026, 4, 17), "TWD", D(1030))
    assert statement.checks == [Check("本期消費", "TWD", D(1030), D(1030)), Check("繳款小計", "TWD", D(-500), D(-500))]
    # Foreign amounts only for a foreign currency.
    assert card_rows(statement) == [
        ("本行自動扣繳", LineKind.PAYMENT, D(-500), "", "", "", None),
        ("測試計程車隊", LineKind.PURCHASE, D(250), "4321", "TW", "", None),
        ("台灣麥當勞MOP-1", LineKind.PURCHASE, D(180), "4321", "TW", "", None),
        ("CAFE PARIS", LineKind.PURCHASE, D(600), "4321", "FR", "EUR", D("17.50")),
    ]
    # No points table: no points account.
    assert [a.kind for a in statement.accounts] == [AccountKind.CREDIT_CARD]
    assert CathayParser().matches_text(FakeDocument([PAGE_1, PAGE_2]))


def test_cathay_without_a_printed_subtotal_is_a_layout_error() -> None:
    # Unrecognized rows and no subtotal would otherwise reconcile as 0 == 0 with no transactions.
    unreadable = "\n".join(line for line in PAGE_2.splitlines() if not line.startswith(("03/", "正卡")))
    with pytest.raises(LayoutError, match="本期消費"):
        parse(unreadable)


def test_cathay_reads_fees_without_country_or_currency_and_foreign_refunds_and_fee_refunds() -> None:
    # A tax-free refund prints a negative foreign amount, and the fee charged on the purchase comes back as a
    # negative 國外退貨手續費 line.
    statement = card(
        parse(
            page(
                CAFE,
                FEE,
                "04/01 04/01 CUBE 卡年費優惠 0 4321",
                "03/20 04/01 國外退貨手續費 -TAXFRE -1 4321",
                "03/20 03/24 TAX FREE REFUND SHOP -95 4321 FR EUR -2.80 03/22",
                total="513",
            )
        )
    )
    assert card_rows(statement)[1:] == [
        ("國外交易手續費 -CAFEPA", LineKind.FOREIGN_TRANSACTION_FEE, D(9), "4321", "", "", None),
        ("CUBE 卡年費優惠", LineKind.ANNUAL_FEE, D(0), "4321", "", "", None),
        ("國外退貨手續費 -TAXFRE", LineKind.FOREIGN_TRANSACTION_FEE, D(-1), "4321", "", "", None),
        ("TAX FREE REFUND SHOP", LineKind.REFUND, D(-95), "4321", "FR", "EUR", D("-2.80")),
    ]
    # No 繳款小計 printed: nothing to check payments against.
    assert [c.name for c in statement.checks] == ["本期消費"]
    assert statement.balanced


def test_cathay_reads_payments_whose_description_has_digits() -> None:
    parsed = parse(PAYMENTS_PAGE)
    payments = [(x.description, x.amount) for x in card(parsed).accounts[0].lines if x.kind is LineKind.PAYMENT]
    assert payments == [("本行自動扣繳", D(-500)), ("ATM轉帳 822", D(-1000))]
    assert check(card(parsed), "繳款小計").balanced
    assert parsed.warnings == []


def test_cathay_checks_payments_against_the_printed_subtotal_on_their_own() -> None:
    parsed = parse(PAYMENTS_PAGE.replace("繳款小計 -1,500", "繳款小計 -2,000"))
    statement = card(parsed)
    assert check(statement, "繳款小計") == Check("繳款小計", "TWD", D(-1500), D(-2000))
    assert not statement.balanced
    # The new charges still balance: payments are not part of them.
    assert check(statement, "本期消費").balanced
    assert parsed.warnings == []


def test_cathay_reads_its_points_and_what_lapses_by_when() -> None:
    parsed = parse(page_1=PAGE_1 + "\n" + POINTS)
    statement = card(parsed)
    points = account(statement, AccountKind.POINTS)
    assert points.balances == [Balance("小樹點(信用卡)", date(2026, 4, 1), D(3206))]
    # The closing month's by its last day; the next twelve months' together, that month's included.
    assert points.expiries == [
        Expiry("小樹點(信用卡)", D(88), date(2026, 4, 30)),
        Expiry("小樹點(信用卡)", D(669), date(2027, 3, 31)),
    ]
    # Three years by month from the month after they are added: the month before a bill closing on the 1st.
    assert points.lapse_rules == [LapseRule("小樹點(信用卡)", months_after_closing=35)]
    assert check(statement, "小樹點(信用卡)").balanced
    assert parsed.warnings == []


def test_cathay_takes_redeemed_points_off_and_reports_points_that_do_not_add_up_as_a_check() -> None:
    parsed = parse(page_1=PAGE_1 + "\n小樹點(信用卡) 3,161 107 0 100 3,170")
    statement = card(parsed)
    points = account(statement, AccountKind.POINTS)
    assert points.balances == [Balance("小樹點(信用卡)", date(2026, 4, 1), D(3170))]
    # Only columns with a figure are lines, under the bill's labels, on the closing date; points used are negative.
    assert [(x.date, x.description, x.kind, x.amount) for x in points.lines] == [
        (date(2026, 4, 1), "本期新增/扣除", LineKind.EARN, D(107)),
        (date(2026, 4, 1), "本期兌/轉換", LineKind.REDEEM, D(-100)),
    ]
    assert check(statement, "小樹點(信用卡)") == Check("小樹點(信用卡)", "小樹點(信用卡)", D(3168), D(3170))
    assert not statement.balanced
    assert parsed.warnings == []


def test_cathay_takes_points_redeemed_against_the_bill_as_a_rebate() -> None:
    page_2 = PAGE_2.replace("正卡本期消費 1,030", "03/20 03/21 小樹點折抵 -30 4321 TW TWD\n正卡本期消費 1,000")
    statement = card(parse(page_2))
    assert [(x.description, x.kind) for x in statement.accounts[0].lines if x.amount == -30] == [
        ("小樹點折抵", LineKind.REBATE)
    ]
    assert check(statement, "本期消費").balanced
