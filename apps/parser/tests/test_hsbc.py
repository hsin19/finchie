from dataclasses import dataclass, field
from datetime import date
from decimal import Decimal

from fakes import FakeDocument, account, baseline, card, card_lines, card_rows, check

from finchie_parser.model import AccountKind, Balance, CardBill, Check, Expiry, LapseRule, LineKind, Statement
from finchie_parser.ocr import OcrLine
from finchie_parser.parsers import Parsed
from finchie_parser.parsers.hsbc import HsbcParser
from finchie_parser.pdf import Document, Word

D = Decimal


@dataclass
class LineOcr:
    """HSBC's descriptions, by the line of the page's text whose row they describe: each placed as OCR boxes
    sit, from above that line's baseline (FakeDocument's) to just below it."""

    descriptions: dict[int, dict[int, str]] = field(default_factory=dict)

    def read_column(self, document: Document, page_index: int, left: float, right: float) -> list[OcrLine]:
        return [
            OcrLine(text, top=baseline(n) - 10, bottom=baseline(n) + 0.5, left=left + 10)
            for n, text in self.descriptions.get(page_index, {}).items()
        ]


PAGE_1 = """1/2
HSBC Traveller s Infinite Credit Card
2026/05/08 3,000
2026/04/21 / -3,000
280,000 0
12,162"""

# Line numbers matter: LineOcr places descriptions on them.
PAGE_2 = """2/2 O
3,000
04/05 04/05 -3,000
04/10 04/12 DEU EUR -10.00 04/10 -340
-3,340
-340
03/25 03/25 8,000
03/30 03/31 30
03/30 03/31 FRA EUR 60.00 03/30 2,000
04/02 04/03 JPN JPY 10,000.00 04/02 2,100
04/02 04/03 32
12,162
11,822
140,000 28,000"""

OCR = {
    1: {
        2: "全國繳費網繳款",
        3: "RefundTaxFreeShop",
        6: "年費",
        7: "國外交易手續費CAFEDEFLORE",
        8: "CAFEDEFLOREPARIS",
        9: "RAMENSHOPTOKYO",
        10: "國外交易手續費RAMENSHOP",
    }
}

# The payments section lists a payment and the annual fee's waiver; the new charges the annual fee,
# revolving interest, a late fee, a cash-back credit, and a foreign transaction fee.
CHARGES_PAGE = """2/2 O
3,000
04/05 04/05 -3,000
04/07 04/07 -1,800
-4,800
-1,800
03/25 03/25 1,800
04/21 04/21 150
04/21 04/21 300
04/02 04/02 -50
04/02 04/03 32
2,232
432
140,000 28,000"""

CHARGES_OCR = {
    1: {
        2: "全國繳費網繳款",
        3: "年費減免",
        6: "年費",
        7: "循環信用利息",
        8: "違約金",
        9: "現金回饋",
        10: "國外交易手續費CAFEDEFLORE",
    }
}

NEW_CHARGES = "消費/新增款項/循環息/其他費用小計"
POINTS = "滙豐旅遊積分"


def parse(ocr: LineOcr | None, page_2: str = PAGE_2, words: list[Word] | None = None) -> Parsed:
    return HsbcParser().parse(FakeDocument([PAGE_1, page_2], words={0: words} if words else {}), ocr=ocr)


def test_hsbc_reads_unlabelled_figures_and_reconciles_new_charges_only() -> None:
    statement = card(parse(LineOcr(OCR)))
    assert statement.closing_date == date(2026, 4, 21)
    assert statement.card_bill == CardBill(date(2026, 5, 8), "TWD", D(11822))
    # The payment and the refund belong to the previous balance, not to this period's charges.
    assert statement.checks == [Check(NEW_CHARGES, "TWD", D(12162), D(12162))]
    # Descriptions come from OCR and classify the rows; countries are mapped to two letters.
    assert card_rows(statement) == [
        ("全國繳費網繳款", LineKind.PAYMENT, D(-3000), "", "", "", None),
        ("RefundTaxFreeShop", LineKind.REFUND, D(-340), "", "DE", "EUR", D("-10.00")),
        ("年費", LineKind.ANNUAL_FEE, D(8000), "", "", "", None),
        ("國外交易手續費CAFEDEFLORE", LineKind.FOREIGN_TRANSACTION_FEE, D(30), "", "", "", None),
        ("CAFEDEFLOREPARIS", LineKind.PURCHASE, D(2000), "", "FR", "EUR", D("60.00")),
        ("RAMENSHOPTOKYO", LineKind.PURCHASE, D(2100), "", "JP", "JPY", D("10000.00")),
        ("國外交易手續費RAMENSHOP", LineKind.FOREIGN_TRANSACTION_FEE, D(32), "", "", "", None),
    ]


def test_hsbc_reads_a_row_whose_currency_runs_into_its_amount() -> None:
    # A wide foreign amount leaves no gap after the currency in the text layer: KRW15,718.00.
    statement = card(parse(LineOcr(OCR), PAGE_2.replace("JPN JPY 10,000.00", "JPN JPY10,000.00")))
    assert card_rows(statement)[5] == ("RAMENSHOPTOKYO", LineKind.PURCHASE, D(2100), "", "JP", "JPY", D("10000.00"))
    assert check(statement, NEW_CHARGES).balanced


