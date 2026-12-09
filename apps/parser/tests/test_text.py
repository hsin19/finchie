from datetime import date
from decimal import Decimal

import pytest

from finchie_parser.errors import LayoutError
from finchie_parser.text import amount, clean, month_day, roc_date


def test_roc_date_converts_minguo_years() -> None:
    assert roc_date("115/09/07") == date(2026, 9, 7)


@pytest.mark.parametrize(
    ("text", "closing", "expected"),
    [
        ("09/04", date(2026, 9, 7), date(2026, 9, 4)),
        # December lines on a January statement, January lines on a December one.
        ("12/28", date(2027, 1, 7), date(2026, 12, 28)),
        ("01/03", date(2026, 12, 28), date(2027, 1, 3)),
        # Shortly after closing, and months before it.
        ("10/20", date(2026, 10, 1), date(2026, 10, 20)),
        ("03/15", date(2026, 11, 7), date(2026, 3, 15)),
        ("02/29", date(2028, 3, 7), date(2028, 2, 29)),
    ],
)
def test_month_day_is_the_latest_such_date_at_most_a_month_after_closing(
    text: str, closing: date, expected: date
) -> None:
    assert month_day(text, closing) == expected


@pytest.mark.parametrize("text", ["02/29", "02/30", "13/01"])
def test_month_day_rejects_dates_that_do_not_exist_near_the_closing_date(text: str) -> None:
    with pytest.raises(LayoutError):
        month_day(text, date(2026, 3, 7))


def test_amount_keeps_decimals_exact() -> None:
    assert amount("-6,552.97") == Decimal("-6552.97")


def test_clean_folds_full_width_text_and_spaces() -> None:
    assert clean("ＵＢｅａｒ卡  網購１０％ ") == "UBear卡 網購10%"
