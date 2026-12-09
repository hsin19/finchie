from datetime import date
from decimal import Decimal

import pytest
from fakes import FakeDocument, account, card, card_lines, card_rows, check

from finchie_parser.model import AccountKind, Balance, CardBill, Expiry, LapseRule, LineKind
from finchie_parser.parsers import Parsed
from finchie_parser.parsers.taishin import TaishinParser

D = Decimal
PAGE_1 = """115年 03月 信用卡電子帳單
帳 務 資 訊
帳單結帳日 115/04/07
繳款截止日 115/04/22
上期應繳總額 2,000
-已繳退款總額 2,000
=前期餘額 0
+本期新增款項 3,170
=本期累計應繳金額 3,170
本期最低應繳金額 1,000"""

HEADER = "消費日 入帳起息日消費明細 新臺幣金額 外幣折算日 消費地 幣別 外幣金額"
PAGE_2 = f"""{HEADER}
台新銀行帳戶自動轉帳扣繳台新信用
115/03/24 115/03/24 -2,000
卡款
Richart卡(原測試御璽) (卡號末四碼:1111)
115/03/05 115/03/07 統一超商－測試店A9999 TAIPEI 65 TW
非常長的商店名稱股份有限公司A9999
115/03/06 115/03/09 1,500 TW
TAIPEI
115/03/10 115/03/11 BOOKSTORE ONLINEO1234 SEATTL 640 0309 US USD 20.00
115/03/10 115/03/11 國外交易服務費－640.00 10
Richart卡(原測試商務 (卡號末四碼:2222)
115/03/15 115/03/16 HOTEL BOOKINGO9157 Intern -800 SG
信用卡消費折抵_測試百貨股份有限
115/03/16 115/03/18 -45
公司
115/04/07 115/04/07 商務卡年費 1,800 TW
115/04/07 115/04/07 商務卡年費減免 -1,800 TW
115/03/20 115/03/22 健身中心 1,800 TW
自民國115年06月結帳日之次日起，您適用之循環信用利率為5.00%"""

POINTS = """台新Point
亞洲萬里通里數
(信用卡)點數
上期結餘點數/里數 2,175 **
新增回饋 129 **
活動回饋/調整 0 **
本期使用點數/里數 -2,175 **
本期結餘回饋 129 **
■台新Point(信用卡)點數到期提醒：您有129點將於
117/01/31到期，請至台新銀行網站查詢/兌換。"""


def parse(*pages: str, page_1: str = PAGE_1) -> Parsed:
    return TaishinParser().parse(FakeDocument([page_1, *(pages or [PAGE_2])]), ocr=None)


def test_taishin_reads_the_bill_and_joins_wrapped_descriptions() -> None:
    statement = card(parse())
    assert statement.closing_date == date(2026, 4, 7)
    assert statement.card_bill == CardBill(date(2026, 4, 22), "TWD", D(3170))
    # No points table: no points account, and only the bill's own check.
    assert [a.kind for a in statement.accounts] == [AccountKind.CREDIT_CARD]
    assert [(c.name, c.balanced) for c in statement.checks] == [("本期新增款項", True)]
    # A wrapped row's description is the lines above and below it, the one below not read again.
    assert card_rows(statement) == [
        ("台新銀行帳戶自動轉帳扣繳台新信用 卡款", LineKind.PAYMENT, D(-2000), "", "", "", None),
        ("統一超商-測試店A9999 TAIPEI", LineKind.PURCHASE, D(65), "1111", "TW", "", None),
        ("非常長的商店名稱股份有限公司A9999 TAIPEI", LineKind.PURCHASE, D(1500), "1111", "TW", "", None),
        ("BOOKSTORE ONLINEO1234 SEATTL", LineKind.PURCHASE, D(640), "1111", "US", "USD", D("20.00")),
        ("國外交易服務費-640.00", LineKind.FOREIGN_TRANSACTION_FEE, D(10), "1111", "", "", None),
        ("HOTEL BOOKINGO9157 Intern", LineKind.REFUND, D(-800), "2222", "SG", "", None),
        ("信用卡消費折抵_測試百貨股份有限 公司", LineKind.REBATE, D(-45), "2222", "", "", None),
        ("商務卡年費", LineKind.ANNUAL_FEE, D(1800), "2222", "TW", "", None),
        ("商務卡年費減免", LineKind.ANNUAL_FEE, D(-1800), "2222", "TW", "", None),
        ("健身中心", LineKind.PURCHASE, D(1800), "2222", "TW", "", None),
    ]


@pytest.mark.parametrize("wording", ["台新自動扣款", "您的付款已收到,謝謝您!"])
def test_taishin_reads_older_bills_wordings_of_a_payment(wording: str) -> None:
    older = PAGE_2.replace(
        "台新銀行帳戶自動轉帳扣繳台新信用\n115/03/24 115/03/24 -2,000\n卡款", f"115/03/24 115/03/24 {wording} -2,000"
    )
    statement = card(parse(older))
    assert {line.description: line.kind for line in card_lines(statement)}[wording] is LineKind.PAYMENT
    assert check(statement, "本期新增款項").balanced