def test_hsbc_without_ocr_still_reconciles_and_warns_and_warns_about_rows_ocr_missed() -> None:
    parsed = parse(None)
    assert card(parsed).balanced
    assert all(line.description == "" for line in card_lines(card(parsed)))
    assert parsed.warnings
    parsed = parse(LineOcr({1: {n: text for n, text in OCR[1].items() if n != 9}}))
    assert len(parsed.warnings) == 1
    assert card(parsed).balanced


def classified(ocr: LineOcr | None) -> Statement:
    statement = card(parse(ocr, CHARGES_PAGE))
    assert statement.checks == [Check(NEW_CHARGES, "TWD", D(2232), D(2232))]
    return statement


def test_hsbc_classifies_plain_rows_by_the_words_in_their_description() -> None:
    assert [row[:3] for row in card_rows(classified(LineOcr(CHARGES_OCR)))] == [
        ("全國繳費網繳款", LineKind.PAYMENT, D(-3000)),
        ("年費減免", LineKind.ANNUAL_FEE, D(-1800)),
        ("年費", LineKind.ANNUAL_FEE, D(1800)),
        ("循環信用利息", LineKind.PURCHASE, D(150)),
        ("違約金", LineKind.PURCHASE, D(300)),
        ("現金回饋", LineKind.REBATE, D(-50)),
        ("國外交易手續費CAFEDEFLORE", LineKind.FOREIGN_TRANSACTION_FEE, D(32)),
    ]


def test_hsbc_counts_a_new_charge_without_country_or_fee_words_as_a_purchase_at_home() -> None:
    # A purchase in Taiwan prints no country or currency, like a foreign transaction fee; only the fee says so.
    home = card_rows(classified(LineOcr({1: CHARGES_OCR[1] | {10: "綠界-全鋒機場接送TAIPEITWN"}})))[-1]
    assert home[:3] == ("綠界-全鋒機場接送TAIPEITWN", LineKind.PURCHASE, D(32))


def test_hsbc_without_ocr_keeps_payments_and_foreign_transaction_fees() -> None:
    kinds = [line.kind for line in card_lines(classified(None))]
    assert kinds == [LineKind.PAYMENT] * 2 + [LineKind.FOREIGN_TRANSACTION_FEE] * 5


# Page 1's summary as positioned words: its own figures at the left, the travel points box at the right,
# both drawn without labels (ADR 0019). Positions as on the real page, in PDF points.
def summary_words(*points: str) -> list[Word]:
    left = [
        Word("2026/04/22", 141.4, 192.7, 230.6),
        Word("2026/04/07", 141.4, 192.7, 243.6),
        Word("1,500", 345.4, 377.0, 269.7),
    ]
    tops = (247.6, 264.4, 281.5, 298.5, 312.7)
    box = [Word(text, 572.6 - 6 * len(text), 572.6, top) for text, top in zip(points, tops, strict=False)]
    return left + box + [Word("(", 456.5, 459.4, 281.5), Word(")", 486.7, 489.6, 281.5)]


def test_hsbc_reads_its_travel_points_box_by_position() -> None:
    parsed = parse(None, words=summary_words("10,770", "18,077", "0", "28,847", "120"))
    statement = card(parsed)
    points = account(statement, AccountKind.POINTS)
    assert points.balances == [Balance(POINTS, date(2026, 4, 21), D(28847))]
    assert [(line.description, line.amount) for line in points.lines] == [("本期新增積分", D(18077))]
    # Next month's expiring points, by its last day.
    assert points.expiries == [Expiry(POINTS, D(120), date(2026, 5, 31))]
    # Three years from the period they are added in, which starts in the month before the closing's.
    assert points.lapse_rules == [LapseRule(POINTS, months_after_closing=35)]
    assert check(statement, POINTS).balanced
    assert not any(POINTS in w for w in parsed.warnings)


def test_hsbc_reports_travel_points_that_do_not_add_up_as_an_unbalanced_check() -> None:
    parsed = parse(None, words=summary_words("10,770", "18,077", "0", "28,000", "120"))
    assert check(card(parsed), POINTS) == Check(POINTS, POINTS, D(28847), D(28000))
    assert not any(POINTS in w for w in parsed.warnings)


def test_hsbc_card_without_a_points_box_has_no_points_and_a_broken_box_is_a_warning() -> None:
    statement = card(parse(None))
    assert [a.kind for a in statement.accounts] == [AccountKind.CREDIT_CARD]
    assert [c.name for c in statement.checks] == [NEW_CHARGES]
    parsed = parse(None, words=summary_words("10,770", "18,077", "0"))
    assert [a.kind for a in card(parsed).accounts] == [AccountKind.CREDIT_CARD]
    assert f"{POINTS}: 3 figures in its box, not 5; points not read" in parsed.warnings
