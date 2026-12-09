"""One set of classification rules for every bank's lines (ADR 0013); descriptions are synthetic (ADR 0006)."""

from decimal import Decimal

import pytest

from finchie_parser.model import LineKind
from finchie_parser.parsers.kinds import card_kind, card_kind_by_words, deposit_kind, is_charge


@pytest.mark.parametrize(
    ("description", "amount", "kind"),
    [
        ("點數折抵－測試商店", "-30", LineKind.REBATE),
        ("信用卡消費折抵_測試百貨", "-45", LineKind.REBATE),
        ("一般消費1%現金回饋", "-12", LineKind.REBATE),
        # parser.proto: REBATE is "cash back and points redeemed against the bill", not a refund.
        ("點數折抵", "-100", LineKind.REBATE),
        ("國外交易服務費", "5", LineKind.FOREIGN_TRANSACTION_FEE),
        ("國外交易手續費 CAFE", "6", LineKind.FOREIGN_TRANSACTION_FEE),
        ("國外退貨手續費", "-6", LineKind.FOREIGN_TRANSACTION_FEE),
        # A fee given back stays a fee, even worded as cash back.
        ("國外交易手續費回饋", "-6", LineKind.FOREIGN_TRANSACTION_FEE),
        ("商務卡年費", "1800", LineKind.ANNUAL_FEE),
        ("商務卡年費減免", "-1800", LineKind.ANNUAL_FEE),
        ("台新銀行帳戶自動轉帳扣繳", "-2000", LineKind.PAYMENT),
        ("您的付款已收到,謝謝您!", "-2000", LineKind.PAYMENT),
        # Payment words on a charge do not make it a payment.
        ("繳款手續費", "15", LineKind.PURCHASE),
        ("測試商店", "-80", LineKind.REFUND),
        ("測試商店", "80", LineKind.PURCHASE),
    ],
)
def test_a_card_line_is_classified_by_its_words_then_its_sign(description: str, amount: str, kind: LineKind) -> None:
    assert card_kind(description, Decimal(amount)) is kind


def test_a_line_without_any_of_the_words_has_no_kind_by_words() -> None:
    assert card_kind_by_words("循環利息", Decimal(30)) is None
    assert is_charge("循環利息")


@pytest.mark.parametrize(
    ("description", "kind"),
    [
        # Every bank's wording of interest, whichever bank prints it.
        *((wording, LineKind.INTEREST) for wording in ("利息", "利息存入", "存款息", "INTEREST")),
        # Interest only when the whole description says so.
        *((wording, LineKind.OTHER) for wording in ("ATM跨行轉", "利息稅", "定存利息轉入其他帳戶", "")),
    ],
)
def test_a_deposit_line_is_interest_only_when_its_whole_description_says_so(description: str, kind: LineKind) -> None:
    assert deposit_kind(description) is kind
