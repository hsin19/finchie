"""Rewards points on a card bill (ADR 0019): each program a unit of the bank's points account, its lines as the
bill totals them, checked against its closing."""

from collections.abc import Sequence
from dataclasses import dataclass
from datetime import date
from decimal import Decimal

from finchie_parser.model import AccountKind, AccountReport, Balance, Check, Expiry, LapseRule, Line, LineKind

# A period's movement as the bill totals it: its label, and its amount seen from the account.
Move = tuple[str, LineKind, Decimal]


@dataclass(frozen=True)
class Program:
    """A program as the bill prints it, and how its points lapse by its terms, where known."""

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


def points_account(programs: Sequence[Program], closing_date: date) -> tuple[list[AccountReport], list[Check]]:
    """The bank's points account, each program a unit, and each program's check: its opening and its lines
    must give its closing. Neither when the bill has no points."""
    if not programs:
        return [], []
    account = AccountReport(
        AccountKind.POINTS,
        number="",
        name="",
        balances=[Balance(p.name, closing_date, p.closing) for p in programs],
        # The bill totals each column over the period: on the closing date, where its closing is. Only a column
        # with a figure is a line.
        lines=[
            Line(closing_date, p.name, value, kind, label) for p in programs for label, kind, value in p.moves if value
        ],
        expiries=[expiry for p in programs for expiry in p.expiries],
        lapse_rules=[p.lapse for p in programs if p.lapse is not None],
    )
    return [account], [
        Check(p.name, p.name, p.opening + sum((value for _, _, value in p.moves if value), Decimal(0)), p.closing)
        for p in programs
    ]
