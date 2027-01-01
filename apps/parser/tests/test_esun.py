from datetime import date
from decimal import Decimal

from fakes import FakeDocument, account, card, card_lines, card_rows, check

from finchie_parser.model import AccountKind, Balance, CardBill, Expiry, LapseRule, LineKind
from finchie_parser.parsers import Parsed
from finchie_parser.parsers.esun import EsunParser

D = Decimal
PAGE_1 = """親愛的 王＊明 您好：
這是您 115年03月 信用卡帳單，感謝您使用電子帳單讓地球更美麗，
1,226 元 120,000 元
115/04/22 11.88%
1,000 元 至 115/04
115/04/07 12,000 / 120,000 元"""

PAGE_2 = """繳款幣別 上期未繳餘額 本期新增款項 本期應繳總金額 本期最低應繳金額
TWD 0 1,226 1,226 1,000
上期應繳金額： TWD 500
03/24 感謝您辦理本行自動轉帳繳款！ TWD -500
本期費用明細：
04/07 04/07 ＵＢｅａｒ卡一般消費１％現金回饋 TWD -12
本期消費明細：
卡號：4000-XXXX-XXXX-1234（Unicard－正卡）
03/08 03/10 高鐵台北站 TWD 700 A
卡號：5500-XXXX-XXXX-5678（U Bear卡－正卡）
03/12 03/15 連支＊巷口麵店 TWD 120
03/18 03/19 STREAMING*SERVICE USA SAN JOSE 03/19 TWD 300 TWD 300
03/18 03/19 國外交易服務費 TWD 5
03/20 03/21 BOOKSHOP TOKYO 03/20 JPY 2,000 TWD 113
本期合計： TWD 1,226
本期應繳總金額： TWD 1,226"""

# `點數明細` on page 1; its headings are an image, so only the figures are text.
POINTS = """28 點 122 點 0 點 0 點 150 點
※e point統計區間為2026/3/7~2026/4/7。
※您有e point點數即將到期：2026/4共0點、2026/5共35點，將依效期每日到期清除，實際到期點數依系統為準。"""


def parse(page_2: str = PAGE_2, page_1: str = PAGE_1) -> Parsed:
    return EsunParser().parse(FakeDocument([page_1, page_2]), ocr=None)


def test_esun_reads_the_bill_its_cards_and_foreign_amounts() -> None:
    statement = card(parse())
    assert statement.closing_date == date(2026, 4, 7)
    assert statement.card_bill == CardBill(date(2026, 4, 22), "TWD", D(1226))
    # The card account has no balance: the caller takes it from the bill's total due (ADR 0022). Without
    # points, the bill reports only its card account and its own check.
    assert [(a.kind, a.number, a.balances, a.expiries) for a in statement.accounts] == [
        (AccountKind.CREDIT_CARD, "", [], [])
    ]
    assert [(c.name, c.unit, c.stated, c.balanced) for c in statement.checks] == [("本期合計", "TWD", D(1226), True)]
    assert {line.unit for line in card_lines(statement)} == {"TWD"}
    # A foreign merchant billing in TWD has no foreign amount to record.
    assert card_rows(statement) == [
        ("感謝您辦理本行自動轉帳繳款!", LineKind.PAYMENT, D(-500), "", "", "", None),
        ("UBear卡一般消費1%現金回饋", LineKind.REBATE, D(-12), "", "", "", None),
        ("高鐵台北站", LineKind.PURCHASE, D(700), "1234", "", "", None),
        ("連支*巷口麵店", LineKind.PURCHASE, D(120), "5678", "", "", None),
        ("STREAMING*SERVICE USA SAN JOSE", LineKind.PURCHASE, D(300), "5678", "", "", None),
        ("國外交易服務費", LineKind.FOREIGN_TRANSACTION_FEE, D(5), "5678", "", "", None),
        ("BOOKSHOP TOKYO", LineKind.PURCHASE, D(113), "5678", "", "JPY", D(2000)),
    ]


def test_esun_flags_a_statement_that_does_not_add_up() -> None:
    statement = card(parse(PAGE_2.replace("本期合計： TWD 1,226", "本期合計： TWD 1,300")))
    subtotal = check(statement, "本期合計")
    assert (subtotal.computed, subtotal.stated, subtotal.balanced) == (D(1226), D(1300), False)
    assert not statement.balanced


