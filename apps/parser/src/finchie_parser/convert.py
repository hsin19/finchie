"""Internal model -> generated proto messages: each dataclass into the message of its name, each field into the
field of its name. Every enum value has its proto value, and every field reaches the wire (test_convert.py)."""

from dataclasses import fields, is_dataclass
from datetime import date, datetime
from decimal import Decimal
from typing import Any

from google.protobuf import timestamp_pb2
from google.protobuf.message import Message
from google.type import date_pb2, decimal_pb2

from finchie.parser.v2 import parser_pb2 as pb
from finchie_parser.model import AccountKind, CardLine, Check, DepositLine, LapseRule, LineKind, ParseResult, Trade
from finchie_parser.reading import OpenedDocument

# The model's kinds are the contract's by name: one the contract lacks fails here, at import.
_ACCOUNT_KINDS = {k: pb.AccountKind.Value(f"ACCOUNT_KIND_{k.name}") for k in AccountKind}
_LINE_KINDS = {k: pb.LineKind.Value(f"LINE_KIND_{k.name}") for k in LineKind}
# A line's detail, by its type, is one member of the `detail` oneof.
_DETAILS = {CardLine: "card", DepositLine: "deposit", Trade: "trade"}


def to_response(result: ParseResult) -> pb.ParseDocumentResponse:
    return _fill(pb.ParseDocumentResponse(), result)


def to_open_response(opened: OpenedDocument) -> pb.OpenDocumentResponse:
    return _fill(pb.OpenDocumentResponse(), opened)


def _fill[M: Message](message: M, value: Any) -> M:
    """`message` with each field of the dataclass `value`; a None leaves its field unset."""
    for field in fields(value):
        item = getattr(value, field.name)
        name = _DETAILS.get(type(item), field.name)
        if isinstance(item, list):
            getattr(message, name).extend(_wire(element) for element in item)
        elif isinstance(wired := _wire(item), Message):
            getattr(message, name).CopyFrom(wired)
        elif item is not None:
            setattr(message, name, wired)
    return message


def _wire(value: Any) -> Any:
    """A model value as its proto field holds it."""
    match value:
        case AccountKind():
            return _ACCOUNT_KINDS[value]
        case LineKind():
            return _LINE_KINDS[value]
        case datetime():
            stamp = timestamp_pb2.Timestamp()
            stamp.FromDatetime(value)
            return stamp
        case date():
            return date_pb2.Date(year=value.year, month=value.month, day=value.day)
        case Decimal():
            # Fixed-point notation: google.type.Decimal allows exponents, but consumers rarely parse them.
            return decimal_pb2.Decimal(value=format(value, "f"))
        case LapseRule():
            return _lapse_rule(value)
        case Check():
            return _fill(pb.Check(balanced=value.balanced), value)
        case _ if is_dataclass(value):
            return _fill(getattr(pb, type(value).__name__)(), value)
    return value


def _lapse_rule(rule: LapseRule) -> pb.LapseRule:
    if rule.months_after_closing is not None:
        return pb.LapseRule(unit=rule.unit, months_after_closing=rule.months_after_closing)
    if rule.purge_last_month is None or rule.purge_years is None:
        raise ValueError(f"{rule.unit}: a lapse rule needs months after closing, or a yearly purge's month and years")
    purge = pb.YearlyPurge(last_month=rule.purge_last_month, years=rule.purge_years)
    return pb.LapseRule(unit=rule.unit, yearly_purge=purge)
