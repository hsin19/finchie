"""What Shin Kong Securities' monthly statement (證券月對帳單, ADR 0017) and daily trade report (證券帳務回報通知,
ADR 0026) share: the sender, the password, the account's masked number beside the owner's name on page 1,
and two tables read the same way.

交易資料明細 lists trades dated by month and day, then a totals row on two lines (合計 on the statement,
台幣合計 on the report). A buy paid in advance prints 0 to pay and, on the row below, the amount prepaid
(預繳金). The report also prints each security's code (股票) before its name and its currency (幣別) before
its net, and every margin column, 0 for a cash trade. 庫存資料明細 lists the holdings, two securities to a
row, the report's with their codes. The columns between 交易稅 and 應收付金額, and every holding column but
普通, belong to margin trading, short selling, and pledged shares: none has been seen, so a number in one
raises a layout error rather than being read as something else. Codes are not kept: a security's unit is
its name (ADR 0017).

The statement's text writes some characters in compatibility forms (⼀ for 一, ⾦ for 金), so every word is
normalized before it is read; securities' names then read as the exchanges spell them.
"""

import re
from abc import ABC
from collections.abc import Sequence
from dataclasses import dataclass, field, replace
from datetime import date
from decimal import Decimal

from finchie_parser.errors import LayoutError
from finchie_parser.model import AccountKind, AccountReport, Balance, Check, Line, LineKind, Trade
from finchie_parser.parsers.base import StatementParser
from finchie_parser.parsers.layout import nearest_column, rows_of
from finchie_parser.passwords import Identity
from finchie_parser.pdf import Document, Word
from finchie_parser.text import MASKED_ACCOUNT, MONTH_DAY, ROC_DATE, amount, clean, day_in_period, find, roc_date, token

_ACCOUNT = re.compile(rf"\( ?({MASKED_ACCOUNT}) ?\)", re.ASCII)
_MONTH_DAY = token(MONTH_DAY)
_ROC_DATE = token(ROC_DATE)
# Never negative: 應收付金額 says which way with (收) or (付).
_AMOUNT = token(r"\d[\d,]*(?:\.\d+)?")
_NET = re.compile(r"(\d[\d,]*)\((付|收)\)")
_TRADE_COLUMNS = ("成交股數", "單價", "價金", "手續費", "交易稅")
_HOLDING_COLUMNS = ("普通", "融資", "融券", "借貸擔保品")
# 預繳金 = 12,345 抵繳金額 = 0 留置款 = 0 借貸還款 = 0
_PREPAID = re.compile(r"預繳金 = ([\d,]+) 抵繳金額 = ([\d,]+) 留置款 = ([\d,]+) 借貸還款 = ([\d,]+)")
_TOTALS = ("合計", "台幣合計")

# What the trades' money is in.
_CURRENCY = "TWD"


class SkisParser(StatementParser, ABC):
    """A Shin Kong Securities e-mail: its sender and its password."""

    institution = "skis"
    sender_domains = ("sk88.com.tw",)
    text_marker = "sk88.com.tw"

    def passwords(self, identity: Identity) -> list[str]:
        # The e-mails: 電子帳單密碼 (您的身分證字號，英文字母需為大寫).
        return [identity.require_national_id().upper()]


@dataclass(frozen=True)
class Tables:
    """The account as the two tables report it: its trades as lines and its holdings as balances on the
    day they are as of, with each column of the totals checked against the trades."""

    account: AccountReport
    checks: list[Check]
    holdings_date: date


def read_tables(document: Document, first: Sequence[str], start: date, end: date) -> Tables:
    """The tables of a statement whose trades fall from `start` to `end`; `first` is page 1's text."""
    account = find(_ACCOUNT, first, "account number").group(1)
    reader = _Reader(start, end)
    for page in range(document.page_count()):
        reader.read_page(document.page_words(page), page + 1)
    if reader.holdings_date is None:
        raise LayoutError("no holdings section found")
    if reader.trades and reader.totals is None:
        raise LayoutError("trades without their totals row")
    report = AccountReport(
        AccountKind.SECURITIES, number=account, name="", balances=reader.holdings, lines=reader.trades
    )
    return Tables(report, _checks(reader.trades, reader.totals), reader.holdings_date)


@dataclass
class _Totals:
    amount: Decimal
    fee: Decimal
    tax: Decimal
    net: Decimal


@dataclass(frozen=True)
class _Half:
    """One of the two securities a holdings row lists: where it starts, its columns, and where its name
    starts, after the code the report prints."""

    start: float
    columns: dict[str, Word]
    name: float