def test_taishin_reads_refunds_of_foreign_purchases() -> None:
    page_2 = f"""{HEADER}
Richart卡(原測試御璽) (卡號末四碼:1111)
115/03/12 115/03/14 ONLINE MARKET SHANGH 280 0313 CN CNY 60.50
115/03/31 115/04/02 ONLINE MARKET SHANGH -125 0401 CN CNY -27.03"""
    statement = card(parse(page_2, page_1=PAGE_1.replace("3,170", "155")))
    # Not 3 read out of "-27.03": the foreign amount is negative too.
    assert card_rows(statement)[-1] == (
        "ONLINE MARKET SHANGH",
        LineKind.REFUND,
        D(-125),
        "1111",
        "CN",
        "CNY",
        D("-27.03"),
    )
    assert check(statement, "本期新增款項").balanced


def test_taishin_never_joins_a_description_across_a_page_break() -> None:
    # The last row of page 2 has its description on the line above; page 3 opens with the statement's header,
    # which names the due date.
    page_2 = f"""{HEADER}
Richart卡(原測試御璽) (卡號末四碼:1111)
115/03/05 115/03/07 統一超商－測試店A9999 TAIPEI 65 TW
網路商店退款
115/03/06 115/03/09 -40 TW"""
    page_3 = f"""繳款截止日 115/04/22
{HEADER}
115/03/20 115/03/22 健身中心 1,800 TW"""
    statement = card(parse(page_2, page_3, page_1=PAGE_1.replace("3,170", "1,825")))
    assert [row[:4] for row in card_rows(statement)] == [
        ("統一超商-測試店A9999 TAIPEI", LineKind.PURCHASE, D(65), "1111"),
        ("網路商店退款", LineKind.REFUND, D(-40), "1111"),
        ("健身中心", LineKind.PURCHASE, D(1800), "1111"),
    ]
    assert check(statement, "本期新增款項").balanced


def test_taishin_reads_its_points_with_used_points_printed_negative() -> None:
    parsed = parse(page_1=PAGE_1 + "\n" + POINTS)
    statement = card(parsed)
    points = account(statement, AccountKind.POINTS)
    assert points.balances == [Balance("台新Point(信用卡)", date(2026, 4, 7), D(129))]
    assert [(x.unit, x.description, x.kind, x.amount) for x in points.lines] == [
        ("台新Point(信用卡)", "新增回饋", LineKind.EARN, D(129)),
        ("台新Point(信用卡)", "本期使用點數/里數", LineKind.REDEEM, D(-2175)),
    ]
    assert points.expiries == [Expiry("台新Point(信用卡)", D(129), date(2028, 1, 31))]
    # Two years, purged yearly at the end of the month the reminder dates: a year ends the month before.
    assert points.lapse_rules == [LapseRule("台新Point(信用卡)", purge_last_month=12, purge_years=2)]
    assert [c.name for c in statement.checks] == ["本期新增款項", "台新Point(信用卡)"]
    assert statement.balanced
    assert parsed.warnings == []


def test_taishin_takes_the_expiry_only_from_its_reminder() -> None:
    promotion = "活動期間您有500點將於117/12/31到期前加碼回饋。\n"
    expiries = account(card(parse(page_1=PAGE_1 + "\n" + promotion + POINTS)), AccountKind.POINTS).expiries
    assert [(e.amount, e.by) for e in expiries] == [(D(129), date(2028, 1, 31))]


def test_taishin_reads_each_column_with_figures_as_a_program_under_its_name_of_the_time() -> None:
    # Before 2022-07 the points were 大集大利點數; a card that earns miles fills the second column.
    old = """准及調整額度之權利。
大集大利點數 亞洲萬里通里數
上期結餘點數/里數 0 1,000
新增回饋 0 200
活動回饋/調整 0 0
本期使用點數/里數 0 -300
本期結餘回饋 0 900
■【大集大利點數到期提醒】 您有0點將於110/01/31到期,請至下述網址查詢/兌換。"""
    parsed = parse(page_1=PAGE_1 + "\n" + old)
    statement = card(parsed)
    points = account(statement, AccountKind.POINTS)
    assert [(b.unit, b.amount) for b in points.balances] == [("大集大利點數", D(0)), ("亞洲萬里通里數", D(900))]
    assert points.expiries == [Expiry("大集大利點數", D(0), date(2021, 1, 31))]
    # Neither the old program's terms nor the miles' are known.
    assert points.lapse_rules == []
    assert [(x.unit, x.amount) for x in points.lines] == [("亞洲萬里通里數", D(200)), ("亞洲萬里通里數", D(-300))]
    assert [(c.name, c.unit, c.balanced) for c in statement.checks[1:]] == [
        ("大集大利點數", "大集大利點數", True),
        ("亞洲萬里通里數", "亞洲萬里通里數", True),
    ]
    assert parsed.warnings == []


def test_taishin_reports_points_that_do_not_add_up_as_an_unbalanced_check() -> None:
    parsed = parse(page_1=PAGE_1 + "\n" + POINTS.replace("本期結餘回饋 129 **", "本期結餘回饋 130 **"))
    program = check(card(parsed), "台新Point(信用卡)")
    assert (program.unit, program.computed, program.stated, program.balanced) == (
        "台新Point(信用卡)",
        D(129),
        D(130),
        False,
    )
    assert parsed.warnings == []


def test_taishin_takes_cash_back_as_a_rebate() -> None:
    statement = card(parse(PAGE_2.replace("115/03/16 115/03/18 -45", "115/03/16 115/03/18 Richart現金回饋 -45")))
    assert [(x.description, x.kind) for x in card_lines(statement) if x.amount == -45] == [
        ("Richart現金回饋", LineKind.REBATE)
    ]
