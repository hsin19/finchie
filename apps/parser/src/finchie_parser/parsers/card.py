"""What every card bill parser shares (ADR 0021): a bill reports the bank's card account, holding its lines,
and its points account (ADR 0019), and carries its own facts as a CardBill. A bank's parser only says where
its lines and figures are printed, and which figures to check."""

from collections.abc import Iterable, Sequence
from dataclasses import dataclass
from datetime import date
from decimal import Decimal

from finchie_parser.model import (
    AccountKind,
    AccountReport,
    Balance,
    CardBill,
    CardLine,
    Check,
    Expiry,
    LapseRule,
    Line,
    LineKind,
    Statement,
)

# Every bill read so far is in NT$.
CURRENCY = "TWD"

# A period's movement of points as the bill totals it: its label, and its amount seen from the account.
Move = tuple[str, LineKind, Decimal]


@dataclass(frozen=True)
class Program:
    """A rewards points program as the bill prints it, and how its points lapse by its terms, where known."""

    name: str
    opening: Decimal
    moves: Sequence[Move]
    closing: Decimal
    expiries: Sequence[Expiry] = ()
    lapse: LapseRule | None = None


def earned(label: str, value: Decimal) -> Move:
    return label, LineKind.EARN, value


def adjusted(label: str, value: Decimal) -> Move:
    return label, LineKind.ADJUST, value


def used(label: str, value: Decimal) -> Move:
    """Points used, taken by their size: one bank prints them positive, another negative (ADR 0019)."""
    return label, LineKind.REDEEM, -abs(value)


def card_line(day: date, description: str, kind: LineKind, amount: Decimal, detail: CardLine) -> Line:
    """A line of the bill, in its currency, as printed: charges positive, credits negative."""
    return Line(day, CURRENCY, amount, kind, description, detail)


def new_charges(lines: Iterable[Line]) -> Decimal:
    """A card bill's new charges: every line but its payments."""
    return sum((line.amount for line in lines if line.kind is not LineKind.PAYMENT), Decimal(0))


def payments(lines: Iterable[Line]) -> Decimal:
    return sum((line.amount for line in lines if line.kind is LineKind.PAYMENT), Decimal(0))


def check(name: str, computed: Decimal, stated: Decimal) -> Check:
    """A figure of the bill, in its currency, under the bill's own label."""
    return Check(name, CURRENCY, computed, stated)


def card_bill(
    institution: str,
    closing: date,
    due: date,
    total_due: Decimal,
    lines: list[Line],
    checks: Sequence[Check],
    programs: Sequence[Program] = (),
) -> Statement:
    """The bill: the card account with its lines and no balance (the caller takes it from the total due,
    ADR 0022); when the bill has points, the bank's points account, each program a unit; and every check,
    then each program's: its opening and its lines must give its closing."""
    accounts = [AccountReport(AccountKind.CREDIT_CARD, number="", name="", lines=lines)]
    if programs:
        points = AccountReport(
            AccountKind.POINTS,
            number="",
            name="",
            balances=[Balance(p.name, closing, p.closing) for p in programs],
            # The bill totals each column over the period: on the closing date, where its closing is. Only a
            # column with a figure is a line.
            lines=[
                Line(closing, p.name, value, kind, label) for p in programs for label, kind, value in p.moves if value
            ],
            expiries=[expiry for p in programs for expiry in p.expiries],
            lapse_rules=[p.lapse for p in programs if p.lapse is not None],
        )
        accounts.append(points)
    points_checks = [
        Check(p.name, p.name, p.opening + sum((value for _, _, value in p.moves if value), Decimal(0)), p.closing)
        for p in programs
    ]
    return Statement(
        institution, None, closing, accounts, [*checks, *points_checks], CardBill(due, CURRENCY, total_due)
    )