@dataclass
class _Reader:
    start: date
    end: date
    section: str = ""
    trade_columns: dict[str, Word] = field(default_factory=dict)
    # The x range of the margin and short-selling columns.
    margin: tuple[float, float] | None = None
    trades: list[Line] = field(default_factory=list)
    totals: _Totals | None = None
    holdings_date: date | None = None
    halves: list[_Half] = field(default_factory=list)
    holdings: list[Balance] = field(default_factory=list)

    def read_page(self, words: Sequence[Word], number: int) -> None:
        rows = rows_of(Word(clean(w.text), w.x0, w.x1, w.top) for w in words)
        # The page's number, alone at its foot: within the trades when they run onto the next page.
        if rows and [w.text for w in rows[-1]] == [str(number)]:
            rows.pop()
        for row in rows:
            texts = [w.text for w in row]
            line = " ".join(texts)
            if "交易資料明細" in texts:
                self.section = "trades"
            elif (day := _holdings_day(texts)) is not None:
                self.section, self.holdings_date = "holdings", day
            elif "其他說明及宣導事項" in texts:
                self.section = ""
            elif self.section == "trades":
                self._trades_row(row, texts, line)
            elif self.section == "holdings":
                self._holdings_row(row, texts)

    def _trades_row(self, row: list[Word], texts: list[str], line: str) -> None:
        if "融資自備款" in texts:
            self.margin = (min(w.x0 for w in row if w.text != "成交"), max(w.x1 for w in row))
        elif "成交股數" in texts:
            self.trade_columns = {w.text: w for w in row}
        elif _MONTH_DAY.fullmatch(texts[0]):
            self.trades.append(self._trade(row))
        elif texts[0] == "預繳金":
            prepaid = _PREPAID.fullmatch(line)
            if prepaid is None or not self.trades or any(amount(prepaid[i]) for i in (2, 3, 4)):
                raise LayoutError(f"{line}: a prepayment not seen yet")
            last = self.trades[-1]
            self.trades[-1] = replace(last, detail=replace(_detail(last), prepaid=amount(prepaid[1])))
        elif texts[0] in _TOTALS:
            self.totals = self._totals(row)
        elif all(_AMOUNT.fullmatch(text) for text in texts) and (
            self.totals is None or any(amount(text) for text in texts)
        ):
            # The second line of a row holds margin and short selling's amounts, 0 for cash trades.
            raise LayoutError(f"{line}: margin or short-selling amounts, a layout not seen yet")

    def _columns(self, row: list[Word]) -> tuple[dict[str, Decimal], Decimal | None, list[Word]]:
        """A trade or totals row's amounts by column, its net, and the words left over."""
        needed = (*_TRADE_COLUMNS, "證券名稱", "類別", "應收付金額")
        missing = [name for name in needed if name not in self.trade_columns]
        if missing or self.margin is None:
            raise LayoutError(f"{row[0].text}: a row before its table's headings")
        columns = {name: self.trade_columns[name] for name in _TRADE_COLUMNS}
        found: dict[str, Decimal] = {}
        net: Decimal | None = None
        rest: list[Word] = []
        for word in row[1:]:
            if (paid := _NET.fullmatch(word.text)) is not None:
                net = amount(paid[1]) * (1 if paid[2] == "收" else -1)
            elif _AMOUNT.fullmatch(word.text) and self.margin[0] - 5 <= word.x0 and word.x1 <= self.margin[1] + 5:
                if amount(word.text):
                    raise LayoutError(f"{row[0].text}: margin or short-selling amounts, a layout not seen yet")
            elif _AMOUNT.fullmatch(word.text) and word.x0 > self.trade_columns["成交股數"].x0 - 30:
                column = nearest_column(word, columns)
                if column in found:
                    raise LayoutError(f"{row[0].text}: two amounts under {column}")
                found[column] = amount(word.text)
            else:
                rest.append(word)
        return found, net, rest

    def _under(self, heading: str, words: list[Word]) -> list[Word]:
        column = self.trade_columns.get(heading)
        if column is None:
            return []
        return [w for w in words if w.x0 >= column.x0 - 5 and w.x1 <= column.x1 + 5]

    def _trade(self, row: list[Word]) -> Line:
        when = row[0].text
        found, net, rest = self._columns(row)
        categories = self._under("類別", rest)
        currencies = self._under("幣別", rest)
        # The report's code, before the name.
        codes = [w for w in rest if w.x1 <= self.trade_columns["證券名稱"].x0 + 2]
        name = clean(" ".join(w.text for w in rest if w not in (*categories, *currencies, *codes)))
        if len(categories) != 1 or not name:
            raise LayoutError(f"{when}: no name or no single category")
        if "幣別" in self.trade_columns and [w.text for w in currencies] != [_CURRENCY]:
            currency = " ".join(w.text for w in currencies) or "no currency"
            raise LayoutError(f"{when} {name}: in {currency}, not seen yet")
        category = categories[0].text
        if "資" in category or "券" in category or category[-1] not in "買賣":
            raise LayoutError(f"{when} {category}: margin or short selling, a layout not seen yet")
        missing = [column for column in ("成交股數", "單價", "價金", "手續費") if column not in found]
        if missing or net is None:
            raise LayoutError(f"{when} {name}: no {', '.join(missing) or '應收付金額'}")
        bought = category.endswith("買")
        # The shares as the account sees them: bought positive, sold negative (ADR 0021).
        shares = found["成交股數"] if bought else -found["成交股數"]
        trade = Trade(
            price=found["單價"],
            category=category,
            amount=found["價金"],
            fee=found["手續費"],
            tax=found.get("交易稅", Decimal(0)),
            net=net,
        )
        kind = LineKind.BUY if bought else LineKind.SELL
        return Line(day_in_period(when, self.start, self.end), name, shares, kind, name, trade)

    def _totals(self, row: list[Word]) -> _Totals:
        found, net, rest = self._columns(row)
        if rest or net is None or "成交股數" in found or "單價" in found:
            raise LayoutError(f"{row[0].text}: {' '.join(w.text for w in row)} is not a row of totals")
        zero = Decimal(0)
        return _Totals(found.get("價金", zero), found.get("手續費", zero), found.get("交易稅", zero), net)

    def _holdings_row(self, row: list[Word], texts: list[str]) -> None:
        if "普通" in texts:
            self.halves = _halves(row)
            return
        if not self.halves or self.holdings_date is None:
            raise LayoutError(f"{texts[0]}: a holding before its table's headings")
        bounds = [half.start for half in self.halves[1:]] + [float("inf")]
        for half, stop in zip(self.halves, bounds, strict=True):
            words = [w for w in row if half.start <= w.x0 < stop]
            if words:
                name, shares = _holding(words, half)
                if any(held.unit == name for held in self.holdings):
                    raise LayoutError(f"{name}: held twice")
                self.holdings.append(Balance(name, self.holdings_date, shares))


