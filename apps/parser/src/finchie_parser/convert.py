"""Internal model -> generated proto messages, field by field. Every enum value has its proto value, and every
field of the model reaches the wire (test_convert.py checks both)."""

from datetime import date, datetime
from decimal import Decimal
from typing import assert_never

from google.protobuf import timestamp_pb2
from google.type import date_pb2, decimal_pb2

from finchie.parser.v2 import parser_pb2 as pb
from finchie_parser.model import (
    AccountKind,
    AccountReport,
    Balance,
    CardBill,
    CardLine,
    Check,
    DepositLine,
    Expiry,
    LapseRule,
    Line,
    LineKind,
    ParseResult,
    Statement,
    Trade,
)
from finchie_parser.reading import OpenedDocument

# The model's kinds are the contract's by name: one the contract lacks fails here, at import.
_ACCOUNT_KINDS = {k: pb.AccountKind.Value(f"ACCOUNT_KIND_{k.name}") for k in AccountKind}
_LINE_KINDS = {k: pb.LineKind.Value(f"LINE_KIND_{k.name}") for k in LineKind}


def to_response(result: ParseResult) -> pb.ParseDocumentResponse:
    response = pb.ParseDocumentResponse(
        parser=result.parser,
        parser_version=result.parser_version,
        statement=_statement(result.statement),
        warnings=result.warnings,
    )
    if result.sent_at is not None:
        response.sent_at.CopyFrom(_timestamp(result.sent_at))
    return response


def to_open_response(opened: OpenedDocument) -> pb.OpenDocumentResponse:
    response = pb.OpenDocumentResponse(
        files=[
            pb.File(
                filename=f.filename, content_type=f.content_type, content=f.data, locked=f.locked, primary=f.primary
            )
            for f in opened.files
        ]
    )
    mail = opened.email
    response.email.CopyFrom(
        pb.Email(sender=mail.sender, recipient=mail.recipient, subject=mail.subject, html=mail.html, text=mail.text)
    )
    if mail.date is not None:
        response.email.date.CopyFrom(_timestamp(mail.date))
    return response


def _timestamp(moment: datetime) -> timestamp_pb2.Timestamp:
    stamp = timestamp_pb2.Timestamp()
    stamp.FromDatetime(moment)
    return stamp


def _statement(statement: Statement) -> pb.Statement:
    message = pb.Statement(
        institution=statement.institution,
        closing_date=_date(statement.closing_date),
        accounts=[_account(account) for account in statement.accounts],
        checks=[_check(check) for check in statement.checks],
    )
    if statement.period_start is not None:
        message.period_start.CopyFrom(_date(statement.period_start))
    if statement.period_end is not None:
        message.period_end.CopyFrom(_date(statement.period_end))
    if statement.card_bill is not None:
        message.card_bill.CopyFrom(_card_bill(statement.card_bill))
    return message


def _card_bill(bill: CardBill) -> pb.CardBill:
    return pb.CardBill(due_date=_date(bill.due_date), currency=bill.currency, total_due=_decimal(bill.total_due))


def _account(account: AccountReport) -> pb.AccountReport:
    return pb.AccountReport(
        kind=_ACCOUNT_KINDS[account.kind],
        number=account.number,
        name=account.name,
        balances=[_balance(balance) for balance in account.balances],
        lines=[_line(line) for line in account.lines],
        expiries=[_expiry(expiry) for expiry in account.expiries],
        lapse_rules=[_lapse_rule(rule) for rule in account.lapse_rules],
    )


def _balance(balance: Balance) -> pb.Balance:
    return pb.Balance(unit=balance.unit, as_of=_date(balance.as_of), amount=_decimal(balance.amount))


def _expiry(expiry: Expiry) -> pb.Expiry:
    return pb.Expiry(unit=expiry.unit, amount=_decimal(expiry.amount), by=_date(expiry.by))


def _lapse_rule(rule: LapseRule) -> pb.LapseRule:
    if rule.months_after_closing is not None:
        return pb.LapseRule(unit=rule.unit, months_after_closing=rule.months_after_closing)
    if rule.purge_last_month is None or rule.purge_years is None:
        raise ValueError(f"{rule.unit}: a lapse rule needs months after closing, or a yearly purge's month and years")
    purge = pb.YearlyPurge(last_month=rule.purge_last_month, years=rule.purge_years)
    return pb.LapseRule(unit=rule.unit, yearly_purge=purge)


def _check(check: Check) -> pb.Check:
    return pb.Check(
        name=check.name,
        unit=check.unit,
        computed=_decimal(check.computed),
        stated=_decimal(check.stated),
        balanced=check.balanced,
    )


def _line(line: Line) -> pb.Line:
    message = pb.Line(
        date=_date(line.date),
        unit=line.unit,
        amount=_decimal(line.amount),
        kind=_LINE_KINDS[line.kind],
        description=line.description,
    )
    match line.detail:
        case CardLine() as card:
            message.card.CopyFrom(_card_line(card))
        case DepositLine() as deposit:
            message.deposit.CopyFrom(_deposit_line(deposit))
        case Trade() as trade:
            message.trade.CopyFrom(_trade(trade))
        case None:
            pass
        case unknown:
            assert_never(unknown)
    return message


def _card_line(card: CardLine) -> pb.CardLine:
    message = pb.CardLine(original_currency=card.original_currency, country=card.country, card_last4=card.card_last4)
    if card.posting_date is not None:
        message.posting_date.CopyFrom(_date(card.posting_date))
    if card.original_amount is not None:
        message.original_amount.CopyFrom(_decimal(card.original_amount))
    return message


def _deposit_line(deposit: DepositLine) -> pb.DepositLine:
    message = pb.DepositLine(memo=deposit.memo, counterparty=deposit.counterparty)
    if deposit.balance is not None:
        message.balance.CopyFrom(_decimal(deposit.balance))
    return message


def _trade(trade: Trade) -> pb.Trade:
    message = pb.Trade(
        price=_decimal(trade.price),
        category=trade.category,
        amount=_decimal(trade.amount),
        fee=_decimal(trade.fee),
        tax=_decimal(trade.tax),
        net=_decimal(trade.net),
    )
    if trade.prepaid is not None:
        message.prepaid.CopyFrom(_decimal(trade.prepaid))
    return message


def _date(value: date) -> date_pb2.Date:
    return date_pb2.Date(year=value.year, month=value.month, day=value.day)


def _decimal(value: Decimal) -> decimal_pb2.Decimal:
    # Fixed-point notation: google.type.Decimal allows exponents, but consumers rarely parse them.
    return decimal_pb2.Decimal(value=format(value, "f"))
