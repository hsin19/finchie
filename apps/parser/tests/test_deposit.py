"""Deposit statements in general (ADR 0013, ADR 0021): each account reported once with all its currencies, its
balances on their days, and each currency checked through its lines against its closing balance.

Amounts are synthetic (ADR 0006).
"""

from datetime import date
from decimal import Decimal

import pytest

from finchie_parser.errors import LayoutError
from finchie_parser.model import AccountKind, Balance, Check, DepositLine, LineKind
from finchie_parser.parsers.deposit import Account, Accounts, Entry, reconcile_account

D = Decimal
START, END = date(2026, 9, 1), date(2026, 9, 30)
NAME = "臺幣活存 1234567***890 TWD"


def entry(amount: str, balance: str | None = None, day: int = 1) -> Entry:
    return Entry(date(2026, 9, day), "ＡＴＭ跨行轉", D(amount), balance=D(balance) if balance else None)


@pytest.mark.parametrize(
    ("closing", "lines", "opening", "expected"),
    [
        # From the opening balance.
        (120, [entry("50"), entry("-30")], 100, Check(f"{NAME} 存款餘額", "TWD", D(120), D(120))),
        # Without one, from where the first running balance says it started.
        (120, [entry("50", "150"), entry("-30", "120")], None, Check(f"{NAME} 存款餘額", "TWD", D(120), D(120))),
        # A dropped line, caught at the first running balance that no longer adds up.
        (
            100,
            [entry("50", "150", day=1), entry("-30", "100", day=2)],
            None,
            Check(f"{NAME} 2026-09-02 ＡＴＭ跨行轉 的餘額", "TWD", D(120), D(100)),
        ),
        # A closing balance the lines do not reach.
        (999, [entry("50", "150")], None, Check(f"{NAME} 存款餘額", "TWD", D(150), D(999))),
        # Nothing to start from: nothing to check.
        (5, [], None, None),
        (5, [entry("5")], None, None),
    ],
)
def test_an_accounts_lines_are_checked_through_their_running_balances_to_its_closing_balance(
    closing: int, lines: list[Entry], opening: int | None, expected: Check | None
) -> None:
    account = Account(
        "1234567***890", "TWD", "臺幣活存", D(closing), D(opening) if opening is not None else None, lines
    )
    assert reconcile_account(account, "存款餘額") == expected


def two_currencies() -> Accounts:
    accounts = Accounts()
    twd = accounts.add("1234567***890", "TWD", "活期存款", D(150))
    twd.lines = [entry("50", "150", day=3)]
    usd = accounts.add("1234567***890", "USD", "活期存款", D("10.25"))
    usd.opening = D("10.00")
    usd.lines = [Entry(date(2026, 9, 2), "INTEREST", D("0.25"), memo="m", counterparty="c")]
    accounts.add("9999999***001", "TWD", "數位帳戶", D(0))
    return accounts


def test_an_account_in_two_currencies_is_one_report_with_both_each_checked_on_its_own() -> None:
    statement = two_currencies().statement("esun", START, END, "存款餘額")
    assert (statement.period_start, statement.closing_date, statement.card_bill) == (START, END, None)
    first, second = statement.accounts
    assert (first.kind, first.number, first.name) == (AccountKind.DEPOSIT, "1234567***890", "活期存款")
    # A printed opening balance is a balance on the day before the period.
    assert first.balances == [
        Balance("TWD", END, D(150)),
        Balance("USD", date(2026, 8, 31), D("10.00")),
        Balance("USD", END, D("10.25")),
    ]
    # A line keeps its memo, counterparty, and running balance, and its kind is what its description says.
    assert [(x.date, x.unit, x.description, x.amount, x.kind, x.detail) for x in first.lines] == [
        (date(2026, 9, 3), "TWD", "ＡＴＭ跨行轉", D(50), LineKind.OTHER, DepositLine(balance=D(150))),
        (date(2026, 9, 2), "USD", "INTEREST", D("0.25"), LineKind.INTEREST, DepositLine("m", "c", None)),
    ]
    assert (second.number, second.balances, second.lines) == ("9999999***001", [Balance("TWD", END, D(0))], [])
    assert [(c.name, c.unit, c.balanced) for c in statement.checks] == [
        ("活期存款 1234567***890 TWD 存款餘額", "TWD", True),
        ("活期存款 1234567***890 USD 存款餘額", "USD", True),
    ]
    assert statement.balanced


def test_a_statement_with_one_currency_that_does_not_add_up_is_not_balanced() -> None:
    accounts = two_currencies()
    accounts["1234567***890", "USD"].closing = D(99)
    statement = accounts.statement("esun", START, END, "存款餘額")
    assert [c.balanced for c in statement.checks] == [True, False]
    assert not statement.balanced


def test_one_account_under_two_names_or_no_account_at_all_is_a_layout_error() -> None:
    accounts = Accounts()
    accounts.add("1234567***890", "TWD", "活期存款", D(1))
    accounts.add("1234567***890", "USD", "外幣活存", D(1))
    with pytest.raises(LayoutError):
        accounts.statement("esun", START, END, "存款餘額")
    with pytest.raises(LayoutError):
        Accounts().statement("esun", START, END, "存款餘額")