def _holdings_day(texts: list[str]) -> date | None:
    """The day a holdings heading gives: `115/08/04 的庫存資料明細` on the statement, `庫存資料明細 115/11/20` on
    the report."""
    days = [text for text in texts if _ROC_DATE.fullmatch(text)]
    if len(days) == 1 and any(text.endswith("庫存資料明細") for text in texts):
        return roc_date(days[0])
    return None


def _halves(row: list[Word]) -> list[_Half]:
    """The holdings headings' two halves: the second starts at the first heading after the first's last
    column, its name (名稱, 證券名稱) after its code's heading (股票) on the report."""
    last = [w for w in row if w.text == _HOLDING_COLUMNS[-1]]
    later = [w.x0 for w in row if last and w.x0 > last[0].x1]
    if len(last) != 2 or not later:
        raise LayoutError(f"{' '.join(w.text for w in row)}: holdings headings not seen yet")
    second = min(later) - 5
    halves = []
    for start, stop in ((0.0, second), (second, float("inf"))):
        words = [w for w in row if start <= w.x0 < stop]
        names = [w for w in words if w.text.endswith("名稱")]
        if len(names) != 1:
            raise LayoutError(f"{' '.join(w.text for w in words)}: holdings headings not seen yet")
        halves.append(_Half(start, {w.text: w for w in words if w.text in _HOLDING_COLUMNS}, names[0].x0))
    return halves


def _holding(words: list[Word], half: _Half) -> tuple[str, Decimal]:
    # The report's code, before the name.
    words = [w for w in words if w.x1 > half.name + 2]
    name = clean(" ".join(w.text for w in words if not _AMOUNT.fullmatch(w.text)))
    shares: dict[str, Decimal] = {}
    for word in words:
        if _AMOUNT.fullmatch(word.text):
            column = nearest_column(word, half.columns)
            if column in shares:
                raise LayoutError(f"{name}: two amounts under {column}")
            shares[column] = amount(word.text)
    if any(column != "普通" and value for column, value in shares.items()):
        raise LayoutError(f"{name}: margin, short, or pledged shares, a layout not seen yet")
    if not name or "普通" not in shares:
        raise LayoutError(f"{' '.join(w.text for w in words)}: not a name and its shares")
    return name, shares["普通"]


def _detail(line: Line) -> Trade:
    if not isinstance(line.detail, Trade):
        raise TypeError(f"{line.date} {line.description}: not a trade")
    return line.detail


def _checks(trades: list[Line], totals: _Totals | None) -> list[Check]:
    """The trades against the totals row, each column a check of its own; none without trades to total."""
    if totals is None:
        return []
    details = [_detail(line) for line in trades]
    return [
        Check("價金", _CURRENCY, sum((t.amount for t in details), Decimal(0)), totals.amount),
        Check("手續費", _CURRENCY, sum((t.fee for t in details), Decimal(0)), totals.fee),
        Check("交易稅", _CURRENCY, sum((t.tax for t in details), Decimal(0)), totals.tax),
        Check("應收付金額", _CURRENCY, sum((t.net for t in details), Decimal(0)), totals.net),
    ]