def test_esun_reads_its_e_points_and_each_months_expiring_ones() -> None:
    parsed = parse(page_1=PAGE_1 + "\n" + POINTS)
    statement = card(parsed)
    points = account(statement, AccountKind.POINTS)
    assert (points.number, points.balances) == ("", [Balance("e point", date(2026, 4, 7), D(150))])
    lines = [(x.date, x.unit, x.description, x.kind, x.amount) for x in points.lines]
    assert lines == [(date(2026, 4, 7), "e point", "本期加點", LineKind.EARN, D(122))]
    assert points.expiries == [Expiry("e point", D(0), date(2026, 4, 30)), Expiry("e point", D(35), date(2026, 5, 31))]
    # A year from the day added, in the month before the bill's or its own: by the 11th month's end at most.
    assert points.lapse_rules == [LapseRule("e point", months_after_closing=11)]
    program = check(statement, "e point")
    assert (program.unit, program.computed, program.stated, program.balanced) == ("e point", D(150), D(150), True)
    assert parsed.warnings == []


def test_esun_checks_its_points_against_their_closing_without_a_warning() -> None:
    parsed = parse(page_1=PAGE_1 + "\n" + POINTS.replace("0 點 150 點", "0 點 151 點"))
    program = check(card(parsed), "e point")
    assert (program.computed, program.stated, program.balanced) == (D(150), D(151), False)
    assert check(card(parsed), "本期合計").balanced
    assert parsed.warnings == []


# From the October 2026 bill: Gregorian dates, rebates under `本期回饋／費用明細`, and no `本期調整點數` column.
PAGE_1_GREGORIAN = """親愛的 王＊明 您好：
這是您 2026年10月 信用卡帳單，感謝您使用電子帳單讓地球更美麗，
1,226 元 120,000 元
2026/11/23 11.88%
1,000 元 至 2026/12
2026/11/07 12,000 / 120,000 元
150 點 35 點 20 點 165 點
※玉山 e point 統計區間為20261007~20261106。
※您有玉山 e point 即將到期：2026/11共0點、2026/12共10點，將依效期每日到期清除，實際到期點數依系統為準。"""

PAGE_2_GREGORIAN = (
    PAGE_2.replace("03/24 ", "10/22 ")
    .replace("本期費用明細：", "本期回饋／費用明細：")
    .replace("04/07 04/07", "11/07 11/07")
    .replace("03/", "10/")
)


def test_esun_reads_the_gregorian_layout_from_october_2026() -> None:
    parsed = parse(PAGE_2_GREGORIAN, PAGE_1_GREGORIAN)
    statement = card(parsed)
    assert statement.closing_date == date(2026, 11, 7)
    assert statement.card_bill is not None
    assert statement.card_bill.due_date == date(2026, 11, 23)
    assert statement.balanced
    rebate = next(line for line in card_lines(statement) if line.kind is LineKind.REBATE)
    assert (rebate.date, rebate.amount) == (date(2026, 11, 7), D(-12))
    points = account(statement, AccountKind.POINTS)
    assert points.balances == [Balance("e point", date(2026, 11, 7), D(165))]
    lines = [(x.description, x.kind, x.amount) for x in points.lines]
    assert lines == [("本期加點", LineKind.EARN, D(35)), ("本期扣點", LineKind.REDEEM, D(-20))]
    assert [(e.amount, e.by) for e in points.expiries] == [(D(0), date(2026, 11, 30)), (D(10), date(2026, 12, 31))]
    assert check(statement, "e point").balanced
    assert parsed.warnings == []


def test_esun_takes_points_redeemed_against_the_bill_as_a_rebate() -> None:
    page = PAGE_2.replace("04/07 04/07 ＵＢｅａｒ卡一般消費１％現金回饋 TWD -12", "04/07 04/07 e point點數折抵 TWD -12")
    assert page != PAGE_2
    lines = card_lines(card(parse(page)))
    assert [(x.description, x.kind) for x in lines if x.amount == -12] == [("e point點數折抵", LineKind.REBATE)]
